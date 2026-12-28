package planner

import (
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	// materialKept is more than a nation starts with, so nobody sells the wood for its first buildings.
	materialKept  = 150 * unit
	offerMinutes  = 6 * 60    // For so long an offer stays before its price is looked at again.
	offerAtLeast  = 10 * unit // A smaller surplus waits.
	hungerMinutes = 240       // For so many the nation buys food.
	// What the nation pays, in percent of what a good is worth. The level says what it asks for.
	bidPercent, hungryPercent = 130, 300
)

func (t *plan) withdraw(o *pb.OwnOffer) {
	t.order(&pb.Command{Intention: &pb.Command_CancelOffer{CancelOffer: &pb.CancelOffer{Offer: o.GetId()}}})
}

// price returns what a good is worth on the market: the average of the hours that are remembered, as long as
// it makes sense.
func (t *plan) price(good string) int64 {
	worth := t.rules.worth[good]
	var paid, sold int64
	for _, p := range t.view.GetMarket().GetPrices() {
		if p.GetGood() == good {
			paid += p.GetPrice() * (p.GetQuantity() / unit)
			sold += p.GetQuantity() / unit
		}
	}
	if sold == 0 {
		return worth
	}
	return min(max(paid/sold, worth/2), worth*3)
}

// trade buys the food and materials that the nation lacks and cannot make soon, and sells what it has too much
// of. Nobody has to answer: nothing else in the plan counts on it.
func (t *plan) trade() {
	market := t.view.GetMarket()
	if len(market.GetPartners()) == 0 {
		return
	}
	open := map[string]*pb.OwnOffer{}
	count := 0
	for _, o := range market.GetOwnOffers() {
		count++
		if !t.keeping() || !t.memory.foreign[o.GetId()] {
			open[o.GetGood()] = o
		}
	}
	under := map[string]int64{} // Cargo on its way.
	for _, c := range market.GetCargo() {
		if t.rules.food[c.GetGood()] {
			under["food"] += c.GetAmount()
		}
		under[c.GetGood()] += c.GetAmount()
	}
	missing := t.eaten*hungerMinutes - t.foodStock() - under["food"]
	starving := t.hungry || t.foodNow < t.eaten && t.foodLasts() < foodAtLeast
	if starving && missing > 0 {
		food := t.cheapestFood()
		t.wanted[food] = missing + under[food] // The offer leaves out what is on its way.
	}
	if t.keeping() {
		t.stopFoodSales(starving)
	} else {
		t.wantLuxuries(under)
	}
	for _, good := range t.rules.goods {
		o := open[good]
		if o != nil && t.keepOffer(o, starving) {
			continue
		}
		if o != nil {
			t.withdraw(o) // What it held is back next minute, and then there may be another.
			continue
		}
		if count >= t.rules.mostOffers {
			return
		}
		if t.keeping() && !t.mayTrade(good, starving) {
			continue
		}
		if t.offer(good, under[good], starving) {
			count++
		}
	}
}

// wantLuxuries adds the luxuries that the artisans of a grown nation should have. It takes any kind, a part of each.
func (t *plan) wantLuxuries(under map[string]int64) {
	_, want := t.artisans()
	_, missing := t.luxuries()
	missing = want*t.rules.level.Luxuries*60/unit*t.rules.artisanWants - missing
	kinds := int64(0)
	for _, good := range t.rules.goods {
		if t.rules.luxury[good] {
			missing -= under[good]
			kinds++
		}
	}
	if missing <= 0 {
		return
	}
	for _, good := range t.rules.goods {
		if t.rules.luxury[good] {
			t.wanted[good] = max(t.wanted[good], missing/kinds+1+under[good])
		}
	}
}

// keepOffer reports whether an open offer is still wanted.
func (t *plan) keepOffer(o *pb.OwnOffer, starving bool) bool {
	if o.GetSide() == pb.OfferSide_OFFER_SIDE_BUY {
		return t.wanted[o.GetGood()] > 0
	}
	if starving && t.rules.food[o.GetGood()] || t.wanted[o.GetGood()] > 0 || t.keeping() && !t.frozen {
		return false
	}
	ask := t.price(o.GetGood()) * t.rules.level.Ask / 100
	old := t.minute-t.memory.posted[o.GetGood()] >= offerMinutes
	return !old || 10*o.GetPrice() >= 8*ask && 10*o.GetPrice() <= 12*ask
}

// offer posts an offer to buy what is missing, or to sell what is left over.
func (t *plan) offer(good string, arriving int64, starving bool) bool {
	o := &pb.PostOffer{Good: good}
	if lack := t.wanted[good] - arriving; lack > 0 {
		if t.rules.luxury[good] && lack < offerAtLeast {
			return false
		}
		percent, left := int64(bidPercent), t.budget.have[money]-t.budget.keep[money]
		if t.rules.food[good] {
			percent, left = hungryPercent, t.money
		}
		if t.debt > 0 || t.frozen && !t.rules.food[good] {
			return false
		}
		o.Side = pb.OfferSide_OFFER_SIDE_BUY
		o.Price = t.price(good) * percent / 100
		o.Quantity = min((lack+unit-1)/unit, left/o.Price) * unit
	} else {
		if starving && t.rules.food[good] {
			return false
		}
		o.Side = pb.OfferSide_OFFER_SIDE_SELL
		o.Price = max(1, t.price(good)*t.rules.level.Ask/100)
		o.Quantity = (t.stock[good] - t.keeps(good)) / unit * unit
		if o.Quantity < offerAtLeast {
			return false
		}
	}
	if o.Quantity <= 0 || !t.order(&pb.Command{Intention: &pb.Command_PostOffer{PostOffer: o}}) {
		return false
	}
	t.memory.posted[good] = t.minute
	return true
}

// keeps returns how much of a good the nation does not sell. Of food it is a share of what all kinds together
// have to last.
func (t *plan) keeps(good string) int64 { return max(t.usuallyKeeps(good), t.reserves[good]) }

func (t *plan) usuallyKeeps(good string) int64 {
	switch {
	case t.rules.material[good]:
		return materialKept
	case t.rules.luxury[good] && t.rules.level.Luxuries > 0 && t.grown():
		return max(t.rules.level.Stock*unit, t.stock[good]) // Its artisans will use them.
	case !t.rules.food[good]:
		return t.rules.level.Stock * unit
	}
	return max(0, t.rules.level.Granary*60*t.eaten-(t.foodStock()-t.stock[good]))
}

func (t *plan) cheapestFood() string {
	foods := slices.DeleteFunc(slices.Clone(t.rules.goods), func(g string) bool { return !t.rules.food[g] })
	return slices.MinFunc(foods, func(a, b string) int { return int(t.price(a) - t.price(b)) })
}
