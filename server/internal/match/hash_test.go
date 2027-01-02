package match

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

func (s *memory) hashTicks() []int64 { return slices.Sorted(maps.Keys(s.hashes)) }

// failOn makes one operation fail.
func (s *memory) failOn(broken string) {
	s.set(func() {
		s.fail = func(operation string) error {
			if operation == broken {
				return errDatabase
			}
			return nil
		}
	})
}

// wantStraightHashes checks that each recorded hash is that of a match that nothing disturbed.
func (s *memory) wantStraightHashes(t *testing.T, ticks ...int64) {
	t.Helper()
	if got := s.hashTicks(); !slices.Equal(got, ticks) {
		t.Errorf("hashes at %v, want %v", got, ticks)
	}
	for tick, h := range s.hashes {
		if want := straightHash(t, s.stored, tick); !bytes.Equal(h.Hash, want[:]) || h.Tick != tick || h.RulesetVersion != "1" {
			t.Errorf("the hash at tick %d is %+v, want %x", tick, h, want)
		}
	}
}

func TestHostRecordsAHashEveryMinute(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := newMemory()
		v := startServer(t, s, nil)
		v.ticks(100)
		v.order(t, 1, "ok")
		v.ticks(250)
		v.order(t, 2, "ok")
		v.ticks(260)
		v.stop()
		s.wantStraightHashes(t, 300, 600)
		if first, second := s.hashes[300].LastSequence, s.hashes[600].LastSequence; first != 1 || second != 2 {
			t.Errorf("last commands %d and %d", first, second)
		}
	})
}

// The last tick of a match has its hash too, if one is due.
func TestHashOfTheLastTick(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s, p := newMemory(), plot{timed: 20}
		v := startServer(t, s, func(c *HostConfig) { c.Rules, c.HashEvery = p.rules(t), 10 })
		v.ticks(30)
		v.stop()
		s.wantStraightHashes(t, 10, 20)
		if s.match.Status != store.StatusFinished {
			t.Errorf("status %s", s.match.Status)
		}
	})
}

// As with snapshots, the match goes on without the database. The next write that works has all hashes.
func TestHashesAreStoredLater(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := newMemory()
		v := startServer(t, s, func(c *HostConfig) { c.HashEvery = 10 })
		s.failOn("hash")
		v.ticks(35)
		v.wantLog(t, "state hashes not saved")
		if got := v.running(t).Tick(); got != 35 || len(s.hashes) != 0 {
			t.Errorf("tick %d with hashes at %v", got, s.hashTicks())
		}
		s.set(func() { s.fail = nil })
		v.ticks(6)
		s.set(func() { s.wantStraightHashes(t, 10, 20, 30, 40) })
		s.failOn("hash")
		v.ticks(10)
		s.set(func() { s.fail = nil })
		v.stop() // It stores what is left.
		s.wantStraightHashes(t, 10, 20, 30, 40, 50)
	})
}

func TestSlowHashes(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		var writes [][]int64
		release := make(chan struct{})
		g := newGame(t, func(c *Config) {
			c.HashEvery = 2
			c.StateHash = func() (store.StateHash, error) { return store.StateHash{Tick: int64(c.Simulation.Tick())}, nil }
			c.SaveHashes = func(_ context.Context, hashes []store.StateHash) error {
				var ticks []int64
				for _, h := range hashes {
					ticks = append(ticks, h.Tick)
				}
				writes = append(writes, ticks)
				held(release)
				return nil
			}
		})
		for range 7 {
			g.clock.advance(TickLength)
		}
		g.wantTick(t, 7) // The match goes on, but starts no second write in the meantime.
		if len(writes) != 1 {
			t.Errorf("%d writes at a time", len(writes))
		}
		g.cancel()
		synctest.Wait()
		select {
		case <-g.Done():
			t.Error("the match ended during a write")
		default:
		}
		close(release)
		g.stop(t)
		if len(writes) != 2 || !slices.Equal(writes[0], []int64{2}) || !slices.Equal(writes[1], []int64{4, 6}) {
			t.Errorf("writes %v", writes)
		}
	})
}

func TestHashThatCannotBeWorkedOutStopsTheMatch(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		g := newGame(t, func(c *Config) {
			c.HashEvery = 1
			c.StateHash = func() (store.StateHash, error) { return store.StateHash{}, errBroken }
		})
		g.clock.advance(TickLength)
		if err := g.Stop(); !errors.Is(err, errBroken) {
			t.Errorf("Stop() = %v", err)
		}
	})
}

// countingGame counts how often its hash is worked out.
type countingGame struct {
	Game
	count int
	err   error
}

func (g *countingGame) Hash() (kernel.Hash, error) {
	g.count++
	return kernel.Hash{}, g.err
}

func TestHashIsWorkedOutOnceForEachTick(t *testing.T) {
	inner, err := testGames(t).New(Setup{Seed: []byte("sixteen byte seed"), Seats: map[kernel.Seat]string{1: "nation_a", 2: "nation_b"}, Days: 7, EndTick: 3_024_000})
	if err != nil {
		t.Fatal(err)
	}
	counting := &countingGame{Game: inner, err: errBroken}
	game := &hashedGame{Game: counting}
	want := func(name string, count int, wantErr error) {
		t.Helper()
		if _, err := game.Hash(); counting.count != count || !errors.Is(err, wantErr) {
			t.Errorf("%s: worked out %d times, %v", name, counting.count, err)
		}
	}
	want("an error is not kept", 1, errBroken)
	counting.err = nil
	want("first time", 2, nil)
	want("again", 2, nil)
	if err := game.Step(); err != nil {
		t.Fatal(err)
	}
	want("after a tick", 3, nil)
}

// A recovery goes through ticks whose hashes are there already, and through some whose hashes the server before lost.
func TestRecoveryRecordsHashesAgain(t *testing.T) {
	all := []int64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}
	for name, tt := range map[string]struct {
		change func(*memory)
		ticks  []int64
		logs   string // Nothing for a recovery without a complaint.
	}{
		"all there":     {func(*memory) {}, all, ""},
		"some are lost": {func(s *memory) { delete(s.hashes, 90); delete(s.hashes, 100) }, all, ""},
		"no write":      {func(s *memory) { delete(s.hashes, 100); s.failOn("hash") }, all[:9], "state hashes not saved"},
	} {
		wait.Bubble(t, func(t *testing.T) {
			s := crashWithHashes(t, 10)
			tt.change(s)
			v := startServer(t, s, func(c *HostConfig) { c.HashEvery = 10 })
			if got := v.running(t).Tick(); got != 100 {
				t.Errorf("%s: resumed at tick %d", name, got)
			}
			v.stop()
			s.wantStraightHashes(t, tt.ticks...)
			if tt.logs != "" {
				v.wantLog(t, tt.logs)
			} else if bytes.Contains(v.logs.Bytes(), []byte("level=ERROR")) {
				t.Errorf("%s:\n%s", name, &v.logs)
			}
		})
	}
}

// If the replay gives another hash than the match before, the first one stays as evidence, the operator hears of it, and the
// match goes on. The log does not say what the hashes are.
func TestRecoveryThatGivesAnotherHash(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := crashWithHashes(t, 10)
		before := s.hashes[90]
		delete(s.snapshots, 80)
		s.stored[1].ID[5]++ // It ran at tick 52, after the snapshot at 40.
		v := startServer(t, s, func(c *HostConfig) { c.HashEvery = 10 })
		v.wantLog(t, "level=ERROR msg=\"the match is not the one whose hashes were recorded, verify it\" match=match-1 token=2 first_tick=60 last_tick=100 hashes=5")
		if got := s.hashes[90]; !bytes.Equal(got.Hash, before.Hash) {
			t.Error("the hash of the first match is gone")
		}
		if bytes.Contains(v.logs.Bytes(), []byte(kernel.Hash(before.Hash).String()[:8])) {
			t.Errorf("a hash in the log:\n%s", &v.logs)
		}
		v.ticks(20)
		v.running(t)
		v.stop()
		got, err := verify(t, s, testGames(t))
		if err != nil || got.Difference == nil || got.Difference.Tick != 60 || got.Tick != 50 || !slices.Equal(sequences(got.Difference.Suspects), []int64{2}) {
			t.Errorf("verdict %+v, %+v, %v", got, got.Difference, err)
		}
	})
}

// The server stored a command, but later than its tick and a hash after it, and died before it could move it. Players saw a
// match without the command, so it has its turn after that.
func TestRecoveryMovesCommandsThatAHashLacks(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := crashWithHashes(t, 10)
		s.stored[2].Tick = 90 // It ran at 92, so the hash at tick 90 is without it.
		if last := s.hashes[90].LastSequence; last != 2 {
			t.Fatalf("last command %d", last)
		}
		v := startServer(t, s, func(c *HostConfig) { c.HashEvery = 10 })
		v.stop()
		if bytes.Contains(v.logs.Bytes(), []byte("level=ERROR")) || s.stored[2].Tick != 92 {
			t.Errorf("the command is at tick %d:\n%s", s.stored[2].Tick, &v.logs)
		}
		if got, err := verify(t, s, testGames(t)); err != nil || got.Difference != nil || got.Tick != 100 {
			t.Errorf("verdict %+v, %+v, %v", got, got.Difference, err)
		}
	})
}

func TestPostpone(t *testing.T) {
	commands := []store.Command{{Sequence: 4, Tick: 9}, {Sequence: 5, Tick: 25}, {Sequence: 6, Tick: 25}, {Sequence: 7, Tick: 45}}
	// The hash at tick 20 was recorded while a recovery replayed the log, so it knows more commands than the one at 30.
	hashes := []store.StateHash{{Tick: 20, LastSequence: 6}, {Tick: 30, LastSequence: 5}, {Tick: 40, LastSequence: 6}}
	late := postpone(commands, hashes, 10)
	want := []store.Command{{Sequence: 4, Tick: 12}, {Sequence: 6, Tick: 32}}
	same := func(a, b store.Command) bool { return a.Sequence == b.Sequence && a.Tick == b.Tick }
	if !slices.EqualFunc(late, want, same) || commands[1].Tick != 25 || commands[2].Tick != 32 || commands[3].Tick != 45 {
		t.Errorf("late %+v, all %+v", late, commands)
	}
}

func TestRecoveryNeedsTheHashesAndTheLease(t *testing.T) {
	for operation, want := range map[string]error{"hashes": errDatabase, "hash": store.ErrLeaseLost} {
		wait.Bubble(t, func(t *testing.T) {
			s := crashWithHashes(t, 10)
			s.fail = func(o string) error {
				if o == operation {
					return want
				}
				return nil
			}
			r := recovery{store: s, rules: testGames(t), logger: slog.New(slog.DiscardHandler), lease: store.Lease{Match: matchID, Token: s.token}, hashEvery: 10}
			if _, err := r.game(t.Context()); !errors.Is(err, want) {
				t.Errorf("%s: %v", operation, err)
			}
		})
	}
	wait.Bubble(t, func(t *testing.T) {
		s, rules := crashWithHashes(t, 10), testGames(t)
		restore := rules.Restore
		rules.Restore = func(data []byte, end kernel.Tick) (Game, error) {
			game, err := restore(data, end)
			return &failsLater{Game: game}, err
		}
		r := recovery{store: s, rules: rules, logger: slog.New(slog.DiscardHandler), lease: store.Lease{Match: matchID, Token: s.token}, hashEvery: 10}
		if _, err := r.game(t.Context()); !errors.Is(err, errBroken) {
			t.Errorf("a hash that cannot be worked out: %v", err)
		}
	})
}

// failsLater has a hash only the first time.
type failsLater struct {
	Game
	asked bool
}

func (g *failsLater) Hash() (kernel.Hash, error) {
	if g.asked {
		return kernel.Hash{}, errBroken
	}
	g.asked = true
	return g.Game.Hash()
}

// The hashes of the log show more than those of the snapshots: which minute it was, and a change that is gone at the next
// snapshot. The check of the latter with the real rules is in cmd/replay.
func TestVerifyWithTheLogOfHashes(t *testing.T) {
	for name, tt := range map[string]struct {
		change       func(*memory)
		hashes       int
		equal, tick  kernel.Tick // Of the last equal hash, and of the difference or -1.
		uncovered    int
		wantSuspects []int64
	}{
		"nothing":         {func(*memory) {}, 11, 100, -1, 0, nil},
		"altered command": {func(s *memory) { s.stored[1].ID[5]++ }, 6, 50, 60, 0, []int64{2}},
		"after the last snapshot": {
			func(s *memory) {
				s.hashes[100] = store.StateHash{Tick: 100, LastSequence: 3, RulesetVersion: "1", Hash: []byte{1}}
			}, 10, 90, 100, 0, []int64{3},
		},
		"recorded only once": {func(s *memory) { delete(s.hashes, 80); delete(s.snapshots, 40) }, 11, 100, -1, 0, nil},
		"two records of a tick that disagree": {
			func(s *memory) { s.alter(40, func(x *store.Snapshot) { x.Hash = []byte{1} }) }, 4, 30, 40, 0, nil,
		},
		// Such as those that a recovery recorded.
		"a hash that knows of more commands than the next": {
			func(s *memory) { h := s.hashes[20]; h.LastSequence = 3; s.hashes[20] = h }, 11, 100, -1, 0, nil,
		},
		"from before there was a log": {func(s *memory) { clear(s.hashes) }, 3, 80, -1, 1, nil},
	} {
		wait.Bubble(t, func(t *testing.T) {
			s := crashWithHashes(t, 10)
			tt.change(s)
			got, err := verify(t, s, testGames(t))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if got.Hashes != tt.hashes || got.Tick != tt.equal || got.Uncovered != tt.uncovered {
				t.Errorf("%s: verdict %+v", name, got)
			}
			d := got.Difference
			if d == nil || tt.tick < 0 {
				if d != nil || tt.tick >= 0 {
					t.Errorf("%s: difference %+v, want one at tick %d", name, d, tt.tick)
				}
				return
			}
			if d.Tick != tt.tick || d.Err != nil || !slices.Equal(sequences(d.Suspects), tt.wantSuspects) {
				t.Errorf("%s: difference %+v, want one at tick %d", name, d, tt.tick)
			}
		})
	}
}

func TestVerifyRefusesHashesOfOtherRules(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := crashWithHashes(t, 10)
		h := s.hashes[30]
		h.RulesetVersion = "0"
		s.hashes[30] = h
		if _, err := verify(t, s, testGames(t)); !errors.Is(err, ErrOtherRules) {
			t.Errorf("%v", err)
		}
		s.failOn("hashes")
		if _, err := verify(t, s, testGames(t)); !errors.Is(err, errDatabase) {
			t.Errorf("%v", err)
		}
	})
}
