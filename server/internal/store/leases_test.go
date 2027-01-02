package store_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// expire makes all leases run out.
func expire(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), "UPDATE match_leases SET expires_at = now() - interval '1 second'"); err != nil {
		t.Fatal(err)
	}
}

func TestClaimMatches(t *testing.T) {
	t.Parallel()
	s, pool, first := started(t)
	alice := signIn(t, s, "alice").ID
	createMatch(t, s, newMatch(alice)) // Still in the lobby.
	second := startMatch(t, s, alice)
	if got := claim(t, s, "second", second); len(got) != 0 {
		t.Errorf("claimed %+v, but one match has an owner and the other was not wanted", got)
	}
	if got := claim(t, s, "second"); !slices.Equal(got, []store.Lease{{Match: second, Token: 1}}) {
		t.Errorf("claimed %+v", got)
	}
	if err := s.ReleaseLease(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	if got := claim(t, s, "third"); !slices.Equal(got, []store.Lease{{Match: first.Match, Token: 2}}) {
		t.Errorf("after the release claimed %+v", got)
	}
	expire(t, pool)
	if got := claim(t, s, "fourth"); !slices.Equal(got, []store.Lease{{Match: first.Match, Token: 3}, {Match: second, Token: 2}}) {
		t.Errorf("after the end claimed %+v", got)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE matches SET status = 'finished'"); err != nil {
		t.Fatal(err)
	}
	expire(t, pool)
	if got := claim(t, s, "fifth"); len(got) != 0 {
		t.Errorf("claimed finished matches: %+v", got)
	}
}

func TestOnlyOneServerGetsAMatch(t *testing.T) {
	t.Parallel()
	s, pool, _ := started(t)
	expire(t, pool)
	var wg sync.WaitGroup
	claimed := make([]int, 8)
	for i := range claimed {
		wg.Go(func() {
			leases, err := s.ClaimMatches(t.Context(), "someone", theRules, time.Hour, nil)
			if err != nil {
				t.Error(err)
			}
			claimed[i] = len(leases)
		})
	}
	wait.Done(t, time.Minute, "the claims", wg.Wait)
	slices.Sort(claimed)
	if claimed[7] != 1 || claimed[6] != 0 {
		t.Errorf("claimed %v, want one to get it", claimed)
	}
}

func TestRenewLease(t *testing.T) {
	t.Parallel()
	s, pool, lease := started(t)
	expire(t, pool)
	if err := s.RenewLease(t.Context(), lease, time.Hour, 70); err != nil { // Nobody has taken it.
		t.Fatal(err)
	}
	if got := claim(t, s, "second"); len(got) != 0 {
		t.Errorf("a renewed lease was taken: %+v", got)
	}
	if err := s.RenewLease(t.Context(), lease, time.Hour, 60); err != nil {
		t.Fatal(err)
	}
	if m, err := s.MatchToRun(t.Context(), lease.Match); err != nil || m.CurrentTick != 70 {
		t.Errorf("current tick %d, %v", m.CurrentTick, err)
	}
}

// writes is every way to write to a running match.
func writes(ctx context.Context, s *store.Store, lease store.Lease) map[string]error {
	_, commands := s.SaveCommands(ctx, lease, []store.Command{command(9, 9, 1, 9)})
	_, hashes := s.SaveStateHashes(ctx, lease, []store.StateHash{hashAt(9)})
	return map[string]error{
		"commands": commands,
		"hashes":   hashes,
		"snapshot": s.SaveSnapshot(ctx, lease, snapshotAt(9)),
		"begin":    s.BeginMatch(ctx, lease, snapshotAt(8)),
		"renew":    s.RenewLease(ctx, lease, time.Hour, 999),
		"losers":   s.SaveEliminations(ctx, lease, []store.Elimination{{Seat: 1, Tick: 9, Route: store.EliminationMilitary}}),
		"end":      s.FinishMatch(ctx, lease, someResults()),
		"pause":    s.PauseMatch(ctx, lease, pauseAt(9)),
	}
}

func TestOldOwnerCannotWrite(t *testing.T) {
	t.Parallel()
	s, pool, old := started(t)
	expire(t, pool)
	if got := claim(t, s, "second"); len(got) != 1 {
		t.Fatalf("claimed %+v", got)
	}
	for name, err := range writes(t.Context(), s, old) {
		if !errors.Is(err, store.ErrLeaseLost) {
			t.Errorf("%s: %v, want ErrLeaseLost", name, err)
		}
	}
	if err := s.ReleaseLease(t.Context(), old); err != nil {
		t.Error(err)
	}
	if got := claim(t, s, "third"); len(got) != 0 {
		t.Errorf("the old owner gave away the lease of the new one: %+v", got)
	}
	m, err := s.MatchToRun(t.Context(), old.Match)
	if err != nil || m.Status != store.StatusStarting || m.CurrentTick != 0 || count(t, pool, "match_commands")+count(t, pool, "match_snapshots")+count(t, pool, "match_results") != 0 {
		t.Errorf("the old owner changed something: %+v, %v", m, err)
	}
}

// A takeover and a write of the old owner at the same moment: the write has to wait, and then finds that
// the lease is gone.
func TestWriteDuringATakeover(t *testing.T) {
	t.Parallel()
	s, pool, old := started(t)
	takeover, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = takeover.Rollback(context.Background()) }()
	if _, err := takeover.Exec(t.Context(), "UPDATE match_leases SET fencing_token = 2"); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := s.SaveCommands(t.Context(), old, []store.Command{command(1, 5, 1, 1)})
		result <- err
	}()
	waitForLock(t, pool)
	if err := takeover.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := wait.Receive(t, time.Minute, "the write of the old owner", result); !errors.Is(err, store.ErrLeaseLost) || count(t, pool, "match_commands") != 0 {
		t.Errorf("error = %v, and %d commands are stored", err, count(t, pool, "match_commands"))
	}
}

// waitForLock returns once a query on the database waits for another.
func waitForLock(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for range 3000 {
		var waits bool
		err := pool.QueryRow(t.Context(), `
			SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waits)
		if err != nil {
			t.Fatal(err)
		}
		if waits {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("nothing waits")
}
