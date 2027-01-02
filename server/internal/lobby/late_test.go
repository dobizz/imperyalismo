package lobby

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// begin makes a match that runs, as a server would after Start.
func (c *club) begin(host store.UserID, change func(*Settings)) store.Match {
	c.t.Helper()
	m := c.create(host, change)
	if _, err := c.Start(c.t.Context(), host, string(m.ID)); err != nil {
		c.t.Fatal(err)
	}
	c.exec("UPDATE matches SET status = 'running' WHERE id = $1", m.ID)
	c.exec("INSERT INTO match_leases (match_id, owner, fencing_token, expires_at) VALUES ($1, 'server', 1, now() + interval '1 hour')", m.ID)
	return c.reload(m)
}

func withBots(n int) func(*Settings) {
	return func(s *Settings) { s.Bots = slices.Repeat([]string{"hard"}, n) }
}

func TestJoinLate(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host, late := c.player("host"), c.player("late")
	m := c.begin(host, withBots(2))
	var changed []store.MatchID
	c.cfg.SeatsChanged = func(_ context.Context, id store.MatchID) { changed = append(changed, id) }

	if got, err := c.Match(t.Context(), late, string(m.ID)); err != nil || !got.TakesLateJoins() {
		t.Errorf("before joining: %+v, %v", got, err)
	}
	_, _, err := c.Results(t.Context(), late, string(m.ID))
	wantErr(t, "results for a stranger", err, store.ErrNotFound)

	joined, err := c.Join(t.Context(), late, string(m.ID), "")
	if err != nil {
		t.Fatal(err)
	}
	seat, ok := joined.SeatOf(late)
	if !ok || seat.Controller != store.ControllerHuman || seat.No == 1 || seat.Nation != m.Seats[seat.No-1].Nation || len(joined.Seats) != 3 {
		t.Errorf("seat %+v in %+v", seat, joined)
	}
	if again, err := c.Join(t.Context(), late, string(m.ID), ""); err != nil || !slices.Equal(again.Seats, joined.Seats) {
		t.Errorf("joining twice: %+v, %v", again.Seats, err)
	}
	if !slices.Equal(changed, []store.MatchID{m.ID}) {
		t.Errorf("told of changes in %v, want one", changed)
	}
	if _, mine, _, err := c.List(t.Context(), late); err != nil || len(mine) != 1 {
		t.Errorf("mine = %+v, %v", mine, err)
	}
}

func TestJoinLateIsRefused(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	busy := c.player("busy")
	c.create(busy, nil)
	c.create(busy, nil)
	for i, tt := range []struct {
		name, change string
		player       store.UserID
		want         error
		hidden       bool // Nobody else gets to see the match either.
	}{
		{"too late", "UPDATE matches SET current_tick = 302400 WHERE id = $1", "", ErrMatchClosed, true},
		{"starting", "UPDATE matches SET status = 'starting' WHERE id = $1", "", ErrMatchClosed, true},
		{"paused", "UPDATE matches SET status = 'paused' WHERE id = $1", "", ErrMatchClosed, true},
		{"suspended", "WITH stopped AS (DELETE FROM match_leases WHERE match_id = $1) UPDATE matches SET suspended_since = now() - interval '1 hour' WHERE id = $1", "", ErrMatchClosed, true},
		{"finished", "UPDATE matches SET status = 'finished' WHERE id = $1", "", ErrMatchClosed, true},
		{"no bot in the game", "UPDATE match_seats SET eliminated_tick = 1, elimination = 'military' WHERE match_id = $1 AND controller = 'bot'", "", ErrMatchFull, true},
		{"too many matches", "UPDATE matches SET current_tick = 5 WHERE id = $1", busy, ErrTooManyMatches, false},
	} {
		m := c.begin(c.player(fmt.Sprint("host", i)), withBots(1))
		c.exec(tt.change, m.ID)
		player := tt.player
		if player == "" {
			player = c.player("late")
		}
		wantErr(t, tt.name, c.join(player, m), tt.want)
		var want error
		if tt.hidden {
			want = store.ErrNotFound
		}
		_, err := c.Match(t.Context(), player, string(m.ID))
		wantErr(t, tt.name+": looking", err, want)
	}
}

// A private match can be joined late with its code, and nobody without it learns that it runs.
func TestJoinAPrivateMatchLate(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host, guest, stranger := c.player("host"), c.player("guest"), c.player("stranger")
	m := c.begin(host, func(s *Settings) { s.Private, s.Bots = true, []string{"easy"} })
	if m.InviteCode == "" {
		t.Fatal("the host has no code")
	}
	_, err := c.Match(t.Context(), stranger, string(m.ID))
	wantErr(t, "looking", err, store.ErrNotFound)
	_, err = c.Join(t.Context(), stranger, string(m.ID), "wrong")
	wantErr(t, "without the code", err, store.ErrNotFound)
	if _, err := c.JoinByCode(t.Context(), guest, m.InviteCode); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "full", c.join(stranger, m), ErrMatchFull)

	// Only who has the code hears of having left.
	if err := c.Leave(t.Context(), guest, string(m.ID)); err != nil {
		t.Fatal(err)
	}
	_, err = c.Join(t.Context(), guest, string(m.ID), "")
	wantErr(t, "back without the code", err, store.ErrNotFound)
	_, err = c.Join(t.Context(), guest, string(m.ID), m.InviteCode)
	wantErr(t, "back with the code", err, ErrLeft)
	_, err = c.JoinByCode(t.Context(), guest, m.InviteCode)
	wantErr(t, "back by the code", err, ErrLeft)
}

func TestLeaveARunningMatch(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host, guest := c.player("host"), c.player("guest")
	m := c.create(host, withBots(1))
	if err := c.join(guest, m); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Start(t.Context(), host, string(m.ID)); err != nil {
		t.Fatal(err)
	}
	var changed int
	c.cfg.SeatsChanged = func(context.Context, store.MatchID) { changed++ }
	wantErr(t, "while it starts", c.Leave(t.Context(), guest, string(m.ID)), ErrMatchClosed)
	if changed != 0 {
		t.Error("told of a change that did not happen")
	}
	for i, tt := range []struct {
		user   store.UserID
		status string
		seat   int
	}{{guest, "paused", 2}, {host, "running", 0}} {
		c.exec("UPDATE matches SET status = $1 WHERE id = $2", tt.status, m.ID)
		if err := c.Leave(t.Context(), tt.user, string(m.ID)); err != nil {
			t.Fatal(err)
		}
		if changed != i+1 {
			t.Errorf("told of %d changes, want %d", changed, i+1)
		}
		c.exec("UPDATE matches SET status = 'running'")
		_, err := c.Match(t.Context(), tt.user, string(m.ID))
		wantErr(t, "looking", err, store.ErrNotFound)
		wantErr(t, "leaving twice", c.Leave(t.Context(), tt.user, string(m.ID)), store.ErrNotFound)
		wantErr(t, "coming back", c.join(tt.user, m), ErrLeft)
		if open, mine, _, err := c.List(t.Context(), tt.user); err != nil || len(open)+len(mine) != 0 {
			t.Errorf("lists %+v and %+v, %v", open, mine, err)
		}
	}
	after := c.reload(m)
	if after.Host != "" || after.Status != store.StatusRunning || len(after.Seats) != 3 {
		t.Errorf("the match without its players is %+v", after)
	}
	for _, seat := range after.Seats {
		if seat.User != "" || seat.Controller != store.ControllerBot || seat.Nation == "" {
			t.Errorf("seat %+v", seat)
		}
	}
	c.exec("UPDATE matches SET status = 'finished', finished_tick = 9, ended_by = 'time'")
	_, _, err := c.Results(t.Context(), guest, string(m.ID))
	wantErr(t, "the results", err, store.ErrNotFound)
	wantErr(t, "coming back to the end", c.join(guest, m), ErrLeft)
}

func TestLosersCannotLeave(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host := c.player("host")
	m := c.begin(host, withBots(1))
	c.exec("UPDATE match_seats SET eliminated_tick = 1, elimination = 'resigned' WHERE user_id = $1", host)
	wantErr(t, "leaving", c.Leave(t.Context(), host, string(m.ID)), ErrEliminated)
	if _, ok := c.reload(m).SeatOf(host); !ok {
		t.Error("the seat is gone")
	}
}

func TestLeavingFreesAPlace(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	user := c.player("user")
	first := c.begin(user, withBots(1))
	c.create(user, nil)
	third := c.create(c.player("host"), nil)
	wantErr(t, "a third", c.join(user, third), ErrTooManyMatches)
	if err := c.Leave(t.Context(), user, string(first.ID)); err != nil {
		t.Fatal(err)
	}
	if err := c.join(user, third); err != nil {
		t.Errorf("after leaving: %v", err)
	}
}

func TestSimultaneousLateJoinsShareNoSeat(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	m := c.begin(c.player("host"), withBots(5))
	guests := c.players("guest", 12)
	got := race(t, len(guests), func(i int) error { return c.join(guests[i], m) })
	if got[nil] != 5 || got[ErrMatchFull] != 7 {
		t.Errorf("results = %v, want 5 joins and 7 refusals", got)
	}
	seated := 0
	for _, guest := range guests {
		if _, ok := c.reload(m).SeatOf(guest); ok {
			seated++
		}
	}
	if after := c.reload(m); seated != 5 || len(after.Seats) != 6 || after.TakesLateJoins() {
		t.Errorf("%d guests have seats in %+v", seated, after)
	}
}

// One person sends both at once, others come and go, and an account is deleted meanwhile. Nothing may block, no seat may
// have two owners, and nobody who has left may have a seat.
func TestSimultaneousJoinsAndLeaves(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	host := c.player("host")
	m := c.begin(host, withBots(6))
	guests := c.players("guest", 4)
	for _, guest := range guests {
		if err := c.join(guest, m); err != nil {
			t.Fatal(err)
		}
	}
	late := c.players("late", 4)
	got := race(t, 13, func(i int) error {
		switch {
		case i < 4:
			return c.Leave(t.Context(), guests[i], string(m.ID))
		case i < 8:
			return c.join(guests[i-4], m)
		case i < 12:
			return c.join(late[i-8], m)
		}
		return c.store.DeleteUser(t.Context(), host)
	})
	for err := range got {
		if err != nil && !errors.Is(err, ErrLeft) && !errors.Is(err, ErrMatchFull) {
			t.Errorf("%d times %v", got[err], err)
		}
	}
	after := c.reload(m)
	if len(after.Seats) != 7 || after.Host != "" {
		t.Errorf("match = %+v", after)
	}
	for _, guest := range guests {
		if seat, ok := after.SeatOf(guest); ok {
			t.Errorf("who has left has seat %+v", seat)
		}
	}
	for _, user := range late {
		if _, ok := after.SeatOf(user); !ok {
			if err := c.join(user, m); err != nil { // There is room for all of them now.
				t.Error(err)
			}
		}
	}
}

func TestLateFailuresAreReported(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	m := c.begin(c.player("host"), withBots(1))
	late := c.player("late")
	c.exec("ALTER TABLE match_departures RENAME TO gone")
	if _, err := c.Match(t.Context(), late, string(m.ID)); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Errorf("looking: %v", err)
	}
}
