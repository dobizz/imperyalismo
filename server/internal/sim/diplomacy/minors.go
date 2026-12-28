package diplomacy

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is about minor nations: who knows them, the favour that they have for the nations with a seat, and when
// they join one. See "Minor nations" in docs/design/gameplay.md. Package state does what follows from it.

// Fate says what became of a minor nation. Snapshots hold these numbers.
type Fate uint8

const (
	// Free is a minor nation with land of its own.
	Free Fate = iota
	// Joined is one that joined another nation of its own will.
	Joined
	// Gone is one that lost its last province in another way.
	Gone
	fateCount
)

// Rank compares the favour that a nation has with a minor one to the highest that any other has.
type Rank uint8

const (
	// Behind means that another nation has more.
	Behind Rank = iota + 1
	// Equal means that the best other nation has as much, which may be none.
	Equal
	// Ahead means that nobody else has as much.
	Ahead
)

// Suit is how a minor nation and one that has a seat stand to each other, as the second may know it.
type Suit struct {
	Minor world.NationID
	Fate  Fate
	// Mine says that the minor nation joined this one, and Courted that this one had favour with it or paid it a
	// subsidy when it joined one.
	Mine, Courted bool
	// Favour is from 0 to the most, and Change what the last hour changed it by.
	Favour, Change int
	// Subsidy is in ducats per hour. Unpaid says that one ended because the nation could not pay it, until it sets
	// another.
	Subsidy int64
	Unpaid  bool
	Rank    Rank
}

// courtRules are the balance numbers of favour.
type courtRules struct {
	most                 int
	perPoint, mostPoints int64 // Of a subsidy: ducats, and points in an hour.
	trade                kernel.Quantity
	decay, conquest      int
	reputation           int64
	garrison             int
	replace              int64 // Hours.
	trades               TradeRules
}

// GoodPrice is a good that every minor nation sells or wants, with its price in thousandths of a ducat per unit.
type GoodPrice struct {
	Good  economy.Asset
	Price int64
}

// TradeRules are the numbers of the trade of minor nations.
type TradeRules struct {
	// Money is what each has at the start.
	Money kernel.Quantity
	// Hours is the time between two rounds.
	Hours int64
	// Yield is what a province gives of a good in a round, until the nation has Stock of it.
	Yield, Stock kernel.Quantity
	// Demand is how many whole units of each good it wants in a round.
	Demand int64
	// Sells and Wants are by good.
	Sells, Wants []GoodPrice
}

func (r *reader) prices(prefix string) []GoodPrice {
	const most = 1_000_000
	var list []GoodPrice
	for key := range r.set.Goods.All() {
		if _, ok := r.set.Balance.Get(prefix + key); ok {
			list = append(list, GoodPrice{economy.Asset(key), r.within(prefix+key, most)})
		}
	}
	return list
}

// court is one minor nation.
type court struct {
	minor world.NationID
	lands []world.ProvinceID // What it had at the start, which follows from the content, or when it fell.
	// fallen marks one that had a seat and lost the game.
	fallen bool
	fate   Fate
	heir   world.NationID // If it joined one.
	// met has a bit for each nation that knows it, and suitors for each that courted it when it joined one.
	met, suitors uint64
	suits        []suit // By position in Courts.players.
}

// suit is what a minor nation keeps about one nation.
type suit struct {
	favour, change int
	last           int // The favour after the last hour.
	subsidy        int64
	unpaid         bool
	traded         kernel.Quantity // The value of what they traded that has not earned a point yet.
	conquered      bool            // The nation took land from the minor one.
}

// Courts holds what the minor nations think of the others. Create it with [NewCourts]. It is not safe for concurrent
// use.
type Courts struct {
	rules    courtRules
	players  []world.NationID // Those that had a seat at the start, in ascending order.
	list     []court          // By minor nation.
	revision uint64
}

// NewCourts returns the minor nations of a world at the start of a match, when nobody knows them.
func NewCourts(w *world.World) (*Courts, error) {
	r := reader{set: w.Content()}
	const most = 1000
	x := &Courts{rules: courtRules{
		most:     int(r.within("minor_favour_joins", most)),
		perPoint: r.within("minor_favour_subsidy_ducats", 1_000_000), mostPoints: r.within("minor_favour_subsidy_maximum", most),
		trade: ducat * kernel.Quantity(r.within("minor_favour_trade_ducats", 1_000_000)),
		decay: int(r.within("minor_favour_decay", most)), conquest: int(r.within("minor_favour_conquest", most)),
		reputation: r.within("minor_suitor_reputation", 10_000),
		garrison:   int(r.within("minor_garrison_province", 10)), replace: r.within("minor_garrison_hours", 10_000),
		trades: TradeRules{
			Money: ducat * kernel.Quantity(r.within("minor_start_money", 1_000_000)), Hours: r.within("minor_trade_hours", 10_000),
			Yield:  kernel.One * kernel.Quantity(r.within("minor_trade_yield", most)),
			Stock:  kernel.One * kernel.Quantity(r.within("minor_trade_stock", most)),
			Demand: r.within("minor_trade_wants", most), Sells: r.prices("minor_price_"), Wants: r.prices("minor_want_"),
		},
	}}
	provinces := map[string]world.ProvinceID{} // For lookup only.
	for p := range w.Provinces() {
		provinces[p.Key] = p.ID
	}
	for n := range w.Seated() {
		x.players = append(x.players, n.ID)
	}
	for n := range w.Minors() {
		if n.ID > mostNations {
			r.problems = append(r.problems, fmt.Errorf("%w: more than %d nations", ErrNation, mostNations))
			break
		}
		c := court{minor: n.ID, fallen: n.Fallen, suits: make([]suit, len(x.players))}
		entry, _ := w.Content().Nations.Get(n.Key)
		for _, ref := range entry.Provinces {
			c.lands = append(c.lands, provinces[string(ref)])
		}
		slices.Sort(c.lands)
		x.list = append(x.list, c)
	}
	return x, errors.Join(r.problems...)
}

// Revision changes whenever anything that a nation may see here does. It is not part of the state.
func (x *Courts) Revision() uint64 { return x.revision }

func (x *Courts) find(minor world.NationID) *court {
	i := slices.IndexFunc(x.list, func(c court) bool { return c.minor == minor })
	if i < 0 {
		return nil
	}
	return &x.list[i]
}

// pair returns a minor nation and what it keeps about a nation, or nil for both if they are not such a pair.
func (x *Courts) pair(nation, minor world.NationID) (*court, *suit) {
	c := x.find(minor)
	i, ok := slices.BinarySearch(x.players, nation)
	if c == nil || !ok {
		return nil, nil
	}
	return c, &c.suits[i]
}

// Met reports whether a nation knows that a minor one exists. Once it does, it never forgets.
func (x *Courts) Met(nation, minor world.NationID) bool {
	c := x.find(minor)
	return c != nil && nation <= mostNations && c.met&(1<<nation) != 0
}

// Introduce lets each nation know the minor ones that own land which it knows. The function says who owns a
// province as far as a nation knows. It reports whether anybody met anybody.
func (x *Courts) Introduce(owner func(world.NationID, world.ProvinceID) (world.NationID, bool)) bool {
	news := false
	for i := range x.list {
		c := &x.list[i]
		for _, nation := range x.players {
			if c.met&(1<<nation) != 0 {
				continue
			}
			if slices.ContainsFunc(c.lands, func(id world.ProvinceID) bool {
				known, ok := owner(nation, id)
				return ok && known == c.minor
			}) {
				c.met |= 1 << nation
				news = true
			}
		}
	}
	if news {
		x.revision++
	}
	return news
}

// MostSubsidy is the largest subsidy in ducats per hour. More would earn nothing more.
func (x *Courts) MostSubsidy() int64 { return x.rules.perPoint * x.rules.mostPoints }

// SetSubsidy sets what a nation pays a minor one in every hour, in ducats. It ends with 0. The error is ErrTerms for
// an amount that is not possible, and ErrNation if there is no such minor nation any more.
func (x *Courts) SetSubsidy(nation, minor world.NationID, ducats int64) error {
	if ducats < 0 || ducats > x.MostSubsidy() {
		return ErrTerms
	}
	c, s := x.pair(nation, minor)
	if c == nil || c.fate != Free {
		return ErrNation
	}
	s.subsidy, s.unpaid = ducats, false
	x.revision++
	return nil
}

// Withdraw ends the favour and the subsidies of a nation that is gone.
func (x *Courts) Withdraw(nation world.NationID) {
	for i := range x.list {
		x.Offend(nation, x.list[i].minor)
	}
}

// Traded counts a sale between two nations for the favour of the one that is minor.
func (x *Courts) Traded(buyer, seller world.NationID, value kernel.Quantity) {
	for _, p := range [][2]world.NationID{{buyer, seller}, {seller, buyer}} {
		if _, s := x.pair(p[0], p[1]); s != nil {
			s.traded = min(s.traded+value, x.mostTraded())
		}
	}
}

// mostTraded is the value of trade that can wait for its points: that of two hours.
func (x *Courts) mostTraded() kernel.Quantity { return 2 * x.rules.trade }

// Offend ends the favour and the subsidy between two nations that are at war now.
func (x *Courts) Offend(a, b world.NationID) {
	for _, p := range [][2]world.NationID{{a, b}, {b, a}} {
		if _, s := x.pair(p[0], p[1]); s != nil {
			s.favour, s.subsidy, s.traded, s.unpaid = 0, 0, 0, false
			x.revision++
		}
	}
}

// Conquered records that a nation took land from another. It reports whether that is the first land that it took from
// a minor one, which costs it favour with all others.
func (x *Courts) Conquered(minor, conqueror world.NationID) bool {
	_, s := x.pair(conqueror, minor)
	if s == nil || s.conquered {
		return false
	}
	s.conquered = true
	at, _ := slices.BinarySearch(x.players, conqueror)
	for i := range x.list {
		if x.list[i].minor != minor {
			other := &x.list[i].suits[at]
			other.favour = max(0, other.favour-x.rules.conquest)
		}
	}
	x.revision++
	return true
}

// Hour pays the subsidies and moves the favour by one hour. A subsidy that a nation cannot pay in full is not paid
// and ends.
func (x *Courts) Hour(l *economy.Ledger, atWar func(a, b world.NationID) bool) error {
	for i := range x.list {
		c := &x.list[i]
		if c.fate != Free {
			continue
		}
		for j, nation := range x.players {
			s := &c.suits[j]
			points, err := x.pay(l, c.minor, nation, s)
			if err != nil {
				return fmt.Errorf("subsidy of nation %d for %d: %w", nation, c.minor, err)
			}
			if s.traded >= x.rules.trade {
				s.traded -= x.rules.trade
				points++
			}
			switch {
			case atWar(nation, c.minor):
				s.favour = 0
			case points > 0:
				s.favour = min(s.favour+points, x.rules.most)
			default:
				s.favour = max(s.favour-x.rules.decay, 0)
			}
			s.change, s.last = s.favour-s.last, s.favour
		}
	}
	if len(x.list) > 0 {
		x.revision++
	}
	return nil
}

// pay pays the subsidy of an hour and returns its points.
func (x *Courts) pay(l *economy.Ledger, minor, nation world.NationID, s *suit) (int, error) {
	if s.subsidy == 0 {
		return 0, nil
	}
	amount := ducat * kernel.Quantity(s.subsidy)
	from := economy.NationAccount(nation)
	if l.Balance(from, economy.Money) < amount {
		s.subsidy, s.unpaid = 0, true
		return 0, nil
	}
	return int(min(s.subsidy/x.rules.perPoint, x.rules.mostPoints)), l.Move(economy.Transfer{
		From: from, To: economy.NationAccount(minor), Asset: economy.Money, Amount: amount, Reason: economy.Agreement,
	})
}

// Choice returns the nation that a minor one would join now: the only one that has all the favour that there is and
// that is fit for it. If there are several, it waits.
func (x *Courts) Choice(minor world.NationID, fit func(world.NationID) bool) (world.NationID, bool) {
	c := x.find(minor)
	if c == nil || c.fate != Free {
		return 0, false
	}
	var best world.NationID
	for i, nation := range x.players {
		if c.suits[i].favour < x.rules.most || !fit(nation) {
			continue
		}
		if best != 0 {
			return 0, false
		}
		best = nation
	}
	return best, best != 0
}

// Fall adds a nation that lost the game to the minor ones, with the land that it has then. Everybody has known it all
// along. It keeps nothing against those that are at war with it now: they did not attack a minor nation.
func (x *Courts) Fall(nation world.NationID, lands []world.ProvinceID, atWar func(a, b world.NationID) bool) {
	c := court{minor: nation, lands: lands, fallen: true, suits: make([]suit, len(x.players))}
	for i, id := range x.players {
		if id != nation {
			c.met |= 1 << id
			c.suits[i].conquered = atWar(id, nation)
		}
	}
	at, _ := slices.BinarySearchFunc(x.list, nation, func(c court, id world.NationID) int { return cmp.Compare(c.minor, id) })
	x.list = slices.Insert(x.list, at, c)
	x.revision++
}

// SuitorReputation is the least reputation of a nation that a minor one joins.
func (x *Courts) SuitorReputation() int64 { return x.rules.reputation }

// End records that a minor nation is no more. The heir is the nation that it joined, or 0 if it lost its land in
// another way. Its favour and the subsidies for it end.
func (x *Courts) End(minor, heir world.NationID) {
	c := x.find(minor)
	if c == nil || c.fate != Free {
		return
	}
	c.fate, c.heir = Gone, heir
	for i, nation := range x.players {
		s := &c.suits[i]
		if heir != 0 && (s.favour > 0 || s.subsidy > 0) {
			c.suitors |= 1 << nation
		}
		*s = suit{conquered: s.conquered}
	}
	if heir != 0 {
		c.fate = Joined
	}
	x.revision++
}

// Fate returns what became of a minor nation.
func (x *Courts) Fate(minor world.NationID) Fate {
	if c := x.find(minor); c != nil {
		return c.fate
	}
	return Gone
}

// Joined iterates over the minor nations that joined another of their own will, by ID, with the nation that they joined.
// It is secret, also from the others that courted them.
func (x *Courts) Joined() iter.Seq2[world.NationID, world.NationID] {
	return func(yield func(minor, heir world.NationID) bool) {
		for i := range x.list {
			if c := &x.list[i]; c.fate == Joined && !yield(c.minor, c.heir) {
				return
			}
		}
	}
}

// Suits returns how the minor nations that a nation knows stand to it, in the order of their IDs. It says nothing of
// others but whether the best of them is ahead, and nothing of who a minor nation joined.
func (x *Courts) Suits(nation world.NationID) []Suit {
	at, ok := slices.BinarySearch(x.players, nation)
	if !ok {
		return nil
	}
	var list []Suit
	for i := range x.list {
		c := &x.list[i]
		if c.met&(1<<nation) == 0 {
			continue
		}
		s := &c.suits[at]
		y := Suit{
			Minor: c.minor, Fate: c.fate, Mine: c.heir == nation, Courted: c.suitors&(1<<nation) != 0,
			Favour: s.favour, Change: s.change, Subsidy: s.subsidy, Unpaid: s.unpaid,
		}
		if c.fate == Free {
			best := 0
			for j := range c.suits {
				if j != at {
					best = max(best, c.suits[j].favour)
				}
			}
			switch {
			case s.favour > best:
				y.Rank = Ahead
			case s.favour == best:
				y.Rank = Equal
			default:
				y.Rank = Behind
			}
		}
		list = append(list, y)
	}
	return list
}

// Garrison returns how many units a minor nation has at the start and at most, and how many hours pass until one
// that is lost is replaced.
func (x *Courts) Garrison(minor world.NationID) (units int, hours int64) {
	if c := x.find(minor); c != nil {
		units = x.rules.garrison * len(c.lands)
	}
	return units, x.rules.replace
}

// Trade returns the numbers of the trade of minor nations, which the caller must not change.
func (x *Courts) Trade() *TradeRules { return &x.rules.trades }

// State implements [kernel.Stateful]. When reading, use a value from [NewCourts] for the same world.
func (x *Courts) State(c *kernel.Coder) {
	for i := range x.list {
		y := &x.list[i]
		kernel.CodeInt(c, &y.fate)
		kernel.CodeInt(c, &y.heir)
		kernel.CodeInt(c, &y.met)
		kernel.CodeInt(c, &y.suitors)
		for j := range y.suits {
			s := &y.suits[j]
			kernel.CodeInt(c, &s.favour)
			kernel.CodeInt(c, &s.change)
			kernel.CodeInt(c, &s.last)
			kernel.CodeInt(c, &s.subsidy)
			c.Bool(&s.unpaid)
			kernel.CodeInt(c, &s.traded)
			c.Bool(&s.conquered)
		}
	}
}

// StateLands codes what the nations had that lost the game with land left, which version 14 of snapshots added.
func (x *Courts) StateLands(c *kernel.Coder) {
	for i := range x.list {
		if x.list[i].fallen {
			kernel.CodeList(c, &x.list[i].lands, func(c *kernel.Coder, id *world.ProvinceID) { kernel.CodeInt(c, id) })
		}
	}
}

// ErrCourts reports minor nations whose favour or fate cannot be.
var ErrCourts = errors.New("invalid minor nations")

// Validate checks what was read against the world and the wars.
func (x *Courts) Validate(w *world.World, wars *Wars) error {
	land := map[world.NationID]bool{} // For lookup only.
	for p := range w.Provinces() {
		land[p.Owner] = true
	}
	var players uint64
	for _, id := range x.players {
		players |= 1 << id
	}
	for i := range x.list {
		c := &x.list[i]
		for j, id := range c.lands {
			if p, ok := w.Province(id); !ok || p.Sea || j > 0 && c.lands[j-1] >= id {
				return fmt.Errorf("%w: nation %d had land that is none", ErrCourts, c.minor)
			}
		}
		if err := x.validate(c, players, land[c.minor], wars); err != nil {
			return fmt.Errorf("%w: nation %d: %w", ErrCourts, c.minor, err)
		}
	}
	return nil
}

func (x *Courts) validate(c *court, players uint64, hasLand bool, wars *Wars) error {
	switch {
	case c.fate >= fateCount || (c.fate == Free) != hasLand:
		return errors.New("a fate that does not fit its land")
	case (c.met|c.suitors)&^players != 0 || c.suitors&^c.met != 0:
		return errors.New("it is known to nobody who can know it")
	case (c.heir != 0) != (c.fate == Joined) || c.heir != 0 && c.met&(1<<c.heir) == 0 || c.heir > mostNations || c.fate != Joined && c.suitors != 0:
		return errors.New("it joined a wrong nation")
	}
	for j, s := range c.suits {
		if s.favour < 0 || s.favour > x.rules.most || s.last < 0 || s.last > x.rules.most || max(s.change, -s.change) > x.rules.most ||
			s.subsidy < 0 || s.subsidy > x.MostSubsidy() || s.traded < 0 || s.traded > x.mostTraded() || s.unpaid && s.subsidy > 0 {
			return errors.New("impossible favour")
		}
		courting := s.favour > 0 || s.subsidy > 0 || s.unpaid
		if courting && (c.fate != Free || c.met&(1<<x.players[j]) == 0 || wars.AtWar(x.players[j], c.minor)) {
			return errors.New("favour for a nation that can have none")
		}
	}
	return nil
}
