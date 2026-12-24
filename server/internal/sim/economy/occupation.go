package economy

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// An occupied province keeps its owner, people, buildings and queues, but gives its owner nothing: no taxes,
// goods or labour, no new buildings, workers or surveys. It is cut off, and no way leads through it. Its
// administrative load stays, and the owner still pays for its buildings. See "Occupation" in
// docs/design/gameplay.md.

// occupied says for each province, by position, whether it is occupied.
func (e *Economy) occupied(w *world.World) []bool {
	list := make([]bool, len(e.provinces))
	for p := range w.Provinces() {
		list[p.ID-1] = p.Occupier != 0
	}
	return list
}

// serves reports whether the province works for the nation: it owns it, and nobody occupies it.
func (n node) serves(nation world.NationID) bool { return n.owner == nation && !n.occupied }

// homeOf returns the province that stands in for the capital of a nation: the capital if it serves the nation,
// and otherwise the first of its provinces that does, or else the first that it owns. It is 0 for a nation
// without a province.
func homeOf(nodes []node, n world.Nation) world.ProvinceID {
	if nodes[n.Capital-1].serves(n.ID) {
		return n.Capital
	}
	first := slices.IndexFunc(nodes, func(at node) bool { return at.serves(n.ID) })
	if first < 0 {
		first = slices.IndexFunc(nodes, func(at node) bool { return at.owner == n.ID })
	}
	return world.ProvinceID(first + 1) //nolint:gosec // At most the number of provinces.
}

// Fortified reports whether a fort stands in a province.
func (e *Economy) Fortified(id world.ProvinceID) bool {
	p := e.province(id)
	return p != nil && slices.ContainsFunc(p.buildings, func(b building) bool { return e.rules.buildings[b.kind].fort })
}
