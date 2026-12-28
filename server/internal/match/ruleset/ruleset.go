// Package ruleset connects the game rules to the matches that a program runs or replays, so that all programs agree on them.
package ruleset

import (
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
)

// Version names the game rules of this program. A match never changes rules by itself.
const Version = "1"

// New returns the rules of this program with some game data.
func New(set *content.Set) match.Rules {
	return match.Rules{
		Version: Version, ContentHash: set.Hash[:],
		New: func(setup match.Setup) (match.Game, error) {
			return state.New(state.Config{Content: set, Seed: setup.Seed, Seats: setup.Seats, Days: setup.Days, EndTick: setup.EndTick})
		},
		Restore: func(snapshot []byte, endTick kernel.Tick) (match.Game, error) {
			m, err := state.Restore(snapshot, set)
			if err != nil {
				return nil, err
			}
			return m, m.EndAt(endTick)
		},
	}
}
