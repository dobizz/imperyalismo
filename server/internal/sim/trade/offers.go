package trade

import (
	"errors"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Side says what an offer is.
type Side uint8

// The sides. Saved offers hold these numbers.
const (
	// Sell offers goods for money.
	Sell Side = iota + 1
	// Buy offers money for goods.
	Buy
)

func (s Side) valid() bool { return s == Sell || s == Buy }

// offer is an open offer. Its escrow account holds exactly its units, or its units times its price.
type offer struct {
	id     uint32 // Across the match, so it is secret. The escrow account is made from it.
	nation world.NationID
	side   Side
	good   economy.Asset
	units  int64 // What is left of it, in whole units.
	price  int64 // The limit, in thousandths of a ducat per unit.
	// period is the economy tick that saw it first. Those with the same one are equally old.
	period int64
	// partners are the only nations that may take part, in ascending order. If there are none, all may.
	partners []world.NationID
	// serials has the number of the offer for each nation that may see it, by position, and 0 for others. Each
	// nation counts only the offers that it may see, so its number says nothing about others. An offer of a minor
	// nation has 0 for whoever did not know that nation then, and never reaches them.
	serials []uint64
}

func (o *offer) account() economy.Account { return economy.EscrowAccount(o.id) }

// admits reports whether a nation may take part.
func (o *offer) admits(id world.NationID) bool {
	if len(o.partners) == 0 {
		return id != o.nation
	}
	_, ok := slices.BinarySearch(o.partners, id)
	return ok
}

// held returns what the escrow account holds.
func (o *offer) held() (economy.Asset, kernel.Quantity) {
	if o.side == Sell {
		return o.good, quantity(o.units)
	}
	return economy.Money, kernel.Quantity(o.units * o.price)
}

func quantity(units int64) kernel.Quantity { return kernel.Quantity(units) * kernel.One }

// Terms is what a nation offers.
type Terms struct {
	Side Side
	Good economy.Asset
	// Quantity must be of whole units, so that no price has to be rounded.
	Quantity kernel.Quantity
	// Price is the limit in thousandths of a ducat per unit: the least that a seller gets after the tariff, or
	// the most that a buyer pays with it.
	Price int64
	// Partners are the only nations that may take part. If there are none, all may. They must be in the match
	// and not the nation itself.
	Partners []world.NationID
}

func (r *rules) sensible(t *Terms) bool {
	_, known := slices.BinarySearch(r.goods, t.Good)
	return known && t.Side.valid() && t.Quantity > 0 && t.Quantity%kernel.One == 0 &&
		int64(t.Quantity/kernel.One) <= r.mostUnits && t.Price > 0 && t.Price <= r.mostPrice
}

// Post opens an offer and sets aside what the nation gives. The result is Malformed for terms that make no
// sense with this content, InvalidTarget for a partner that is not in the match or is the nation itself, and
// NotAble if the nation lacks what it offers, has too many offers, is out of the game or, for an offer to
// buy, has a debt or is in default on a loan.
func (x *Market) Post(m Match, tick kernel.Tick, nation world.NationID, t Terms) (kernel.Result, error) {
	if !x.rules.sensible(&t) {
		return kernel.Malformed, nil
	}
	partners := slices.Clone(t.Partners)
	slices.Sort(partners)
	partners = slices.Compact(partners)
	for _, id := range partners {
		if _, ok := x.position(id); !ok || id == nation {
			return kernel.InvalidTarget, nil
		}
	}
	at, _ := x.position(nation)
	open := 0
	for i := range x.offers {
		if x.offers[i].nation == nation {
			open++
		}
	}
	if open >= x.rules.perNation || x.lastOffer >= lastEscrow || x.homes(m)[at] == 0 ||
		t.Side == Buy && (m.Economy.Finances(m.Ledger, nation).Stage != economy.Solvent || m.inDefault(nation)) {
		return kernel.NotAble, nil
	}
	o := offer{
		id: x.lastOffer + 1, nation: nation, side: t.Side, good: t.Good, units: int64(t.Quantity / kernel.One), price: t.Price,
		period: x.rules.period(tick), partners: partners, serials: make([]uint64, len(x.nations)),
	}
	asset, amount := o.held()
	err := m.Ledger.Move(economy.Transfer{
		From: economy.NationAccount(nation), To: o.account(), Asset: asset, Amount: amount, Reason: economy.Escrow,
	})
	if errors.Is(err, economy.ErrInsufficient) {
		return kernel.NotAble, nil
	}
	if err != nil {
		return 0, err
	}
	for i, id := range x.nations {
		if id == nation || o.admits(id) && x.reaches(m, at, i) {
			x.issued[i]++
			o.serials[i] = x.issued[i]
		}
	}
	x.lastOffer = o.id
	x.offers = append(x.offers, o)
	x.revision++
	return kernel.Accepted, nil
}

// reaches reports whether a new offer of the nation at a position reaches that at another. Minor nations trade only
// with nations that have a seat and know them.
func (x *Market) reaches(m Match, from, to int) bool {
	return !x.minor[from] || !x.minor[to] && (m.Met == nil || m.Met(x.nations[to], x.nations[from]))
}

// find returns the place of the offer of a nation that the nation knows by a serial number, or -1.
func (x *Market) find(nation world.NationID, serial uint64) int {
	at, ok := x.position(nation)
	if !ok || serial == 0 {
		return -1
	}
	return slices.IndexFunc(x.offers, func(o offer) bool { return o.nation == nation && o.serials[at] == serial })
}

// Owns reports whether a nation has an open offer with a serial number from its [Report]. The answer is the
// same for an offer that is gone, that never was, and that belongs to another nation.
func (x *Market) Owns(nation world.NationID, serial uint64) bool { return x.find(nation, serial) >= 0 }

// Cancel takes back an offer that the nation owns, with all that is left of it.
func (x *Market) Cancel(l *economy.Ledger, nation world.NationID, serial uint64) (kernel.Result, error) {
	i := x.find(nation, serial)
	if i < 0 {
		return kernel.InvalidTarget, nil
	}
	if err := x.offers[i].release(l); err != nil {
		return 0, err
	}
	x.offers = slices.Delete(x.offers, i, i+1)
	x.revision++
	return kernel.Accepted, nil
}

// CancelAll takes back every offer of a nation.
func (x *Market) CancelAll(l *economy.Ledger, nation world.NationID) error {
	kept := x.offers[:0]
	for i := range x.offers {
		o := x.offers[i]
		if o.nation != nation {
			kept = append(kept, o)
			continue
		}
		if err := o.release(l); err != nil {
			return err
		}
		x.revision++
	}
	x.keep(kept)
	return nil
}

func (m *Match) inDefault(nation world.NationID) bool {
	return m.InDefault != nil && m.InDefault(nation)
}

// release gives back what is set aside.
func (o *offer) release(l *economy.Ledger) error {
	asset, amount := o.held()
	return l.Move(economy.Transfer{
		From: o.account(), To: economy.NationAccount(o.nation), Asset: asset, Amount: amount, Reason: economy.Release,
	})
}

// withdraw cancels the offers to buy of nations that are insolvent or in default on a loan, so that their money
// goes to their debts,
// and every offer of a nation that is out of the game.
func (x *Market) withdraw(m Match, homes []world.ProvinceID) error {
	kept := x.offers[:0]
	for i := range x.offers {
		o := x.offers[i]
		at, _ := x.position(o.nation)
		if homes[at] != 0 && (o.side == Sell ||
			m.Economy.Finances(m.Ledger, o.nation).Stage < economy.Insolvent && !m.inDefault(o.nation)) {
			kept = append(kept, o)
			continue
		}
		if err := o.release(m.Ledger); err != nil {
			return err
		}
		x.revision++
	}
	x.keep(kept)
	return nil
}

// keep replaces the offers by some of them, which are at the front of the same memory.
func (x *Market) keep(kept []offer) {
	clear(x.offers[len(kept):])
	x.offers = kept
}
