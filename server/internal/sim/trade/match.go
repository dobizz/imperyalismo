package trade

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// bid is an offer while its good is matched.
type bid struct {
	*offer
	at int // The position of its nation.
}

// pairing is an offer to buy and one to sell that can trade with each other.
type pairing struct {
	buy, sell int // Places in the lists of bids.
	// landed is the least price at which the seller gets its limit after the tariff.
	landed   int64
	relation int64
	// older and newer are the periods of the two offers.
	older, newer int64
	units        int64 // What they trade.
	next         int64 // Scratch space of share.
}

// rank puts better pairings of the same buying price first. Those that are equal share.
func (p *pairing) rank(q *pairing) int {
	return cmp.Or(
		cmp.Compare(p.landed, q.landed), cmp.Compare(q.relation, p.relation),
		cmp.Compare(p.older, q.older), cmp.Compare(p.newer, q.newer),
	)
}

// terms is what counts between the nations at two positions in one economy tick.
type terms struct {
	open     bool
	relation int64
	tariff   int64 // That of the first nation on what it buys from the second.
}

// session is one run of the matching.
type session struct {
	*Market
	m     Match
	tick  kernel.Tick
	homes []world.ProvinceID
	// between holds the terms by position, like Market.policies.
	between []terms
	// loading has the place in Market.shipments of each shipment that leaves now, for lookup only.
	loading map[lane]int
	// tariffs holds what each nation has collected, by position.
	tariffs []kernel.Quantity
	// worth is the market price of the good that is matched, before anybody trades it in this tick.
	worth int64
}

// match trades every good. The highest offer to buy comes first, and takes the lowest price that includes
// the tariff, then the better relation, then the older offer. Offers that are equal in all of these share.
//
// Nothing here may depend on the order or the IDs of the offers, which say who came first within a minute.
func (x *Market) match(m Match, homes []world.ProvinceID, tick kernel.Tick) error {
	if len(x.offers) < 2 {
		return nil
	}
	s := session{Market: x, m: m, tick: tick, homes: homes, loading: map[lane]int{}, tariffs: make([]kernel.Quantity, len(x.nations))}
	for a := range x.nations {
		for b := range x.nations {
			t := terms{open: x.open(m, a, b)}
			if t.open {
				t.relation, _ = m.Relations.Relation(x.nations[a], x.nations[b])
				t.tariff = x.tariff(m, a, b)
			}
			s.between = append(s.between, t)
		}
	}
	bids := make([]bid, 0, len(x.offers))
	for i := range x.offers {
		at, _ := x.position(x.offers[i].nation)
		bids = append(bids, bid{&x.offers[i], at})
	}
	slices.SortFunc(bids, s.compare)
	for len(bids) > 0 {
		end := slices.IndexFunc(bids, func(b bid) bool { return b.good != bids[0].good })
		if end < 0 {
			end = len(bids)
		}
		firstBuy := slices.IndexFunc(bids[:end], func(b bid) bool { return b.side == Buy })
		if firstBuy > 0 {
			if err := s.matchGood(bids[firstBuy:end], bids[:firstBuy]); err != nil {
				return err
			}
		}
		bids = bids[end:]
	}
	x.keep(slices.DeleteFunc(x.offers, func(o offer) bool { return o.units == 0 }))
	return s.reward()
}

// reward gives nations what their technologies add to the tariffs that they have just collected. This is new
// money, and the nations choose the prices that tariffs come from: two of them could sell the same goods to
// each other again and again at any price. So the income of the nation, which trade does not change, limits it.
func (s *session) reward() error {
	if s.m.TariffIncome == nil {
		return nil
	}
	minutes := int64(s.rules.governance / s.rules.economyTick) // Income is per hour.
	for at, collected := range s.tariffs {
		id := s.nations[at]
		extra := s.m.TariffIncome(id) - 100
		if collected == 0 || extra <= 0 {
			continue
		}
		bonus, err := collected.Scale(extra, 100)
		if err != nil {
			return err
		}
		limit, err := s.m.Economy.Finances(s.m.Ledger, id).Income.Scale(extra, 100*minutes)
		if err != nil {
			return err
		}
		if limit, err = limit.Scale(s.rules.mostBonus, 100); err != nil {
			return err
		}
		if bonus = min(bonus, limit); bonus <= 0 {
			continue
		}
		if err := s.m.Ledger.Move(economy.Transfer{
			From: economy.Outside, To: economy.NationAccount(id), Asset: economy.Money, Amount: bonus, Reason: economy.Taxation,
		}); err != nil {
			return err
		}
	}
	return nil
}

// compare orders offers by good, side and falling price. Then it decides who gets the units that cannot be
// shared: the larger offer, and then the nation whose turn it is, which is another one in every economy tick.
// Offers that are still equal belong to one nation and differ in nothing but their partners.
func (s *session) compare(a, b bid) int {
	turn := func(b bid) int { return (b.at + int(s.rules.period(s.tick)%int64(len(s.nations)))) % len(s.nations) }
	return cmp.Or(
		cmp.Compare(a.good, b.good), cmp.Compare(a.side, b.side), cmp.Compare(b.price, a.price),
		cmp.Compare(b.units, a.units), cmp.Compare(turn(a), turn(b)),
		cmp.Compare(a.period, b.period), slices.Compare(a.partners, b.partners),
	)
}

// matchGood matches the offers to buy and to sell one good, both in the order of compare.
func (s *session) matchGood(buys, sells []bid) error {
	var pairs []pairing
	s.worth = s.Worth(sells[0].good)
	cheapest := sells[len(sells)-1].price
	for start := 0; start < len(buys) && buys[start].price >= cheapest; {
		end := start
		pairs = pairs[:0]
		for ; end < len(buys) && buys[end].price == buys[start].price; end++ {
			pairs = s.appendPairs(pairs, buys, sells, end)
		}
		slices.SortFunc(pairs, func(p, q pairing) int {
			return cmp.Or(p.rank(&q), cmp.Compare(p.buy, q.buy), cmp.Compare(p.sell, q.sell))
		})
		for rest := pairs; len(rest) > 0; {
			equal := slices.IndexFunc(rest, func(p pairing) bool { return p.rank(&rest[0]) != 0 })
			if equal < 0 {
				equal = len(rest)
			}
			if err := s.trade(buys, sells, rest[:equal]); err != nil {
				return err
			}
			rest = rest[equal:]
		}
		start = end
	}
	return nil
}

// appendPairs appends the pairings of one offer to buy.
func (s *session) appendPairs(pairs []pairing, buys, sells []bid, i int) []pairing {
	buy := buys[i]
	for j, sell := range sells {
		t := &s.between[buy.at*len(s.nations)+sell.at]
		if !t.open || sell.units == 0 || sell.price > buy.price {
			continue
		}
		landed := (sell.price*100 + 99 - t.tariff) / (100 - t.tariff) // Rounded up, for the seller.
		if landed > buy.price || !buy.admits(sell.nation) || !sell.admits(buy.nation) ||
			buy.serials[sell.at] == 0 || sell.serials[buy.at] == 0 {
			continue
		}
		pairs = append(pairs, pairing{
			buy: i, sell: j, landed: landed, relation: t.relation,
			older: min(buy.period, sell.period), newer: max(buy.period, sell.period),
		})
	}
	return pairs
}

// trade shares what there is among pairings of the same rank, and settles them.
func (s *session) trade(buys, sells []bid, pairs []pairing) error {
	share(buys, sells, pairs)
	for i := range pairs {
		if p := &pairs[i]; p.units > 0 {
			if err := s.settle(buys[p.buy], sells[p.sell], p); err != nil {
				return err
			}
		}
	}
	return nil
}

// share divides units among pairings of the same rank until none has both an offer to buy and one to sell
// left, and takes them off the offers.
//
// In each round a pairing gets the product of the two quantities divided by all that the one of them could
// get, or the other, whichever is more. If everybody can trade with everybody, each offer on the longer side
// thereby gets its part in proportion to its quantity, and the shorter side is served in full. Parts are
// rounded down. When all are less than a unit, each pairing gets one unit in turn while there are any.
func share(buys, sells []bid, pairs []pairing) {
	supply, demand := make([]int64, len(buys)), make([]int64, len(sells)) // What each could get.
	take := func(p *pairing, units int64) {
		p.units += units
		buys[p.buy].units -= units
		sells[p.sell].units -= units
	}
	for {
		clear(supply)
		clear(demand)
		for _, p := range pairs {
			if buys[p.buy].units > 0 && sells[p.sell].units > 0 {
				supply[p.buy] += sells[p.sell].units
				demand[p.sell] += buys[p.buy].units
			}
		}
		moved := false
		for i := range pairs {
			p := &pairs[i]
			// The product is at most the square of boundUnits.
			p.next = buys[p.buy].units * sells[p.sell].units
			if p.next > 0 {
				p.next /= max(supply[p.buy], demand[p.sell])
			}
			moved = moved || p.next > 0
		}
		for i := range pairs {
			take(&pairs[i], pairs[i].next)
		}
		if moved {
			continue
		}
		for i := range pairs {
			if p := &pairs[i]; buys[p.buy].units > 0 && sells[p.sell].units > 0 {
				take(p, 1)
				moved = true
			}
		}
		if !moved {
			return
		}
	}
}

// settle moves the goods and the money of one trade. The price is halfway between the limit of the buyer and
// that of the seller with the tariff, rounded down. The tariff is rounded down too, so the seller never gets
// less than its limit.
func (s *session) settle(buy, sell bid, p *pairing) error {
	price := (buy.price + p.landed) / 2
	gross := kernel.Quantity(p.units * price)
	tariff := gross * kernel.Quantity(s.between[buy.at*len(s.nations)+sell.at].tariff) / 100
	importer := economy.NationAccount(buy.nation)
	cargo, err := s.load(buy, sell, p.units)
	if err != nil {
		return err
	}
	s.tariffs[buy.at] += tariff // A nation has at most boundOffers offers, so the sum fits.
	transfers := []economy.Transfer{
		{From: sell.account(), To: cargo, Asset: sell.good, Amount: quantity(p.units), Reason: economy.Shipment},
		{From: buy.account(), To: economy.NationAccount(sell.nation), Asset: economy.Money, Amount: gross - tariff, Reason: economy.Trade},
	}
	for _, t := range []economy.Transfer{
		{From: buy.account(), To: importer, Amount: tariff, Reason: economy.Tariff},
		{From: buy.account(), To: importer, Amount: kernel.Quantity(p.units * (buy.price - price)), Reason: economy.Release},
	} {
		if t.Asset = economy.Money; t.Amount > 0 {
			transfers = append(transfers, t)
		}
	}
	if len(buy.partners)+len(sell.partners) == 0 {
		s.note(sell.good, s.rules.hour(s.tick), p.units, int64(gross))
	}
	if s.m.Traded != nil {
		s.m.Traded(buy.nation, sell.nation, gross)
	}
	units := kernel.Quantity(p.units) * kernel.One
	s.deals = append(s.deals, Deal{buy.nation, true, sell.good, units}, Deal{sell.nation, false, sell.good, units})
	s.sales = append(s.sales, Sale{buy.nation, sell.nation, gross - tariff, kernel.Quantity(p.units * s.worth)})
	s.revision++
	return s.m.Ledger.Move(transfers...)
}
