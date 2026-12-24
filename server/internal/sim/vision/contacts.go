package vision

import (
	"iter"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Contacts iterates over the units of others that a nation sees as of the last update. The order means
// nothing to the nation, so a rule must not depend on it.
func (v *Vision) Contacts(nation world.NationID) iter.Seq[world.Contact] {
	return func(yield func(world.Contact) bool) {
		s := v.sightOf(nation)
		if s == nil {
			return
		}
		for position, serial := range s.serials {
			u := &v.state.units[position]
			if serial != 0 && u.Owner != nation && !yield(world.Contact{Number: serial, Owner: u.Owner, Hex: u.Hex}) {
				return
			}
		}
	}
}

// Contact returns the unit of another nation that a nation means by an ID from its view, and whether there
// is one. An own unit gives the same answer as one that is out of sight or does not exist: see [Vision.Unit].
func (v *Vision) Contact(nation world.NationID, id uint64) (world.Contact, bool) {
	position, ok := v.position(nation, id)
	if !ok || v.state.units[position].Owner == nation {
		return world.Contact{}, false
	}
	u := &v.state.units[position]
	return world.Contact{Number: v.nations[nation].serials[position], Owner: u.Owner, Hex: u.Hex}, true
}
