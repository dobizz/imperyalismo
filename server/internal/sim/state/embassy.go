package state

import (
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// figures returns the exact numbers that an embassy shows rounded. A soldier is a unit on land that has a class,
// and a warship one on water, so civilians and merchant ships are neither.
func (s *State) figures(nation world.NationID) diplomacy.Figures {
	var f diplomacy.Figures
	var people kernel.Quantity
	for p := range s.World.Provinces() {
		if p.Owner == nation {
			f.Provinces++
			people += s.Economy.Population(p.ID)
		}
	}
	finances := s.Economy.Finances(s.Ledger, nation)
	// A treasury below 0 is a debt, which counts as 0 when it is rounded.
	f.Population, f.Money, f.Income = int64(people), int64(finances.Treasury), int64(finances.Income)
	units := s.World.Content().Units
	for u := range s.World.Units() {
		if u.Owner != nation {
			continue
		}
		switch kind, _ := units.Get(u.Type); {
		case kind.Class == "" || kind.Class == content.ClassTransport:
		case kind.Naval():
			f.Warships++
		default:
			f.Soldiers++
		}
	}
	return f
}
