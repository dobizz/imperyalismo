package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// The requests of the fake store behave like those of the database, which internal/store tests. All are for alice.

func (f *fakeStore) find(is func(store.AgentRequest) bool) (*store.AgentRequest, error) {
	if f.err != nil {
		return nil, f.err
	}
	i := slices.IndexFunc(f.asked, is)
	if i < 0 {
		return &store.AgentRequest{}, store.ErrNotFound
	}
	r := &f.asked[i]
	if r.State == store.RequestWaiting && !r.Confirmed && !r.ExpiresAt.After(time.Now()) {
		r.State = store.RequestExpired
	}
	return r, nil
}

func (f *fakeStore) AgentRequest(_ context.Context, _ store.MatchID, user store.UserID, id store.CommandID) (store.AgentRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, err := f.find(func(r store.AgentRequest) bool { return user == "alice" && r.Client == id.String() })
	if err != nil {
		return store.AgentRequest{}, err
	}
	return *r, nil
}

func (f *fakeStore) AskPlayer(_ context.Context, n store.NewAgentRequest) (store.AgentRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	waiting := 0
	for _, r := range f.asked {
		if r.State == store.RequestWaiting {
			waiting++
		}
	}
	switch {
	case f.err != nil:
		return store.AgentRequest{}, f.err
	case n.Right.Grant != "grant":
		return store.AgentRequest{}, store.ErrNotFound
	case waiting >= store.MaxWaiting:
		return store.AgentRequest{}, &store.TooManyRequests{Wait: 7 * time.Hour}
	}
	f.asked = append(f.asked, store.AgentRequest{
		ID: commandID(900 + len(f.asked)), Match: n.Match, Client: n.ID.String(), Payload: n.Payload, Shown: n.Shown,
		State: store.RequestWaiting, ExpiresAt: time.Now().Add(24 * time.Hour),
	})
	return f.asked[len(f.asked)-1], nil
}

func (f *fakeStore) PlayerRequest(_ context.Context, user store.UserID, id string) (store.AgentRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, err := f.find(func(r store.AgentRequest) bool { return user == "alice" && r.ID == id })
	if err != nil {
		return store.AgentRequest{}, err
	}
	return *r, nil
}

func (f *fakeStore) AnswerRequest(_ context.Context, user store.UserID, id string, confirm bool) (store.AgentRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, err := f.find(func(r store.AgentRequest) bool { return user == "alice" && r.ID == id })
	switch {
	case err != nil:
		return store.AgentRequest{}, err
	case r.Confirmed && confirm, r.State == store.RequestDeclined && !confirm:
		return *r, nil
	case r.State != store.RequestWaiting || r.Confirmed:
		return store.AgentRequest{}, store.ErrAnswered
	}
	if r.Confirmed = confirm; !confirm {
		r.State = store.RequestDeclined
	}
	return *r, nil
}

func (f *fakeStore) FinishRequest(_ context.Context, id string, result int, tick int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, err := f.find(func(r store.AgentRequest) bool { return r.ID == id })
	if err == nil {
		r.State, r.Result, r.Tick = store.RequestConfirmed, result, tick
	}
	return err
}

func treaty(n int, c *pb.Command) *pb.ClientMessage {
	c.ClientCommandId = commandID(n)
	return &pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: c}}
}

func vassalage(vassal pb.TreatySide) []*pb.TreatyTerm {
	return []*pb.TreatyTerm{{Term: &pb.TreatyTerm_Vassalage{Vassalage: &pb.TreatyVassalage{Vassal: vassal, TributePercent: 10}}}}
}

func propose(n int, nation string, terms []*pb.TreatyTerm) *pb.ClientMessage {
	return treaty(n, &pb.Command{Intention: &pb.Command_ProposeTreaty{ProposeTreaty: &pb.ProposeTreaty{Nation: nation, Terms: terms}}})
}

func accept(n int, nation string, number uint32) *pb.ClientMessage {
	return treaty(n, &pb.Command{Intention: &pb.Command_AcceptTreaty{AcceptTreaty: &pb.AcceptTreaty{Nation: nation, Number: number}}})
}

const sender, other = pb.TreatySide_TREATY_SIDE_SENDER, pb.TreatySide_TREATY_SIDE_OTHER

func (s *site) wantHeld(when string, m *pb.ClientMessage, want store.RequestState) {
	s.t.Helper()
	result, err := s.gateway.Order(s.t.Context(), aliceAgent, m.GetCommand())
	var held *Held
	if result != nil || !errors.As(err, &held) || held.State != want || held.Until.IsZero() || held.Error() == "" {
		s.t.Errorf("%s: %v, %v, want it held and %s", when, result, err, want)
	}
}

// What alice's agent gives away waits for alice, and runs as her own command once she says yes.
func TestCedingWaitsForThePlayer(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		w := &watcher{}
		s.gateway.config.Signals = w
		bob, _ := s.join("bob")
		bob.say(propose(1, "venice", vassalage(other)))
		bob.wantResult(1, codeAccepted, uint32(s.match.Tick()+2)) //nolint:gosec // Few.

		yes := accept(1, "ming_china", 1)
		if _, err := s.try(yes); !errors.As(err, new(*Held)) {
			t.Errorf("tried: %v", err)
		}
		time.Sleep(time.Minute)
		for range 3 {
			s.wantHeld("asked", yes, store.RequestWaiting)
		}
		time.Sleep(time.Minute)
		if got := s.sources(); !slices.Equal(got, []store.Source{store.SourceWeb}) || len(s.store.asked) != 1 {
			t.Errorf("the log has commands from %v, and there are %d requests", got, len(s.store.asked))
		}
		var q Question
		var term pb.TreatyTerm
		if err := json.Unmarshal(s.store.asked[0].Shown, &q); err != nil || q.Kind != "accept" || q.Nation != "ming_china" || len(q.Terms) != 1 {
			t.Fatalf("the question is %s, %v", s.store.asked[0].Shown, err)
		}
		if err := protojson.Unmarshal(q.Terms[0], &term); err != nil || term.GetVassalage().GetVassal() != sender {
			t.Errorf("the term is %v, %v", &term, err)
		}
		s.wantOrder("another with the ID", <-s.orderSoon(accept(1, "ottoman_empire", 1)), 0, 0, 0, ErrIDUsed)

		// Nobody else can answer, and nothing that the agent knows names the request.
		for user, id := range map[store.UserID]string{"bob": commandID(900), "alice": commandID(1)} {
			if _, err := s.gateway.Confirm(t.Context(), user, id); !errors.Is(err, ErrNoRequest) {
				t.Errorf("%s confirms %s: %v", user, id, err)
			}
			if err := s.gateway.Decline(t.Context(), user, id); !errors.Is(err, ErrNoRequest) {
				t.Errorf("%s declines %s: %v", user, id, err)
			}
		}

		first, err := s.gateway.Confirm(t.Context(), "alice", commandID(900))
		if err != nil || first.GetCode() != codeAccepted || first.GetTick() == 0 {
			t.Fatalf("confirmed: %v, %v", first, err)
		}
		again, err := s.gateway.Confirm(t.Context(), "alice", commandID(900))
		if err != nil || again.GetCode() != codeAccepted || again.GetTick() != first.GetTick() {
			t.Errorf("confirmed again: %v, %v", again, err)
		}
		if err := s.gateway.Decline(t.Context(), "alice", commandID(900)); !errors.Is(err, ErrAnswered) {
			t.Errorf("no after yes: %v", err)
		}
		s.wantOrder("the agent asks what became of it", <-s.orderSoon(yes), 1, codeAccepted, first.GetTick(), nil)
		if got := s.sources(); !slices.Equal(got, []store.Source{store.SourceWeb, store.SourceWeb}) {
			t.Errorf("the log has commands from %v", got)
		}
		w.want(t)
	})
}

func TestCedingThatIsNotConfirmed(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		w := &watcher{}
		s.gateway.config.Signals = w
		s.wantHeld("asked", propose(1, "ming_china", vassalage(sender)), store.RequestWaiting)
		for range 2 {
			if err := s.gateway.Decline(t.Context(), "alice", commandID(900)); err != nil {
				t.Fatal(err)
			}
		}
		s.wantHeld("declined", propose(1, "ming_china", vassalage(sender)), store.RequestDeclined)
		if _, err := s.gateway.Confirm(t.Context(), "alice", commandID(900)); !errors.Is(err, ErrAnswered) {
			t.Errorf("yes after no: %v", err)
		}
		time.Sleep(time.Minute)
		s.wantHeld("asked", propose(2, "ming_china", vassalage(sender)), store.RequestWaiting)
		s.store.set(func() { s.store.asked[1].ExpiresAt = time.Now() })
		s.wantHeld("ran out", propose(2, "ming_china", vassalage(sender)), store.RequestExpired)
		if _, err := s.gateway.Confirm(t.Context(), "alice", commandID(901)); !errors.Is(err, ErrAnswered) {
			t.Errorf("yes, too late: %v", err)
		}
		time.Sleep(time.Minute)

		// What would be refused is no question to the player, and leaves the sign that it leaves in the match.
		for n, m := range []*pb.ClientMessage{
			propose(10, "atlantis", vassalage(sender)), accept(11, "ming_china", 5),
			treaty(12, &pb.Command{Intention: &pb.Command_AnswerConference{AnswerConference: &pb.AnswerConference{Accept: true, Revision: 1 << 30}}}),
		} {
			s.wantOrder("impossible", <-s.orderSoon(m), 10+n, codeInvalid, 0, nil)
			time.Sleep(time.Minute)
		}
		w.want(t, "invalid target match-1 alice", "invalid target match-1 alice", "invalid target match-1 alice")

		for n := range store.MaxWaiting {
			s.wantHeld("asked", propose(20+n, "ming_china", vassalage(sender)), store.RequestWaiting)
			time.Sleep(time.Minute)
		}
		s.wantSpent("too many", (<-s.orderSoon(propose(30, "ming_china", vassalage(sender)))).err, BudgetRequests, 7*time.Hour)
		resign := treaty(31, &pb.Command{Intention: &pb.Command_Resign{Resign: &pb.Resign{}}})
		s.wantOrder("resign", <-s.orderSoon(resign), 0, 0, 0, ErrPlayerOnly)
		s.wantSpent("tries cost", (<-s.orderSoon(propose(32, "ming_china", vassalage(sender)))).err, BudgetRequests, 7*time.Hour)
		wait.UseUp(t, "the budget for previews", func() bool { return s.gateway.config.Limits.Preview(matchID, 1) })
		s.wantSpent("too fast", (<-s.orderSoon(propose(33, "ming_china", vassalage(sender)))).err, BudgetDryRuns, previewEvery)
		time.Sleep(time.Minute)
		if len(s.sources()) > 0 {
			t.Error("a command is in the log")
		}

		gone := aliceAgent
		gone.Right.Grant = "revoked"
		if _, err := s.gateway.Order(t.Context(), gone, propose(40, "ming_china", vassalage(sender)).GetCommand()); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("without a grant: %v", err)
		}
		// The browser of alice needs nobody's consent, and its IDs are taken for the agent too.
		alice, _ := s.join("alice")
		alice.say(propose(50, "ming_china", vassalage(sender)))
		alice.wantResult(50, codeAccepted, uint32(s.match.Tick()+2)) //nolint:gosec // Few.
		s.wantOrder("the ID of the browser", <-s.orderSoon(propose(50, "ming_china", vassalage(sender))), 0, 0, 0, ErrIDUsed)
	})
}

// failingMatch fails where a test wants it to.
type failingMatch struct {
	*fakeRunning
	look, cedes, confirm error
	view                 *pb.ViewSnapshot
	ran                  match.Ran
}

func (m *failingMatch) Look(ctx context.Context, seat kernel.Seat) (*pb.ViewSnapshot, error) {
	if m.view != nil || m.look != nil {
		return m.view, m.look
	}
	return m.fakeRunning.Look(ctx, seat)
}

func (m *failingMatch) Cedes(ctx context.Context, seat kernel.Seat, payload []byte) (gives, unsure bool, err error) {
	if m.cedes != nil {
		return false, false, m.cedes
	}
	return m.fakeRunning.Cedes(ctx, seat, payload)
}

func (m *failingMatch) Try(context.Context, kernel.Seat, []byte) (kernel.Result, error) {
	return kernel.Accepted, nil
}

func (m *failingMatch) Confirm(context.Context, kernel.Seat, kernel.CommandID, []byte) (match.Ran, error) {
	return m.ran, m.confirm
}

// A failure never lets anything through, and the player can say yes again.
func TestCedingWhenThingsFail(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		bob, _ := s.join("bob")
		bob.say(propose(1, "venice", vassalage(other)))
		bob.wantResult(1, codeAccepted, uint32(s.match.Tick()+2)) //nolint:gosec // Few.
		m := &failingMatch{fakeRunning: s.match}
		here := true
		s.gateway.config.Running = func(store.MatchID) (Match, bool) { return m, here }
		order := func(when string, c *pb.ClientMessage, want error) {
			t.Helper()
			if result, err := s.gateway.Order(t.Context(), aliceAgent, c.GetCommand()); err == nil || want != nil && !errors.Is(err, want) {
				t.Errorf("%s: %v, %v, want %v", when, result, err, want)
			}
			time.Sleep(time.Minute)
		}
		m.cedes = match.ErrGameOver
		order("the game is over", accept(1, "ming_china", 1), ErrNoSeat)
		if _, err := s.try(accept(1, "ming_china", 1)); !errors.Is(err, ErrNoSeat) {
			t.Errorf("tried when the game is over: %v", err)
		}
		m.cedes, m.look = nil, match.ErrStopped
		order("the match stops", accept(1, "ming_china", 1), ErrNotHere)
		m.look, m.view = nil, &pb.ViewSnapshot{}
		s.wantOrder("the proposal has just gone", <-s.orderSoon(accept(1, "ming_china", 1)), 1, codeInvalid, 0, nil)
		talks := &pb.Command{Intention: &pb.Command_AnswerConference{AnswerConference: &pb.AnswerConference{Accept: true, Revision: 5}}}
		if _, ok, err := s.gateway.question(t.Context(), m, 1, talks); ok || err != nil {
			t.Errorf("the conference has just gone: %t, %v", ok, err)
		}
		m.view.PeaceTalks = &pb.PeaceTalks{Conferences: []*pb.PeaceConference{{Nation: "venice", Revision: 5}}}
		if text, ok, err := s.gateway.question(t.Context(), m, 1, talks); !ok || err != nil || !json.Valid(text) {
			t.Errorf("a conference: %s, %t, %v", text, ok, err)
		}
		if _, _, err := s.gateway.question(t.Context(), m, 1, train(1, "x").GetCommand()); err == nil {
			t.Error("a question about nothing")
		}
		m.view = nil
		s.store.set(func() { s.store.err = errDatabase })
		order("no database", accept(1, "ming_china", 1), errDatabase)
		if _, err := s.gateway.Confirm(t.Context(), "alice", commandID(900)); !errors.Is(err, errDatabase) {
			t.Errorf("confirmed without a database: %v", err)
		}
		s.store.set(func() { s.store.err = nil })
		time.Sleep(time.Minute)

		s.wantHeld("asked", accept(1, "ming_china", 1), store.RequestWaiting)
		confirm := func(when string, want error) {
			t.Helper()
			if result, err := s.gateway.Confirm(t.Context(), "alice", commandID(900)); !errors.Is(err, want) {
				t.Errorf("%s: %v, %v, want %v", when, result, err, want)
			}
		}
		here = false
		confirm("the match runs elsewhere", ErrNotHere)
		if s.store.asked[0].Confirmed {
			t.Error("the answer is kept, but nothing ran")
		}
		here = true
		seats := s.match.Seats()
		s.match.set(nil)
		confirm("no seat", ErrNoSeat)
		s.match.set(seats)
		m.confirm = match.ErrStopped
		confirm("the match stops", ErrNotHere)
		m.confirm = match.ErrRefused
		confirm("the log refuses", ErrNoSeat)
		m.confirm, m.ran = nil, match.Ran{Result: kernel.RateLimited}
		confirm("too much at once", nil)
		if s.store.asked[0].State != store.RequestWaiting {
			t.Error("the player cannot try again")
		}
		wait.UseUp(t, "the budget for messages", func() bool { return s.gateway.config.Limits.Message(matchID, 1) == Allowed })
		if result, err := s.gateway.Confirm(t.Context(), "alice", commandID(900)); err != nil || result.GetCode() != codeRateLimited {
			t.Errorf("too many messages: %v, %v", result, err)
		}
		time.Sleep(time.Minute)
		s.store.set(func() { s.store.asked[0].Payload = []byte{0xff} })
		if _, err := s.gateway.Confirm(t.Context(), "alice", commandID(900)); err == nil {
			t.Error("confirmed what cannot be read")
		}
		order("a request that cannot be read", accept(1, "ming_china", 1), nil)
	})
}

// SaveAgentChat is SaveChat with an ID that counts once.
func (f *fakeStore) SaveAgentChat(
	ctx context.Context, id store.MatchID, user store.UserID, from store.AgentMessage, recipient int, body string,
) (store.ChatMessage, store.UserID, error) {
	f.mu.Lock()
	for _, m := range f.chat.messages {
		if m.id == from.ID && m.from == user {
			f.mu.Unlock()
			if m.Body == body && m.Recipient == recipient {
				return store.ChatMessage{}, "", store.ErrSaid
			}
			return store.ChatMessage{}, "", store.ErrSaidOther
		}
	}
	f.mu.Unlock()
	if from.Right.Grant != "grant" {
		return store.ChatMessage{}, "", store.ErrNotGranted
	}
	m, reader, err := f.SaveChat(ctx, id, user, recipient, body)
	if err == nil {
		f.set(func() { f.chat.messages[len(f.chat.messages)-1].id = from.ID })
	}
	return m, reader, err
}

func TestAnAgentWrites(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		say := func(when string, n int, to, body string, want pb.ChatResultCode, wantErr error) {
			t.Helper()
			code, err := s.gateway.Say(t.Context(), aliceAgent, commandID(n), &pb.SendChat{Recipient: to, Body: body})
			if code != want || !errors.Is(err, wantErr) {
				t.Errorf("%s: %v, %v, want %v, %v", when, code, err, want, wantErr)
			}
			time.Sleep(chatEvery)
		}
		say("to a room without a socket", 1, "", "hello", done, nil)
		if len(s.gateway.rooms) != 0 {
			t.Error("the room is kept")
		}
		alice, _ := s.join("alice")
		bob, _ := s.join("bob")
		synctest.Wait() // Until both have the history, or the message could come with it.
		say("to one", 2, "ming_china", "a\nsecret", done, nil)
		for name, p := range map[string]*player{"alice": alice, "bob": bob} {
			got := p.until("what the agent wrote", func(m *pb.ServerMessage) bool { return m.GetChatMessage() != nil }).GetChatMessage()
			if got.GetSender() != "venice" || got.GetRecipient() != "ming_china" || got.GetBody() != "a secret" {
				t.Errorf("%s reads %v", name, got)
			}
		}
		say("the same again", 2, "ming_china", "a\nsecret", done, nil)
		say("another with the ID", 2, "", "a secret", 0, ErrIDUsed)
		if n := len(s.store.chat.messages); n != 2 {
			t.Errorf("%d messages are stored", n)
		}
		say("nothing", 3, "", " \n", badText, nil)
		say("to nobody", 3, "atlantis", "hello", pb.ChatResultCode_CHAT_RESULT_CODE_INVALID_NATION, nil)
		if code, err := s.gateway.Say(t.Context(), aliceAgent, "7", &pb.SendChat{Body: "hello"}); code != 0 || !errors.Is(err, ErrCommandID) {
			t.Errorf("no ID: %v, %v", code, err)
		}
		gone := aliceAgent
		gone.Right.Grant = "revoked"
		if _, err := s.gateway.Say(t.Context(), gone, commandID(4), &pb.SendChat{Body: "hello"}); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("without a grant: %v", err)
		}
		gone.No = 2
		if _, err := s.gateway.Say(t.Context(), gone, commandID(4), &pb.SendChat{Body: "hello"}); !errors.Is(err, ErrNoSeat) {
			t.Errorf("for another seat: %v", err)
		}
		s.store.set(func() { s.store.chat.err = store.ErrMuted })
		say("muted by a moderator", 5, "", "hello", pb.ChatResultCode_CHAT_RESULT_CODE_FORBIDDEN, nil)
		s.store.set(func() { s.store.chat.err = errDatabase })
		say("no database", 5, "", "hello", pb.ChatResultCode_CHAT_RESULT_CODE_FAILED, nil)
		s.store.set(func() { s.store.chat.err = nil })

		// The agent leaves some of what the seat may say to the player.
		time.Sleep(time.Minute)
		said := 0
		for n := range chatBurst + 2 {
			if code, _ := s.gateway.Say(t.Context(), aliceAgent, commandID(50+n), &pb.SendChat{Body: "hello"}); code == done {
				said++
			}
		}
		if said != chatBurst-2 || !s.gateway.config.Limits.Chat(matchID, 1) || !s.gateway.config.Limits.Chat(matchID, 1) || s.gateway.config.Limits.Chat(matchID, 1) {
			t.Errorf("the agent wrote %d messages, or left too much or too little", said)
		}
		synctest.Wait()
	})
}
