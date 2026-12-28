package store_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// endless returns the lease of a match without an end. Its commands 1 to 60 are 100 days old, and 61 to 80 are new. The
// snapshots at the ticks 10, 20 and 30 are as old and include as many commands.
func endless(t *testing.T) (*store.Store, *pgxpool.Pool, store.Lease) {
	t.Helper()
	s, pool, lease := started(t)
	run(t, pool, "UPDATE matches SET duration_days = NULL, end_tick = NULL")
	for n := int64(1); n <= 80; n++ {
		if _, err := s.SaveCommands(t.Context(), lease, []store.Command{command(n, n, 1, byte(n))}); err != nil {
			t.Fatal(err)
		}
	}
	run(t, pool, "UPDATE match_commands SET received_at = now() - interval '100 days' WHERE seq <= 60")
	for tick := int64(10); tick <= 30; tick += 10 {
		saveWith(t, s, lease, tick, tick)
	}
	run(t, pool, "UPDATE match_snapshots SET created_at = now() - interval '100 days' + tick * interval '1 day'")
	return s, pool, lease
}

func run(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

// saveWith saves a snapshot that includes the commands up to one.
func saveWith(t *testing.T, s *store.Store, lease store.Lease, tick, last int64) {
	t.Helper()
	x := snapshotAt(tick)
	x.LastSequence = last
	if err := s.SaveSnapshot(t.Context(), lease, x); err != nil {
		t.Fatal(err)
	}
}

func prune(t *testing.T, s *store.Store, lease store.Lease, want int) {
	t.Helper()
	if got, err := s.PruneCommands(t.Context(), lease); err != nil || got != want {
		t.Errorf("removed %d commands, %v, want %d", got, err, want)
	}
}

// wantKept checks which commands and snapshots there are.
func wantKept(t *testing.T, pool *pgxpool.Pool, first int64, commands int, ticks ...int64) {
	t.Helper()
	var lowest int64
	if err := pool.QueryRow(t.Context(), "SELECT min(seq) FROM match_commands").Scan(&lowest); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, "match_commands"); lowest != first || n != commands {
		t.Errorf("%d commands from %d on, want %d from %d on", n, lowest, commands, first)
	}
	var kept []int64
	if err := pool.QueryRow(t.Context(), "SELECT array_agg(tick ORDER BY tick) FROM match_snapshots").Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(kept, ticks) {
		t.Errorf("snapshots at %v, want %v", kept, ticks)
	}
}

func TestPruneCommands(t *testing.T) {
	t.Parallel()
	s, pool, lease := endless(t)
	recent := []int64{101, 102, 103, 104, 105, 106, 107, 108, 109, 110, 111, 112}
	for _, tick := range recent[:8] { // With the old ones there are 11.
		saveWith(t, s, lease, tick, 80)
	}
	prune(t, s, lease, 0)
	wantKept(t, pool, 1, 80, append([]int64{10, 20, 30}, recent[:8]...)...)

	// Now the newest 12 are those from tick 10 on, which has only the first 10 commands.
	saveWith(t, s, lease, recent[8], 80)
	prune(t, s, lease, 10)
	prune(t, s, lease, 0)
	wantKept(t, pool, 11, 70, append([]int64{10, 20, 30}, recent[:9]...)...) // The one of tick 10 needs none of them.

	for _, tick := range recent[9:] {
		saveWith(t, s, lease, tick, 80)
	}
	prune(t, s, lease, 50) // Up to 60, because the rest is new. The old snapshots would lack some of them.
	prune(t, s, lease, 0)
	wantKept(t, pool, 61, 20, recent...)

	// The match goes on as before.
	if saved, err := s.SaveCommands(t.Context(), lease, []store.Command{command(81, 90, 1, 81)}); err != nil || len(saved) != 1 {
		t.Errorf("saved %v, %v", saved, err)
	}
}

// Nothing can be replayed to a hash from before the oldest snapshot, so it goes with the commands. The others stay.
func TestPruneStateHashes(t *testing.T) {
	t.Parallel()
	s, pool, lease := endless(t)
	var hashes []store.StateHash
	for _, tick := range []int64{5, 15, 50, 101, 102, 112} {
		hashes = append(hashes, hashAt(tick))
	}
	if _, err := s.SaveStateHashes(t.Context(), lease, hashes); err != nil {
		t.Fatal(err)
	}
	want := func(ticks ...int64) {
		t.Helper()
		var kept []int64
		if err := pool.QueryRow(t.Context(), "SELECT array_agg(tick ORDER BY tick) FROM match_state_hashes").Scan(&kept); err != nil || !slices.Equal(kept, ticks) {
			t.Errorf("hashes at %v, want %v, %v", kept, ticks, err)
		}
	}
	for tick := int64(101); tick <= 109; tick++ {
		saveWith(t, s, lease, tick, 80)
	}
	prune(t, s, lease, 10) // The snapshot at tick 10 needs none of them, so it stays.
	want(15, 50, 101, 102, 112)
	for tick := int64(110); tick <= 112; tick++ {
		saveWith(t, s, lease, tick, 80)
	}
	run(t, pool, "UPDATE match_leases SET fencing_token = 2")
	if _, err := s.PruneCommands(t.Context(), lease); !errors.Is(err, store.ErrLeaseLost) {
		t.Errorf("without the lease: %v", err)
	}
	want(15, 50, 101, 102, 112)
	lease.Token = 2
	prune(t, s, lease, 50) // The oldest snapshot is the one at tick 101 now.
	want(101, 102, 112)
	prune(t, s, lease, 0)
	want(101, 102, 112)
}

// Whatever the clock of the database did, a new command stays, and no snapshot is left that lacks a removed one.
func TestPruneCommandsStoredOutOfOrder(t *testing.T) {
	t.Parallel()
	s, pool, lease := endless(t)
	for tick := int64(101); tick <= 112; tick++ {
		saveWith(t, s, lease, tick, 80)
	}
	run(t, pool, "UPDATE match_commands SET received_at = now() WHERE seq BETWEEN 1 AND 40")
	prune(t, s, lease, 20)
	wantKept(t, pool, 1, 60, 101, 102, 103, 104, 105, 106, 107, 108, 109, 110, 111, 112)
}

func TestPruneCommandsInParts(t *testing.T) {
	t.Parallel()
	s, pool, lease := endless(t)
	run(t, pool, `
		INSERT INTO match_commands (match_id, seq, tick, seat_no, source, client_command_id, payload, ruleset_version, received_at)
		SELECT id, n, n, 1, 'web', gen_random_uuid(), '', '7', now() - interval '91 days'
		FROM matches, generate_series(81, 7000) AS n`)
	run(t, pool, "UPDATE match_commands SET received_at = now() - interval '91 days'")
	for tick := int64(101); tick <= 112; tick++ {
		saveWith(t, s, lease, tick, 7000)
	}
	for _, want := range []int{5000, 2000, 0} {
		prune(t, s, lease, want)
	}
}

func TestNothingIsPruned(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		change string
		token  int64
		want   error
	}{
		"a timed match":        {"UPDATE matches SET duration_days = 30, end_tick = 12960000", 1, nil},
		"commands of 89 days":  {"UPDATE match_commands SET received_at = now() - interval '89 days'", 1, nil},
		"the lease is lost":    {"UPDATE match_leases SET fencing_token = 2", 1, store.ErrLeaseLost},
		"a token from nowhere": {"SELECT", 3, store.ErrLeaseLost},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, pool, lease := endless(t)
			for tick := int64(101); tick <= 112; tick++ {
				saveWith(t, s, lease, tick, 80)
			}
			run(t, pool, tt.change)
			removed, err := s.PruneCommands(t.Context(), store.Lease{Match: lease.Match, Token: tt.token})
			if removed != 0 || !errors.Is(err, tt.want) {
				t.Errorf("removed %d, %v, want %v", removed, err, tt.want)
			}
			wantKept(t, pool, 1, 80, 10, 20, 30, 101, 102, 103, 104, 105, 106, 107, 108, 109, 110, 111, 112)
		})
	}
	s, _, lease := started(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.PruneCommands(ctx, lease); !errors.Is(err, context.Canceled) {
		t.Errorf("without a database: %v", err)
	}
}
