package main

import (
	"github.com/dobizz/imperyalismo/server/internal/bots/driver"
	"github.com/dobizz/imperyalismo/server/internal/gateway"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/notify"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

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

// alertMatches lets the alerts find the matches of a host.
func alertMatches(host *match.Host) func() map[store.MatchID]notify.Match {
	return func() map[store.MatchID]notify.Match {
		matches := map[store.MatchID]notify.Match{}
		for id, running := range host.Matches() {
			matches[id] = running
		}
		return matches
	}
}
