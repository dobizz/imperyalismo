package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

func (c *talking) read() store.Match {
	c.Helper()
	m, err := c.store.Match(c.Context(), c.match)
	if err != nil {
		c.Fatal(err)
	}
	return m
}

func (c *talking) leave(user store.UserID) error {
	return c.store.LeaveMatch(c.Context(), c.match, user, func(store.Match) (bool, error) { return false, nil })
}

func (c *talking) joinLate(user store.UserID) error {
	return c.store.JoinMatch(c.Context(), c.match, user, allowJoin)
}

// This is the check of task P7-12. Bob leaves, and dora takes over his seat from the bot.
func TestANewOwnerGetsNothingOfThePlayerBefore(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.exec("UPDATE match_seats SET eliminated_tick = 1, elimination = 'military' WHERE seat_no = 4") // Only the seat of bob gets free.
	c.exec("UPDATE matches SET current_tick = 5000")
	c.say(c.alice, 2, "secret to bob")
	c.say(c.bob, 1, "secret of bob")
	c.say(c.bob, 0, "to all")
	c.mute(c.bob, 3, true)
	if err := c.store.SaveVisit(t.Context(), c.match, c.bob, 4990); err != nil {
		t.Fatal(err)
	}
	if err := c.leave(c.bob); err != nil {
		t.Fatal(err)
	}
	if seat := c.read().Seats[1]; seat != (store.Seat{No: 2, Controller: store.ControllerBot, BotLevel: "medium", Nation: "nation 2"}) {
		t.Errorf("the seat is %+v after bob left", seat)
	}
	if n := count(t, c.pool, "chat_mutes") + count(t, c.pool, "match_seats WHERE last_seen_tick IS NOT NULL"); n != 0 {
		t.Errorf("%d mutes and visits are left", n)
	}
	if got := c.say(c.alice, 2, "to a bot"); got != "" {
		t.Errorf("read by %q", got)
	}

	if err := c.joinLate(c.dora); err != nil {
		t.Fatal(err)
	}
	if seat := c.read().Seats[1]; seat != (store.Seat{No: 2, User: c.dora, Controller: store.ControllerHuman, Nation: "nation 2"}) {
		t.Errorf("the seat is %+v after dora came", seat)
	}
	c.want("dora", c.dora, nil, "2>0 to all")
	c.want("bob", c.bob, nil)
	c.want("alice", c.alice, nil, "1>2 secret to bob", "2>1 secret of bob", "2>0 to all", "1>2 to a bot")
	if visit, err := c.store.LastVisit(t.Context(), c.match, c.dora); err != nil || visit != (store.Visit{Last: 5100, Joined: 5100}) {
		t.Errorf("the visit of dora is %+v, %v", visit, err)
	}

	// What is written from now on is for her, and only for her.
	if got := c.say(c.alice, 2, "to dora"); got != c.dora {
		t.Errorf("read by %q", got)
	}
	c.want("dora", c.dora, nil, "2>0 to all", "1>2 to dora")
	c.want("bob", c.bob, nil)
	_, _, said := c.store.SaveChat(t.Context(), c.match, c.bob, 0, "still here")
	_, visited := c.store.LastVisit(t.Context(), c.match, c.bob)
	for name, err := range map[string]error{
		"chat": said, "mute": c.store.MuteChat(t.Context(), c.match, c.bob, 1, true), "visit": visited,
	} {
		if !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s of bob: %v", name, err)
		}
	}
	if err := c.store.SaveVisit(t.Context(), c.match, c.bob, 9000); err != nil { // His socket closes.
		t.Fatal(err)
	}
	if visit, err := c.store.LastVisit(t.Context(), c.match, c.dora); err != nil || visit.Last != 5100 {
		t.Errorf("bob changed the visit of dora to %+v, %v", visit, err)
	}
}

func TestLeavingIsForGood(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	if err := c.store.CreateSession(t.Context(), c.alice, []byte("a"), "", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := c.store.CreateSession(t.Context(), c.bob, []byte("b"), "", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b"} {
		if err := c.store.IssueTicket(t.Context(), []byte("ticket "+name), []byte(name), c.match, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	if left, err := c.store.HasLeft(t.Context(), c.match, c.alice); err != nil || left {
		t.Errorf("HasLeft() = %t, %v before", left, err)
	}
	if err := c.leave(c.alice); err != nil {
		t.Fatal(err)
	}
	if left, err := c.store.HasLeft(t.Context(), c.match, c.alice); err != nil || !left {
		t.Errorf("HasLeft() = %t, %v", left, err)
	}
	if m := c.read(); m.Host != "" || m.Status != store.StatusRunning || len(m.Seats) != 4 {
		t.Errorf("the match of the host who left is %+v", m)
	}
	_, err := c.store.RedeemTicket(t.Context(), []byte("ticket a"))
	wantErr(t, "her ticket", err, store.ErrNotFound)
	if _, err := c.store.RedeemTicket(t.Context(), []byte("ticket b")); err != nil {
		t.Errorf("the ticket of bob: %v", err)
	}
	wantErr(t, "joining again", c.store.JoinMatch(t.Context(), c.match, c.alice, func(m store.Match, player store.Joiner) error {
		if player != (store.Joiner{Left: true}) || !m.TakesLateJoins() {
			t.Errorf("asked about %+v in %+v", player, m)
		}
		return nil
	}), store.ErrLeft)
	wantErr(t, "leaving again", c.leave(c.alice), store.ErrEliminated) // Allow has to refuse it.
	if n := count(t, c.pool, "match_departures"); n != 1 {
		t.Errorf("%d departures", n)
	}
}

func TestOnlyNationsInTheGameAreTakenOver(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	for _, user := range []store.UserID{c.alice, c.bob} {
		if err := c.leave(user); err != nil {
			t.Fatal(err)
		}
	}
	c.exec("UPDATE match_seats SET eliminated_tick = 3, elimination = 'economic' WHERE seat_no IN (1, 4)")
	if err := c.joinLate(c.dora); err != nil {
		t.Fatal(err)
	}
	if seat, ok := c.read().SeatOf(c.dora); !ok || seat.No != 2 {
		t.Errorf("dora has seat %+v", seat)
	}
	if c.read().TakesLateJoins() {
		t.Error("there is still a seat")
	}
	wantErr(t, "no seat", c.joinLate(signIn(t, c.store, "eve").ID), store.ErrNoBotSeat)
}

// Which seat somebody gets is up to chance, so no nation can be aimed at.
func TestTheSeatIsDrawn(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.exec("UPDATE match_seats SET user_id = NULL, controller = 'bot', bot_level = 'easy' WHERE seat_no > 1")
	got := map[int]int{}
	for range 200 {
		if err := c.joinLate(c.dora); err != nil {
			t.Fatal(err)
		}
		seat, _ := c.read().SeatOf(c.dora)
		got[seat.No]++
		c.exec("UPDATE match_seats SET user_id = NULL, controller = 'bot', bot_level = 'easy' WHERE seat_no > 1")
	}
	for no := 2; no <= 4; no++ {
		if got[no] < 30 { // One in three, so this is six standard deviations away.
			t.Errorf("the seats were drawn %v times", got)
		}
	}
}

func TestYoung(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	for _, tt := range []struct {
		status  string
		endTick any
		tick    int64
		want    bool
	}{
		{"running", 3_024_000, 0, true},
		{"running", 3_024_000, 302_399, true},
		{"running", 3_024_000, 302_400, false},
		{"running", 12_960_000, 1_295_999, true},
		{"running", 12_960_000, 1_296_000, false},
		{"running", 205, 20, true}, // A tenth that is no whole number.
		{"running", 205, 21, false},
		{"running", nil, 1_295_999, true}, // The first 3 days without an end.
		{"running", nil, 1_296_000, false},
		{"lobby", 3_024_000, 0, false},
		{"starting", 3_024_000, 0, false},
		{"paused", 3_024_000, 0, false},
		{"finished", 3_024_000, 0, false},
		{"cancelled", 3_024_000, 0, false},
	} {
		c.exec(`UPDATE matches SET status = $1, end_tick = $2, current_tick = $3, duration_days = CASE WHEN $2::bigint IS NULL THEN NULL ELSE 7 END`,
			tt.status, tt.endTick, tt.tick)
		if m := c.read(); m.Young != tt.want || m.TakesLateJoins() != tt.want {
			t.Errorf("%+v: young %t, takes late joins %t", tt, m.Young, m.TakesLateJoins())
		}
	}
}

func TestOpenMatchesHasThoseThatCanBeJoinedLate(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	open := func(what string, user store.UserID, want bool) {
		t.Helper()
		if list, err := c.store.OpenMatches(t.Context(), user); err != nil || (len(list) == 1) != want {
			t.Errorf("%s: %d open matches, %v, want one: %t", what, len(list), err, want)
		}
	}
	open("nobody runs it", c.dora, false)
	c.exec("INSERT INTO match_leases (match_id, owner, fencing_token, expires_at) VALUES ($1, 'server', 1, now() + interval '1 hour')", c.match)
	open("a stranger", c.dora, true)
	open("a member", c.bob, false)
	if err := c.leave(c.bob); err != nil {
		t.Fatal(err)
	}
	open("who has left", c.bob, false)
	open("a stranger still", c.dora, true)
	for name, change := range map[string][2]string{
		"too late": {"UPDATE matches SET current_tick = 302400", "UPDATE matches SET current_tick = 5"},
		"paused":   {"UPDATE matches SET status = 'paused'", "UPDATE matches SET status = 'running'"},
		"private":  {"UPDATE matches SET is_private = true, invite_code = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ'", "UPDATE matches SET is_private = false, invite_code = NULL"},
		"no bot in the game": {
			"UPDATE match_seats SET eliminated_tick = 5, elimination = 'military' WHERE controller = 'bot'",
			"UPDATE match_seats SET eliminated_tick = NULL, elimination = NULL",
		},
	} {
		c.exec(change[0])
		open(name, c.dora, false)
		c.exec(change[1])
		open("not "+name, c.dora, true)
	}
}

// The data of a player includes what they left, and nothing of it stays when the account is gone.
func TestDeparturesBelongToTheAccount(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	if err := c.store.SetDisplayName(t.Context(), c.alice, "Lapulapu"); err != nil {
		t.Fatal(err)
	}
	c.exec("UPDATE matches SET name = 'The war of lapulapu', current_tick = 77")
	if err := c.leave(c.alice); err != nil {
		t.Fatal(err)
	}
	document, err := c.store.ExportUser(t.Context(), c.alice)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Matches []struct {
			ID   store.MatchID
			Host bool
			Seat *struct{}
			Left *struct {
				Tick int64 `json:"left_tick"`
			}
		}
	}
	if err := json.Unmarshal(document, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Matches) != 1 || got.Matches[0].ID != c.match || got.Matches[0].Host || got.Matches[0].Seat != nil ||
		got.Matches[0].Left == nil || got.Matches[0].Left.Tick != 77 || strings.Contains(string(document), string(c.bob)) {
		t.Errorf("export = %s", document)
	}
	if document, err = c.store.ExportUser(t.Context(), c.bob); err != nil || strings.Contains(string(document), "left_tick") {
		t.Errorf("the export of bob = %s, %v", document, err)
	}

	if err := c.store.DeleteUser(t.Context(), c.alice); err != nil {
		t.Fatal(err)
	}
	if n := count(t, c.pool, "match_departures"); n != 0 {
		t.Errorf("%d departures of nobody", n)
	}
	if m := c.read(); m.Name != "Renamed match" {
		t.Errorf("the match still bears the name of alice: %q", m.Name)
	}
}

func TestLeavingThatFailsChangesNothing(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	c.mute(c.alice, 2, true)
	before := c.read()
	wantErr(t, "refused", c.store.LeaveMatch(t.Context(), c.match, c.alice, func(store.Match) (bool, error) { return false, errRefused }), errRefused)
	wantErr(t, "nobody", c.leave(unknownUser), store.ErrNotFound)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := c.store.HasLeft(gone, c.match, c.alice)
	wantErr(t, "cancelled", err, context.Canceled)
	// Each step fails in turn. The last one is made first.
	for _, table := range []string{"socket_tickets", "chat_mutes", "match_departures"} {
		c.exec(fmt.Sprintf("ALTER TABLE %s RENAME TO hidden_%[1]s", table))
		if err := c.leave(c.alice); err == nil {
			t.Errorf("left without %s", table)
		}
	}
	if err := c.joinLate(c.dora); err == nil {
		t.Error("joined without a look at the departures")
	}
	if after := c.read(); !slices.Equal(after.Seats, before.Seats) || after.Host != before.Host {
		t.Errorf("the match changed from %+v to %+v", before, after)
	}
}
