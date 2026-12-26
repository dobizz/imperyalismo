package trade

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// record adds up the trades of a good in an hour between offers that were open to everyone.
type record struct {
	good  economy.Asset
	hour  int64
	units int64
	// value is what the buyers paid, in thousandths of a ducat. A nation has at most boundOffers offers, so an
	// hour of trades fits even if all of them are as large as they can be.
	value int64
}

func (r record) compare(s record) int {
	return cmp.Or(cmp.Compare(r.good, s.good), cmp.Compare(r.hour, s.hour))
}

// note adds a trade.
func (x *Market) note(good economy.Asset, hour, units, value int64) {
	r := record{good: good, hour: hour}
	i, ok := slices.BinarySearchFunc(x.prices, r, record.compare)
	if !ok {
		x.prices = slices.Insert(x.prices, i, r)
	}
	x.prices[i].units += units
	x.prices[i].value += value
}

// forget drops the prices that are too old.
func (x *Market) forget(tick kernel.Tick) {
	before := len(x.prices)
	oldest := x.rules.hour(tick) - x.rules.history + 1
	x.prices = slices.DeleteFunc(x.prices, func(r record) bool { return r.hour < oldest })
	if len(x.prices) != before {
		x.revision++
	}
}

// Reference returns the price of a unit of a good that the content names, in thousandths of a ducat, whatever anybody pays
// for it on the market. It is 0 for what is not a good.
func (x *Market) Reference(good economy.Asset) int64 {
	at, ok := slices.BinarySearch(x.rules.goods, good)
	if !ok {
		return 0
	}
	return x.rules.references[at]
}

// SetAside calls visit with what nations have in their open offers, and with the cargo that is on its way to them. The
// seller has been paid for that already.
func (x *Market) SetAside(visit func(world.NationID, economy.Asset, kernel.Quantity)) {
	for i := range x.offers {
		asset, amount := x.offers[i].held()
		visit(x.offers[i].nation, asset, amount)
	}
	for _, s := range x.shipments {
		visit(s.buyer, s.good, quantity(s.units))
	}
}

// Worth returns what a unit of a good brings in a liquidation, in thousandths of a ducat: the average price of the last
// hour in which anybody traded it openly, or the reference price of the content if nobody has for as long as prices are
// remembered. A market price above the limit counts as the limit, because two nations can agree on any price.
func (x *Market) Worth(good economy.Asset) int64 {
	at, ok := slices.BinarySearch(x.rules.goods, good)
	if !ok {
		return 0
	}
	reference := x.rules.references[at]
	next, _ := slices.BinarySearchFunc(x.prices, good, func(r record, good economy.Asset) int {
		return cmp.Or(cmp.Compare(r.good, good), -1) // After all records of the good.
	})
	if next == 0 || x.prices[next-1].good != good {
		return reference
	}
	last := x.prices[next-1]
	return min(last.value/last.units, reference*x.rules.mostWorth/100)
}
