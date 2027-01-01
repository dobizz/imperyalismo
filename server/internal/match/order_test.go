package match

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

type ranAnswer struct {
	ran Ran
	err error
}

var mayOrder = store.AgentRight{Grant: "grant", Scopes: []string{"game:economy"}}

// orderAs gives an order of an agent without waiting for the result.
func (g *game) orderAs(ctx context.Context, seat kernel.Seat, id byte) <-chan ranAnswer {
	result := make(chan ranAnswer, 1)
	go func() {
		ran, err := g.Order(ctx, seat, mayOrder, kernel.CommandID{id}, []byte("ok"))
		result <- ranAnswer{ran, err}
	}()
	synctest.Wait()
	return result
}

func waits(t *testing.T, when string, answers ...<-chan ranAnswer) {
	t.Helper()
	synctest.Wait()
	for i, a := range answers {
		if len(a) > 0 {
			t.Errorf("%s: order %d has the answer %+v already", when, i, <-a) // Ends without a limit: the answer is there.
		}
	}
}

func wantRan(t *testing.T, when string, a <-chan ranAnswer, want Ran, wantErr error) {
	t.Helper()
	synctest.Wait()
	select {
	case got := <-a:
		if got.ran != want || !errors.Is(got.err, wantErr) {
			t.Errorf("%s: %+v, %v, want %+v, %v", when, got.ran, got.err, want, wantErr)
		}
	default:
		t.Errorf("%s: no answer", when)
	}
}

func TestOrderWaitsLikeABrowser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, feedAll)
		var browser eye
		g.attach(t, 1, &browser)
		first := g.orderAs(t.Context(), 1, 1)
		again := g.orderAs(t.Context(), 1, 1) // At the same time.
		foreign := g.orderAs(t.Context(), 2, 1)
		if c := g.log.stored[0]; c.Source != store.SourceMCP || c.Agent == nil || c.Agent.Grant != "grant" || c.Seat != 1 {
			t.Errorf("the log got %+v", c)
		}
		g.pass(1)
		waits(t, "before the tick", first, again, foreign)
		g.pass(1)
		want := Ran{ID: kernel.CommandID{1}, Tick: 2, Result: kernel.Accepted}
		wantRan(t, "first", first, want, nil)
		wantRan(t, "a repeat at the same time", again, want, nil)
		wantRan(t, "another seat with the same ID", foreign, want, nil)
		if !slices.Equal(browser.ran, []Ran{want}) {
			t.Errorf("the browser learns of %+v", browser.ran)
		}
		wantRan(t, "a repeat later", g.orderAs(t.Context(), 1, 1), Ran{ID: kernel.CommandID{1}, Result: kernel.Accepted}, nil)
		if len(g.log.stored) != 2 {
			t.Errorf("%d commands are in the log", len(g.log.stored))
		}

		ctx, cancel := context.WithCancel(t.Context())
		left := g.orderAs(ctx, 1, 2)
		cancel()
		wantRan(t, "a call that is given up", left, Ran{}, context.Canceled)
		stopped := g.orderAs(t.Context(), 1, 3)
		g.stop(t)
		wantRan(t, "the match stops", stopped, Ran{}, ErrStopped)
		wantRan(t, "after the end", g.orderAs(t.Context(), 1, 4), Ran{}, ErrStopped)
		if len(g.waiters) != 0 && g.waiters[0].id != (kernel.CommandID{3}) {
			t.Errorf("%d waiters are left", len(g.waiters))
		}
	})
}

// A late match runs several ticks before it shows anything. The agent has to wait for that too.
func TestOrderIsNotToldBeforeTheViewers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var answer <-chan ranAnswer
		g := newGame(t, func(c *Config) {
			feedAll(c)
			next := c.OnTick
			c.OnTick = func(tick kernel.Tick, o []kernel.Outcome) error {
				if tick >= 2 && len(answer) > 0 {
					t.Errorf("the agent knows the result in tick %d, before anybody was shown it", tick)
				}
				return next(tick, o)
			}
		})
		answer = g.orderAs(t.Context(), 1, 1)
		g.clock.advance(4 * TickLength)
		wantRan(t, "after the ticks were shown", answer, Ran{kernel.CommandID{1}, 2, kernel.Accepted}, nil)
		g.stop(t)
	})
}

func TestOrderAtTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var lost, over bool
		g := newGame(t, func(c *Config) {
			feedAll(c)
			c.Over = func(seat kernel.Seat) *pb.GameOver {
				if over || lost && seat == 1 {
					return &pb.GameOver{}
				}
				return nil
			}
			next := c.OnTick
			c.OnTick = func(tick kernel.Tick, o []kernel.Outcome) error { over = tick == 5; return next(tick, o) }
			c.Ended = func() bool { return over }
		})
		g.pass(3)
		last := g.orderAs(t.Context(), 2, 1)
		lost = true
		wantRan(t, "a nation that has lost", g.orderAs(t.Context(), 1, 1), Ran{}, ErrGameOver)
		if _, err := g.Try(t.Context(), 1, nil); !errors.Is(err, ErrGameOver) {
			t.Errorf("a try of a nation that has lost: %v", err)
		}
		g.pass(2)
		wantRan(t, "in the last tick", last, Ran{kernel.CommandID{1}, 5, kernel.Accepted}, nil)
		wait.Receive(t, time.Minute, "the match to end", g.Done())
	})
}

// The grant is asked for with the first write. When that failed, the command may be in the log, so then nobody may refuse it.
func TestOrderAsksForTheGrantOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, nil)
		var asked []bool
		g.log.refuses = func(c store.Command) bool { asked = append(asked, c.Agent != nil); return c.ID == store.CommandID{1} }
		g.log.after = func(write int) error {
			if write == 2 {
				return errDatabase
			}
			return nil
		}
		wantRan(t, "a grant that is gone", g.orderAs(t.Context(), 1, 1), Ran{}, ErrRefused)
		second := g.orderAs(t.Context(), 1, 2)
		for range 10 {
			g.pass(1)
		}
		synctest.Wait()
		if got := wait.Receive(t, time.Minute, "the answer to the second order", second); got.err != nil || got.ran.Result != kernel.Accepted {
			t.Errorf("after a failed write: %+v", got)
		}
		if !slices.Equal(asked, []bool{true, true, false}) {
			t.Errorf("asked for the grant: %v", asked)
		}
		g.stop(t)
	})
}

// The log refuses an order in a write in which another command comes too late for its tick. The next write, which has that one
// again, must not bring the refused one back: it would not be asked for its grant any more.
func TestARefusedOrderStaysRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, nil)
		var hold [4]chan struct{}
		for i := range hold {
			hold[i] = make(chan struct{})
		}
		g.log.before = func(write int) error { held(hold[min(write, 3)]); return nil }
		g.log.refuses = func(c store.Command) bool { return c.Agent != nil }
		first := g.send(t.Context(), 1, 1) // Alone in the first write, so the next two are together in the second.
		late, refused := g.send(t.Context(), 1, 2), g.orderAs(t.Context(), 1, 3)
		close(hold[1])
		synctest.Wait()
		g.pass(5)
		close(hold[2])
		wantRan(t, "the order", refused, Ran{}, ErrRefused)
		close(hold[3])
		synctest.Wait()
		if a, b := wait.Receive(t, time.Minute, "the first answer", first), wait.Receive(t, time.Minute, "the late answer", late); a.err != nil || b.err != nil {
			t.Errorf("the other commands: %v, %v", a.err, b.err)
		}
		if slices.ContainsFunc(g.log.stored, func(c store.Command) bool { return c.Source == store.SourceMCP }) || g.log.writes != 3 {
			t.Errorf("after %d writes the log has %+v", g.log.writes, g.log.stored)
		}
		g.stop(t)
	})
}

// An order of an agent keeps the caretaker away like a visit, but only one that the match accepts, and it is no visit.
func TestAnOrderSendsTheCaretakerAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, func(c *Config) {
			feedAll(c)
			c.CaretakerAfter, c.LastVisit = 10, never
			c.Commands.(*kernel.Queue[testWorld, string]).System() // It is one of ours.
		})
		g.pass(10)
		gone := 0
		care := g.caretake(t, 1, &eye{}, func() { gone++ })
		other := g.caretake(t, 2, &eye{}, func() { t.Error("the caretaker of another seat went") })
		answer := g.orderAs(t.Context(), 1, 1)
		if gone != 0 {
			t.Error("the caretaker went before the order was accepted")
		}
		g.pass(2)
		wantRan(t, "the order", answer, Ran{kernel.CommandID{1}, 12, kernel.Accepted}, nil)
		if _, err := care.Submit(t.Context(), kernel.CommandID{9}, []byte("ok")); gone != 1 || !errors.Is(err, ErrNotAway) || g.Away(1) || !g.Away(2) {
			t.Errorf("after the order: dismissed %d times, %v, away %v", gone, err, g.Away(1))
		}
		g.pass(5)
		wait.Receive(t, time.Minute, "the answer to a repeat", g.orderAs(t.Context(), 1, 1)) // A repeat is no new contact.
		g.pass(4)
		if g.Away(1) {
			t.Error("away too soon after the order")
		}
		g.pass(1)
		if !g.Away(1) {
			t.Error("not away long after the order")
		}
		if len(g.told) > 0 || g.present[1].here != 0 {
			t.Error("an order counts as a visit")
		}
		other.End()
		g.stop(t)
	})
}

// What the player confirms at a page is a command of the player, waits for its result like an order of an agent, and sends the
// caretaker away.
func TestConfirm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, func(c *Config) {
			feedAll(c)
			c.CaretakerAfter, c.LastVisit = 10, never
		})
		g.pass(10)
		gone := 0
		g.caretake(t, 1, &eye{}, func() { gone++ })
		confirm := func() <-chan ranAnswer {
			result := make(chan ranAnswer, 1)
			go func() {
				ran, err := g.Confirm(t.Context(), 1, kernel.CommandID{1}, []byte("ok"))
				result <- ranAnswer{ran, err}
			}()
			synctest.Wait()
			return result
		}
		first := confirm()
		if c := g.log.stored[0]; c.Source != store.SourceWeb || c.Agent != nil {
			t.Errorf("the log got %+v", c)
		}
		waits(t, "before the tick", first)
		g.pass(2)
		wantRan(t, "the command", first, Ran{kernel.CommandID{1}, 12, kernel.Accepted}, nil)
		if gone != 1 || g.Away(1) || g.present[1].here != 0 {
			t.Errorf("dismissed %d times, away %v", gone, g.Away(1))
		}
		wantRan(t, "a repeat", confirm(), Ran{ID: kernel.CommandID{1}, Result: kernel.Accepted}, nil)
		if len(g.log.stored) != 1 {
			t.Errorf("%d commands are in the log", len(g.log.stored))
		}
		g.stop(t)
	})
}

func TestCedes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGame(t, func(c *Config) {
			c.Cedes = func(seat kernel.Seat, payload []byte) (gives, unsure bool) {
				return seat == 1, string(payload) == "later"
			}
			c.Over = func(seat kernel.Seat) *pb.GameOver {
				if seat == 3 {
					return &pb.GameOver{}
				}
				return nil
			}
		})
		if gives, unsure, err := g.Cedes(t.Context(), 1, []byte("later")); !gives || !unsure || err != nil {
			t.Errorf("Cedes() = %t, %t, %v", gives, unsure, err)
		}
		if gives, unsure, err := g.Cedes(t.Context(), 2, nil); gives || unsure || err != nil {
			t.Errorf("Cedes() = %t, %t, %v", gives, unsure, err)
		}
		if _, _, err := g.Cedes(t.Context(), 3, nil); !errors.Is(err, ErrGameOver) {
			t.Errorf("a nation that has lost: %v", err)
		}
		g.stop(t)
		blind := newGame(t, nil)
		if _, _, err := blind.Cedes(t.Context(), 1, nil); !errors.Is(err, ErrNoView) {
			t.Errorf("a match that cannot say: %v", err)
		}
		blind.stop(t)
	})
}

func TestARefusedOrderIsNoContact(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := lonely(t, never)
		g.contacts[7] = true
		g.config.Commands = outcomes{g.config.Commands, []kernel.Outcome{{Seat: 1, ID: kernel.CommandID{1}, Sequence: 7, Result: kernel.NotAble}}}
		g.pass(10)
		if !g.Away(1) || len(g.contacts) != 0 {
			t.Errorf("away %v, %v left", g.Away(1), g.contacts)
		}
		g.stop(t)
	})
}

// outcomes says always the same about the last tick.
type outcomes struct {
	Commands
	list []kernel.Outcome
}

func (o outcomes) Outcomes() []kernel.Outcome { return o.list }

// The contact survives a restart, because the log says which commands were given by an agent. So does the ID of an order.
func TestARestartKnowsTheOrdersOfAgents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMemory()
		s.visits = map[int]int64{1: 0}
		care := func(c *HostConfig) { c.CaretakerAfter = 40 }
		v := startServer(t, s, care)
		v.ticks(30)
		done := make(chan error, 1)
		go func() {
			_, err := v.running(t).Order(t.Context(), 1, mayOrder, kernel.CommandID{1}, []byte("ok"))
			done <- err
		}()
		synctest.Wait()
		v.ticks(2)
		if err := wait.Receive(t, time.Minute, "the answer to the order", done); err != nil {
			t.Fatal(err)
		}
		v.stop()
		s.fail = func(operation string) error {
			if operation == "orders" {
				return errDatabase
			}
			return nil
		}
		v = startServer(t, s, care)
		if _, ok := v.Match(matchID); ok {
			t.Error("the match runs without knowing the orders of agents")
		}
		v.stop()
		s.fail = nil
		v = startServer(t, s, care)
		m := v.running(t)
		// The same order again is known, and acts no second time.
		stored := len(s.stored)
		if ran, err := m.Order(t.Context(), 1, mayOrder, kernel.CommandID{1}, []byte("ok")); err != nil || ran != (Ran{ID: kernel.CommandID{1}, Result: kernel.Accepted}) || len(s.stored) != stored {
			t.Errorf("repeated after the restart: %+v, %v, and %d commands more", ran, err, len(s.stored)-stored)
		}
		v.ticks(int(32 + 39 - m.Tick()))
		if m.Away(1) {
			t.Errorf("away at tick %d", m.Tick())
		}
		v.ticks(1)
		if !m.Away(1) {
			t.Errorf("not away at tick %d", m.Tick())
		}
		v.stop()
	})
}

func TestTry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var crash string
		g := newGame(t, func(c *Config) {
			c.Try = func(seat kernel.Seat, payload []byte) (func() (kernel.Result, error), bool, error) {
				if crash == "copy" {
					panic("a bug")
				}
				return func() (kernel.Result, error) {
					if crash == "run" {
						panic("a bug")
					}
					return kernel.NotAble, nil
				}, seat == 1, map[string]error{"bad": errBroken}[string(payload)]
			}
		})
		if r, err := g.Try(t.Context(), 1, nil); err != nil || r != kernel.NotAble {
			t.Errorf("Try() = %v, %v", r, err)
		}
		if _, err := g.Try(t.Context(), 2, nil); !errors.Is(err, ErrNoView) {
			t.Errorf("a seat without a nation: %v", err)
		}
		if _, err := g.Try(t.Context(), 1, []byte("bad")); !errors.Is(err, errBroken) {
			t.Errorf("a failed copy: %v", err)
		}
		for _, crash = range []string{"copy", "run"} {
			if _, err := g.Try(t.Context(), 1, nil); !errors.Is(err, ErrPanic) {
				t.Errorf("a panic in %s: %v", crash, err)
			}
		}
		if len(g.log.stored) > 0 {
			t.Error("a try is in the log")
		}
		g.stop(t)
		blind := newGame(t, nil)
		if _, err := blind.Try(t.Context(), 1, nil); !errors.Is(err, ErrNoView) {
			t.Errorf("a match that cannot try: %v", err)
		}
		blind.stop(t)
	})
}
