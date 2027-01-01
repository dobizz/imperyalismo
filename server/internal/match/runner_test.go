package match

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// Every test runs in a synctest bubble. There synctest.Wait returns once the match has nothing left to
// do, and the test fails if a goroutine outlives it.

// fakeClock moves only when a test says so.
type fakeClock struct {
	now     time.Time
	pending chan timer // Holds the one timer that a match has at a time.
}

type timer struct {
	at   time.Time
	wake chan time.Time
}

func newClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), pending: make(chan timer, 100)}
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	t := timer{c.now.Add(d), make(chan time.Time, 1)}
	c.pending <- t
	return t.wake
}

// advance moves the time in one jump, as if the match had been held up, and lets the match react.
func (c *fakeClock) advance(d time.Duration) {
	synctest.Wait()
	c.now = c.now.Add(d)
	// Ends without a limit: whoever wakes waits for a later moment, and the clock stands still.
	for {
		var waiting []timer
		fired := false
		for len(c.pending) > 0 {
			t := <-c.pending // Ends without a limit: only this takes from it, and it is not empty.
			if t.at.After(c.now) {
				waiting = append(waiting, t)
				continue
			}
			t.wake <- c.now
			fired = true
		}
		for _, t := range waiting {
			c.pending <- t
		}
		if !fired {
			return
		}
		synctest.Wait()
	}
}

// held holds up a part that a test has replaced, such as a slow database, until the test lets it go on.
func held(release <-chan struct{}) {
	// Ends without a limit: the test closes release or sends to it, in a bubble.
	<-release
}

type testWorld = *world.World

// game is a match on a real loop and queue. Its command "ok" is accepted, "panic" panics and anything
// else makes the simulation fail.
type game struct {
	*Match
	clock    *fakeClock
	log      *fakeLog
	loop     *kernel.Loop[testWorld]
	outcomes []kernel.Outcome
	logs     bytes.Buffer
}

var errBroken = errors.New("ledger does not balance")

func testRules() kernel.Rules[testWorld, string] {
	return kernel.Rules[testWorld, string]{
		Decode: func(payload []byte) (string, error) { return string(payload), nil },
		Owns:   func(testWorld, kernel.Seat, string) bool { return true },
		Apply: func(_ testWorld, _ kernel.Tick, _ *kernel.Stream, _ kernel.Seat, command string) (kernel.Result, error) {
			switch command {
			case "ok":
				return kernel.Accepted, nil
			case "panic":
				panic("bug in a rule")
			}
			return 0, errBroken
		},
	}
}

func newGame(t *testing.T, change func(*Config)) *game {
	t.Helper()
	queue, loop := newLoop(t)
	g := &game{clock: newClock(), loop: loop, log: &fakeLog{}}
	config := Config{
		Simulation: loop, Commands: queue, Log: g.log, Clock: g.clock,
		Logger: slog.New(slog.NewTextHandler(&g.logs, nil)),
		OnTick: func(tick kernel.Tick, outcomes []kernel.Outcome) error {
			if tick != loop.Tick() {
				t.Errorf("OnTick got tick %d at tick %d", tick, loop.Tick())
			}
			g.outcomes = append(g.outcomes, outcomes...)
			return nil
		},
	}
	if change != nil {
		change(&config)
	}
	var err error
	if g.Match, err = Start(t.Context(), config); err != nil {
		t.Fatal(err)
	}
	return g
}

func (g *game) wantTick(t *testing.T, want kernel.Tick) {
	t.Helper()
	synctest.Wait()
	if got := g.loop.Tick(); got != want {
		t.Errorf("tick = %d, want %d", got, want)
	}
}

func (g *game) stop(t *testing.T) {
	t.Helper()
	if err := g.Stop(); err != nil {
		t.Errorf("stop: %v", err)
	}
}

func (g *game) submit(t *testing.T, id byte, payload string) kernel.Receipt {
	t.Helper()
	receipt, err := g.Submit(t.Context(), 1, store.SourceWeb, kernel.CommandID{id}, []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func TestSteadyTicking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, func(c *Config) { c.SnapshotEvery = 5 }) // Without Capture there are none.
		g.clock.advance(TickLength - 1)
		g.wantTick(t, 0)
		g.clock.advance(1)
		g.wantTick(t, 1)
		for range 50 { // 10 seconds in uneven steps, none longer than a tick.
			g.clock.advance(70 * time.Millisecond)
			g.clock.advance(130 * time.Millisecond)
		}
		g.wantTick(t, 51)
		g.stop(t)
	})
}

func TestLateTicking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, nil)
		g.clock.advance(3*TickLength + TickLength/2) // Up to 5 ticks are caught up.
		g.wantTick(t, 3)
		g.clock.advance(TickLength / 2) // The rhythm is kept.
		g.wantTick(t, 4)
		g.clock.advance(5 * TickLength)
		g.wantTick(t, 9)
		if g.logs.Len() > 0 {
			t.Errorf("logged %s", &g.logs)
		}

		g.clock.advance(time.Hour) // Only 5 ticks run, and the rest is skipped for good.
		g.wantTick(t, 14)
		if !strings.Contains(g.logs.String(), "skipped_ticks=17995") {
			t.Errorf("logged %q", &g.logs)
		}
		g.clock.advance(TickLength - 1)
		g.wantTick(t, 14)
		g.clock.advance(1)
		g.wantTick(t, 15)

		g.clock.now = g.clock.now.Add(-time.Second) // A clock that goes back must do no harm.
		g.clock.advance(time.Second)
		g.wantTick(t, 15)
		g.clock.advance(TickLength)
		g.wantTick(t, 16)
		g.stop(t)
	})
}

// A timer may fire early, for example on another clock than Now.
func TestEarlyTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, nil)
		early := wait.Receive(t, time.Minute, "the first timer", g.clock.pending)
		early.wake <- g.clock.now
		g.wantTick(t, 0)
		g.clock.advance(TickLength)
		g.wantTick(t, 1)
		g.stop(t)
	})
}

func TestPausedTicking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, nil)
		g.clock.advance(TickLength)
		for range 2 { // Doing either twice changes nothing.
			if err := g.Pause(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		g.clock.advance(time.Hour)
		if got := g.submit(t, 1, "ok"); got.Result != kernel.Waiting || got.Tick != 3 {
			t.Errorf("a command during the pause got %+v", got)
		}
		g.wantTick(t, 1)
		for range 2 {
			if err := g.Resume(t.Context()); err != nil {
				t.Fatal(err)
			}
			g.clock.advance(TickLength / 2)
		}
		g.wantTick(t, 2)
		g.clock.advance(TickLength)
		g.wantTick(t, 3)
		if len(g.outcomes) != 1 || g.logs.Len() > 0 {
			t.Errorf("outcomes = %v, logs = %s", g.outcomes, &g.logs)
		}
		if err := g.Pause(t.Context()); err != nil {
			t.Fatal(err)
		}
		g.stop(t) // A paused match can be stopped.
	})
}

func TestCommandsReachTheSimulation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, nil)
		if got := g.submit(t, 9, "ok"); got != (kernel.Receipt{Tick: 2, Sequence: 1}) {
			t.Errorf("receipt = %+v", got)
		}
		if _, err := g.Submit(t.Context(), 0, store.SourceWeb, kernel.CommandID{}, nil); !errors.Is(err, kernel.ErrSeat) {
			t.Errorf("seat 0: %v", err)
		}
		g.clock.advance(2 * TickLength)
		synctest.Wait()
		if want := []kernel.Outcome{{Seat: 1, ID: kernel.CommandID{9}, Sequence: 1, Result: kernel.Accepted}}; !slices.Equal(g.outcomes, want) {
			t.Errorf("outcomes = %v, want %v", g.outcomes, want)
		}
		if got := g.submit(t, 9, "ok"); got.Result != kernel.Accepted {
			t.Errorf("a repeat got %+v", got)
		}
		g.stop(t)
	})
}

func TestFailureStopsOneMatch(t *testing.T) {
	for payload, want := range map[string]error{"fail": errBroken, "panic": ErrPanic} {
		synctest.Test(t, func(t *testing.T) {
			broken, healthy := newGame(t, nil), newGame(t, nil)
			broken.submit(t, 1, payload)
			if err := broken.Err(); err != nil {
				t.Errorf("an error before the failure: %v", err)
			}
			for range 5 {
				broken.clock.advance(TickLength)
				healthy.clock.advance(TickLength)
			}
			wait.Receive(t, time.Minute, "the broken match to stop", broken.Done())
			if !errors.Is(broken.Err(), want) || !errors.Is(broken.Stop(), want) {
				t.Errorf("%s: error = %v, want %v", payload, broken.Err(), want)
			}
			if !strings.Contains(broken.logs.String(), "match failed") {
				t.Errorf("%s: logged %q", payload, &broken.logs)
			}
			broken.wantTick(t, 1) // The last complete tick.
			if _, err := kernel.HashState(broken.loop); err == nil {
				t.Errorf("%s: a half-finished tick can be saved", payload)
			}
			if _, err := broken.Submit(t.Context(), 1, store.SourceWeb, kernel.CommandID{2}, nil); !errors.Is(err, ErrStopped) {
				t.Errorf("%s: a command after the failure: %v", payload, err)
			}
			healthy.wantTick(t, 5)
			healthy.stop(t)
		})
	}
}

func TestOnTick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		failing := newGame(t, func(c *Config) {
			c.OnTick = func(kernel.Tick, []kernel.Outcome) error { return errBroken }
		})
		failing.clock.advance(3 * TickLength)
		failing.wantTick(t, 1)
		if err := failing.Stop(); !errors.Is(err, errBroken) || err.Error() != "after tick 1: ledger does not balance" {
			t.Errorf("error = %v", err)
		}
		without := newGame(t, func(c *Config) { c.OnTick = nil })
		without.clock.advance(3 * TickLength)
		without.wantTick(t, 3)
		without.stop(t)
	})
}

func TestStopping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Stopping during a catch-up ends it after the tick that is running.
		ctx, cancel := context.WithCancel(t.Context())
		var loop Simulation
		g := newGame(t, func(c *Config) {
			loop = c.Simulation
			c.OnTick = func(tick kernel.Tick, _ []kernel.Outcome) error {
				if tick == 2 {
					cancel()
				}
				return nil
			}
		})
		g.stop(t)
		m, err := Start(ctx, Config{Simulation: loop, Commands: g.config.Commands, Log: g.log, Clock: g.clock, OnTick: g.config.OnTick})
		if err != nil {
			t.Fatal(err)
		}
		g.clock.advance(5 * TickLength)
		wait.Receive(t, time.Minute, "the match to stop", m.Done())
		if err := m.Stop(); err != nil || loop.Tick() != 2 {
			t.Errorf("stopped at tick %d with %v, want 2", loop.Tick(), err)
		}
		if err := m.Pause(t.Context()); !errors.Is(err, ErrStopped) {
			t.Errorf("pause after the stop: %v", err)
		}
	})
}

// slowCommands holds the match up in Reserve until released, then panics if told to.
type slowCommands struct {
	entered, release chan struct{}
	panics           bool
}

func (*slowCommands) Outcomes() []kernel.Outcome { return nil }

func (*slowCommands) Place(kernel.Tick) []kernel.Command { return nil }
func (*slowCommands) Commit(kernel.Sequence) error       { return nil }
func (*slowCommands) Release(kernel.Sequence)            {}

func (s *slowCommands) Reserve(kernel.Seat, kernel.CommandID, []byte) (kernel.Receipt, bool, error) {
	close(s.entered)
	held(s.release)
	if s.panics {
		panic("bug in the queue")
	}
	return kernel.Receipt{Result: kernel.Accepted, Tick: 7}, false, nil
}

func TestCallsDuringAStop(t *testing.T) {
	for _, panics := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			slow := &slowCommands{make(chan struct{}), make(chan struct{}), panics}
			g := newGame(t, func(c *Config) { c.Commands = slow })
			result := make(chan error, 1)
			go func() {
				receipt, err := g.Submit(context.Background(), 1, store.SourceWeb, kernel.CommandID{}, nil)
				if err == nil && receipt.Tick != 7 {
					err = errors.New("the receipt was lost")
				}
				result <- err
			}()
			wait.Receive(t, time.Minute, "the match to take the command", slow.entered)
			// The match is busy, so another caller can give up.
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if err := g.Pause(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("a call that gave up: %v", err)
			}
			g.cancel()
			close(slow.release)
			err := wait.Receive(t, time.Minute, "the answer", result)
			if panics && (!errors.Is(err, ErrStopped) || !errors.Is(g.Stop(), ErrPanic)) {
				t.Errorf("a panic: the call got %v, the match %v", err, g.Stop())
			}
			if !panics && (err != nil || g.Stop() != nil) {
				t.Errorf("a finished call got %v, the match %v", err, g.Stop())
			}
		})
	}
}

// Inside the bubble the system clock is a fake one too, so this takes no time.
func TestSystemClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, func(c *Config) { c.Clock, c.Logger = nil, nil })
		time.Sleep(time.Minute + TickLength/2)
		g.wantTick(t, 300)
		g.stop(t)
	})
}

func TestStartNeedsASimulation(t *testing.T) {
	if _, err := Start(t.Context(), Config{}); !errors.Is(err, ErrConfig) {
		t.Errorf("error = %v", err)
	}
}
