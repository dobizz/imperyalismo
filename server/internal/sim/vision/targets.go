package vision

import (
	"iter"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Targets iterates over the same units as [Vision.Contacts], with the ID that each has on the server. Only the rules
// of combat may use it, to harm the unit that a nation means. They come in ID order. A unit may have
// died since the last update.
func (v *Vision) Targets(nation world.NationID) iter.Seq2[world.UnitID, world.Contact] {
	return func(yield func(world.UnitID, world.Contact) bool) {
		s := v.sightOf(nation)
		if s == nil {
			return
		}
		for position, serial := range s.serials {
			u := &v.state.units[position]
			if serial != 0 && u.Owner != nation &&
				!yield(u.ID, world.Contact{Number: serial, Owner: u.Owner, Hex: u.Hex}) {
				return
			}
		}
	}
}
