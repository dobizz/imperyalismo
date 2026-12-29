package trade

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

var (
	// ErrBalance reports balance numbers that are missing or make no sense.
	ErrBalance = errors.New("invalid trade balance")
	// ErrState reports a market that breaks its own rules, such as an offer that nothing covers.
	ErrState = errors.New("invalid market state")
	// ErrShipment reports a shipment that does not exist, or a captor that is not in the match.
	ErrShipment = errors.New("no such shipment")
)

// Match is the rest of the match, as far as the market needs it.
type Match struct {
	World     *world.World
	Ledger    *economy.Ledger
	Economy   *economy.Economy
	Relations *diplomacy.Relations

	// The rest are rules of other parts, and nil means that there is none. If the answer of one changes, its
	// part must call [Market.Touch], so that players see it.

	// Agreement reports whether two nations have a trade agreement, which limits their tariffs.
	Agreement func(a, b world.NationID) bool
	// Closed reports whether something other than the embargo that a nation has set closes its trade with a
	// partner, such as a treaty, or a war. If it does in either direction, the two do not trade.
	Closed func(nation, partner world.NationID) bool
	// InDefault reports whether a nation has not paid a loan in default. Then it cannot buy.
	InDefault func(world.NationID) bool
	// TariffIncome returns what a nation gets for each 100 of its tariffs, from its technologies. What is above
	// 100 is new money, which the income of the nation limits, and less than 100 counts as 100.
	TariffIncome func(world.NationID) int64
	// Met reports whether a nation knows that a minor one exists. The offers of a minor nation reach only those
	// that knew it when it posted them.
	Met func(nation, minor world.NationID) bool
	// Traded is told what a sale between two nations was worth, with the tariff.
	Traded func(buyer, seller world.NationID, value kernel.Quantity)
}

// Market holds the offers, tariffs, embargoes, shipments and recent prices of a match. Create it with [New].
// It is not safe for concurrent use.
//
// An error from a method that changes something means that the state can no longer be trusted.
type Market struct {
	rules   rules
	nations []world.NationID // In ascending order. It never changes. A position is one in this list.
	minor   []bool           // By position, whether the nation is a minor one. It follows from the world.

	offers    []offer // By id.
	lastOffer uint32
	// issued counts the offers that each nation was ever allowed to see, by position.
	issued []uint64
	// policies holds what each nation has decided about each other one: see policy.
	policies     []policy
	shipments    []shipment // By id.
	lastShipment uint32
	prices       []record // By good and hour.
	// raids holds the latest raids that each nation was told of, by position, oldest first.
	raids [][]Raid

	revision uint64 // See Revision.
	ways     ways
	deals    []Deal // See TakeDeals.
	sales    []Sale // See Sales.
}

// Deal is one side of a trade between two nations.
type Deal struct {
	Nation   world.NationID
	Bought   bool
	Good     economy.Asset
	Quantity kernel.Quantity
}

// TakeDeals returns the trades since the last call, and forgets them. It is not part of the state.
func (x *Market) TakeDeals() []Deal {
	list := x.deals
	x.deals = nil
	return list
}

// Sale is a trade between two nations, for whoever looks for trades that make no sense. No player may learn of it.
type Sale struct {
	Buyer, Seller world.NationID
	// Paid is what the seller got. The tariff is not in it, because the nation of the buyer keeps that.
	Paid kernel.Quantity
	// Worth is what the goods would have cost at the market price before the trades of the tick, see [Market.Worth].
	Worth kernel.Quantity
}

// SeatSale is a [Sale] between the nations of two seats.
type SeatSale struct {
	Buyer, Seller kernel.Seat
	Paid, Worth   kernel.Quantity
}

// Sales returns the trades of the last economy tick. It is not part of the state, and nothing in a match depends on it.
func (x *Market) Sales() []Sale { return x.sales }

// rules is what the content says. It never changes.
type rules struct {
	goods       []economy.Asset // In key order.
	perNation   int             // The most open offers of a nation.
	mostUnits   int64           // In an offer.
	raids       int             // The most raids that a nation is told of.
	mostPrice   int64           // In thousandths of a ducat per unit.
	tariff      int64           // Without a setting, in percent.
	agreed      int64           // The most with a trade agreement.
	mostTariff  int64
	mostBonus   int64       // Percent of income for each 100% that technologies add to tariffs.
	embargo     kernel.Tick // The shortest time between two changes.
	history     int64       // Hours.
	references  []int64     // Of each good, by position in goods: what it is worth in a liquidation. 0 for nothing.
	mostWorth   int64       // Percent of the reference price that a market price counts for at most.
	land, sea   uint16      // Ticks that cargo takes to enter a hex.
	costs       world.Costs // The same by terrain.
	governance  kernel.Tick
	economyTick kernel.Tick
}

// The bounds of what the content can allow. The value of an offer, and that of all trades of an hour, fit in
// 64 bits with them.
const (
	boundUnits  = 1_000_000
	boundPrice  = 10_000_000
	boundOffers = 100
)

// New returns a market without offers, with the rules in the content of the world.
func New(w *world.World) (*Market, error) {
	rules, err := newRules(w.Content())
	if err != nil {
		return nil, err
	}
	m := &Market{rules: rules}
	for n := range w.Nations() {
		m.nations, m.minor = append(m.nations, n.ID), append(m.minor, w.IsMinor(n.ID))
	}
	m.issued, m.raids = make([]uint64, len(m.nations)), make([][]Raid, len(m.nations))
	m.policies = make([]policy, len(m.nations)*len(m.nations))
	return m, nil
}

func hasNumber(set *content.Set, key string) bool {
	_, ok := set.Balance.Get(key)
	return ok
}

func newRules(set *content.Set) (rules, error) {
	var problems []error
	number := func(key string, least, most int64) int64 {
		p, ok := set.Balance.Get(key)
		if !ok || p.Value < least || p.Value > most {
			problems = append(problems, fmt.Errorf("%w: %s must be from %d to %d", ErrBalance, key, least, most))
			return least
		}
		return p.Value
	}
	r := rules{governance: kernel.Tick(kernel.Governance), economyTick: kernel.Tick(kernel.Economy)}
	for key := range set.Goods.All() {
		r.goods = append(r.goods, economy.Asset(key))
	}
	r.perNation = int(number("market_offers_maximum", 1, boundOffers))
	r.mostUnits = number("market_quantity_maximum", 1000, boundUnits*int64(kernel.One)) / int64(kernel.One)
	r.mostPrice = number("market_price_maximum", 1, boundPrice)
	r.raids = int(number("raid_reports", 1, 1000))
	r.history = number("market_history_hours", 1, 1000)
	r.mostWorth = number("liquidation_price_maximum_percent", 1, 100_000)
	for _, good := range r.goods {
		price := int64(0)
		if key := "liquidation_price_" + string(good); hasNumber(set, key) {
			price = number(key, 1, boundPrice)
		}
		r.references = append(r.references, price)
	}
	r.mostTariff = number("tariff_maximum_percent", 0, 99)
	r.mostBonus = number("tariff_bonus_income_percent", 0, 100)
	r.tariff = number("tariff_default_percent", 0, r.mostTariff)
	r.agreed = number("tariff_agreement_percent", 0, r.mostTariff)
	r.embargo = kernel.Tick(number("embargo_change_hours", 0, 100_000)) * r.governance
	// A speed is in thousandths of a hex per economy tick, as in content/units.
	pace := func(key string) uint16 {
		speed := number(key, 10, 1_000_000)
		ticks := (int64(r.economyTick)*int64(kernel.One) + speed - 1) / speed
		return uint16(ticks) //nolint:gosec // At most 30,000.
	}
	r.land, r.sea = pace("cargo_speed_land"), pace("cargo_speed_sea")
	for t := range world.Terrain(world.TerrainCount) {
		r.costs[t] = r.land
		if t.IsSea() {
			r.costs[t] = r.sea
		}
	}
	return r, errors.Join(problems...)
}

// position returns the place of a nation in Market.nations, and whether it is in the match.
func (x *Market) position(id world.NationID) (int, bool) { return slices.BinarySearch(x.nations, id) }

// Revision changes whenever anything that a nation may see of the market does. It is not part of the state.
func (x *Market) Revision() uint64 { return x.revision }

// Touch says that something in the market looks different, because another part of the match has changed.
func (x *Market) Touch() { x.revision++ }

// homes returns for each nation, by position, the province that its cargo leaves from and goes to. That is its
// capital or, if it has lost that or it is occupied, the first of its provinces that is not occupied, or else the
// first of them. It is 0 for a nation that is out of the game,
// because it has no province or is bankrupt. Such a nation does not trade.
func (x *Market) homes(m Match) []world.ProvinceID {
	homes := make([]world.ProvinceID, len(x.nations))
	occupied := make([]world.ProvinceID, len(x.nations)) // The first that the nation owns, but does not hold.
	for p := range m.World.Provinces() {
		if i, ok := x.position(p.Owner); ok {
			switch {
			case p.Occupier != 0 && occupied[i] == 0:
				occupied[i] = p.ID
			case p.Occupier == 0 && homes[i] == 0:
				homes[i] = p.ID
			}
		}
	}
	for i, id := range x.nations {
		nation, _ := m.World.Nation(id)
		if homes[i] == 0 {
			homes[i] = occupied[i]
		}
		if capital, ok := m.World.Province(nation.Capital); ok && capital.Holder() == id {
			homes[i] = capital.ID
		}
		if m.Economy.Finances(m.Ledger, id).Stage == economy.Bankrupt {
			homes[i] = 0
		}
	}
	return homes
}

// Run is the market in an economy tick, after production, food and upkeep. Cargo arrives, offers that may not
// stay open are withdrawn, and the others are matched. It ends with proof that every offer and shipment is
// covered.
func (x *Market) Run(m Match, tick kernel.Tick) error {
	x.sales = nil
	homes := x.homes(m)
	if err := x.unload(m, homes, tick); err != nil {
		return fmt.Errorf("cargo: %w", err)
	}
	if err := x.withdraw(m, homes); err != nil {
		return fmt.Errorf("withdraw offers: %w", err)
	}
	x.forget(tick)
	if err := x.match(m, homes, tick); err != nil {
		return fmt.Errorf("match offers: %w", err)
	}
	return x.Check(m.Ledger)
}

// period returns the number of the economy tick that first sees an offer that is posted at a tick.
func (r *rules) period(tick kernel.Tick) int64 {
	return int64((tick + r.economyTick - 1) / r.economyTick)
}

// hour returns the number of the hour that an economy tick is the end of a minute in.
func (r *rules) hour(tick kernel.Tick) int64 { return int64((tick - 1) / r.governance) }

// lastEscrow is the highest ID of an escrow account of an offer. Those of treaties are above it.
const lastEscrow = math.MaxUint32 / 2
