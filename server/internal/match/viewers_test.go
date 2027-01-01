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
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// testFeed returns a feed for seats 1 and 2, whose nations have the same numbers.
func testFeed(loop *kernel.Loop[testWorld], seat kernel.Seat) (*vision.Feed, bool) {
	params := vision.Params{Unit: func(world.Unit) int { return 1 }}
	return vision.New(loop.World(), params, vision.Secret{}).Feed(world.NationID(seat))
}

// eye notes what it is shown.
type eye struct {
	nations []string // Of the snapshots.
	views   int
	ran     []Ran
	over    []*pb.GameOver
}

func (e *eye) View(feed *vision.Feed, ran []Ran) {
	if snapshot := feed.Next().GetViewSnapshot(); snapshot != nil {
		e.nations = append(e.nations, snapshot.GetNation())
	}
	e.views++
	e.ran = append(e.ran, ran...)
}

func (e *eye) Over(over *pb.GameOver, ran []Ran) {
	e.over = append(e.over, over)
	e.ran = append(e.ran, ran...)
}

func watchedGame(t *testing.T) *game {
	return newGame(t, feedAll)
}

func feedAll(c *Config) {
	loop := c.Simulation.(*kernel.Loop[testWorld])
	c.Feed = func(seat kernel.Seat) (*vision.Feed, bool) { return testFeed(loop, seat) }
}

func (g *game) attach(t *testing.T, seat kernel.Seat, v Viewer) (detach func()) {
	t.Helper()
	detach, err := g.Attach(t.Context(), seat, v)
	if err != nil {
		t.Fatal(err)
	}
	return detach
}

func TestViewersSeeTheirSeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := watchedGame(t)
		var one, two, late eye
		detach := g.attach(t, 1, &one)
		g.attach(t, 2, &two)
		if one.views != 1 || two.views != 1 { // Even if the match is paused.
			t.Errorf("%d and %d views after attaching", one.views, two.views)
		}
		g.submit(t, 1, "ok")
		if _, err := g.Submit(t.Context(), 2, store.SourceBot, kernel.CommandID{2}, []byte("ok")); err != nil {
			t.Fatal(err)
		}
		g.clock.advance(TickLength)
		g.clock.advance(TickLength)
		g.wantTick(t, 2)
		if one.views != 3 || !slices.Equal(one.nations, []string{"nation_a"}) || !slices.Equal(two.nations, []string{"nation_b"}) {
			t.Errorf("seat 1 saw %+v, seat 2 %+v", one, two)
		}
		if want := []Ran{{kernel.CommandID{1}, 2, kernel.Accepted}}; !slices.Equal(one.ran, want) {
			t.Errorf("seat 1 got results %+v, want %+v", one.ran, want)
		}
		if want := []Ran{{kernel.CommandID{2}, 2, kernel.Accepted}}; !slices.Equal(two.ran, want) {
			t.Errorf("seat 2 got results %+v, want %+v", two.ran, want)
		}

		g.attach(t, 1, &late)
		detach()
		detach() // Does no harm.
		g.submit(t, 3, "ok")
		g.clock.advance(4 * TickLength) // Caught up in one go, so shown once, with what ran on the way.
		g.wantTick(t, 6)
		if one.views != 3 || two.views != 4 || late.views != 2 {
			t.Errorf("%d, %d and %d views", one.views, two.views, late.views)
		}
		if want := []Ran{{kernel.CommandID{3}, 4, kernel.Accepted}}; !slices.Equal(late.ran, want) {
			t.Errorf("results of the late ticks: %+v, want %+v", late.ran, want)
		}
		g.stop(t)
		if _, err := g.Attach(t.Context(), 1, &late); !errors.Is(err, ErrStopped) {
			t.Errorf("Attach() after the end: %v", err)
		}
	})
}

func TestAttachRefuses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := watchedGame(t)
		blind := newGame(t, nil)
		ended, cancel := context.WithCancel(t.Context())
		cancel()
		var nobody eye
		for name, tt := range map[string]struct {
			game *game
			ctx  context.Context
			seat kernel.Seat
			want error
		}{
			"empty seat":   {g, t.Context(), 99, ErrNoView},
			"without feed": {blind, t.Context(), 1, ErrNoView},
		} {
			if _, err := tt.game.Attach(tt.ctx, tt.seat, &nobody); !errors.Is(err, tt.want) {
				t.Errorf("%s: Attach() = %v, want %v", name, err, tt.want)
			}
		}
		// The match may take the request in the same moment as the context ends, so it needs to be busy.
		busy, free := make(chan struct{}), make(chan struct{})
		go func() { _ = g.call(t.Context(), func() { close(busy); <-free }) }()
		wait.Receive(t, time.Minute, "the match to be busy", busy)
		if _, err := g.Attach(ended, 1, &nobody); !errors.Is(err, context.Canceled) {
			t.Errorf("Attach() with an ended context = %v", err)
		}
		close(free)
		g.clock.advance(TickLength)
		if nobody.views != 0 {
			t.Errorf("%d views were shown", nobody.views)
		}
		g.stop(t)
		blind.stop(t)
	})
}
