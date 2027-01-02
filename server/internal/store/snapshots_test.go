package store_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

func snapshotAt(tick int64) store.Snapshot {
	return store.Snapshot{Tick: tick, LastSequence: tick * 2, RulesetVersion: "7", Hash: []byte{1}, State: []byte{2}}
}

func TestMatchToRun(t *testing.T) {
	t.Parallel()
	s, pool, lease := started(t)
	m, err := s.MatchToRun(t.Context(), lease.Match)
	if err != nil || m.ID != lease.Match || m.Status != store.StatusStarting || m.RulesetVersion != "7" || m.CurrentTick != 0 ||
		!slices.Equal(m.ContentHash, []byte{2}) || string(m.Seed) != "0123456789abcdef" || len(m.Seats) != 2 || m.Seats[1].Nation != "venice" {
		t.Errorf("match = %+v, %v", m, err)
	}
	_, err = s.MatchToRun(t.Context(), store.MatchID(unknownUser))
	wantErr(t, "unknown match", err, store.ErrNotFound)

	if err := s.BeginMatch(t.Context(), lease, snapshotAt(0)); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "beginning twice", s.BeginMatch(t.Context(), lease, snapshotAt(0)), store.ErrLeaseLost)
	if m, err = s.MatchToRun(t.Context(), lease.Match); err != nil || m.Status != store.StatusRunning {
		t.Errorf("match = %+v, %v", m, err)
	}
	var started bool
	if err := pool.QueryRow(t.Context(), "SELECT started_at IS NOT NULL FROM matches WHERE id = $1", lease.Match).Scan(&started); err != nil || !started {
		t.Errorf("no start time, %v", err)
	}
}

func TestSnapshots(t *testing.T) {
	t.Parallel()
	s, pool, lease := started(t)
	save := func(snapshot store.Snapshot) {
		t.Helper()
		if err := s.SaveSnapshot(t.Context(), lease, snapshot); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.SnapshotBefore(t.Context(), lease.Match, math.MaxInt64)
	wantErr(t, "no snapshot", err, store.ErrNotFound)
	save(snapshotAt(10))
	save(snapshotAt(20))
	again := snapshotAt(20)
	again.State = []byte{9}
	save(again)
	for before, want := range map[int64]store.Snapshot{math.MaxInt64: again, 20: snapshotAt(10)} {
		if got, err := s.SnapshotBefore(t.Context(), lease.Match, before); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("before %d: %+v, %v", before, got, err)
		}
	}
	// A snapshot from an earlier tick, as after a recovery from an older one, does not turn time back.
	save(snapshotAt(15))
	if m, err := s.MatchToRun(t.Context(), lease.Match); err != nil || m.CurrentTick != 20 {
		t.Errorf("current tick %d, %v", m.CurrentTick, err)
	}

	// The newest 12 stay, and the first of each day.
	if _, err := pool.Exec(t.Context(), "UPDATE match_snapshots SET created_at = now() - interval '3 days'"); err != nil {
		t.Fatal(err)
	}
	for tick := int64(30); tick <= 45; tick++ {
		save(snapshotAt(tick))
	}
	var ticks []int64
	if err := pool.QueryRow(t.Context(), "SELECT array_agg(tick ORDER BY tick) FROM match_snapshots").Scan(&ticks); err != nil {
		t.Fatal(err)
	}
	if want := []int64{10, 30, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45}; !slices.Equal(ticks, want) {
		t.Errorf("kept %v, want %v", ticks, want)
	}
}

func TestCommandsAfter(t *testing.T) {
	t.Parallel()
	s, _, lease := started(t)
	all := []store.Command{command(1, 5, 1, 1), command(2, 5, 2, 1), command(4, 6, 1, 2)}
	all[1].Source = store.SourceBot
	if _, err := s.SaveCommands(t.Context(), lease, all); err != nil {
		t.Fatal(err)
	}
	for after, want := range map[int64][]store.Command{0: all, 1: all[1:], 4: nil} {
		got, err := s.CommandsAfter(t.Context(), lease.Match, after)
		if err != nil || len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Errorf("after %d: %+v, %v", after, got, err)
		}
	}
}

func TestRunningMatchReportsDatabaseErrors(t *testing.T) {
	t.Parallel()
	s, pool, lease := started(t)
	check := func(ctx context.Context) {
		t.Helper()
		_, claim := s.ClaimMatches(ctx, "x", theRules, 0, nil)
		_, setup := s.MatchToRun(ctx, lease.Match)
		_, snapshot := s.SnapshotBefore(ctx, lease.Match, 1)
		_, commands := s.CommandsAfter(ctx, lease.Match, 0)
		_, hashes := s.StateHashesAfter(ctx, lease.Match, 0)
		_, hash := s.SaveStateHashes(ctx, lease, []store.StateHash{hashAt(1)})
		for name, err := range map[string]error{
			"claim": claim, "renew": s.RenewLease(ctx, lease, 0, 0), "release": s.ReleaseLease(ctx, lease), "setup": setup, "snapshot": snapshot, "commands": commands,
			"hashes": hashes, "save hashes": hash,
			"begin": s.BeginMatch(ctx, lease, snapshotAt(0)), "save": s.SaveSnapshot(ctx, lease, snapshotAt(0)),
		} {
			if err == nil || errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrLeaseLost) {
				t.Errorf("%s: error = %v, want a database error", name, err)
			}
		}
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	check(cancelled)
	if _, err := pool.Exec(t.Context(), "ALTER TABLE match_seats RENAME TO gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MatchToRun(t.Context(), lease.Match); err == nil {
		t.Error("want an error without the seats")
	}
}
