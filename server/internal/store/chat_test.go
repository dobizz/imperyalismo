package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

// talking is a running match in which alice has seat 1, bob seat 2, carol seat 3 and a bot seat 4. Dora has none.
type talking struct {
	*testing.T
	store                   *store.Store
	pool                    *pgxpool.Pool
	match                   store.MatchID
	alice, bob, carol, dora store.UserID
}

func newTalking(t *testing.T) *talking {
	t.Helper()
	pool := storetest.New(t)
	s := store.New(pool)
	c := &talking{T: t, store: s, pool: pool}
	for name, id := range map[string]*store.UserID{"alice": &c.alice, "bob": &c.bob, "carol": &c.carol, "dora": &c.dora} {
		*id = signIn(t, s, name).ID
	}
	c.match = createMatch(t, s, newMatch(c.alice))
	c.exec("DELETE FROM match_seats WHERE match_id = $1", c.match)
	for no, user := range []store.UserID{c.alice, c.bob, c.carol, ""} {
		controller := "human"
		if user == "" {
			controller = "bot"
		}
		c.exec(`INSERT INTO match_seats (match_id, seat_no, user_id, controller, bot_level, nation_key)
			VALUES ($1, $2, nullif($3, '')::uuid, $4::text, CASE WHEN $4::text = 'bot' THEN 'easy' END, $5)`,
			c.match, no+1, string(user), controller, fmt.Sprintf("nation %d", no+1))
	}
	c.exec("UPDATE matches SET status = 'running' WHERE id = $1", c.match)
	return c
}

func (c *talking) exec(sql string, args ...any) {
	c.Helper()
	if _, err := c.pool.Exec(c.Context(), sql, args...); err != nil {
		c.Fatal(err)
	}
}

// say saves a message and returns the account that may read it.
func (c *talking) say(user store.UserID, recipient int, body string) store.UserID {
	c.Helper()
	m, reader, err := c.store.SaveChat(c.Context(), c.match, user, recipient, body)
	if err != nil {
		c.Fatalf("%q: %v", body, err)
	}
	if m.Author != user || m.Recipient != recipient || m.Body != body || m.Sender == 0 || time.Since(m.SentAt).Abs() > time.Minute {
		c.Errorf("saved %+v", m)
	}
	return reader
}

func (c *talking) mute(user store.UserID, seat int, muted bool) {
	c.Helper()
	if err := c.store.MuteChat(c.Context(), c.match, user, seat, muted); err != nil {
		c.Fatal(err)
	}
}

func (c *talking) want(name string, user store.UserID, muted []int, lines ...string) {
	c.Helper()
	got, err := c.store.Chat(c.Context(), c.match, user, 100)
	if err != nil {
		c.Fatal(err)
	}
	var read []string
	for _, m := range got.Messages {
		read = append(read, fmt.Sprintf("%d>%d %s", m.Sender, m.Recipient, m.Body))
	}
	if !slices.Equal(read, lines) || !slices.Equal(got.Muted, muted) {
		c.Errorf("%s reads %q and mutes %v, want %q and %v", name, read, got.Muted, lines, muted)
	}
}

func TestChatIsForThoseItWasWrittenTo(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	for name, tt := range map[string]struct {
		recipient int
		want      store.UserID
	}{"all": {0, ""}, "bob": {2, c.bob}, "bot": {4, ""}} {
		if got := c.say(c.alice, tt.recipient, "from alice"); got != tt.want {
			t.Errorf("%s: read by %q, want %q", name, got, tt.want)
		}
	}
	c.exec("DELETE FROM chat_messages")
	c.say(c.alice, 0, "to all")
	c.say(c.bob, 1, "secret")
	c.say(c.alice, 4, "to a bot")
	c.want("alice", c.alice, nil, "1>0 to all", "2>1 secret", "1>4 to a bot")
	c.want("bob", c.bob, nil, "1>0 to all", "2>1 secret")
	c.want("carol", c.carol, nil, "1>0 to all")
	c.want("dora", c.dora, nil)

	newest, err := c.store.Chat(t.Context(), c.match, c.alice, 2)
	if err != nil || len(newest.Messages) != 2 || newest.Messages[0].Body != "secret" || newest.Messages[1].Body != "to a bot" {
		t.Errorf("the newest two are %+v, %v", newest, err)
	}

	// Dora takes over the seat of alice: she reads only what is for all, and alice, who left, nothing.
	c.exec("UPDATE match_seats SET user_id = $2 WHERE match_id = $1 AND seat_no = 1", c.match, c.dora)
	c.want("the new player", c.dora, nil, "1>0 to all")
	if got, err := c.store.Chat(t.Context(), c.match, c.dora, 1); err != nil || got.Messages[0].Author != c.alice {
		t.Errorf("the message from before is %+v, %v", got.Messages, err)
	}
	c.want("the old player", c.alice, nil)
	c.want("the other side", c.bob, nil, "1>0 to all", "2>1 secret")
	if got := c.say(c.bob, 1, "to the new one"); got != c.dora {
		t.Errorf("read by %q", got)
	}
	c.want("the new player", c.dora, nil, "1>0 to all", "2>1 to the new one")

	// A bot takes the seat of bob, whose account is still in it.
	c.exec("UPDATE match_seats SET controller = 'bot', bot_level = 'easy' WHERE match_id = $1 AND seat_no = 2", c.match)
	c.want("bob without his seat", c.bob, nil)
	if got := c.say(c.dora, 2, "hello?"); got != "" {
		t.Errorf("read by %q", got)
	}

	// Messages stay without their writer.
	c.exec("DELETE FROM chat_mutes")
	c.exec("UPDATE match_seats SET user_id = NULL, controller = 'bot', bot_level = 'easy' WHERE match_id = $1 AND seat_no = 3", c.match)
	c.exec("UPDATE matches SET host_user_id = $2 WHERE id = $1", c.match, c.dora)
	c.exec("DELETE FROM users WHERE id = $1", c.alice)
	c.want("after the account is gone", c.dora, nil, "1>0 to all", "2>1 to the new one", "1>2 hello?")
	if got, err := c.store.Chat(t.Context(), c.match, c.dora, 100); err != nil || got.Messages[0].Author != "" || got.Messages[2].Author != c.dora {
		t.Errorf("the authors are wrong: %+v, %v", got.Messages, err)
	}
}

func TestMuteChat(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.say(c.bob, 0, "to all")
	c.say(c.bob, 1, "secret")
	c.say(c.carol, 1, "hi")
	c.mute(c.alice, 3, true)
	c.mute(c.alice, 2, true)
	c.mute(c.alice, 2, true) // Again changes nothing.
	c.mute(c.alice, 4, true)
	c.want("alice", c.alice, []int{2, 3, 4})
	c.say(c.alice, 2, "still to you")
	c.want("alice", c.alice, []int{2, 3, 4}, "1>2 still to you")
	c.want("bob", c.bob, nil, "2>0 to all", "2>1 secret", "1>2 still to you")
	c.mute(c.alice, 2, false)
	c.mute(c.alice, 2, false)
	c.want("alice again", c.alice, []int{3, 4}, "2>0 to all", "2>1 secret", "1>2 still to you")

	for name, seat := range map[string]int{"her own seat": 1, "no seat": 0, "no such seat": 9} {
		if err := c.store.MuteChat(t.Context(), c.match, c.alice, seat, true); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := c.store.MuteChat(t.Context(), c.match, c.dora, 1, true); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("without a seat: %v", err)
	}
}

func TestChatThatIsNotSaved(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	refused := func(name string, user store.UserID, recipient int) {
		t.Helper()
		if m, reader, err := c.store.SaveChat(t.Context(), c.match, user, recipient, "hi"); !errors.Is(err, store.ErrNotFound) || m != (store.ChatMessage{}) || reader != "" {
			t.Errorf("%s: %+v for %q, %v", name, m, reader, err)
		}
	}
	refused("to oneself", c.alice, 1)
	refused("to no seat", c.alice, 9)
	refused("without a seat", c.dora, 0)
	c.exec("UPDATE match_seats SET controller = 'bot', bot_level = 'easy' WHERE match_id = $1 AND seat_no = 2", c.match)
	refused("without control", c.bob, 0)
	c.exec("UPDATE matches SET status = 'paused' WHERE id = $1", c.match)
	refused("not running", c.alice, 0)
	if n := count(t, c.pool, "chat_messages"); n != 0 {
		t.Errorf("%d messages are saved", n)
	}

	c.exec("UPDATE matches SET status = 'running' WHERE id = $1", c.match)
	for name, body := range map[string]string{"empty": "", "too long": fmt.Sprintf("%0501d", 0)} {
		if _, _, err := c.store.SaveChat(t.Context(), c.match, c.alice, 0, body); err == nil || errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, saved := c.store.SaveChat(gone, c.match, c.alice, 0, "hi")
	_, read := c.store.Chat(gone, c.match, c.alice, 1)
	muted := c.store.MuteChat(gone, c.match, c.alice, 2, true)
	for name, err := range map[string]error{"save": saved, "read": read, "mute": muted} {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
