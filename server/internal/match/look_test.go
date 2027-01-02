package match

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// first keeps the first message that a viewer gets.
type first struct{ message *pb.ServerMessage }

func (f *first) View(feed *vision.Feed, _ []Ran) {
	if f.message == nil {
		f.message = feed.Next()
	}
}
func (*first) Over(*pb.GameOver, []Ran) {}

func TestLookIsTheFirstMessageOfAViewer(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		made, lost := 0, false
		var crash bool
		g := newGame(t, func(c *Config) {
			feedAll(c)
			feed := c.Feed
			c.Feed = func(seat kernel.Seat) (*vision.Feed, bool) {
				if crash {
					panic("a bug")
				}
				made++
				return feed(seat)
			}
			c.Over = func(seat kernel.Seat) *pb.GameOver {
				if lost && seat == 1 {
					return &pb.GameOver{}
				}
				return nil
			}
		})
		for range 3 {
			g.clock.advance(TickLength)
			synctest.Wait()
			made = 0
			for seat, nation := range map[kernel.Seat]string{1: "nation_a", 2: "nation_b"} {
				view, err := g.Look(t.Context(), seat)
				if err != nil || view.GetNation() != nation {
					t.Fatalf("seat %d: %v, %v", seat, view, err)
				}
				for range 5 { // Nothing is worked out again before the next tick.
					if again, err := g.Look(t.Context(), seat); err != nil || again != view {
						t.Errorf("another view in the same tick: %v, %v", again, err)
					}
				}
				var socket first
				g.attach(t, seat, &socket)()
				if !proto.Equal(socket.message.GetViewSnapshot(), view) {
					t.Errorf("seat %d: a viewer gets %v, and a look %v", seat, socket.message, view)
				}
			}
			if made != 4 { // One for the looks and one for the viewer of each seat.
				t.Errorf("%d views were made", made)
			}
		}
		if _, err := g.Look(t.Context(), 99); !errors.Is(err, ErrNoView) {
			t.Errorf("a seat without a nation: %v", err)
		}
		lost = true
		if view, err := g.Look(t.Context(), 1); !errors.Is(err, ErrGameOver) || view != nil {
			t.Errorf("a nation that has lost: %v, %v", view, err)
		}
		g.clock.advance(TickLength)
		synctest.Wait()
		crash = true
		if view, err := g.Look(t.Context(), 2); !errors.Is(err, ErrPanic) || view != nil {
			t.Errorf("a crash: %v, %v", view, err)
		}
		g.stop(t)
		if _, err := g.Look(context.Background(), 2); !errors.Is(err, ErrStopped) {
			t.Errorf("after the end: %v", err)
		}
		blind := newGame(t, nil)
		if _, err := blind.Look(t.Context(), 1); !errors.Is(err, ErrNoView) {
			t.Errorf("a match without views: %v", err)
		}
		if _, err := blind.ReportSince(t.Context(), 1, 0, 0); !errors.Is(err, ErrNoView) {
			t.Errorf("a match without journals: %v", err)
		}
		blind.stop(t)
	})
}

// A look is no visit, so whoever looks does not keep a caretaker away or change what the player is told later.
func TestLookIsNoVisit(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		g := newGame(t, func(c *Config) {
			feedAll(c)
			c.Journal = func(kernel.Seat) ([]vision.Entry, bool) { return nil, true }
			c.CaretakerAfter, c.LastVisit = 3, func(kernel.Seat) (kernel.Tick, bool) { return 0, true }
		})
		for range 4 {
			if _, err := g.Look(t.Context(), 1); err != nil {
				t.Fatal(err)
			}
			if _, err := g.ReportSince(t.Context(), 1, 0, 0); err != nil {
				t.Fatal(err)
			}
			g.clock.advance(TickLength)
			synctest.Wait()
		}
		if !g.Away(1) || len(g.present) > 0 || len(g.told) > 0 || len(g.viewers) > 0 {
			t.Errorf("away: %v, present %v, told %v", g.Away(1), g.present, g.told)
		}
		g.stop(t)
	})
}

func TestReportSince(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		journals := map[kernel.Seat][]vision.Entry{
			1: {
				once(1, vision.About{Kind: vision.WarDeclared, Nation: "a"}), once(3, vision.About{Kind: vision.TownLost, Nation: "b"}),
				once(4, vision.About{Kind: vision.PeaceMade, Nation: "c"}),
			},
			2: {once(4, vision.About{Kind: vision.Insolvency})}, // What another nation reads.
		}
		g := newGame(t, func(c *Config) {
			feedAll(c)
			c.Journal = func(seat kernel.Seat) ([]vision.Entry, bool) { j, ok := journals[seat]; return j, ok }
		})
		for range 5 {
			g.clock.advance(TickLength)
			synctest.Wait()
		}
		for _, tt := range []struct {
			joined, after kernel.Tick
			lines         int
			from          uint32
		}{{0, 0, 3, 0}, {0, 1, 2, 1}, {0, 3, 1, 3}, {0, 5, 0, 5}, {0, 99, 0, 5}, {2, 0, 2, 2}, {2, 3, 1, 3}} {
			report, err := g.ReportSince(t.Context(), 1, tt.joined, tt.after)
			if err != nil || len(report.GetLines()) != tt.lines || report.GetFromTick() != tt.from || report.GetToTick() != 5 {
				t.Errorf("after %d, joined at %d: %v, %v; want %d lines from %d", tt.after, tt.joined, report, err, tt.lines, tt.from)
			}
			if want := Summarize(ownPart(journals[1], tt.joined), kernel.Tick(tt.from), 5); !proto.Equal(report, want) {
				t.Errorf("after %d, joined at %d: %v, want what the player is told: %v", tt.after, tt.joined, report, want)
			}
		}
		if _, err := g.ReportSince(t.Context(), 9, 0, 0); !errors.Is(err, ErrNoView) {
			t.Errorf("a seat without a nation: %v", err)
		}
		g.stop(t)
	})
}
