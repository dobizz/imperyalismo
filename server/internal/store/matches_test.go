package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

var errRefused = errors.New("refused")

func allowCreate(int) error                     { return nil }
func allowJoin(store.Match, store.Joiner) error { return nil }

func newMatch(host store.UserID) store.NewMatch {
	return store.NewMatch{
		Name: "Test match", Host: host, DurationDays: 7, EndTick: 3_024_000, MaxSeats: 4,
		RulesetVersion: "1", ContentHash: []byte{1}, Seed: []byte("0123456789abcdef"), BotLevels: []string{"easy"},
	}
}

func createMatch(t *testing.T, s *store.Store, m store.NewMatch) store.MatchID {
	t.Helper()
	id, err := s.CreateMatch(t.Context(), m, allowCreate)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestCreateAndReadMatch(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	alice, bob := signIn(t, s, "alice").ID, signIn(t, s, "bob").ID
	if err := s.SetDisplayName(t.Context(), alice, "Alice"); err != nil {
		t.Fatal(err)
	}
	private := newMatch(alice)
	private.Private, private.InviteCode, private.DurationDays, private.EndTick = true, "ABCDEFGHIJKLMNOPQRSTUVWXYZ", 0, 0
	id := createMatch(t, s, private)

	m, err := s.Match(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != id || m.Host != alice || m.Status != store.StatusLobby || m.DurationDays != 0 || m.MaxSeats != 4 ||
		!m.Private || m.InviteCode != private.InviteCode || m.CreatedAt.IsZero() {
		t.Errorf("match = %+v", m)
	}
	host := store.Seat{No: 1, User: alice, PlayerName: "Alice", Controller: store.ControllerHuman}
	if !slices.Equal(m.Seats, []store.Seat{host, {No: 2, Controller: store.ControllerBot, BotLevel: "easy"}}) {
		t.Errorf("seats = %+v", m.Seats)
	}
	if got, ok := m.SeatOf(alice); !ok || got != host {
		t.Errorf("SeatOf(alice) = %+v, %v", got, ok)
	}
	if got, ok := m.SeatOf(bob); ok {
		t.Errorf("SeatOf(bob) = %+v", got)
	}
	_, err = s.Match(t.Context(), store.MatchID(unknownUser))
	wantErr(t, "unknown match", err, store.ErrNotFound)

	_, err = s.CreateMatch(t.Context(), newMatch(alice), func(active int) error {
		if active != 1 {
			t.Errorf("%d active matches, want 1", active)
		}
		return errRefused
	})
	wantErr(t, "refused", err, errRefused)
	_, err = s.CreateMatch(t.Context(), newMatch(unknownUser), allowCreate)
	wantErr(t, "unknown host", err, store.ErrNotFound)
	bad := newMatch(alice)
	bad.BotLevels = []string{"godlike"}
	if _, err := s.CreateMatch(t.Context(), bad, allowCreate); err == nil {
		t.Error("an unknown bot level was accepted")
	}
	bad = newMatch(alice)
	bad.Seed = nil
	if _, err := s.CreateMatch(t.Context(), bad, allowCreate); err == nil {
		t.Error("a match without a seed was accepted")
	}
	if n := count(t, pool, "matches"); n != 1 {
		t.Errorf("%d matches stored, want 1: a refused match must leave nothing", n)
	}
}

func TestJoinMatchTakesTheLowestFreeSeat(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	alice, bob, carol := signIn(t, s, "alice").ID, signIn(t, s, "bob").ID, signIn(t, s, "carol").ID
	id := createMatch(t, s, newMatch(alice))
	if err := s.JoinMatch(t.Context(), id, bob, allowJoin); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM match_seats WHERE seat_no = 2"); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "refused", s.JoinMatch(t.Context(), id, carol, func(m store.Match, player store.Joiner) error {
		if m.ID != id || len(m.Seats) != 2 || player != (store.Joiner{}) {
			t.Errorf("asked about %+v with %+v", m, player)
		}
		return errRefused
	}), errRefused)
	if err := s.JoinMatch(t.Context(), id, carol, allowJoin); err != nil {
		t.Fatal(err)
	}
	m, err := s.Match(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	got := map[store.UserID]int{}
	for _, seat := range m.Seats {
		got[seat.User] = seat.No
	}
	if got[alice] != 1 || got[carol] != 2 || got[bob] != 3 {
		t.Errorf("seats = %v", got)
	}
	wantErr(t, "unknown match", s.JoinMatch(t.Context(), store.MatchID(unknownUser), bob, allowJoin), store.ErrNotFound)
	wantErr(t, "unknown player", s.JoinMatch(t.Context(), id, unknownUser, allowJoin), store.ErrNotFound)
}

func TestReserveNation(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))
	alice, bob, carol := signIn(t, s, "alice").ID, signIn(t, s, "bob").ID, signIn(t, s, "carol").ID
	id := createMatch(t, s, newMatch(alice))
	if err := s.JoinMatch(t.Context(), id, bob, allowJoin); err != nil {
		t.Fatal(err)
	}
	reserve := func(id store.MatchID, user store.UserID, nation string) error {
		return s.ReserveNation(t.Context(), id, user, nation, func(store.Match) error { return nil })
	}
	if err := reserve(id, alice, "ming"); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "taken", reserve(id, bob, "ming"), store.ErrNationTaken)
	wantErr(t, "no seat", reserve(id, carol, "venice"), store.ErrNotFound)
	wantErr(t, "unknown match", reserve(store.MatchID(unknownUser), alice, "venice"), store.ErrNotFound)
	wantErr(t, "refused", s.ReserveNation(t.Context(), id, alice, "venice", func(m store.Match) error {
		if seat, _ := m.SeatOf(alice); seat.Nation != "ming" || !seat.Picked {
			t.Errorf("asked about %+v", seat)
		}
		return errRefused
	}), errRefused)
	if err := reserve(createMatch(t, s, newMatch(alice)), alice, "ming"); err != nil {
		t.Errorf("the same nation in another match: %v", err)
	}
}

func TestStartMatch(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))
	alice := signIn(t, s, "alice").ID
	id := createMatch(t, s, newMatch(alice))
	start := func(id store.MatchID, nations map[int]string, err error) error {
		return s.StartMatch(t.Context(), id, "2", []byte{2}, func(m store.Match, seed []byte) (map[int]string, error) {
			if m.ID != id || m.Status != store.StatusLobby || string(seed) != "0123456789abcdef" {
				t.Errorf("asked about %+v with seed %q", m, seed)
			}
			return nations, err
		})
	}
	wantErr(t, "refused", start(id, nil, errRefused), errRefused)
	if err := start(id, map[int]string{1: "ming", 2: "ming"}, nil); err == nil {
		t.Error("one nation for two seats was accepted")
	}
	wantErr(t, "unknown match", start(store.MatchID(unknownUser), nil, nil), store.ErrNotFound)
	if err := start(id, map[int]string{1: "ming", 2: "venice"}, nil); err != nil {
		t.Fatal(err)
	}
	m, err := s.Match(t.Context(), id)
	if err != nil || m.Status != "starting" || m.Seats[0].Nation != "ming" || m.Seats[1].Nation != "venice" || m.Seats[1].Picked {
		t.Errorf("match = %+v, %v", m, err)
	}
}

func TestMatchLists(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	alice, bob := signIn(t, s, "alice").ID, signIn(t, s, "bob").ID
	var ids []store.MatchID
	for range 102 {
		ids = append(ids, createMatch(t, s, newMatch(alice)))
	}
	names := func(matches []store.Match, err error) (list []store.MatchID) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range matches {
			if len(m.Seats) != 2 {
				t.Errorf("%s has %d seats, want 2", m.ID, len(m.Seats))
			}
			list = append(list, m.ID)
		}
		return list
	}
	slices.Reverse(ids)
	if got := names(s.OpenMatches(t.Context(), bob)); !slices.Equal(got, ids[:100]) {
		t.Errorf("open matches = %v, want the newest 100", got)
	}
	if got := names(s.OpenMatches(t.Context(), alice)); len(got) != 0 {
		t.Errorf("open matches for someone in all of them = %v", got)
	}
	if got := names(s.ActiveMatches(t.Context(), alice)); !slices.Equal(got, ids) {
		t.Errorf("active matches = %v, want all", got)
	}
}

func TestMatchQueriesReportDatabaseErrors(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	alice, bob := signIn(t, s, "alice").ID, signIn(t, s, "bob").ID
	id := createMatch(t, s, newMatch(alice))

	check := func(ctx context.Context, what string) {
		t.Helper()
		_, createErr := s.CreateMatch(ctx, newMatch(alice), allowCreate)
		_, getErr := s.Match(ctx, id)
		_, openErr := s.OpenMatches(ctx, bob)
		_, activeErr := s.ActiveMatches(ctx, alice)
		for name, err := range map[string]error{
			"create": createErr, "get": getErr, "open": openErr, "active": activeErr,
			"join":    s.JoinMatch(ctx, id, bob, allowJoin),
			"reserve": s.ReserveNation(ctx, id, alice, "ming", func(store.Match) error { return nil }),
			"start":   s.StartMatch(ctx, id, "1", nil, func(store.Match, []byte) (map[int]string, error) { return nil, nil }),
		} {
			if err == nil || errors.Is(err, store.ErrNotFound) {
				t.Errorf("%s with %s: error = %v, want a database error", name, what, err)
			}
		}
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	check(cancelled, "a cancelled request")
	// Break one table at a time, so that each step of a query fails once.
	for _, table := range []string{"match_seats", "matches", "users"} {
		if _, err := pool.Exec(t.Context(), fmt.Sprintf("ALTER TABLE %[1]s RENAME TO %[1]s_gone", table)); err != nil {
			t.Fatal(err)
		}
		if table != "users" {
			check(t.Context(), "no "+table)
		}
		if table == "match_seats" {
			if _, err := pool.Exec(t.Context(), "ALTER TABLE match_seats_gone RENAME TO match_seats"); err != nil {
				t.Fatal(err)
			}
		}
	}
	check(t.Context(), "no users")
}
