package main

import (
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
)

// matchRules returns the rules that this program runs matches with.
func matchRules(set *content.Set) match.Rules {
	return match.Rules{
		Version: rulesetVersion, ContentHash: set.Hash[:],
		New: func(setup match.Setup) (match.Game, error) {
			return state.New(state.Config{Content: set, Seed: setup.Seed, Seats: setup.Seats, Days: setup.Days})
		},
		Restore: func(snapshot []byte) (match.Game, error) { return state.Restore(snapshot, set) },
	}
}
