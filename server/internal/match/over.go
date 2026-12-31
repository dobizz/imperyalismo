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
	told := &pb.GameOver{MatchOver: over, Won: over && end.Winner == seat, Winner: end.Nation, TimeUp: end.TimeUp, Tick: tick32(end.Tick)}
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
	if m.ended() { // There will be no other time to tell them.
		m.tellWaiters()
	}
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

// read takes the seats and the last visits of their players as they are in the database.
func (r *Running) read(seats []store.Seat, visits map[int]int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stored, r.visits = seats, visits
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

// lastVisit returns the last visit to a seat, or order of an agent, that the database knew when the match began to run here, or
// has heard of since, and whether a player controls the seat.
func (r *Running) lastVisit(seat kernel.Seat) (kernel.Tick, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.stored {
		if s.No == int(seat) && s.Controller == store.ControllerHuman && s.User != "" {
			tick, ok := r.visits[s.No]
			return kernel.Tick(max(tick, r.orders[s.No])), ok
		}
	}
	return 0, false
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

// events are the names of the events in the database.
var events = map[victory.EventKind]string{
	victory.Annexation: store.EventAnnexation, victory.Embargo: store.EventEmbargo, victory.Claim: store.EventClaim,
	victory.Condemnation: store.EventCondemnation,
}

// results returns what is written down about a match that is over.
func results(game Game, end victory.End) (store.Results, error) {
	told, err := game.Results()
	if err != nil {
		return store.Results{}, err
	}
	r := store.Results{Tick: int64(end.Tick), Winner: int(end.Winner), EndedBy: store.EndedByLastNation, Losers: losers(game)}
	switch {
	case end.TimeUp:
		r.EndedBy = store.EndedByTime
	case end.Winner == 0:
		r.EndedBy = store.EndedByNobody
	}
	for _, x := range told.Ranking {
		r.Ranking = append(r.Ranking, store.Rank{
			Seat: int(x.Seat), Rank: x.Rank, Economy: int(x.Economy), Diplomacy: int(x.Diplomacy), Military: int(x.Military),
		})
	}
	for _, x := range told.Events {
		r.Events = append(r.Events, store.Event{
			Tick: int64(x.Tick), Kind: events[x.Kind], Seat: int(x.Seat), Other: int(x.Other), Province: x.Province,
		})
	}
	for _, x := range told.Days {
		r.Days = append(r.Days, store.DayScore{Tick: int64(x.Tick), Seat: int(x.Seat), Total: int(x.Total)})
	}
	return r, nil
}

// finish records the end of a match that is over, with its results. The store writes all of it or nothing, and only once.
// If that fails, the match is still running for the database, so a server recovers it from its last snapshot, which gives
// the same results, and tries again.
func (h *Host) finish(ctx context.Context, lease store.Lease, game Game) error {
	end, over := game.Over()
	if !over {
		return nil
	}
	r, err := results(game, end)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), claimTimeout)
	defer cancel()
	if err := h.config.Store.FinishMatch(ctx, lease, r); err != nil {
		return errors.Join(errStorage, err)
	}
	return nil
}
