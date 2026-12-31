package match

import (
	"context"
	"errors"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
)

// ErrNoView reports a seat without a nation, which has nothing to see.
var ErrNoView = errors.New("the seat has no view")

// Viewer watches a match from one seat, for example for a socket.
type Viewer interface {
	// View is called once when the viewer is attached, and then after every tick, or after the last one if
	// a late match runs several in one go. ran holds the commands of the seat that ran since the last call,
	// whoever sent them.
	//
	// It runs in the goroutine of the match, which waits for it. So it must be quick, never wait for
	// anything, and not call methods of the Match. Only there may the feed be used.
	View(feed *vision.Feed, ran []Ran)
	// Over is called instead of View once the game is over for the seat, and is the last call. It is called in Attach if
	// that is so already. The same rules hold for it.
	Over(over *pb.GameOver, ran []Ran)
}

// Ran is a command that has run.
type Ran struct {
	ID     kernel.CommandID
	Tick   kernel.Tick
	Result kernel.Result
}

type viewer struct {
	Viewer
	seat kernel.Seat
	feed *vision.Feed
	ran  []Ran
}

// Attach lets a viewer watch from a seat, which must come from the session of the player, until detach is
// called or the match ends. It is for whoever controls the seat, who counts as present meanwhile: a caretaker of the seat has to
// go before the first view, see [Match.Caretake]. Once detach returns, View is not called any more. Like View itself, it must not
// be called from View. If the game is over for the seat, Attach returns ErrGameOver.
func (m *Match) Attach(ctx context.Context, seat kernel.Seat, v Viewer) (detach func(), err error) {
	var watching *viewer
	if callErr := m.call(ctx, func() {
		if watching, err = m.watch(seat, v); err == nil {
			m.arrive(seat)
			v.View(watching.feed, nil)
		}
	}); callErr != nil {
		return nil, callErr
	}
	if err != nil {
		return nil, err
	}
	return func() {
		// An error means that the match has ended, and with it all calls.
		_ = m.call(context.Background(), func() {
			if m.forget(watching) {
				m.leave(seat)
			}
		})
	}, nil
}

// watch adds a viewer, which has seen nothing yet. It runs in the goroutine of the match.
func (m *Match) watch(seat kernel.Seat, v Viewer) (*viewer, error) {
	if m.config.Feed == nil {
		return nil, ErrNoView
	}
	if m.config.Over != nil {
		if over := m.config.Over(seat); over != nil {
			v.Over(over, nil)
			return nil, ErrGameOver
		}
	}
	feed, ok := m.config.Feed(seat)
	if !ok {
		return nil, ErrNoView
	}
	watching := &viewer{Viewer: v, seat: seat, feed: feed}
	m.viewers = append(m.viewers, watching)
	return watching, nil
}

// forget removes a viewer, and reports whether it was still there. It runs in the goroutine of the match.
func (m *Match) forget(watching *viewer) bool {
	before := len(m.viewers)
	m.viewers = slices.DeleteFunc(m.viewers, func(o *viewer) bool { return o == watching })
	return len(m.viewers) < before
}

// noteOutcomes keeps the results of a tick for the viewers and agents that they belong to.
func (m *Match) noteOutcomes(tick kernel.Tick) {
	for _, o := range m.config.Commands.Outcomes() {
		if m.byAgents[o.Sequence] {
			delete(m.byAgents, o.Sequence)
			if o.Result == kernel.Accepted {
				m.contact(o.Seat)
			}
		}
		for _, w := range m.waiters {
			if w.seat == o.Seat && w.id == o.ID {
				w.outcome = &Ran{o.ID, tick, o.Result}
			}
		}
		for _, v := range m.viewers {
			if v.seat == o.Seat {
				v.ran = append(v.ran, Ran{o.ID, tick, o.Result})
			}
		}
	}
}

// show lets every viewer see the state after the last tick. Ticks that are caught up in one go are shown
// together, because a match that is late has no time to build views that are out of date at once.
func (m *Match) show() {
	for _, v := range m.viewers {
		v.View(v.feed, v.ran)
		v.ran = nil
	}
	m.tellWaiters()
}
