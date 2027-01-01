package match

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// lonely is a match whose players the caretaker replaces after 10 ticks.
func lonely(t *testing.T, visits func(seat kernel.Seat) (kernel.Tick, bool)) *game {
	return newGame(t, func(c *Config) {
		feedAll(c)
		c.CaretakerAfter, c.LastVisit = 10, visits
	})
}

func never(kernel.Seat) (kernel.Tick, bool) { return 0, true }

func (g *game) pass(n int) {
	for range n {
		g.clock.advance(TickLength)
		synctest.Wait()
	}
}

func (g *game) caretake(t *testing.T, seat kernel.Seat, v Viewer, dismissed func()) *Care {
	t.Helper()
	c, err := g.Caretake(t.Context(), seat, v, dismissed)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCaretakerComesAndGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := lonely(t, never)
		var bot, player eye
		refused := func(when string) {
			t.Helper()
			if _, err := g.Caretake(t.Context(), 1, &bot, func() {}); !errors.Is(err, ErrNotAway) || g.Away(1) {
				t.Errorf("Caretake() %s: %v, away %v", when, err, g.Away(1))
			}
		}
		refused("at the start")
		g.pass(9)
		refused("too early")
		g.pass(1)
		if !g.Away(1) {
			t.Error("a player who never came is not away")
		}
		gone := 0
		care := g.caretake(t, 1, &bot, func() { gone++ })
		if receipt, err := care.Submit(t.Context(), kernel.CommandID{1}, []byte("ok")); err != nil || receipt.Result != kernel.Waiting {
			t.Fatalf("Submit() = %+v, %v", receipt, err)
		}
		if c := g.log.stored[0]; c.Source != store.SourceBot || c.Seat != 1 {
			t.Errorf("the log has %+v", c)
		}
		views := bot.views

		detach := g.attach(t, 1, &player) // The command before it still runs, and the player sees that.
		if gone != 1 || player.views != 1 {
			t.Errorf("dismissed %d times, %d views", gone, player.views)
		}
		if _, err := care.Submit(t.Context(), kernel.CommandID{2}, []byte("ok")); !errors.Is(err, ErrNotAway) {
			t.Errorf("a command after the player is back: %v", err)
		}
		g.pass(5)
		if bot.views != views || len(player.ran) != 1 {
			t.Errorf("the caretaker had %d views more, the player saw %d commands run", bot.views-views, len(player.ran))
		}
		care.End() // Does no harm.
		g.pass(20)
		refused("while the player is here")
		second := g.attach(t, 1, &eye{})
		detach()
		g.pass(20)
		refused("while the player is here on another device")
		second()
		second()
		refused("right after the visit")
		g.pass(9)
		refused("soon after the visit")
		g.pass(1)
		care = g.caretake(t, 1, &bot, func() { gone++ })
		views = bot.views
		care.End()
		g.pass(1)
		if gone != 1 || bot.views != views {
			t.Errorf("a caretaker that ended: dismissed %d times, %d more views", gone, bot.views-views)
		}
		if _, err := care.Submit(t.Context(), kernel.CommandID{3}, []byte("ok")); !errors.Is(err, ErrNotAway) {
			t.Errorf("a command after the end: %v", err)
		}
		g.stop(t)
		if _, err := g.Caretake(t.Context(), 1, &bot, func() {}); !errors.Is(err, ErrStopped) {
			t.Errorf("Caretake() after the match: %v", err)
		}
	})
}

func TestWhoNeedsACaretaker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var gone atomic.Bool
		g := lonely(t, func(seat kernel.Seat) (kernel.Tick, bool) {
			return map[kernel.Seat]kernel.Tick{1: 0, 2: 15}[seat], !gone.Load() // Seat 2 was taken over at tick 15.
		})
		g.pass(24)
		if !g.Away(1) || g.Away(2) {
			t.Errorf("away: %v and %v, want only seat 1", g.Away(1), g.Away(2))
		}
		if err := g.Pause(t.Context()); err != nil {
			t.Fatal(err)
		}
		g.pass(50)
		if g.Away(2) {
			t.Error("a pause counted as time")
		}
		if err := g.Resume(t.Context()); err != nil {
			t.Fatal(err)
		}
		g.pass(1)
		if !g.Away(2) {
			t.Error("seat 2 is not away")
		}
		care := g.caretake(t, 2, &eye{}, func() {})
		gone.Store(true) // The player gives the seat up, and a bot gets it.
		if _, err := care.Submit(t.Context(), kernel.CommandID{1}, []byte("ok")); !errors.Is(err, ErrNotAway) {
			t.Errorf("a command for a seat without a player: %v", err)
		}
		g.stop(t)

		without := newGame(t, func(c *Config) { feedAll(c); c.LastVisit = never })
		without.pass(30)
		if without.Away(1) {
			t.Error("a match without caretakers has one")
		}
		without.stop(t)
		blind := newGame(t, func(c *Config) { c.CaretakerAfter, c.LastVisit = 1, never })
		blind.pass(3)
		if _, err := blind.Caretake(t.Context(), 1, &eye{}, func() {}); !errors.Is(err, ErrNoView) {
			t.Errorf("a match without views: %v", err)
		}
		blind.stop(t)
	})
}

// Whatever a caretaker does while the player comes back, no command of it is taken after the player has seen the first view.
func TestNoCommandAfterThePlayerIsBack(t *testing.T) {
	for range 200 {
		synctest.Test(t, func(t *testing.T) {
			g := lonely(t, never)
			g.pass(10)
			care := g.caretake(t, 1, &eye{}, func() {})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var back atomic.Bool
			var work sync.WaitGroup
			for n := range byte(4) {
				work.Go(func() {
					for i := range byte(20) {
						late := back.Load()
						_, err := care.Submit(ctx, kernel.CommandID{n + 1, i + 1}, []byte("ok"))
						if err == nil && late {
							t.Error("a command was taken after the player was back")
						}
						if err != nil && !errors.Is(err, ErrNotAway) {
							t.Error(err)
						}
					}
				})
			}
			g.attach(t, 1, &eye{})
			back.Store(true)
			wait.Done(t, time.Minute, "the commands of the caretaker", work.Wait)
			if _, err := care.Submit(ctx, kernel.CommandID{9}, []byte("ok")); !errors.Is(err, ErrNotAway) {
				t.Errorf("Submit() = %v", err)
			}
			g.stop(t)
		})
	}
}

func TestHostKnowsWhoIsAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMemory()
		s.visits = map[int]int64{1: 30}
		broken := false
		s.fail = func(operation string) error {
			if operation == "visits" && broken {
				return errors.New("no database")
			}
			return nil
		}
		v := startServer(t, s, func(c *HostConfig) { c.CaretakerAfter = 40 })
		v.ticks(69)
		m := v.running(t)
		if m.Away(1) || m.Away(2) {
			t.Error("a caretaker came too early, or to a bot")
		}
		v.ticks(1)
		if !m.Away(1) || m.Away(2) || m.Seats()[0].Controller != store.ControllerHuman {
			t.Errorf("away: %v and %v, seats %+v", m.Away(1), m.Away(2), m.Seats())
		}
		// Another server notes a visit. While the database does not answer, what is known stays.
		s.set(func() { s.visits = map[int]int64{1: 60}; broken = true })
		v.SeatsChanged(t.Context(), matchID)
		if !m.Away(1) {
			t.Error("a failed read changed who is away")
		}
		s.set(func() { broken = false })
		v.SeatsChanged(t.Context(), matchID)
		if m.Away(1) {
			t.Error("the visit was not heard of")
		}
	})
}
