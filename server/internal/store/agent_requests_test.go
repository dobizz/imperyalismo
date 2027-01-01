package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

var ceding = []string{"game:diplomacy"}

// asking is alice with an agent that may do diplomacy.
type asking struct {
	*talking
	right store.AgentRight
}

func newAsking(t *testing.T) *asking {
	t.Helper()
	c := &asking{talking: newTalking(t)}
	if err := c.grant(c.alice, agent, []string{"game:read", "game:diplomacy", "game:chat"}, 0); err != nil {
		t.Fatal(err)
	}
	c.right = store.AgentRight{Grant: c.grantOf(c.alice, agent), Scopes: ceding}
	return c
}

func (c *asking) ask(id byte) (store.AgentRequest, error) {
	return c.store.AskPlayer(c.Context(), store.NewAgentRequest{
		Match: c.match, User: c.alice, Right: c.right, ID: store.CommandID{id}, Payload: []byte{id}, Shown: json.RawMessage(`{"nation": "france"}`),
	})
}

func (c *asking) mustAsk(id byte) store.AgentRequest {
	c.Helper()
	r, err := c.ask(id)
	if err != nil {
		c.Fatal(err)
	}
	return r
}

// state checks what became of a request, and how many wait for the player.
func (c *asking) state(when string, id byte, want store.RequestState, waiting int) store.AgentRequest {
	c.Helper()
	r, err := c.store.AgentRequest(c.Context(), c.match, c.alice, store.CommandID{id})
	if err != nil || r.State != want {
		c.Errorf("%s: %q, %v, want %q", when, r.State, err, want)
	}
	for _, match := range []string{"", string(c.match)} {
		if list, err := c.store.WaitingRequests(c.Context(), c.alice, match); err != nil || len(list) != waiting {
			c.Errorf("%s: %d requests wait, %v, want %d", when, len(list), err, waiting)
		}
	}
	return r
}

func TestAskPlayer(t *testing.T) {
	t.Parallel()
	c := newAsking(t)
	r := c.mustAsk(1)
	if left := time.Until(r.ExpiresAt); r.Match != c.match || r.Client != agent || string(r.Payload) != "\x01" || string(r.Shown) != `{"nation": "france"}` ||
		r.State != store.RequestWaiting || r.Confirmed || left < 23*time.Hour || left > 24*time.Hour || r.ID == (store.CommandID{1}).String() {
		t.Errorf("asked: %+v", r)
	}
	if again := c.mustAsk(1); again.ID != r.ID {
		t.Error("the same ID asks twice")
	}
	c.state("asked", 1, store.RequestWaiting, 1)

	// Nobody else can see or answer it.
	for _, user := range []store.UserID{c.bob, c.dora} {
		if list, err := c.store.WaitingRequests(t.Context(), user, ""); err != nil || len(list) > 0 {
			t.Errorf("another player has %d, %v", len(list), err)
		}
		_, err := c.store.AnswerRequest(t.Context(), user, r.ID, true)
		wantErr(t, "the answer of another player", err, store.ErrNotFound)
	}
	for _, id := range []string{"", "nonsense", "a\x00b", string(unknownUser), (store.CommandID{1}).String()} {
		_, err := c.store.AnswerRequest(t.Context(), c.alice, id, true)
		wantErr(t, fmt.Sprintf("the ID %q", id), err, store.ErrNotFound)
	}
	if list, err := c.store.WaitingRequests(t.Context(), c.alice, "a\x00b"); err != nil || len(list) > 0 {
		t.Errorf("in a match that cannot be: %d, %v", len(list), err)
	}

	// The player says yes. Until there is a result it can be repeated, and nothing else can be said.
	for range 2 {
		if r, err := c.store.AnswerRequest(t.Context(), c.alice, r.ID, true); err != nil || !r.Confirmed || r.State != store.RequestWaiting {
			t.Errorf("confirmed: %+v, %v", r, err)
		}
	}
	_, err := c.store.AnswerRequest(t.Context(), c.alice, r.ID, false)
	wantErr(t, "no after yes", err, store.ErrAnswered)
	c.state("confirmed", 1, store.RequestWaiting, 1)
	for _, result := range []int{1, 4} {
		if err := c.store.FinishRequest(t.Context(), r.ID, result, 77); err != nil {
			t.Fatal(err)
		}
	}
	if r := c.state("done", 1, store.RequestConfirmed, 0); r.Result != 1 || r.Tick != 77 {
		t.Errorf("done: %+v", r)
	}

	second := c.mustAsk(2)
	if err := c.store.FinishRequest(t.Context(), second.ID, 1, 78); err != nil {
		t.Fatal(err)
	}
	c.state("a result without a yes", 2, store.RequestWaiting, 1)
	for range 2 {
		if r, err := c.store.AnswerRequest(t.Context(), c.alice, second.ID, false); err != nil || r.State != store.RequestDeclined {
			t.Errorf("declined: %+v, %v", r, err)
		}
	}
	_, err = c.store.AnswerRequest(t.Context(), c.alice, second.ID, true)
	wantErr(t, "yes after no", err, store.ErrAnswered)
	c.state("declined", 2, store.RequestDeclined, 0)

	third := c.mustAsk(3)
	c.exec("UPDATE agent_requests SET expires_at = now() WHERE id = $1", third.ID)
	c.state("too late", 3, store.RequestExpired, 0)
	for _, confirm := range []bool{true, false} {
		_, err = c.store.AnswerRequest(t.Context(), c.alice, third.ID, confirm)
		wantErr(t, "an answer that is too late", err, store.ErrAnswered)
	}
	_, err = c.store.AgentRequest(t.Context(), c.match, c.bob, store.CommandID{1})
	wantErr(t, "the same ID of another player", err, store.ErrNotFound)
}

// A pause of the agent does not take back what it has asked, but an end of its grant does, and so does the end of the game.
func TestRequestsGoWithTheGrant(t *testing.T) {
	t.Parallel()
	for what, x := range map[string]struct {
		end  func(c *asking) error
		want store.RequestState
	}{
		"paused":  {func(c *asking) error { return c.store.PauseAgent(c.Context(), c.alice, c.right.Grant) }, store.RequestWaiting},
		"revoked": {func(c *asking) error { return c.store.RevokeAgent(c.Context(), c.alice, c.right.Grant) }, store.RequestExpired},
		"ran out": {func(c *asking) error { c.exec("UPDATE agent_grants SET ends_at = now()"); return nil }, store.RequestExpired},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := newAsking(t)
			r := c.mustAsk(1)
			if err := x.end(c); err != nil {
				t.Fatal(err)
			}
			waiting := 0
			if x.want == store.RequestWaiting {
				waiting = 1
			}
			c.state(what, 1, x.want, waiting)
			if _, err := c.ask(2); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("asking now: %v", err)
			}
			if _, err := c.store.AnswerRequest(t.Context(), c.alice, r.ID, true); (err == nil) != (waiting == 1) {
				t.Errorf("answering now: %v", err)
			}
		})
	}
	c := newAsking(t)
	r := c.mustAsk(1)
	for what, scopes := range map[string][]string{"nothing granted": {"game:military"}, "more than granted": {"game:diplomacy", "game:economy"}} {
		c.right.Scopes = scopes
		_, err := c.ask(2)
		wantErr(t, what, err, store.ErrNotFound)
	}
	c.exec("UPDATE match_seats SET eliminated_tick = 5, elimination = 'resigned' WHERE seat_no = 1")
	_, err := c.store.PlayerRequest(t.Context(), c.alice, r.ID)
	wantErr(t, "after the nation has lost", err, store.ErrNotFound)
	if err := c.store.DeleteUser(t.Context(), c.alice); err != nil {
		t.Fatal(err)
	}
	if n := count(t, c.pool, "agent_requests"); n != 0 {
		t.Errorf("%d requests of a deleted account", n)
	}
}

func TestLimitsOfRequests(t *testing.T) {
	t.Parallel()
	c := newAsking(t)
	var all sync.WaitGroup
	results := make(chan error, 8)
	for i := range byte(8) {
		all.Go(func() { _, err := c.ask(i + 1); results <- err })
	}
	wait.Done(t, time.Minute, "the requests", all.Wait)
	close(results)
	refused := 0
	for err := range results {
		if full, ok := errors.AsType[*store.TooManyRequests](err); ok {
			refused++
			if full.Wait < 23*time.Hour || full.Wait > 24*time.Hour { // When the first of them runs out.
				t.Errorf("wait %v", full.Wait)
			}
		}
	}
	if refused != 8-store.MaxWaiting {
		t.Errorf("%d of 8 are refused", refused)
	}
	// Another grant is no way around it.
	c.exec("UPDATE agent_requests SET decision = 'declined', decided_at = now()")
	for i := range byte(7) {
		r := c.mustAsk(20 + i)
		if _, err := c.store.AnswerRequest(t.Context(), c.alice, r.ID, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.store.RevokeAgent(t.Context(), c.alice, c.right.Grant); err != nil {
		t.Fatal(err)
	}
	if err := c.grant(c.alice, agent, ceding, 0); err != nil {
		t.Fatal(err)
	}
	c.right.Grant = c.grantOf(c.alice, agent)
	c.exec("UPDATE agent_requests SET created_at = now() - interval '20 hours' WHERE id = (SELECT id FROM agent_requests ORDER BY id LIMIT 1)")
	_, err := c.ask(40)
	if full, ok := errors.AsType[*store.TooManyRequests](err); !ok || full.Wait < 3*time.Hour || full.Wait > 4*time.Hour {
		t.Errorf("the eleventh of a day: %+v", err)
	}
	c.exec("UPDATE agent_requests SET created_at = now() - interval '25 hours'")
	c.mustAsk(41)
}

func TestChatOfAgents(t *testing.T) {
	t.Parallel()
	c := newAsking(t)
	from := store.AgentMessage{Right: store.AgentRight{Grant: c.right.Grant, Scopes: []string{"game:chat"}}, ID: store.CommandID{1}}
	say := func(recipient int, body string) (store.UserID, error) {
		_, reader, err := c.store.SaveAgentChat(t.Context(), c.match, c.alice, from, recipient, body)
		return reader, err
	}
	if reader, err := say(2, "hello"); err != nil || reader != c.bob {
		t.Errorf("said to %q, %v", reader, err)
	}
	_, err := say(2, "hello")
	wantErr(t, "the same again", err, store.ErrSaid)
	_, err = say(2, "hello!")
	wantErr(t, "another text", err, store.ErrSaidOther)
	_, err = say(0, "hello")
	wantErr(t, "another reader", err, store.ErrSaidOther)
	from.ID = store.CommandID{2}
	_, err = say(9, "hello")
	wantErr(t, "nobody", err, store.ErrNotFound)
	// The browser needs no ID, and what it reads says nothing about the agent.
	c.say(c.alice, 2, "hello")
	c.say(c.alice, 2, "hello")
	chat, err := c.store.Chat(t.Context(), c.match, c.bob, 10)
	if err != nil || len(chat.Messages) != 3 {
		t.Fatalf("%d messages, %v", len(chat.Messages), err)
	}

	var all sync.WaitGroup
	results := make(chan error, 4)
	for range 4 {
		all.Go(func() { _, err := say(0, "at once"); results <- err })
	}
	wait.Done(t, time.Minute, "the messages", all.Wait)
	close(results)
	stored := 0
	for err := range results {
		switch {
		case err == nil:
			stored++
		case !errors.Is(err, store.ErrSaid):
			t.Errorf("at once: %v", err)
		}
	}
	if stored != 1 {
		t.Errorf("stored %d times", stored)
	}

	from.ID = store.CommandID{3}
	from.Right.Scopes = []string{"game:chat", "game:economy"}
	_, err = say(0, "more than granted")
	wantErr(t, "a scope that was not granted", err, store.ErrNotGranted)
	from.Right.Scopes = []string{"game:chat"}
	if err := c.store.PauseAgent(t.Context(), c.alice, c.right.Grant); err != nil {
		t.Fatal(err)
	}
	_, err = say(0, "paused")
	wantErr(t, "paused", err, store.ErrNotGranted)
	c.exec("INSERT INTO sanctions (user_id, kind, reason) VALUES ($1, 'chat_mute', 'rude')", c.alice)
	_, err = say(0, "muted")
	wantErr(t, "muted", err, store.ErrMuted)
	c.exec("DROP TABLE agent_grants CASCADE")
	c.exec("DELETE FROM sanctions")
	if _, err = say(0, "broken"); err == nil {
		t.Error("said without a table")
	}
}
