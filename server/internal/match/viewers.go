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
// called or the match ends. Once detach returns, View is not called any more. Like View itself, it must not
// be called from View. If the game is over for the seat, Attach returns ErrGameOver.
func (m *Match) Attach(ctx context.Context, seat kernel.Seat, v Viewer) (detach func(), err error) {
	if m.config.Feed == nil {
		return nil, ErrNoView
	}
	watching := &viewer{Viewer: v, seat: seat}
	if callErr := m.call(ctx, func() {
		if m.config.Over != nil {
			if over := m.config.Over(seat); over != nil {
				v.Over(over, nil)
				err = ErrGameOver
				return
			}
		}
		var ok bool
		if watching.feed, ok = m.config.Feed(seat); !ok {
			err = ErrNoView
			return
		}
		m.viewers = append(m.viewers, watching)
		v.View(watching.feed, nil)
	}); callErr != nil {
		return nil, callErr
	}
	if err != nil {
		return nil, err
	}
	return func() {
		// An error means that the match has ended, and with it all calls.
		_ = m.call(context.Background(), func() {
			m.viewers = slices.DeleteFunc(m.viewers, func(o *viewer) bool { return o == watching })
		})
	}, nil
}

// noteOutcomes keeps the results of a tick for the viewers that they belong to.
func (m *Match) noteOutcomes(tick kernel.Tick) {
	for _, o := range m.config.Commands.Outcomes() {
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
}
