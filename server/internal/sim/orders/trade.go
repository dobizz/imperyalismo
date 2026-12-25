package orders

import (
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The limits of an offer in the content, which package trade checks.
const (
	balanceQuantity = "market_quantity_maximum"
	balancePrice    = "market_price_maximum"
)

const tradePeriod = kernel.Tick(kernel.Economy)

// Traders is what the rules that trade need of the match. An offer goes by the number that its nation knows it
// by.
type Traders interface {
	// Stage says how solvent the nation is.
	Stage(nation world.NationID) economy.Stage
	// Arriving returns what the nation has bought and not yet received, in the order of the assets.
	Arriving(nation world.NationID) []economy.Amount
	// FreeOffers returns how many more offers the nation can open.
	FreeOffers(nation world.NationID) int
	// Offered returns what is left of an open offer of the nation, and whether there is one.
	Offered(nation world.NationID, offer uint64) (kernel.Quantity, bool)
	// Post opens an offer to everyone, like the command of a player, and returns its number.
	Post(nation world.NationID, buy bool, good economy.Asset, quantity kernel.Quantity, price int64) (uint64, kernel.Result, error)
	// Withdraw cancels an offer that is [Traders.Offered], like the command of a player.
	Withdraw(nation world.NationID, offer uint64) error
}

// Trade is the rule "buy up to a quantity of a good at a price or less, while the stock is under a level", or
// "sell up to a quantity at a price or more, while the stock is over a level". It has at most one open offer.
type Trade struct {
	Buy      bool
	Good     economy.Asset
	Quantity kernel.Quantity // The most in one offer, in whole units.
	Price    int64           // In thousandths of a ducat per unit.
	Stock    kernel.Quantity
}

// Kind implements [Rule].
func (r *Trade) Kind() Kind {
	if r.Buy {
		return KindBuy
	}
	return KindSell
}

// Valid implements [Rule]. Nothing can be under a level of 0, so nobody can buy with that.
func (r *Trade) Valid() bool {
	return r.Good != "" && r.Quantity > 0 && r.Quantity%kernel.One == 0 && r.Price > 0 &&
		r.Stock >= 0 && r.Stock <= MaxReserve && (r.Stock > 0 || !r.Buy)
}

// Allowed implements [Rule]. All goods are public, and an offer is open to everyone.
func (r *Trade) Allowed(World, world.NationID) bool { return true }

func (r *Trade) period() kernel.Tick { return tradePeriod }

// evaluate posts an offer for what is missing to the level, or is over it, as far as the stock above the reserves
// reaches. While the offer is open, the rule only looks whether the stock still asks for it.
//
// After it has taken an offer back it pauses, or a stock that moves around the level would make it post and
// cancel in turns every minute.
func (r *Trade) evaluate(w World, t turn, budget Budget) answer {
	rest, open := kernel.Quantity(0), t.entry.Offer != 0
	if open {
		rest, _ = w.Offered(t.nation, t.entry.Offer)
	}
	held := w.Held(t.nation, r.Good)
	units := 0 // Those to trade.
	if r.Buy {
		// Rounded up, so that the stock gets to the level.
		units = int(max(0, r.Stock-held-t.arriving(w, r.Good)+kernel.One-1) / kernel.One)
	} else {
		level := r.Stock
		if open { // Without an offer, the budget says that the reserve is in the way.
			level = max(level, budget.book.Reserve(t.nation, r.Good))
		}
		units = int(max(0, held+rest-level) / kernel.One)
	}
	switch {
	case open && units > 0:
		return answer{outcome: OfferOpen}
	case open:
		return answer{outcome: Withdrawn, act: func() (kernel.Result, error) {
			err := w.Withdraw(t.nation, t.entry.Offer)
			t.entry.Offer = 0
			return kernel.Accepted, err
		}}
	case t.entry.Outcome == Withdrawn && t.tick-t.entry.Since < t.pause:
		return answer{outcome: Withdrawn}
	case units == 0:
		return answer{outcome: NothingToDo}
	}
	each, refused := economy.Amount{Asset: r.Good, Amount: kernel.One}, NotPossible
	if r.Buy {
		switch stage := w.Stage(t.nation); {
		case stage >= economy.Insolvent:
			return answer{outcome: Insolvent}
		case stage != economy.Solvent:
			return answer{outcome: InDebt}
		}
		// Nothing but what the nation owes can still keep it from buying.
		each, refused = economy.Amount{Asset: economy.Money, Amount: kernel.Quantity(r.Price)}, InDebt
	}
	if w.FreeOffers(t.nation) <= 0 {
		return answer{outcome: OfferLimit}
	}
	n, why := budget.times([]economy.Amount{each}, min(units, int(r.Quantity/kernel.One)))
	if n == 0 {
		return answer{outcome: why}
	}
	return answer{
		cost:    []economy.Amount{{Asset: each.Asset, Amount: each.Amount * kernel.Quantity(n)}},
		refused: refused,
		act: func() (kernel.Result, error) {
			offer, result, err := w.Post(t.nation, r.Buy, r.Good, kernel.Quantity(n)*kernel.One, r.Price)
			if err == nil && result == kernel.Accepted {
				t.entry.Offer = offer
			}
			return result, err
		},
	}
}

func (r *Trade) fits(w *world.World) bool {
	set := w.Content()
	_, known := set.Goods.Get(string(r.Good))
	quantity, _ := set.Balance.Get(balanceQuantity)
	price, _ := set.Balance.Get(balancePrice)
	return known && int64(r.Quantity) <= quantity.Value && r.Price <= price.Value
}

// code leaves out Buy, which the kind says.
func (r *Trade) code(c *kernel.Coder) {
	c.Text((*string)(&r.Good))
	kernel.CodeInt(c, &r.Quantity)
	kernel.CodeInt(c, &r.Price)
	kernel.CodeInt(c, &r.Stock)
}
