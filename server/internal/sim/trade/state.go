package trade

import (
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// State implements [kernel.Stateful]. Read into a market from [New] for the same world, and call
// [Market.Validate] afterwards.
func (x *Market) State(c *kernel.Coder) {
	nation := func(c *kernel.Coder, id *world.NationID) { kernel.CodeInt(c, id) }
	for i := range x.nations {
		id := x.nations[i]
		if nation(c, &id); id != x.nations[i] {
			c.Fail("the market has nation %d in place of %d", id, x.nations[i])
		}
	}
	kernel.CodeInt(c, &x.lastOffer)
	kernel.CodeList(c, &x.offers, func(c *kernel.Coder, o *offer) {
		kernel.CodeInt(c, &o.id)
		nation(c, &o.nation)
		kernel.CodeInt(c, &o.side)
		c.Text((*string)(&o.good))
		kernel.CodeInt(c, &o.units)
		kernel.CodeInt(c, &o.price)
		kernel.CodeInt(c, &o.period)
		kernel.CodeList(c, &o.partners, nation)
		kernel.CodeList(c, &o.serials, func(c *kernel.Coder, n *uint64) { kernel.CodeInt(c, n) })
	})
	for i := range x.issued {
		kernel.CodeInt(c, &x.issued[i])
	}
	for i := range x.policies {
		p := &x.policies[i]
		c.Bool(&p.set)
		kernel.CodeInt(c, &p.tariff)
		c.Bool(&p.closed)
		kernel.CodeInt(c, &p.changed)
	}
	kernel.CodeInt(c, &x.lastShipment)
	kernel.CodeList(c, &x.shipments, func(c *kernel.Coder, s *shipment) {
		kernel.CodeInt(c, &s.id)
		nation(c, &s.seller)
		nation(c, &s.buyer)
		c.Text((*string)(&s.good))
		kernel.CodeInt(c, &s.units)
		kernel.CodeInt(c, &s.from)
		kernel.CodeInt(c, &s.to)
		kernel.CodeInt(c, &s.departed)
		kernel.CodeInt(c, &s.due)
	})
	kernel.CodeList(c, &x.prices, func(c *kernel.Coder, r *record) {
		c.Text((*string)(&r.good))
		kernel.CodeInt(c, &r.hour)
		kernel.CodeInt(c, &r.units)
		kernel.CodeInt(c, &r.value)
	})
}

// Validate checks everything that the rules rely on, for a market that was read. The error wraps ErrState.
func (x *Market) Validate(w *world.World, l *economy.Ledger) error {
	if x.lastOffer > lastEscrow {
		return fmt.Errorf("%w: the last offer is out of range", ErrState)
	}
	for _, check := range []func() error{
		x.validateOffers, x.validatePolicies, func() error { return x.validateShipments(w) }, x.validatePrices, x.validateRaids,
	} {
		if err := check(); err != nil {
			return fmt.Errorf("%w: %w", ErrState, err)
		}
	}
	return x.Check(l)
}

func (x *Market) known(good economy.Asset) bool {
	_, ok := slices.BinarySearch(x.rules.goods, good)
	return ok
}

func (x *Market) validateOffers() error {
	open := make([]int, len(x.nations))
	last := make([]uint64, len(x.nations)) // Serial numbers rise with the IDs.
	previous := uint32(0)
	for i := range x.offers {
		o := &x.offers[i]
		at, ok := x.position(o.nation)
		if !ok || o.id <= previous || o.id > x.lastOffer {
			return errors.New("an offer of nobody, or out of order")
		}
		previous = o.id
		if open[at]++; open[at] > x.rules.perNation {
			return errors.New("a nation has too many offers")
		}
		// The units are bounded first, so that their quantity cannot overflow.
		if o.units < 1 || o.units > x.rules.mostUnits || o.period < 0 ||
			!x.rules.sensible(&Terms{Side: o.side, Good: o.good, Quantity: quantity(o.units), Price: o.price}) {
			return errors.New("an offer that makes no sense")
		}
		for j, id := range o.partners {
			if _, ok := x.position(id); !ok || id == o.nation || j > 0 && o.partners[j-1] >= id {
				return errors.New("an offer has a wrong partner")
			}
		}
		if len(o.serials) != len(x.nations) {
			return errors.New("an offer lacks numbers")
		}
		for j, serial := range o.serials {
			sees := j == at || o.admits(x.nations[j])
			// One of a minor nation has none for those that did not know it.
			if serial != 0 && !sees || serial == 0 && sees && (!x.minor[at] || j == at) || serial != 0 && (serial <= last[j] || serial > x.issued[j]) {
				return errors.New("an offer has a wrong number")
			}
			last[j] = max(last[j], serial)
		}
	}
	return nil
}

func (x *Market) validatePolicies() error {
	for i, p := range x.policies {
		itself := i/len(x.nations) == i%len(x.nations)
		if itself && p != (policy{}) || int64(p.tariff) > x.rules.mostTariff || !p.set && p.tariff != 0 ||
			p.changed < 0 || p.closed && p.changed == 0 {
			return errors.New("a tariff or an embargo that is not possible")
		}
	}
	return nil
}

func (x *Market) validateShipments(w *world.World) error {
	previous := uint32(0)
	for _, s := range x.shipments {
		if s.id <= previous || s.id > x.lastShipment {
			return errors.New("shipments are out of order")
		}
		previous = s.id
		if _, _, ok := x.pair(s.seller, s.buyer); !ok || !x.known(s.good) {
			return errors.New("a shipment of nobody or of nothing")
		}
		// All offers of a nation together are the most that can go on one shipment.
		if s.units < 1 || s.units > x.rules.mostUnits*int64(x.rules.perNation) {
			return errors.New("a shipment of an impossible size")
		}
		for _, id := range []world.ProvinceID{s.from, s.to} {
			if p, ok := w.Province(id); !ok || p.Sea {
				return errors.New("a shipment without a way")
			}
		}
		if s.departed < 0 || s.due-s.departed != x.travel(w, s.from, s.to) {
			return errors.New("a shipment at the wrong time")
		}
	}
	return nil
}

func (x *Market) validatePrices() error {
	for i, r := range x.prices {
		if !x.known(r.good) || r.hour < 0 || r.units < 1 || r.value < 0 || i > 0 && x.prices[i-1].compare(r) >= 0 {
			return errors.New("a price that is not possible")
		}
	}
	return nil
}

// Check proves that the account of every offer and shipment holds exactly what it should, and that there is
// no other escrow of an offer and no other cargo. The error wraps ErrState.
func (x *Market) Check(l *economy.Ledger) error {
	offers, shipments := x.offers, x.shipments
	for _, a := range l.Accounts() {
		var asset economy.Asset
		var amount kernel.Quantity
		switch {
		case a.Kind() == economy.KindEscrow && a.ID() <= lastEscrow:
			if len(offers) == 0 || offers[0].account() != a {
				return fmt.Errorf("%w: an escrow and an offer do not belong together", ErrState)
			}
			asset, amount = offers[0].held()
			offers = offers[1:]
		case a.Kind() == economy.KindCargo:
			if len(shipments) == 0 || shipments[0].account() != a {
				return fmt.Errorf("%w: a cargo and a shipment do not belong together", ErrState)
			}
			asset, amount = shipments[0].good, quantity(shipments[0].units)
			shipments = shipments[1:]
		default:
			continue
		}
		for held, q := range l.Balances(a) {
			if held != asset || q != amount {
				return fmt.Errorf("%w: an account of the market holds the wrong amount", ErrState)
			}
		}
	}
	if len(offers)+len(shipments) > 0 {
		return fmt.Errorf("%w: an offer or a shipment that nothing covers", ErrState)
	}
	return nil
}
