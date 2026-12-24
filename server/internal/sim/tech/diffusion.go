package tech

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Meet counts for every nation how many of its contacts know each technology, and sets its discounts. A
// contact is a neighbour, which owns a land province next to one of the nation, or a partner in a treaty that
// is in force. One that is both counts once.
//
// The discounts are the only thing about the knowledge of others that a nation learns. They change only here,
// once in an economy tick, so that they do not tell at which moment another nation learned something.
func (t *Tech) Meet(w *world.World, e *economy.Economy, treaties *diplomacy.Treaties) {
	contacts := make([][]bool, len(t.nations)) // Both by position in nations.
	for i := range contacts {
		contacts[i] = make([]bool, len(t.nations))
	}
	meet := func(a, b world.NationID) {
		i, first := t.position(a)
		j, second := t.position(b)
		if first && second && i != j {
			contacts[i][j], contacts[j][i] = true, true
		}
	}
	for p := range w.Provinces() {
		if p.Owner == 0 {
			continue
		}
		for _, id := range e.LandNeighbours(p.ID) {
			next, _ := w.Province(id)
			meet(p.Owner, next.Owner)
		}
	}
	for a, b := range treaties.InForce() {
		meet(a, b)
	}
	for i := range t.nations {
		n := &t.nations[i]
		know := make([]int, len(t.rules.techs)) // How many contacts know each technology.
		for j, met := range contacts[i] {
			if met {
				for _, id := range t.nations[j].known {
					know[id]++
				}
			}
		}
		discounts := make([]uint8, len(know))
		for id, count := range know {
			if !n.knows(techID(id)) { //nolint:gosec // At most the number of technologies.
				discounts[id] = uint8(min(count*t.rules.perContact, t.rules.mostDiscount)) //nolint:gosec // At most 100.
			}
		}
		if !slices.Equal(discounts, n.discounts) {
			n.discounts = discounts
			t.revision++
		}
	}
}
