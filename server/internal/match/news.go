package match

import (
	"context"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
)

// News is how often things have begun for a nation, by kind. It has no names, so whoever sends it on cannot tell more.
type News map[vision.EntryKind]int64

// News returns what has begun for a seat after a tick while nobody was there, and the tick up to which that is so. It comes from
// the journal of the nation, like [Match.AwayReport], and so from what its player could have seen. It returns ErrNotAway if somebody
// is there now, and ErrGameOver if the game is over for the seat. The seat and the tick must come from the server. The match
// only waits for a copy of the journal.
func (m *Match) News(ctx context.Context, seat kernel.Seat, after kernel.Tick) (News, kernel.Tick, error) {
	if m.config.Journal == nil {
		return nil, 0, ErrNoView
	}
	var journal []vision.Entry
	var now kernel.Tick
	var err error
	if callErr := m.call(ctx, func() {
		err = guard(func() error {
			m.presenceLock.Lock()
			seen := m.present[seat]
			m.presenceLock.Unlock()
			if seen.here > 0 {
				return ErrNotAway
			}
			if m.config.Over != nil && m.config.Over(seat) != nil {
				return ErrGameOver
			}
			after = max(after, seen.left) // The database may not know of the end of the visit yet.
			var ok bool
			if journal, ok = m.config.Journal(seat); !ok {
				return ErrNoView
			}
			now = m.config.Simulation.Tick()
			return nil
		})
	}); callErr != nil {
		return nil, 0, callErr
	}
	if err != nil {
		return nil, 0, err
	}
	news := News{}
	for _, e := range journal {
		for _, s := range e.Spans {
			// What was put together from times on both sides of the tick is left out, because its number cannot be told apart.
			if s.From > after {
				news[e.Kind] += s.Count
			}
		}
	}
	return news, now, nil
}
