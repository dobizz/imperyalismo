package lobby

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

func newSchool(t *testing.T) *club {
	t.Helper()
	c := newClub(t)
	c.cfg.Nations = append(slices.Clone(c.cfg.Nations), TutorialSeats...)
	slices.Sort(c.cfg.Nations)
	return c
}

func (c *club) tutorial(player store.UserID) store.Match {
	c.t.Helper()
	m, err := c.Tutorial(c.t.Context(), player)
	if err != nil {
		c.t.Fatal(err)
	}
	return m
}

func TestTutorialIsARealMatchOfOnePlayer(t *testing.T) {
	t.Parallel()
	c := newSchool(t)
	alice := c.player("alice")
	m := c.tutorial(alice)
	if !m.Tutorial || !m.Private || m.Status != store.StatusStarting || m.DurationDays != 7 || m.Host != alice || m.MaxSeats != 2 {
		t.Errorf("tutorial = %+v", m)
	}
	want := []store.Seat{
		{No: 1, User: alice, Controller: store.ControllerHuman, Nation: "england"},
		{No: 2, Controller: store.ControllerBot, BotLevel: "easy", Nation: "portugal"},
	}
	if !slices.Equal(m.Seats, want) {
		t.Errorf("seats = %+v", m.Seats)
	}
	run, err := c.store.MatchToRun(t.Context(), m.ID)
	if err != nil || run.EndTick != 2*ticksPerDay || run.RulesetVersion != "1" || string(run.ContentHash) != "hash" || len(run.Seed) != seedSize {
		t.Errorf("to run: %+v, %v", run, err)
	}

	// Asking again, also at the same moment, gives the same one.
	bob := c.player("bob")
	var all sync.WaitGroup
	ids := make([]store.MatchID, 8)
	for i := range ids {
		all.Go(func() {
			if one, err := c.Tutorial(t.Context(), bob); err != nil {
				t.Error(err)
			} else {
				ids[i] = one.ID
			}
		})
	}
	wait.Done(t, time.Minute, "the tutorials", all.Wait)
	if ids = slices.Compact(ids); len(ids) != 1 || ids[0] == m.ID {
		t.Errorf("bob got %v", ids)
	}
}

func TestTutorialCountsForNothing(t *testing.T) {
	t.Parallel()
	c := newSchool(t)
	alice, bob := c.player("alice"), c.player("bob")
	first := c.create(alice, nil)
	c.create(alice, nil)
	_, err := c.Create(t.Context(), alice, Settings{Name: "One too many", DurationDays: 7, Seats: 2})
	wantErr(t, "a third match", err, ErrTooManyMatches)
	m := c.tutorial(alice) // No limit stops it.
	if err := c.Leave(t.Context(), alice, string(first.ID)); err != nil {
		t.Fatal(err)
	}
	c.create(alice, nil) // Nor does it take the place of a match.
	c.exec("UPDATE matches SET status = 'running' WHERE id = $1", m.ID)
	c.exec("INSERT INTO match_leases (match_id, owner, fencing_token, expires_at) VALUES ($1, 'server', 1, now() + interval '1 hour')", m.ID)

	// Nobody else sees it or gets in, not even with the code, although a bot has a seat in it.
	if open, _, _, err := c.List(t.Context(), bob); err != nil || slices.ContainsFunc(open, func(x store.Match) bool { return x.ID == m.ID }) {
		t.Errorf("open matches = %+v, %v", open, err)
	}
	_, err = c.Match(t.Context(), bob, string(m.ID))
	wantErr(t, "a look at it", err, store.ErrNotFound)
	_, err = c.Join(t.Context(), bob, string(m.ID), m.InviteCode)
	wantErr(t, "joining", err, store.ErrNotFound)
	_, err = c.JoinByCode(t.Context(), bob, m.InviteCode)
	wantErr(t, "joining by the code", err, store.ErrNotFound)

	// No signs of cheating are kept from it.
	signal := store.Signal{User: alice, Kind: "no_rest", Weight: 30, Evidence: json.RawMessage(`{}`)}
	inTutorial, inMatch := signal, signal
	inTutorial.Match, inMatch.Match = m.ID, first.ID
	if err := c.store.SaveSignals(t.Context(), []store.Signal{inTutorial, inMatch}); err != nil {
		t.Fatal(err)
	}
	var kept []string
	if err := c.pool.QueryRow(t.Context(), "SELECT array_agg(match_id::text) FROM cheat_signals").Scan(&kept); err != nil || !slices.Equal(kept, []string{string(first.ID)}) {
		t.Errorf("signals of %v, %v", kept, err)
	}

	// Nor are emails sent about it.
	c.exec("UPDATE users SET email = 'alice@example.com' WHERE id = $1", alice)
	if err := c.store.SaveAlertSettings(t.Context(), alice, store.AlertSettings{Email: []string{"war"}, TimeZone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	if seats, err := c.store.AlertSeats(t.Context(), []store.MatchID{m.ID, first.ID}); err != nil || slices.ContainsFunc(seats, func(s store.AlertSeat) bool { return s.Match == m.ID }) {
		t.Errorf("alerts for %+v, %v", seats, err)
	}

	// It is on the list while it goes on, and leaves neither a result nor an entry behind.
	if _, mine, _, err := c.List(t.Context(), alice); err != nil || len(mine) != 3 {
		t.Errorf("%d matches, %v", len(mine), err)
	}
	c.exec("UPDATE matches SET status = 'finished', finished_at = now(), finished_tick = 864000, ended_by = 'time', winner_seat = 1 WHERE id = $1", m.ID)
	_, mine, finished, err := c.List(t.Context(), alice)
	if err != nil || len(mine) != 2 || len(finished) != 0 {
		t.Errorf("mine = %d, finished = %+v, %v", len(mine), finished, err)
	}
	_, _, err = c.Results(t.Context(), alice, string(m.ID))
	wantErr(t, "results", err, ErrNoResults)
}

func TestLeavingEndsATutorial(t *testing.T) {
	t.Parallel()
	c := newSchool(t)
	alice := c.player("alice")
	m := c.tutorial(alice)
	wantErr(t, "leaving while it starts", c.Leave(t.Context(), alice, string(m.ID)), ErrMatchClosed)
	c.exec("UPDATE matches SET status = 'running' WHERE id = $1", m.ID)
	var told []store.MatchID
	c.cfg.SeatsChanged = func(_ context.Context, id store.MatchID) { told = append(told, id) }
	if err := c.Leave(t.Context(), alice, string(m.ID)); err != nil {
		t.Fatal(err)
	}
	over := c.reload(m)
	if over.Status != store.StatusFinished || over.FinishedAt == nil || over.EndedBy != "" || over.Seats[0].User != alice {
		t.Errorf("after leaving: %+v", over)
	}
	if !slices.Equal(told, []store.MatchID{m.ID}) {
		t.Errorf("told of %v", told)
	}
	wantErr(t, "leaving twice", c.Leave(t.Context(), alice, string(m.ID)), ErrMatchClosed)
	if next := c.tutorial(alice); next.ID == m.ID || next.Status != store.StatusStarting {
		t.Errorf("the next one is %+v", next)
	}
	leases, err := c.store.ClaimMatches(t.Context(), "server", store.Ruleset{Version: "1", ContentHash: []byte("hash")}, 1e9, nil)
	if err != nil || len(leases) != 1 || leases[0].Match == m.ID {
		t.Errorf("claimed %+v, %v", leases, err)
	}
}

func TestTutorialFailures(t *testing.T) {
	t.Parallel()
	c := newClub(t)
	alice := c.player("alice")
	_, err := c.Tutorial(t.Context(), alice)
	wantErr(t, "without its nations", err, ErrTooFewNations)
	c = newSchool(t)
	_, err = c.Tutorial(t.Context(), unknownMatch) // No account has this ID.
	wantErr(t, "without an account", err, store.ErrNotFound)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = c.Tutorial(ctx, alice)
	wantErr(t, "without a database", err, context.Canceled)
}
