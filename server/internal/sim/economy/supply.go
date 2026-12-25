package economy

import (
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// SupplyBase says what the armies of its owner can draw from in a province.
type SupplyBase struct {
	// Connected is true for the capital and the provinces that its goods come to the capital from. A nation
	// without its capital, or whose capital is occupied, has one such province: that which its trade goes from,
	// if one is not occupied. An occupied province is never connected.
	Connected bool
	// Port is true if it is connected and has a port that is not blockaded.
	Port bool
}

// SupplyBases returns what armies can draw from in every province, by ID less 1. See "Supply" in
// docs/design/gameplay.md. The provinces of minor nations supply nobody.
func (e *Economy) SupplyBases(w *world.World) []SupplyBase {
	links := e.links(w)
	bases := make([]SupplyBase, len(e.provinces))
	nodes := e.network.nodes
	homeless := map[world.NationID]bool{} // For lookup only.
	for n := range w.Players() {
		homeless[n.ID] = !nodes[n.Capital-1].serves(n.ID)
	}
	for i, at := range nodes {
		connected := links[i] != NoLink && links[i] != Blockaded
		if homeless[at.owner] && !at.occupied {
			connected, homeless[at.owner] = true, false
		}
		bases[i] = SupplyBase{Connected: connected, Port: connected && at.port && !at.blockaded}
	}
	return bases
}

// Ration takes what an army eats from the stock of a nation: any food, as its people do. It takes what there
// is, and reports whether that was all of it. It never takes on credit.
func (e *Economy) Ration(l *Ledger, nation world.NationID, need kernel.Quantity) (bool, error) {
	missing, err := consume(l, NationAccount(nation), e.rules.food, sum{total: need}, MilitaryStock)
	return missing == 0, err
}

// Draw is Ration for one other good that an army uses.
func (e *Economy) Draw(l *Ledger, nation world.NationID, good Asset, need kernel.Quantity) (bool, error) {
	missing, err := consume(l, NationAccount(nation), []Asset{good}, sum{total: need}, MilitaryStock)
	return missing == 0, err
}
