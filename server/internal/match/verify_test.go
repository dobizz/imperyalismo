package match

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

func verify(t *testing.T, archive Archive, rules Rules) (Verdict, error) {
	t.Helper()
	return Verify(t.Context(), archive, rules, matchID, slog.New(slog.DiscardHandler))
}

func sequences(commands []store.Command) (list []int64) {
	for _, c := range commands {
		list = append(list, c.Sequence)
	}
	return list
}

// alter changes a snapshot.
func (s *memory) alter(tick int64, change func(*store.Snapshot)) {
	snapshot := s.snapshots[tick]
	change(&snapshot)
	s.snapshots[tick] = snapshot
}

// This is the check of task P10-04, with the small rules of these tests. That of cmd/replay has the real ones.
func TestVerifyFindsWhatWasAltered(t *testing.T) {
	// The store has snapshots at the ticks 0, 40 and 80, and commands 1 to 3 for the ticks 12, 52 and 92.
	for name, tt := range map[string]struct {
		change func(*memory)
		rules  func(*testing.T) Rules // Nil for the usual ones.
		// hashes is how many are equal, and tick where the first difference is, or -1 if there is none.
		hashes   int
		tick     kernel.Tick
		err      error
		suspects []int64
	}{
		"nothing": {change: func(*memory) {}, hashes: 3, tick: -1},
		"payload that breaks the rules": {
			change: func(s *memory) { s.stored[1].Payload = []byte("fail") }, hashes: 2, tick: 52, err: errBroken, suspects: []int64{2},
		},
		"payload that panics": {
			change: func(s *memory) { s.stored[0].Payload = []byte("panic") }, hashes: 1, tick: 12, err: ErrPanic, suspects: []int64{1},
		},
		"ID":   {change: func(s *memory) { s.stored[1].ID[5]++ }, hashes: 2, tick: 80, suspects: []int64{2}},
		"seat": {change: func(s *memory) { s.stored[0].Seat = 2 }, hashes: 1, tick: 40, suspects: []int64{1}},
		"seat that no match has": {
			change: func(s *memory) { s.stored[0].Seat = 17 }, hashes: 1, tick: 12, err: kernel.ErrSeat, suspects: []int64{1},
		},
		"later tick":   {change: func(s *memory) { s.stored[0].Tick = 60 }, hashes: 1, tick: 40, suspects: []int64{1}},
		"earlier tick": {change: func(s *memory) { s.stored[1].Tick = 20 }, hashes: 1, tick: 40, err: errMisplaced, suspects: []int64{2}},
		"tick before the match": {
			change: func(s *memory) { s.stored[0].Tick = 0 }, hashes: 0, tick: 0, err: errMisplaced, suspects: []int64{1},
		},
		"missing command": {change: func(s *memory) { s.stored = slices.Delete(s.stored, 1, 2) }, hashes: 2, tick: 80},
		"recorded hash": {
			change: func(s *memory) { s.alter(40, func(x *store.Snapshot) { x.Hash = []byte{1} }) }, hashes: 1, tick: 40, suspects: []int64{1},
		},
		"an end that the match did not have": {
			change: func(*memory) {}, rules: func(t *testing.T) Rules { return plot{timed: 60}.rules(t) },
			hashes: 2, tick: 80, err: errOver, suspects: []int64{2},
		},
		"no tick 0": {change: func(s *memory) { delete(s.snapshots, 0) }, hashes: 2, tick: -1},
		"no tick 0, and an altered command": {
			change: func(s *memory) { delete(s.snapshots, 0); s.stored[0].ID[5]++ }, hashes: 0, tick: 40, suspects: []int64{1},
		},
		"no tick 0, and a tick before the match": {
			change: func(s *memory) { delete(s.snapshots, 0); s.stored[0].Tick = 0 }, hashes: 0, tick: 1, err: kernel.ErrTooLate, suspects: []int64{1},
		},
		// No hash was recorded after the last command, so all that can be said is that nobody checked it.
		"command after the last hash": {change: func(s *memory) { s.stored[2].ID[5]++ }, hashes: 3, tick: -1},
	} {
		wait.Bubble(t, func(t *testing.T) {
			s := crash(t)
			tt.change(s)
			rules := testGames(t)
			if tt.rules != nil {
				rules = tt.rules(t)
			}
			got, err := verify(t, s, rules)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if !got.Rebuilt || got.Hashes != tt.hashes || got.Uncovered != 1 {
				t.Errorf("%s: verdict %+v", name, got)
			}
			d := got.Difference
			if d == nil || tt.tick < 0 {
				if d != nil || tt.tick >= 0 {
					t.Errorf("%s: difference %+v, want one at tick %d", name, d, tt.tick)
				}
				return
			}
			if d.Tick != tt.tick || !errors.Is(d.Err, tt.err) || !slices.Equal(sequences(d.Suspects), tt.suspects) {
				t.Errorf("%s: difference %+v, want one at tick %d with %v", name, d, tt.tick, tt.err)
			}
			if tt.err == nil && (len(d.Replayed) == 0 || slices.Equal(d.Replayed, d.Recorded)) {
				t.Errorf("%s: hashes %x and %x", name, d.Recorded, d.Replayed)
			}
		})
	}
}

func TestVerifyAFinishedMatch(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s, p := newMemory(), plot{timed: 30}
		v := startPlot(t, s, p)
		v.ticks(5)
		v.order(t, 1, "ok")
		v.ticks(30)
		v.stop()
		got, err := verify(t, s, p.rules(t))
		if err != nil || s.match.Status != store.StatusFinished || got.Difference != nil || got.Tick != 30 || got.Uncovered != 0 {
			t.Errorf("%s: %+v, %v", s.match.Status, got, err)
		}
	})
}

// A write that is late makes the match place later commands before earlier ones once the database is quick again.
func TestVerifyCommandsOutOfTheOrderOfTheirTicks(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := newMemory()
		v := startServer(t, s, nil)
		v.ticks(2)
		v.order(t, 1, "ok")
		v.order(t, 2, "ok")
		v.ticks(20)
		v.stop()
		queue, loop := newLoop(t)
		s.stored[0].Tick = 12
		for _, c := range s.stored {
			if err := queue.Enqueue(logged(c)); err != nil {
				t.Fatal(err)
			}
		}
		for range 22 {
			if err := loop.Step(); err != nil {
				t.Fatal(err)
			}
		}
		hash, err := kernel.HashState(loop)
		if err != nil {
			t.Fatal(err)
		}
		s.alter(22, func(x *store.Snapshot) { x.Hash = hash[:] })
		if got, err := verify(t, s, testGames(t)); err != nil || got.Difference != nil || got.Tick != 22 {
			t.Errorf("%+v, %v", got, err)
		}
	})
}

func TestVerifyCannotTell(t *testing.T) {
	database := func(broken string) func(*memory, *Rules) {
		return func(s *memory, _ *Rules) {
			s.fail = func(operation string) error {
				if operation == broken {
					return errDatabase
				}
				return nil
			}
		}
	}
	for name, tt := range map[string]struct {
		change func(*memory, *Rules)
		want   error
	}{
		"other rules":   {func(_ *memory, r *Rules) { r.Version = "2" }, ErrOtherRules},
		"other content": {func(_ *memory, r *Rules) { r.ContentHash = []byte{2} }, ErrOtherRules},
		"other rules on the way": {func(s *memory, _ *Rules) {
			s.alter(40, func(x *store.Snapshot) { x.RulesetVersion = "0" })
		}, ErrOtherRules},
		"nothing recorded": {func(s *memory, _ *Rules) { clear(s.snapshots) }, ErrNoSnapshot},
		"removed after the end": {func(s *memory, _ *Rules) {
			s.match.Status = store.StatusFinished
			clear(s.snapshots)
		}, ErrCleared},
		"removed after the end, by other rules": {func(s *memory, r *Rules) {
			s.match.Status, r.Version = store.StatusFinished, "2"
			clear(s.snapshots)
		}, ErrCleared},
		"removed while it is read": {func(s *memory, _ *Rules) { // The snapshots are gone before the first command is.
			s.match.Status = store.StatusFinished
			s.fail = func(operation string) error {
				if operation == "commands" {
					clear(s.snapshots)
					s.stored = s.stored[1:]
				}
				return nil
			}
		}, ErrPruned},
		"finished, without a database": {func(s *memory, r *Rules) {
			s.match.Status = store.StatusFinished
			database("snapshot")(s, r)
		}, errDatabase},
		"no match":     {database("setup"), errDatabase},
		"no snapshots": {database("snapshot"), errDatabase},
		"no commands":  {database("commands"), errDatabase},
		"no second look": {func(s *memory, _ *Rules) {
			reads := 0
			s.fail = func(operation string) error {
				if operation == "snapshot" {
					reads++
				}
				if reads > 4 {
					return errDatabase
				}
				return nil
			}
		}, errDatabase},
		"removed meanwhile": {func(s *memory, _ *Rules) {
			s.fail = func(operation string) error {
				if operation == "commands" {
					delete(s.snapshots, 0)
				}
				return nil
			}
		}, ErrPruned},
		"cannot be built": {func(_ *memory, r *Rules) {
			r.New = func(Setup) (Game, error) { return nil, errBroken }
		}, errBroken},
		"cannot be hashed": {func(_ *memory, r *Rules) {
			build := r.New
			r.New = func(s Setup) (Game, error) { g, err := build(s); return halfGame{Game: g, hash: errBroken}, err }
		}, errBroken},
	} {
		wait.Bubble(t, func(t *testing.T) {
			s, rules := crash(t), testGames(t)
			tt.change(s, &rules)
			if got, err := verify(t, s, rules); !errors.Is(err, tt.want) {
				t.Errorf("%s: %+v, %v, want %v", name, got, err, tt.want)
			}
		})
	}
	wait.Bubble(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := Verify(ctx, crash(t), testGames(t), matchID, slog.New(slog.DiscardHandler)); !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled: %v", err)
		}
	})
}

// Without its oldest commands, a match can be checked from the oldest snapshot on that is left.
func TestVerifyAfterPruning(t *testing.T) {
	t.Parallel()
	m := newLongMatch(t)
	m.play(20)
	check := func() Verdict {
		t.Helper()
		got, err := Verify(t.Context(), m.store, m.recovery.rules, m.recovery.lease.Match, m.recovery.logger)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := check(); !got.Rebuilt || got.Difference != nil || got.Tick != 60 {
		t.Errorf("before: %+v", got)
	}
	m.exec("UPDATE match_commands SET received_at = now() - interval '91 days'")
	m.prune(9)
	if got := check(); got.Rebuilt || got.From != 27 || got.Hashes != 23 || got.Tick != 60 || got.Difference != nil {
		t.Errorf("after: %+v", got) // 12 from snapshots, 17 from the log, and 6 ticks have both.
	}
	if left, err := m.store.StateHashesAfter(t.Context(), m.recovery.lease.Match, -1); err != nil || len(left) != 17 || left[0].Tick != 28 {
		t.Errorf("%d hashes are left, %v", len(left), err)
	}
	m.exec("UPDATE match_commands SET client_command_id = uuidv7() WHERE seq = 15")
	if got := check(); got.Difference == nil || got.Difference.Tick != 44 || !slices.Equal(sequences(got.Difference.Suspects), []int64{15}) {
		t.Errorf("altered: %+v", got.Difference)
	}
	m.exec("DELETE FROM match_state_hashes") // As in a match from before there was a log of hashes.
	if got := check(); got.Hashes != 6 || got.Difference == nil || got.Difference.Tick != 45 {
		t.Errorf("with the hashes of the snapshots only: %+v", got)
	}
	m.exec("UPDATE match_snapshots SET state_hash = '1' WHERE tick = 27")
	if got := check(); got.Hashes != 0 || got.Difference == nil || got.Difference.Tick != 27 || !errors.Is(got.Difference.Err, ErrNoSnapshot) {
		t.Errorf("damaged: %+v", got)
	}
	if _, err := Verify(t.Context(), m.store, m.recovery.rules, "00000000-0000-4000-8000-000000000000", m.recovery.logger); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("no such match: %v", err)
	}
	if x, err := m.store.SnapshotBefore(t.Context(), m.recovery.lease.Match, math.MaxInt64); err != nil || x.Tick != 60 {
		t.Errorf("the newest snapshot is at %d, %v", x.Tick, err)
	}
}
