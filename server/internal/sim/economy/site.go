package economy

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// findSite returns the deposit that a building would stand on, or 0 if it needs none, and whether the
// province has a place for it. It does not look at the building slots.
//
// A good without deposits, such as grain, can be extracted on any land that suits the building, and as
// often as there are slots. Where no land suits it, a deposit from the start guarantee serves as a place on
// any terrain. Each deposit has room for one building.
func (e *Economy) findSite(w *world.World, id world.ProvinceID, kind uint16, choice uint8) (world.DepositID, bool) {
	rule := &e.rules.buildings[kind]
	suits := e.rules.suits(int(id)-1, rule)
	if !rule.extracts {
		return 0, suits
	}
	o := &rule.options[choice]
	if suits && !o.deposit {
		return 0, true
	}
	for d := range w.Deposits() {
		if Asset(d.Good) != o.outputs[0].asset || w.Tile(d.Hex).Province != id || e.provinces[id-1].uses(d.ID) {
			continue
		}
		// Nobody has prospected yet, so a hidden deposit is treated like none. Task P4-04 asks here whether
		// the nation knows of it.
		if !d.Hidden {
			return d.ID, true
		}
	}
	return 0, false
}

// uses reports whether a building stands on the deposit or is going to.
func (p *province) uses(d world.DepositID) bool {
	return slices.ContainsFunc(p.buildings, func(b building) bool { return b.deposit == d }) ||
		slices.ContainsFunc(p.queue, func(w work) bool { return w.building.deposit == d })
}
