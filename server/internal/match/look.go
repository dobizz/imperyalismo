package match

import (
	"context"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
)

// looks holds the views of the last tick at which somebody looked, by seat. Only the goroutine of the match uses it.
type looks struct {
	tick  kernel.Tick
	views map[kernel.Seat]*pb.ViewSnapshot
}

// Look returns what the player of a seat sees after the last tick: the message that a new viewer of the seat, such as the
// socket of a browser, would get first. The viewers have been shown that tick already. The seat must come from the server.
//
// Unlike [Match.Attach] it is no visit: nobody counts as present, and a caretaker stays. A view is made once for each seat and
// tick, so asking more often neither shows more nor costs the match more. Several callers share it, so nobody may change it.
// It returns ErrGameOver if the game is over for the seat, and ErrNoView if the seat has no nation.
func (m *Match) Look(ctx context.Context, seat kernel.Seat) (view *pb.ViewSnapshot, err error) {
	err = m.ask(ctx, seat, func() error {
		if now := m.config.Simulation.Tick(); m.looks.views == nil || m.looks.tick != now {
			m.looks = looks{now, map[kernel.Seat]*pb.ViewSnapshot{}}
		}
		if view = m.looks.views[seat]; view != nil {
			return nil
		}
		if m.config.Feed == nil {
			return ErrNoView
		}
		feed, ok := m.config.Feed(seat)
		if !ok {
			return ErrNoView
		}
		view = feed.Next().GetViewSnapshot() // The first message of a feed is always a snapshot.
		m.looks.views[seat] = view
		return nil
	})
	return view, err
}

// ReportSince returns the report of what happened to the nation of a seat after a tick, made like [Match.AwayReport] from the
// journal of the nation. It goes back as far as the journal, and never to the time before joined, the tick at which the player
// got the seat. Unlike that report it can be asked for at any time, is not kept, and is no visit. The errors are those of
// [Match.Look].
func (m *Match) ReportSince(ctx context.Context, seat kernel.Seat, joined, after kernel.Tick) (*pb.AwayReport, error) {
	var journal []vision.Entry
	var now kernel.Tick
	if err := m.ask(ctx, seat, func() error {
		if m.config.Journal == nil {
			return ErrNoView
		}
		var ok bool
		if journal, ok = m.config.Journal(seat); !ok {
			return ErrNoView
		}
		now = m.config.Simulation.Tick()
		return nil
	}); err != nil {
		return nil, err
	}
	if joined > 0 {
		journal = ownPart(journal, joined)
	}
	return Summarize(journal, min(max(after, joined), now), now), nil
}

// ask runs f in the goroutine of the match, unless the game is over for the seat. A panic of f is an error.
func (m *Match) ask(ctx context.Context, seat kernel.Seat, f func() error) error {
	var err error
	if callErr := m.call(ctx, func() {
		err = guard(func() error {
			if m.config.Over != nil && m.config.Over(seat) != nil {
				return ErrGameOver
			}
			return f()
		})
	}); callErr != nil {
		return callErr
	}
	return err
}
