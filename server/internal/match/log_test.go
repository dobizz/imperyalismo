package match

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

var errDatabase = errors.New("the database is gone")

// fakeLog is a command log that works at once, unless before or after say otherwise.
type fakeLog struct {
	stored []store.Command
	writes int
	// before runs before a write and may refuse to do it; after runs once the commands are stored and may
	// still report a failure.
	before, after func(write int) error
	refuses       func(store.Command) bool
}

func (l *fakeLog) SaveCommands(_ context.Context, commands []store.Command) ([]int64, error) {
	l.writes++
	if l.before != nil {
		if err := l.before(l.writes); err != nil {
			return nil, err
		}
	}
	var saved []int64
	for _, c := range commands {
		if l.refuses != nil && l.refuses(c) {
			continue
		}
		saved = append(saved, c.Sequence)
		if i := slices.IndexFunc(l.stored, func(o store.Command) bool { return o.Sequence == c.Sequence }); i >= 0 {
			l.stored[i].Tick = max(l.stored[i].Tick, c.Tick)
			continue
		}
		l.stored = append(l.stored, c)
	}
	if l.after != nil {
		if err := l.after(l.writes); err != nil {
			return nil, err
		}
	}
	return saved, nil
}

// answer is what Submit returned.
type answer struct {
	receipt kernel.Receipt
	err     error
}

// send submits a command without waiting for the answer.
func (g *game) send(ctx context.Context, seat kernel.Seat, id byte) <-chan answer {
	result := make(chan answer, 1)
	go func() {
		receipt, err := g.Submit(ctx, seat, store.SourceWeb, kernel.CommandID{id}, []byte("ok"))
		result <- answer{receipt, err}
	}()
	synctest.Wait()
	return result
}

func waiting(t *testing.T, name string, answers ...<-chan answer) {
	t.Helper()
	synctest.Wait()
	for i, a := range answers {
		select {
		case got := <-a:
			t.Errorf("%s: call %d has the answer %+v already", name, i, got)
		default:
		}
	}
}

func wantReceipt(t *testing.T, name string, a <-chan answer, want kernel.Receipt) {
	t.Helper()
	synctest.Wait()
	select {
	case got := <-a:
		if got.err != nil || got.receipt != want {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	default:
		t.Errorf("%s: no answer", name)
	}
}

// This is the check of task P2-10. The store is slow and unreliable in every way.
func TestNoUnsavedCommandRuns(t *testing.T) {
	for seed := range uint64(20) {
		synctest.Test(t, func(t *testing.T) {
			random := rand.New(rand.NewPCG(seed, 10)) //nolint:gosec // A repeatable test.
			release := make(chan struct{})
			var g *game
			ran := map[int64]bool{}
			var hashes []kernel.Hash
			g = newGame(t, func(c *Config) {
				c.OnTick = func(tick kernel.Tick, outcomes []kernel.Outcome) error {
					for _, o := range outcomes {
						ran[int64(o.Sequence)] = true
						if !slices.ContainsFunc(g.log.stored, func(s store.Command) bool {
							return s.Sequence == int64(o.Sequence) && s.Tick == int64(tick) && s.ID == store.CommandID(o.ID)
						}) {
							t.Errorf("seed %d: command %d ran at tick %d but is not stored there", seed, o.Sequence, tick)
						}
					}
					if tick%hashEvery != 0 {
						return nil
					}
					hash, err := kernel.HashState(g.loop)
					hashes = append(hashes, hash)
					return err
				}
			})
			fail := func(int) error {
				if random.IntN(3) == 0 {
					return errDatabase
				}
				return nil
			}
			g.log.before = func(write int) error { held(release); return fail(write) }
			g.log.after = fail
			var answers []<-chan answer
			for i := range 200 {
				if i < 100 && random.IntN(2) == 0 {
					seat := kernel.Seat(1 + random.IntN(3))                                     //nolint:gosec // Small.
					answers = append(answers, g.send(t.Context(), seat, byte(random.IntN(60)))) //nolint:gosec // Small.
				}
				if g.logSaving() && random.IntN(6) == 0 {
					release <- struct{}{}
				}
				g.clock.advance(TickLength)
			}
			close(release)
			for range 200 { // Now the store is only unreliable.
				g.clock.advance(TickLength)
			}
			for i, a := range answers {
				select {
				case got := <-a:
					if got.err != nil {
						t.Errorf("seed %d: call %d: %v", seed, i, got.err)
					}
				default:
					t.Errorf("seed %d: call %d has no answer", seed, i)
				}
			}
			g.stop(t)
			if len(ran) == 0 || len(ran) != len(g.log.stored) {
				t.Errorf("seed %d: %d commands ran, %d are stored", seed, len(ran), len(g.log.stored))
			}
			replay(t, g.log.stored, hashes)
		})
	}
}

func (g *game) logSaving() (saving bool) {
	_ = g.call(context.Background(), func() { saving = g.Match.log.saving })
	return saving
}

// hashEvery is how many ticks lie between two hashes, because they take long.
const hashEvery = 50

// replay runs the log from the start and compares the hashes.
func replay(t *testing.T, commands []store.Command, hashes []kernel.Hash) {
	t.Helper()
	queue, loop := newLoop(t)
	for _, c := range commands {
		if err := queue.Enqueue(kernel.Command{
			Tick: kernel.Tick(c.Tick), Sequence: kernel.Sequence(c.Sequence),
			Seat: kernel.Seat(c.Seat), ID: kernel.CommandID(c.ID), Payload: c.Payload, //nolint:gosec // Small.
		}); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range hashes {
		for range hashEvery {
			if err := loop.Step(); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := kernel.HashState(loop); err != nil || got != want {
			t.Fatalf("tick %d: the replay has another hash, %v", (i+1)*hashEvery, err)
		}
	}
}

func TestSlowWriteMovesCommands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		g := newGame(t, nil)
		g.log.before = func(int) error { held(release); return nil }
		first := g.send(t.Context(), 1, 1)
		g.clock.advance(TickLength)
		second := g.send(t.Context(), 2, 2) // While the first is being written.
		repeat := g.send(t.Context(), 1, 1)
		g.clock.advance(TickLength)
		g.clock.advance(TickLength)
		g.wantTick(t, 3) // The match did not wait for the database.
		waiting(t, "stored too late", first, second, repeat)

		release <- struct{}{} // Tick 2 is over, so the first command moves to 4 ticks ahead.
		waiting(t, "moved", first, second, repeat)
		release <- struct{}{}
		want := kernel.Receipt{Tick: 7, Sequence: 1}
		wantReceipt(t, "first", first, want)
		wantReceipt(t, "repeat", repeat, want)
		wantReceipt(t, "second", second, kernel.Receipt{Tick: 7, Sequence: 2})
		if g.log.writes != 2 || len(g.log.stored) != 2 || g.log.stored[0].Tick != 7 || g.log.stored[0].Source != store.SourceWeb {
			t.Errorf("%d writes stored %+v", g.log.writes, g.log.stored)
		}
		if len(g.outcomes) != 0 {
			t.Errorf("ran early: %v", g.outcomes)
		}
		third := g.send(t.Context(), 1, 3) // A write in time brings the short delay back.
		release <- struct{}{}
		wantReceipt(t, "third", third, kernel.Receipt{Tick: 5, Sequence: 3})
		g.stop(t)
	})
}

func TestVerySlowWritesSucceedInTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		g := newGame(t, nil)
		g.log.before = func(int) error { held(release); return nil }
		a := g.send(t.Context(), 1, 1)
		for range 8 {
			for range saveTimeout / TickLength {
				g.clock.advance(TickLength)
			}
			select {
			case release <- struct{}{}:
			default:
			}
		}
		if got := wait.Receive(t, time.Minute, "the answer", a); got.err != nil {
			t.Error(got.err)
		}
		if g.log.writes != 5 { // 2, 4, 8, 16 and 32 ticks ahead, of which 25 pass.
			t.Errorf("%d writes", g.log.writes)
		}
		g.stop(t)
	})
}

func TestFailedWriteIsRepeated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, nil)
		g.log.after = func(write int) error {
			if write == 1 {
				return errDatabase
			}
			return nil
		}
		a := g.send(t.Context(), 1, 1)
		b := g.send(t.Context(), 1, 2) // Waits for the next attempt too.
		waiting(t, "after the failure", a, b)
		if g.log.writes != 1 {
			t.Errorf("%d writes before the pause was over", g.log.writes)
		}
		g.clock.advance(saveRetry)
		wantReceipt(t, "first", a, kernel.Receipt{Tick: 7, Sequence: 1})
		wantReceipt(t, "second", b, kernel.Receipt{Tick: 7, Sequence: 2})
		g.stop(t)
	})
}

func TestRefusedCommandNeverRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, nil)
		g.log.refuses = func(c store.Command) bool { return c.Seat == 5 }
		if got := wait.Receive(t, time.Minute, "the answer", g.send(t.Context(), 5, 1)); !errors.Is(got.err, ErrRefused) {
			t.Errorf("got %+v", got)
		}
		wantReceipt(t, "another seat", g.send(t.Context(), 1, 1), kernel.Receipt{Tick: 2, Sequence: 2})
		for range 5 {
			g.clock.advance(TickLength)
		}
		if len(g.outcomes) != 1 || g.outcomes[0].Seat != 1 {
			t.Errorf("outcomes = %v", g.outcomes)
		}
		g.stop(t)
	})
}

func TestCallerStopsWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		g := newGame(t, nil)
		g.log.before = func(int) error { held(release); return nil }
		ctx, cancel := context.WithCancel(t.Context())
		a := g.send(ctx, 1, 1)
		cancel()
		if got := wait.Receive(t, time.Minute, "the answer", a); !errors.Is(got.err, context.Canceled) {
			t.Errorf("got %+v", got)
		}
		close(release)
		wantReceipt(t, "asking again", g.send(t.Context(), 1, 1), kernel.Receipt{Tick: 2, Sequence: 1})
		g.stop(t)
	})
}

// A match that stops waits for its last write, so nothing is written after it has ended.
func TestStopWaitsForTheWrite(t *testing.T) {
	for _, inTime := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			release := make(chan struct{})
			g := newGame(t, nil)
			g.log.before = func(int) error { held(release); return nil }
			a := g.send(t.Context(), 1, 1)
			b := g.send(t.Context(), 1, 2) // Its write has not begun.
			if !inTime {
				g.clock.advance(3 * TickLength)
			}
			g.cancel()
			synctest.Wait()
			select {
			case <-g.Done():
				t.Error("the match ended during a write")
			default:
			}
			close(release)
			wait.Receive(t, time.Minute, "the match to stop", g.Done())
			if inTime {
				wantReceipt(t, "stored", a, kernel.Receipt{Tick: 2, Sequence: 1})
			} else if got := wait.Receive(t, time.Minute, "the answer", a); !errors.Is(got.err, ErrStopped) {
				t.Errorf("stored too late: %+v", got)
			}
			if got := wait.Receive(t, time.Minute, "the answer to the second command", b); !errors.Is(got.err, ErrStopped) {
				t.Errorf("not stored: %+v", got)
			}
			if g.log.writes != 1 || g.Stop() != nil {
				t.Errorf("%d writes, %v", g.log.writes, g.Stop())
			}
		})
	}
}

// brokenQueue cannot take a command back.
type brokenQueue struct{ Commands }

func (brokenQueue) Commit(kernel.Sequence) error { return kernel.ErrCommand }

func TestQueueThatRefusesAStoredCommandStopsTheMatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, func(c *Config) { c.Commands = brokenQueue{c.Commands} })
		if got := wait.Receive(t, time.Minute, "the answer", g.send(t.Context(), 1, 1)); !errors.Is(got.err, ErrStopped) {
			t.Errorf("got %+v", got)
		}
		if err := g.Stop(); !errors.Is(err, kernel.ErrCommand) {
			t.Errorf("Stop() = %v", err)
		}
	})
}

func newLoop(t *testing.T) (*kernel.Queue[testWorld, string], *kernel.Loop[testWorld]) {
	t.Helper()
	queue, err := kernel.NewQueue(testRules())
	if err != nil {
		t.Fatal(err)
	}
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), worldtest.New(), queue.System())
	if err != nil {
		t.Fatal(err)
	}
	return queue, loop
}

func TestTimeouts(t *testing.T) {
	if ticks := kernel.Tick(saveTimeout / TickLength); ticks+MaxCatchUp > maxDelay {
		t.Errorf("a write can take %d ticks, more than any delay", ticks)
	}
}
