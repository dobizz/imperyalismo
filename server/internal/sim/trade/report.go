package trade

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Report is what a nation may know of the market. It is made for package vision, which decides what players
// get.
type Report struct {
	Offers   []Offer // The nation's own, and those of others that it may take part in now.
	Arrivals []Arrival
	Partners []Partner // Every other nation of the match, in the order of their IDs.
	Prices   []Price   // By good and hour.
	Raids    []Raid    // The latest, oldest first.
}

// Offer describes an open offer for one nation.
type Offer struct {
	// Serial counts the offers that this nation was ever allowed to see.
	Serial   uint64
	Nation   world.NationID
	Side     Side
	Good     economy.Asset
	Quantity kernel.Quantity // What is left.
	Price    int64
	// Partners is set only for the nation's own offers, and empty if everyone may take part.
	Partners []world.NationID
}

// Arrival is what a nation has bought from another and gets at a tick.
type Arrival struct {
	Good     economy.Asset
	Quantity kernel.Quantity
	Seller   world.NationID
	Due      kernel.Tick
}

func (a Arrival) compare(b Arrival) int {
	return cmp.Or(cmp.Compare(a.Due, b.Due), cmp.Compare(a.Good, b.Good), cmp.Compare(a.Seller, b.Seller))
}

// Partner is how trade with another nation stands.
type Partner struct {
	Nation world.NationID
	// Tariff is what the nation takes of what it buys there, and TariffAbroad what the other takes of what it
	// buys here, in percent.
	Tariff, TariffAbroad int64
	// Embargo says that the nation closes its trade with the other, by its own setting or by something else that
	// binds it, and EmbargoAbroad the same of the other.
	Embargo, EmbargoAbroad bool
	// Free is the tick from which the nation can change its embargo, or 0 if it never has.
	Free kernel.Tick
}

// Price is what a good cost in an hour, counting only trades between offers that were open to everyone.
type Price struct {
	Good economy.Asset
	// Start is the tick at which the hour began.
	Start kernel.Tick
	// Average is in thousandths of a ducat per unit, with the tariff, rounded down.
	Average  int64
	Quantity kernel.Quantity
}

// Report returns what a nation may know. It is empty if there is no such nation.
func (x *Market) Report(m Match, nation world.NationID) Report {
	at, ok := x.position(nation)
	if !ok {
		return Report{}
	}
	r := Report{Raids: slices.Clone(x.raids[at])}
	for i := range x.offers {
		o := &x.offers[i]
		seen := Offer{
			Serial: o.serials[at], Nation: o.nation, Side: o.side, Good: o.good, Quantity: quantity(o.units), Price: o.price,
		}
		if o.nation == nation {
			seen.Partners = o.partners
		} else if owner, _ := x.position(o.nation); o.serials[at] == 0 || !x.open(m, at, owner) {
			continue
		}
		r.Offers = append(r.Offers, seen)
	}
	for _, s := range x.shipments {
		if s.buyer != nation {
			continue
		}
		a := Arrival{s.good, quantity(s.units), s.seller, s.due}
		i, found := slices.BinarySearchFunc(r.Arrivals, a, Arrival.compare)
		if found { // It left later, but from a nearer place.
			r.Arrivals[i].Quantity += a.Quantity
		} else {
			r.Arrivals = slices.Insert(r.Arrivals, i, a)
		}
	}
	for i, id := range x.nations {
		if i == at || !x.reaches(m, i, at) {
			continue
		}
		own, theirs := x.policy(at, i), x.policy(i, at)
		r.Partners = append(r.Partners, Partner{
			Nation: id, Tariff: x.tariff(m, at, i), TariffAbroad: x.tariff(m, i, at),
			Embargo: own.closed || m.closed(nation, id), EmbargoAbroad: theirs.closed || m.closed(id, nation), Free: x.free(own),
		})
	}
	for _, p := range x.prices {
		r.Prices = append(r.Prices, Price{
			Good: p.good, Start: kernel.Tick(p.hour) * x.rules.governance, Average: p.value / p.units, Quantity: quantity(p.units),
		})
	}
	return r
}
