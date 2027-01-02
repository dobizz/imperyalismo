package store_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

// started returns the lease of a match with seats 1 and 2 that has left the lobby.
func started(t *testing.T) (*store.Store, *pgxpool.Pool, store.Lease) {
	t.Helper()
	pool := storetest.New(t)
	s := store.New(pool)
	id := startMatch(t, s, signIn(t, s, "alice").ID)
	leases := claim(t, s, "first")
	if len(leases) != 1 || leases[0] != (store.Lease{Match: id, Token: 1}) {
		t.Fatalf("leases = %+v", leases)
	}
	return s, pool, leases[0]
}

// theRules are those that startMatch starts a match with.
var theRules = store.Ruleset{Version: "7", ContentHash: []byte{2}}

func claim(t *testing.T, s *store.Store, owner string, except ...store.MatchID) []store.Lease {
	t.Helper()
	var all []store.Lease
	for _, rules := range []store.Ruleset{theRules, {Version: "1", ContentHash: []byte{1}}} { // Those of newMatch too.
		leases, err := s.ClaimMatches(t.Context(), owner, rules, time.Hour, except)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, leases...)
	}
	return all
}

func startMatch(t *testing.T, s *store.Store, host store.UserID) store.MatchID {
	t.Helper()
	id := createMatch(t, s, newMatch(host))
	if err := s.StartMatch(t.Context(), id, "7", []byte{2}, func(store.Match, []byte) (map[int]string, error) {
		return map[int]string{1: "ming", 2: "venice"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func command(sequence, tick int64, seat int, id byte) store.Command {
	return store.Command{
		Sequence: sequence, Tick: tick, Seat: seat, Source: store.SourceWeb, ID: store.CommandID{0xab, 15: id},
		Payload: []byte{id, 0},
	}
}

func TestCommandIDText(t *testing.T) {
	t.Parallel()
	id := store.CommandID{0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef}
	if got := id.String(); got != "01234567-89ab-cdef-0123-456789abcdef" {
		t.Errorf("String() = %s", got)
	}
}

func TestSaveCommands(t *testing.T) {
	t.Parallel()
	s, pool, lease := started(t)
	save := func(name string, want []int64, commands ...store.Command) {
		t.Helper()
		saved, err := s.SaveCommands(t.Context(), lease, commands)
		if err != nil || !slices.Equal(saved, want) {
			t.Errorf("%s: saved %v, %v, want %v", name, saved, err, want)
		}
	}
	tick := func(sequence int64) (tick int64) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), "SELECT tick FROM match_commands WHERE seq = $1", sequence).Scan(&tick); err != nil {
			t.Fatal(err)
		}
		return tick
	}
	empty := command(2, 5, 2, 1) // The same ID as another seat's, and no payload.
	empty.Payload = nil
	save("new", []int64{1, 2}, command(1, 5, 1, 1), empty)
	save("empty seat", []int64{4}, command(3, 5, 3, 2), command(4, 5, 1, 2))
	save("used ID", []int64{6}, command(5, 6, 1, 1), command(6, 6, 1, 3))
	save("nothing", []int64{})
	save("moved", []int64{4, 6}, command(4, 9, 1, 2), command(6, 9, 1, 3))
	save("an old write that arrives late", []int64{4}, command(4, 7, 1, 2))
	if tick(1) != 5 || tick(4) != 9 || tick(6) != 9 {
		t.Errorf("ticks are %d, %d and %d", tick(1), tick(4), tick(6))
	}
	var ruleset, clientID string
	var payload []byte
	if err := pool.QueryRow(t.Context(), "SELECT ruleset_version, client_command_id, payload FROM match_commands WHERE seq = 1").
		Scan(&ruleset, &clientID, &payload); err != nil {
		t.Fatal(err)
	}
	if ruleset != "7" || clientID != "ab000000-0000-0000-0000-000000000001" || !slices.Equal(payload, []byte{1, 0}) {
		t.Errorf("stored %s, %s, %v", ruleset, clientID, payload)
	}

	bad := command(7, 9, 1, 9)
	bad.Source = "carrier pigeon"
	if _, err := s.SaveCommands(t.Context(), lease, []store.Command{command(8, 9, 1, 8), bad}); err == nil || count(t, pool, "match_commands") != 4 {
		t.Errorf("a batch with a bad command: %v, and %d are stored", err, count(t, pool, "match_commands"))
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.SaveCommands(cancelled, lease, nil); err == nil {
		t.Error("want an error without a database")
	}
}
