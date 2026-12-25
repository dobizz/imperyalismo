package vision

import (
	"iter"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Supplies says how short of supply units are.
type Supplies interface {
	// SupplyStages iterates over the units that are not supplied or lack another good than food, in the order of their
	// IDs.
	SupplyStages() iter.Seq[world.Supply]
}

// readSupply notes the supply stage of each unit that is not supplied, and which lack other goods. The units come from
// [observe] and are in the order of their IDs.
func (v *Vision) readSupply(units []source) {
	if v.books.Supplies == nil {
		return
	}
	i := 0
	for x := range v.books.Supplies.SupplyStages() {
		for i < len(units) && units[i].ID < x.Unit {
			i++
		}
		if i < len(units) && units[i].ID == x.Unit {
			units[i].supply, units[i].dry = x.Stage, x.Dry
		}
	}
}
