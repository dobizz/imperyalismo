package main

import (
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
)

// matchRules returns the rules that this program runs matches with.
func matchRules(set *content.Set) match.Rules {
	return match.Rules{
		Version: rulesetVersion, ContentHash: set.Hash[:],
		New: func(seed []byte, seats map[kernel.Seat]string) (match.Game, error) {
			return state.New(state.Config{Content: set, Seed: seed, Seats: seats})
		},
		Restore: func(snapshot []byte) (match.Game, error) { return state.Restore(snapshot, set) },
	}
}
