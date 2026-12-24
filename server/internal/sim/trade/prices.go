package trade

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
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
