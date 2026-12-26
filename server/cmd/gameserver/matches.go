package main

import (
	"github.com/dobizz/imperyalismo/server/internal/bots/driver"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/gateway"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// matchRules returns the rules that this program runs matches with.
func matchRules(set *content.Set) match.Rules {
	return match.Rules{
		Version: rulesetVersion, ContentHash: set.Hash[:],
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

// runningOn lets the gateway find the matches of a host.
func runningOn(host *match.Host) func(store.MatchID) (gateway.Match, bool) {
	return func(id store.MatchID) (gateway.Match, bool) {
		running, ok := host.Match(id)
		if !ok {
			return nil, false // Not running, which would be a pointer to nothing.
		}
		return running, true
	}
}

// botMatches lets the driver of the bots find the matches of a host.
func botMatches(host *match.Host) func() map[store.MatchID]driver.Match {
	return func() map[store.MatchID]driver.Match {
		matches := map[store.MatchID]driver.Match{}
		for id, running := range host.Matches() {
			matches[id] = running
		}
		return matches
	}
}
