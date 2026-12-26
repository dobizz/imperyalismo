package victory

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is what a match is remembered by once it is over.

// Place is where a nation came in at the end.
type Place struct {
	Nation world.NationID
	// Rank is 1 for the best. Nations that share a rank leave a gap after it: 1, 2, 2, 4.
	Rank int
	// Score is empty for a nation that has lost.
	Score Score
}

// Rank puts all nations of a match in order, the best first. Those still in the game are in the order of their scores,
// which are given like that. Below them come the nations that lost, the later the better, and those of one tick share a
// rank. The falls are in the order in which they happened.
func Rank(scores []Score, falls []Fall) []Place {
	places := make([]Place, 0, len(scores)+len(falls))
	for i, s := range scores {
		places = append(places, Place{s.Nation, i + 1, s})
	}
	falls = slices.Clone(falls)
	slices.SortStableFunc(falls, func(a, b Fall) int { return cmp.Compare(b.Tick, a.Tick) })
	for i, f := range falls {
		rank := len(places) + 1
		if i > 0 && falls[i-1].Tick == f.Tick {
			rank = places[len(places)-1].Rank
		}
		places = append(places, Place{Nation: f.Nation, Rank: rank, Score: Score{Nation: f.Nation}})
	}
	return places
}

// EventKind is what happened at a moment of the timeline.
type EventKind uint8

const (
	// Annexation is a nation that became a part of its overlord, the other one.
	Annexation EventKind = iota + 1
	// Embargo is a resolution against the other one, like the next two.
	Embargo
	// Claim also names the province.
	Claim
	// Condemnation costs reputation.
	Condemnation
)

// eventOf returns what the adoption of a resolution is in the timeline, or 0 if there is no such kind.
func eventOf(kind diplomacy.ResolutionKind) EventKind {
	switch kind {
	case diplomacy.EmbargoResolution:
		return Embargo
	case diplomacy.ClaimResolution:
		return Claim
	case diplomacy.CondemnResolution:
		return Condemnation
	}
	return 0
}

// Event is something that everybody in the match knew when it happened.
type Event struct {
	Tick kernel.Tick
	Kind EventKind
	// Seat is that of the nation that was annexed, or that brought the resolution.
	Seat, Other kernel.Seat
	// Province is the key of a claimed one.
	Province string
}

// Result is how a seat did.
type Result struct {
	Seat                         kernel.Seat
	Rank                         int
	Economy, Diplomacy, Military int64
}

// DayTotal is the total score of a seat at the end of a day.
type DayTotal struct {
	Tick  kernel.Tick
	Seat  kernel.Seat
	Total int64
}

// Results is all that is told about a match that is over.
type Results struct {
	// Ranking has the best seat first.
	Ranking []Result
	// Events are in the order in which they happened. How seats lost is not among them.
	Events []Event
	Days   []DayTotal
}

// Event returns the resolution as an event of the timeline. seat returns the seat of a nation.
func (x Adoption) Event(seat func(world.NationID) kernel.Seat, province string) Event {
	return Event{x.Tick, eventOf(x.Kind), seat(x.Proposer), seat(x.Target), province}
}
