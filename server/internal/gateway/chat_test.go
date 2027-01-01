package gateway

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// fakeChat keeps the chat of one match, as the database does.
type fakeChat struct {
	match    *fakeRunning
	messages []fakeMessage
	muted    map[store.UserID][]int
	err      error
	// A question waits for its answer until these are closed, unless they are nil. What it does is done by then.
	hold, holdHistory chan struct{}
}

type fakeMessage struct {
	store.ChatMessage
	id       store.CommandID // Of an agent.
	from, to store.UserID
}

// seats returns the seat of a player and another one. The caller holds the lock.
func (f *fakeStore) seats(user store.UserID, other int) (own, second store.Seat, err error) {
	if f.chat.err != nil {
		return own, second, f.chat.err
	}
	for _, s := range f.chat.match.Seats() {
		if s.User == user {
			own = s
		}
		if s.No == other {
			second = s
		}
	}
	if own.No == 0 || other != 0 && second.No == 0 || own.No == other {
		return own, second, store.ErrNotFound
	}
	return own, second, nil
}

// SaveChat keeps the message even if ctx ends before the answer, as the database may do.
func (f *fakeStore) SaveChat(ctx context.Context, _ store.MatchID, user store.UserID, recipient int, body string) (store.ChatMessage, store.UserID, error) {
	f.mu.Lock()
	hold := f.chat.hold
	own, other, err := f.seats(user, recipient)
	if err != nil {
		f.mu.Unlock()
		return store.ChatMessage{}, "", err
	}
	m := store.ChatMessage{Sender: own.No, Author: user, Recipient: recipient, Body: body, SentAt: time.Now()}
	f.chat.messages = append(f.chat.messages, fakeMessage{ChatMessage: m, from: user, to: other.User})
	f.mu.Unlock()
	if hold != nil {
		// Ends without a limit: the test closes hold, in a bubble.
		<-hold
	}
	if err := ctx.Err(); err != nil {
		return store.ChatMessage{}, "", err
	}
	return m, other.User, nil
}

func (f *fakeStore) Chat(_ context.Context, _ store.MatchID, user store.UserID, most int) (store.Chat, error) {
	f.mu.Lock()
	hold := f.chat.holdHistory
	if hold != nil {
		// Ends without a limit: as above.
		defer func() { <-hold }()
	}
	defer f.mu.Unlock() // Runs before the wait.
	if f.chat.err != nil {
		return store.Chat{}, f.chat.err
	}
	known := store.Chat{Muted: slices.Clone(f.chat.muted[user])}
	for _, m := range f.chat.messages {
		if (m.Recipient == 0 || m.from == user || m.to == user) && !slices.Contains(known.Muted, m.Sender) {
			known.Messages = append(known.Messages, m.ChatMessage)
		}
	}
	known.Messages = known.Messages[max(0, len(known.Messages)-most):]
	return known, nil
}

func (f *fakeStore) MuteChat(_ context.Context, _ store.MatchID, user store.UserID, seat int, muted bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, _, err := f.seats(user, seat); err != nil {
		return err
	}
	kept := slices.DeleteFunc(slices.Clone(f.chat.muted[user]), func(s int) bool { return s == seat })
	if muted {
		kept = append(kept, seat)
	}
	f.chat.muted[user] = kept
	return nil
}

const (
	done          = pb.ChatResultCode_CHAT_RESULT_CODE_DONE
	chatLimited   = pb.ChatResultCode_CHAT_RESULT_CODE_RATE_LIMITED
	badText       = pb.ChatResultCode_CHAT_RESULT_CODE_INVALID_TEXT
	badNation     = pb.ChatResultCode_CHAT_RESULT_CODE_INVALID_NATION
	chatForbidden = pb.ChatResultCode_CHAT_RESULT_CODE_FORBIDDEN
	chatFailed    = pb.ChatResultCode_CHAT_RESULT_CODE_FAILED
	aliceNation   = "venice"
	bobNation     = "ming_china"
	botNation     = "ottoman_empire"
	toEverybody   = ""
	secretInText  = "SECRETPLAN"
)

func sendChat(nonce uint32, recipient, body string) *pb.ClientMessage {
	return &pb.ClientMessage{Message: &pb.ClientMessage_SendChat{SendChat: &pb.SendChat{Nonce: nonce, Recipient: recipient, Body: body}}}
}

func mute(nonce uint32, nation string, muted bool) *pb.ClientMessage {
	return &pb.ClientMessage{Message: &pb.ClientMessage_MuteNation{MuteNation: &pb.MuteNation{Nonce: nonce, Nation: nation, Muted: muted}}}
}

// heard is what a client got of the chat, in order: "sender>recipient: text", or a history in brackets.
type heard struct {
	lines   []string
	results []pb.ChatResultCode
	muted   []string
}

func line(m *pb.ChatMessage) string {
	return m.GetSender() + ">" + m.GetRecipient() + ": " + m.GetBody()
}

// chatUntil reads until the answers to n requests have come, or, if n is 0, until a pong.
func (p *player) chatUntil(n int) (got heard) {
	p.t.Helper()
	if n == 0 {
		synctest.Wait() // Whatever is under way, such as the history, comes before the pong.
		p.say(ping(99))
	}
	p.until("the chat", func(m *pb.ServerMessage) bool {
		if h := m.GetChatHistory(); h != nil {
			var lines []string
			for _, m := range h.GetMessages() {
				lines = append(lines, line(m))
			}
			got.lines = append(got.lines, "["+strings.Join(lines, "|")+"]")
			got.muted = h.GetMuted()
		}
		if m.GetChatMessage() != nil {
			got.lines = append(got.lines, line(m.GetChatMessage()))
		}
		if r := m.GetChatResult(); r != nil {
			got.results = append(got.results, r.GetCode())
		}
		return n == 0 && m.GetPong() != nil || n > 0 && len(got.results) == n
	})
	return got
}

func (p *player) wantChat(name string, n int, lines []string, results ...pb.ChatResultCode) {
	p.t.Helper()
	synctest.Wait() // What others said has arrived in the line of this socket.
	if got := p.chatUntil(n); !slices.Equal(got.lines, lines) || !slices.Equal(got.results, results) {
		p.t.Errorf("%s: heard %q with %v, want %q with %v", name, got.lines, got.results, lines, results)
	}
}

func TestChatReachesThoseWhoMayReadIt(t *testing.T) {
	inBubble(t, func(_ *testing.T, s *site) {
		seats := s.match.Seats()
		seats = append(seats, store.Seat{No: 5, Nation: "spain", User: "carol", Controller: store.ControllerHuman})
		s.match.set(seats)
		alice, bob := s.connect("alice"), s.connect("bob")
		alice.say(hello(protocolVersion))
		bob.say(hello(protocolVersion))
		alice.wantChat("history of alice", 0, []string{"[]"})
		bob.wantChat("history of bob", 0, []string{"[]"})

		alice.say(sendChat(1, toEverybody, " <b>Hello</b>\nall "))
		alice.wantChat("sender", 1, []string{"venice>: <b>Hello</b> all"}, done)
		bob.say(sendChat(2, aliceNation, "only you"))
		bob.wantChat("bob", 1, []string{"venice>: <b>Hello</b> all", "ming_china>venice: only you"}, done)
		alice.wantChat("alice", 0, []string{"ming_china>venice: only you"})

		// The seat of a bot can be written to. Nobody else hears of it, and the answer is the same.
		alice.say(sendChat(3, botNation, "peace?"))
		alice.wantChat("to a bot", 1, []string{"venice>ottoman_empire: peace?"}, done)
		alice.say(sendChat(4, "spain", "psst"))
		alice.wantChat("to spain", 1, []string{"venice>spain: psst"}, done)
		bob.wantChat("bob does not hear", 0, nil)

		// After a reload the history has what the player may read.
		bob = s.connect("bob")
		bob.say(hello(protocolVersion))
		bob.wantChat("history", 0, []string{"[venice>: <b>Hello</b> all|ming_china>venice: only you]"})
	})
}

func TestChatSaysWhenItWasSent(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		alice.say(sendChat(7, toEverybody, "hi"))
		result := alice.until("the result", func(m *pb.ServerMessage) bool {
			if got := m.GetChatMessage(); got != nil {
				if want := (&pb.ChatMessage{Sender: aliceNation, Body: "hi", SentAt: time.Now().Unix()}); !proto.Equal(got, want) {
					t.Errorf("message %v, want %v", got, want)
				}
			}
			return m.GetChatResult() != nil
		})
		if result.GetChatResult().GetNonce() != 7 {
			t.Errorf("result %v", result)
		}
	})
}

func TestChatRefusals(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		bob, _ := s.join("bob")
		alice.chatUntil(0)
		bob.chatUntil(0)
		for name, tt := range map[string]struct {
			message *pb.ClientMessage
			want    pb.ChatResultCode
		}{
			"nothing left":    {sendChat(1, toEverybody, " \u200b\n"), badText},
			"too long":        {sendChat(1, bobNation, strings.Repeat("a", 501)), badText},
			"no such nation":  {sendChat(1, "atlantis", secretInText), badNation},
			"to oneself":      {sendChat(1, aliceNation, secretInText), badNation},
			"mute nobody":     {mute(1, "", true), badNation},
			"mute no such":    {mute(1, "atlantis", true), badNation},
			"mute oneself":    {mute(1, aliceNation, true), badNation},
			"unmute, already": {mute(1, bobNation, false), done},
		} {
			alice.say(tt.message)
			if got := alice.chatUntil(1).results; got[0] != tt.want {
				t.Errorf("%s: %v, want %v", name, got, tt.want)
			}
			rest(chatEvery, alice, bob)
		}
		// A moderator has forbidden alice to write.
		s.store.set(func() { s.store.chat.err = store.ErrMuted })
		alice.say(sendChat(2, toEverybody, secretInText))
		alice.wantChat("the player learns it", 1, nil, chatForbidden)
		bob.wantChat("nobody else does", 0, nil)
		if logs := s.logs.String(); logs != "" {
			t.Errorf("refusals are in the log:\n%s", logs)
		}
	})
}

// Too much chat is answered and never closes the socket, whatever bucket is empty.
func TestChatIsLimited(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		alice.chatUntil(0)
		for n := range uint32(chatBurst) {
			alice.say(sendChat(n, toEverybody, "hi"))
		}
		alice.say(sendChat(6, toEverybody, "hi"))
		alice.say(mute(7, bobNation, true))
		results := alice.chatUntil(chatBurst + 2).results
		slices.Sort(results)
		if want := []pb.ChatResultCode{done, done, done, done, done, chatLimited, chatLimited}; !slices.Equal(results, want) {
			t.Errorf("results %v, want %v", results, want)
		}
		alice.say(train(1, s.province(1))) // Commands have a bucket of their own.
		if got := alice.result().GetCode(); got != pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED {
			t.Errorf("command: %v", got)
		}
		rest(chatEvery, alice)
		alice.say(sendChat(8, toEverybody, "again"))
		if got := alice.chatUntil(1).results; got[0] != done {
			t.Errorf("after a pause: %v", got)
		}

		rest(chatBurst*chatEvery, alice)
		alice.send(messageBurst, ping(1))
		alice.say(sendChat(9, toEverybody, "hi"))
		alice.say(mute(10, bobNation, true))
		if got := alice.chatUntil(2).results; got[0] != chatLimited || got[1] != chatLimited {
			t.Errorf("without a token for messages: %v", got)
		}
	})
}

func TestMute(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		bob, _ := s.join("bob")
		alice.chatUntil(0)
		bob.chatUntil(0)
		alice.say(sendChat(1, toEverybody, "one"))
		alice.wantChat("alice", 1, []string{"venice>: one"}, done)
		bob.wantChat("bob", 0, []string{"venice>: one"})

		bob.say(mute(1, aliceNation, true))
		synctest.Wait()
		if got := bob.chatUntil(1); !slices.Equal(got.lines, []string{"[]"}) || !slices.Equal(got.muted, []string{aliceNation}) {
			t.Errorf("after the mute: %+v", got)
		}
		alice.say(sendChat(2, bobNation, "two"))
		alice.wantChat("the muted player sees no difference", 1, []string{"venice>ming_china: two"}, done)
		bob.say(sendChat(2, aliceNation, "three"))
		bob.wantChat("bob hears only himself", 1, []string{"ming_china>venice: three"}, done)

		bob, _ = s.join("bob")
		synctest.Wait()
		bob.say(mute(3, aliceNation, false))
		if got := bob.chatUntil(1); !slices.Equal(got.lines[len(got.lines)-1:], []string{"[venice>: one|venice>ming_china: two|ming_china>venice: three]"}) || len(got.muted) != 0 {
			t.Errorf("after the end of the mute: %+v", got)
		}
		alice.say(sendChat(4, toEverybody, "four"))
		alice.wantChat("alice", 1, []string{"ming_china>venice: three", "venice>: four"}, done)
		bob.wantChat("bob hears again", 0, []string{"venice>: four"})
	})
}

// All readers get the messages in the same order.
func TestChatHasOneOrder(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		bob, _ := s.join("bob")
		alice.chatUntil(0)
		bob.chatUntil(0)
		for n := range uint32(chatBurst) {
			alice.say(sendChat(n, toEverybody, "a"+string('0'+rune(n)))) //nolint:gosec // A digit.
			bob.say(sendChat(n, toEverybody, "b"+string('0'+rune(n))))   //nolint:gosec // A digit.
		}
		synctest.Wait()
		one, two := alice.chatUntil(0).lines, bob.chatUntil(0).lines
		if len(one) != 2*chatBurst || !slices.Equal(one, two) {
			t.Errorf("alice heard %q, bob %q", one, two)
		}
	})
}

// Whoever joins while a message is saved gets it once, in the history or after it.
func TestChatWhileSomebodyJoins(t *testing.T) {
	for name, tt := range map[string]struct {
		saveFirst bool
		want      []string
	}{
		"the save is first":    {true, []string{"[venice>: hi]"}},
		"the history is first": {false, []string{"[]", "venice>: hi"}},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(_ *testing.T, s *site) {
				alice, _ := s.join("alice")
				alice.chatUntil(0)
				hold := make(chan struct{})
				var bob *player
				// Whoever is second waits for a lock, during which synctest.Wait would not return.
				if tt.saveFirst {
					s.store.set(func() { s.store.chat.hold = hold })
					alice.say(sendChat(1, toEverybody, "hi"))
					synctest.Wait()
					bob, _ = s.join("bob")
				} else {
					s.store.set(func() { s.store.chat.holdHistory = hold })
					bob, _ = s.join("bob")
					synctest.Wait()
					alice.say(sendChat(1, toEverybody, "hi"))
				}
				close(hold)
				bob.wantChat("bob", 0, tt.want)
				alice.wantChat("alice", 1, []string{"venice>: hi"}, done)
			})
		})
	}
}

// The database may keep a message whose sender leaves while it is saved, so the others must get it. What waits behind it
// is not saved any more.
func TestChatOfASenderWhoLeaves(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		bob, _ := s.join("bob")
		alice.chatUntil(0)
		bob.chatUntil(0)
		hold := make(chan struct{})
		s.store.set(func() { s.store.chat.hold = hold })
		alice.say(sendChat(1, toEverybody, "one"))
		alice.say(sendChat(2, toEverybody, "two"))
		synctest.Wait()
		_ = alice.conn.CloseNow()
		synctest.Wait()
		close(hold)
		bob.wantChat("bob", 0, []string{"venice>: one"})
		s.store.set(func() {
			if n := len(s.store.chat.messages); n != 1 {
				t.Errorf("%d messages were saved, want 1", n)
			}
		})
	})
}

func TestChatWithoutTheDatabase(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		s.store.set(func() { s.store.chat.err = errDatabase })
		alice, _ := s.join("alice")
		alice.wantChat("no history yet", 0, nil)
		s.store.set(func() { s.store.chat.err = nil })
		time.Sleep(historyRetry)
		alice.wantChat("the history comes later", 0, []string{"[]"})

		s.store.set(func() { s.store.chat.err = errDatabase })
		alice.say(sendChat(1, bobNation, secretInText))
		alice.wantChat("message", 1, nil, chatFailed)
		alice.say(mute(2, bobNation, true))
		alice.wantChat("mute", 1, nil, chatFailed)

		// A socket that leaves while it waits for its history is gone at once.
		bob, _ := s.join("bob")
		synctest.Wait()
		_ = bob.conn.CloseNow()
		synctest.Wait()
		logs := s.logs.String()
		if strings.Contains(logs, secretInText) || strings.Contains(logs, "alice") || strings.Count(logs, "chat failed") != 4 {
			t.Errorf("want four failures without the text or the player in the log:\n%s", logs)
		}
	})
}

// While the database is slow, only so much waits for it.
func TestTooMuchChatWaits(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		hold := make(chan struct{})
		s.store.chat.hold = hold
		alice, _ := s.join("alice")
		alice.chatUntil(0)
		for n := range uint32(maxTalk + 1) { // One is with the database.
			alice.say(sendChat(n, toEverybody, "hi"))
			synctest.Wait()
			rest(chatEvery, alice)
		}
		alice.say(sendChat(99, toEverybody, "hi"))
		alice.wantChat("no place", 1, nil, chatLimited)
		close(hold)
		results := alice.chatUntil(maxTalk + 1).results
		if slices.Contains(results, chatLimited) {
			t.Errorf("results %v", results)
		}
	})
}

// rest lets time pass while clients go on to read, and fails if one hears something of the chat.
func rest(d time.Duration, players ...*player) {
	for range d / step {
		time.Sleep(step)
		for _, p := range players {
			p.until("a view", func(m *pb.ServerMessage) bool {
				if m.GetChatMessage() != nil || m.GetChatResult() != nil {
					p.t.Errorf("heard %v", m)
				}
				return m.GetViewDelta() != nil || m.GetViewSnapshot() != nil
			})
		}
	}
}

// Somebody who takes no messages is cut off, and does not hold up the others.
func TestChatToAFullClient(t *testing.T) {
	ctx, end := context.WithCancelCause(t.Context())
	s := &socket{ctx: ctx, end: end, out: newOutbox()}
	for range maxReplies {
		s.tell(&pb.ServerMessage{})
	}
	if ctx.Err() != nil {
		t.Fatal("cut off too early")
	}
	s.tell(&pb.ServerMessage{})
	if got := context.Cause(ctx); !errors.Is(got, errTooSlow) {
		t.Errorf("ended with %v", got)
	}
}

// An agent reads what a new socket of its player gets, without waiting for those who write, and the names of the seat list.
func TestAnAgentReadsTheChat(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		seats := s.match.Seats()
		for i := range seats {
			seats[i].PlayerName = "Name of " + seats[i].Nation // Of the bot too: the player that it stands in for.
		}
		s.match.set(append(seats, store.Seat{No: 5, Nation: "spain", User: "carol", Controller: store.ControllerHuman}))
		alice, bob := s.connect("alice"), s.connect("bob")
		for _, p := range []*player{alice, bob} {
			p.say(hello(protocolVersion))
			p.chatUntil(0)
		}
		bob.say(sendChat(1, toEverybody, "to all"))
		bob.say(sendChat(2, aliceNation, "to alice"))
		bob.say(sendChat(3, "spain", "to carol"))
		synctest.Wait()
		if _, _, err := s.store.SaveChat(t.Context(), matchID, "carol", 0, "from carol"); err != nil {
			t.Fatal(err)
		}
		wantTalk := func(when string, muted []string, lines ...string) {
			t.Helper()
			talk, err := s.gateway.Talk(t.Context(), aliceAgent)
			var got []string
			for i, m := range talk.History.GetMessages() {
				by := talk.Writers[i]
				got = append(got, fmt.Sprintf("%s (%s, %t)", line(m), by.Name, by.Own))
			}
			if err != nil || !slices.Equal(got, lines) || talk.Nation != aliceNation || !slices.Equal(talk.History.GetMuted(), muted) {
				t.Errorf("%s: %q for %s, muted %v, %v", when, got, talk.Nation, talk.History.GetMuted(), err)
			}
		}
		wantTalk("before a mute", nil, "ming_china>: to all (Name of ming_china, false)", "ming_china>venice: to alice (Name of ming_china, false)", "spain>: from carol (, false)")
		alice.say(mute(1, bobNation, true))
		synctest.Wait()
		wantTalk("after a mute", []string{bobNation}, "spain>: from carol (, false)")

		// Alice writes, and then has the nation in which carol wrote: that is still not hers, and has no name.
		if _, _, err := s.store.SaveChat(t.Context(), matchID, "alice", 0, "from alice"); err != nil {
			t.Fatal(err)
		}
		wantTalk("after her own", []string{bobNation}, "spain>: from carol (, false)", "venice>: from alice (Name of venice, true)")
		changed := s.match.Seats()
		s.store.set(func() {
			for i := range s.store.chat.messages {
				if m := &s.store.chat.messages[i]; m.Body == "from carol" {
					m.Sender = 1
				}
			}
		})
		wantTalk("after a takeover", []string{bobNation}, "venice>: from carol (, false)", "venice>: from alice (Name of venice, true)")
		for i := range changed {
			if changed[i].No == 5 {
				changed[i].User, changed[i].PlayerName = "dora", "Dora"
			}
		}
		s.store.set(func() {
			for i := range s.store.chat.messages {
				if m := &s.store.chat.messages[i]; m.Body == "from carol" {
					m.Sender = 5
				}
			}
		})
		s.match.set(changed)
		wantTalk("after a takeover by another", []string{bobNation}, "spain>: from carol (, false)", "venice>: from alice (Name of venice, true)")

		for want, at := range map[error]AgentSeat{ErrNotHere: {Match: "another", User: "alice", No: 1}, ErrNoSeat: {Match: matchID, User: "alice", No: 2}} {
			if _, err := s.gateway.Talk(t.Context(), at); !errors.Is(err, want) {
				t.Errorf("%+v: %v", at, err)
			}
		}
		s.store.set(func() { s.store.chat.err = errors.New("no database") })
		if _, err := s.gateway.Talk(t.Context(), aliceAgent); err == nil {
			t.Error("no error without a database")
		}
	})
}
