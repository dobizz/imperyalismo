package trade

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This is what the standing orders of a nation may know of its own part of the market.

// Issued returns the newest serial number that a nation has for an offer. Directly after an accepted
// [Market.Post] it is that of the new offer.
func (x *Market) Issued(nation world.NationID) uint64 {
	if at, ok := x.position(nation); ok {
		return x.issued[at]
	}
	return 0
}

// Left returns what is left of an open offer that the nation owns, and whether there is one with the serial
// number.
func (x *Market) Left(nation world.NationID, serial uint64) (kernel.Quantity, bool) {
	i := x.find(nation, serial)
	if i < 0 {
		return 0, false
	}
	return quantity(x.offers[i].units), true
}

// FreeOffers returns how many more offers a nation can open.
func (x *Market) FreeOffers(nation world.NationID) int {
	free := x.rules.perNation
	for i := range x.offers {
		if x.offers[i].nation == nation {
			free--
		}
	}
	return free
}

// Arriving returns all that is on its way to a nation, by good in key order.
func (x *Market) Arriving(nation world.NationID) []economy.Amount {
	var list []economy.Amount
	for i := range x.shipments {
		s := &x.shipments[i]
		if s.buyer != nation {
			continue
		}
		at, ok := slices.BinarySearchFunc(list, s.good, func(a economy.Amount, good economy.Asset) int { return cmp.Compare(a.Asset, good) })
		if !ok {
			list = slices.Insert(list, at, economy.Amount{Asset: s.good})
		}
		list[at].Amount += quantity(s.units)
	}
	return list
}
