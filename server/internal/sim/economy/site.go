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
func (e *Economy) findSite(
	w *world.World, owner world.NationID, id world.ProvinceID, kind uint16, choice uint8,
) (world.DepositID, bool) {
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
		if w.Tile(d.Hex).Province == id && e.provinces[id-1].free(owner, d, o) {
			return d.ID, true
		}
	}
	return 0, false
}

// free reports whether a deposit in the province has room for a building that extracts what the option says.
// Players learn the answer, so it must not depend on anything that the nation does not know: a hidden deposit
// that it has not found is treated like none.
func (p *province) free(nation world.NationID, d world.Deposit, o *option) bool {
	return (!d.Hidden || p.surveyed(nation)) && Asset(d.Good) == o.outputs[0].asset && !p.uses(d.ID)
}

// uses reports whether a building stands on the deposit or is going to.
func (p *province) uses(d world.DepositID) bool {
	return slices.ContainsFunc(p.buildings, func(b building) bool { return b.deposit == d }) ||
		slices.ContainsFunc(p.queue, func(w work) bool { return w.building.deposit == d })
}

// Yields returns the goods that the land of a province suits, as everybody who sees the land knows it: what needs no
// deposit, and the visible deposits. Hidden ones are left out, whoever has found them.
func (e *Economy) Yields(w *world.World, id world.ProvinceID) []Asset {
	p := e.province(id)
	if p == nil {
		return nil
	}
	seen := map[Asset]bool{} // For lookup only.
	for d := range w.Deposits() {
		if !d.Hidden && w.Tile(d.Hex).Province == id {
			seen[Asset(d.Good)] = true
		}
	}
	var list []Asset
	for i := range e.rules.buildings {
		rule := &e.rules.buildings[i]
		for _, o := range rule.options {
			if !rule.extracts {
				continue
			}
			good := o.outputs[0].asset
			if (o.deposit && seen[good] || !o.deposit && e.rules.suits(int(id)-1, rule)) && !slices.Contains(list, good) {
				list = append(list, good)
			}
		}
	}
	slices.Sort(list)
	return list
}
