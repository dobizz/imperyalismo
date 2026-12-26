package store_test

import (
	"errors"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// A seat whose nation has lost stays with its player, does not count towards the limit, and cannot be left or taken again.
func TestEliminations(t *testing.T) {
	t.Parallel()
	c := newTalking(t)
	leases := claim(t, c.store, "server")
	if len(leases) != 1 {
		t.Fatalf("claimed %+v", leases)
	}
	lease := leases[0]
	active := func(user store.UserID) int {
		t.Helper()
		list, err := c.store.ActiveMatches(t.Context(), user)
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	if active(c.alice) != 1 || active(c.bob) != 1 {
		t.Fatal("the match does not count")
	}
	for _, list := range [][]store.Elimination{
		{{Seat: 2, Tick: 700, Route: store.EliminationResigned}, {Seat: 4, Tick: 700, Route: store.EliminationEconomic}},
		{{Seat: 2, Tick: 900, Route: store.EliminationMilitary}}, // The first one stays.
		{},
	} {
		if err := c.store.SaveEliminations(t.Context(), lease, list); err != nil {
			t.Fatal(err)
		}
	}
	m, err := c.store.Match(t.Context(), c.match)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []store.Elimination{{}, {Tick: 700, Route: store.EliminationResigned}, {}, {Tick: 700, Route: store.EliminationEconomic}} {
		if s := m.Seats[i]; s.Elimination != want.Route || s.EliminatedTick != want.Tick {
			t.Errorf("seat %+v, want %+v", s, want)
		}
	}
	if active(c.alice) != 1 || active(c.bob) != 0 {
		t.Error("the wrong matches count towards the limit")
	}

	// Whatever the callers allow, the player gets no other seat and keeps this one.
	if err := c.store.JoinMatch(t.Context(), c.match, c.bob, func(store.Match, int) error { return nil }); !errors.Is(err, store.ErrEliminated) {
		t.Errorf("JoinMatch() = %v", err)
	}
	if err := c.store.LeaveMatch(t.Context(), c.match, c.bob, func(store.Match) (bool, error) { return false, nil }); !errors.Is(err, store.ErrEliminated) {
		t.Errorf("LeaveMatch() = %v", err)
	}
	// Nobody talks with it.
	if _, _, err := c.store.SaveChat(t.Context(), c.match, c.bob, 0, "I am still here"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SaveChat() of the loser = %v", err)
	}
	if _, _, err := c.store.SaveChat(t.Context(), c.match, c.alice, 2, "Are you there?"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SaveChat() to the loser = %v", err)
	}
	if _, _, err := c.store.SaveChat(t.Context(), c.match, c.alice, 0, "Anyone?"); err != nil {
		t.Error(err)
	}
}
