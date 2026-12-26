package match

import (
	"context"
	"errors"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// ErrGameOver reports a seat for which the game is over. Its viewer has been told how.
var ErrGameOver = errors.New("the game is over for the seat")

// GameOver returns how the game is over for a seat, or nil as long as its nation plays. This is all that its player gets
// to know from then on.
func GameOver(game interface {
	Fall(seat kernel.Seat) (victory.Fall, bool)
	Over() (victory.End, bool)
}, seat kernel.Seat,
) *pb.GameOver {
	fall, lost := game.Fall(seat)
	end, over := game.Over()
	if !lost && !over {
		return nil
	}
	told := &pb.GameOver{MatchOver: over, Won: over && end.Winner == seat, Winner: end.Nation, Tick: tick32(end.Tick)}
	if lost {
		told.Route, told.Tick = pb.EliminationRoute(fall.Route), tick32(fall.Tick) // The numbers are the same.
	}
	return told
}

// dismiss tells the viewers for whom the game is over, and shows them nothing any more.
func (m *Match) dismiss() {
	if m.config.Over == nil {
		return
	}
	m.viewers = slices.DeleteFunc(m.viewers, func(v *viewer) bool {
		over := m.config.Over(v.seat)
		if over != nil {
			v.Over(over, v.ran)
		}
		return over != nil
	})
}

// ended reports whether the whole match is over, so that there is nothing left to run.
func (m *Match) ended() bool { return m.config.Ended != nil && m.config.Ended() }

// routes are the names of the routes in the database.
var routes = map[victory.Route]string{
	victory.Military: store.EliminationMilitary, victory.Economic: store.EliminationEconomic,
	victory.Diplomatic: store.EliminationDiplomatic, victory.Resigned: store.EliminationResigned,
}

// losers returns the seats whose nations have lost.
func losers(game Game) (list []store.Elimination) {
	for seat := kernel.Seat(1); seat <= kernel.MaxSeats; seat++ {
		if fall, lost := game.Fall(seat); lost {
			list = append(list, store.Elimination{Seat: int(seat), Tick: int64(fall.Tick), Route: routes[fall.Route]})
		}
	}
	return list
}

// lost notes who has lost, for [Running.Seats] at once and for the database soon. The match calls it after every tick.
func (r *Running) lost(list []store.Elimination) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(list) == len(r.losers) {
		return
	}
	r.losers = list
	r.merge()
	select {
	case r.fell <- struct{}{}:
	default: // The one before is not saved yet, and then this one is saved with it.
	}
}

// read takes the seats as they are in the database.
func (r *Running) read(seats []store.Seat) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stored = seats
	r.merge()
}

// merge publishes the seats with those who have lost. The caller holds the lock.
func (r *Running) merge() {
	seats := slices.Clone(r.stored)
	for i := range seats {
		for _, e := range r.losers {
			if e.Seat == seats[i].No {
				seats[i].Elimination, seats[i].EliminatedTick = e.Route, e.Tick
			}
		}
	}
	r.seats.Store(&seats)
}

// saveLosers writes down who has lost, unless that is done.
func (h *Host) saveLosers(ctx context.Context, lease store.Lease, r *Running) error {
	r.mu.Lock()
	list, saved := r.losers, r.saved
	r.mu.Unlock()
	if len(list) == saved {
		return nil
	}
	if err := h.config.Store.SaveEliminations(ctx, lease, list); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.saved = max(r.saved, len(list))
	return nil
}

// finish records the end of a match that is over. If that fails, the match is still running for the database, so a server
// recovers it and tries again.
func (h *Host) finish(ctx context.Context, lease store.Lease, r *Running, game Game) error {
	end, over := game.Over()
	if !over {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), claimTimeout)
	defer cancel()
	err := h.saveLosers(ctx, lease, r)
	if err == nil {
		err = h.config.Store.FinishMatch(ctx, lease, int64(end.Tick), int(end.Winner))
	}
	if err != nil {
		return errors.Join(errStorage, err)
	}
	return nil
}
