package lobby

import (
	"context"
	"errors"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// minPlayers is how many seats must be taken before a match can start, counting bots.
	minPlayers = 2
	// nationStream names the random numbers that assign nations. The match seed is secret and the
	// stream reveals nothing about it, so seeing who got what tells nobody where deposits are.
	nationStream = "lobby/nations"
)

// Nation is a nation that a player can get.
type Nation struct {
	Key  string
	Name string
}

// Nations lists the nations that players can get, in order of their keys.
func (l *Lobby) Nations() []Nation {
	nations := make([]Nation, 0, len(l.cfg.Nations))
	for _, key := range l.cfg.Nations {
		nations = append(nations, Nation{Key: key, Name: l.cfg.NationNames[key]})
	}
	return nations
}

// MinorNations lists the nations that are in every match and that no player can get.
func (l *Lobby) MinorNations() []Nation { return l.cfg.Minor }

// PickNation reserves a nation for the player, in place of any they reserved before. The first
// player to ask gets it. It returns store.ErrNotFound unless the player is in the match.
func (l *Lobby) PickNation(ctx context.Context, user store.UserID, id, nation string) (store.Match, error) {
	if !validID(id) {
		return store.Match{}, store.ErrNotFound
	}
	if _, known := slices.BinarySearch(l.cfg.Nations, nation); !known {
		return store.Match{}, ErrUnknownNation
	}
	if err := l.require(ctx, user, billing.NationPick); err != nil {
		return store.Match{}, err
	}
	err := l.store.ReserveNation(ctx, store.MatchID(id), user, nation, func(m store.Match) error {
		if _, member := m.SeatOf(user); !member {
			return store.ErrNotFound
		}
		if m.Status != store.StatusLobby {
			return ErrMatchClosed
		}
		return nil
	})
	if errors.Is(err, store.ErrNationTaken) {
		return store.Match{}, ErrNationTaken
	}
	if err != nil {
		return store.Match{}, err
	}
	return l.store.Match(ctx, store.MatchID(id))
}

// Start closes the lobby of a match and gives every seat a nation. Only the host may do it. Seats
// that nobody took stay empty. A match without an end needs the entitlement again here, because the one that it was made
// with may be over by now.
func (l *Lobby) Start(ctx context.Context, user store.UserID, id string) (store.Match, error) {
	if !validID(id) {
		return store.Match{}, store.ErrNotFound
	}
	before, err := l.store.Match(ctx, store.MatchID(id))
	if err != nil {
		return store.Match{}, err
	}
	// Asked before the transaction, which would hold a second connection meanwhile. Neither the host nor the length changes.
	var refusal error
	if before.DurationDays == 0 && before.Host == user {
		refusal = l.require(ctx, user, billing.InfiniteMatch)
	}
	err = l.store.StartMatch(ctx, store.MatchID(id), l.cfg.RulesetVersion, l.cfg.ContentHash,
		func(m store.Match, seed []byte) (map[int]string, error) {
			_, member := m.SeatOf(user)
			switch {
			case !member:
				return nil, store.ErrNotFound
			case m.Host != user:
				return nil, ErrNotHost
			case m.Status != store.StatusLobby:
				return nil, ErrMatchClosed
			case len(m.Seats) < minPlayers:
				return nil, ErrTooFewPlayers
			case refusal != nil:
				return nil, refusal
			}
			return assign(seed, l.cfg.Nations, m.Seats)
		})
	if err != nil {
		return store.Match{}, err
	}
	return l.store.Match(ctx, store.MatchID(id))
}

// assign draws a nation for every seat without a reservation, each free nation being equally likely.
// Reservations are settled first. One for a nation that the game data no longer has counts as none.
// The nations must be sorted, so that the same seed and seats always give the same result.
func assign(seed []byte, nations []string, seats []store.Seat) (map[int]string, error) {
	free := slices.Clone(nations)
	var waiting []int
	for _, seat := range seats {
		if i, ok := slices.BinarySearch(free, seat.Nation); ok && seat.Picked {
			free = slices.Delete(free, i, i+1)
		} else {
			waiting = append(waiting, seat.No)
		}
	}
	if len(free) < len(waiting) {
		return nil, ErrTooFewNations
	}
	random, err := kernel.NewStream(seed, nationStream)
	if err != nil {
		return nil, err
	}
	assigned := make(map[int]string, len(waiting))
	for _, no := range waiting {
		i, err := random.Int64N(int64(len(free)))
		if err != nil {
			return nil, err
		}
		assigned[no] = free[i]
		free = slices.Delete(free, int(i), int(i)+1)
	}
	return assigned, nil
}
