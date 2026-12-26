package diplomacy

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// In a peace conference, those who are winning a war against one nation, the enemy, settle it together. See "Peace
// conferences" in docs/design/gameplay.md. This file decides who gets what. Package state carries it out.

var (
	// ErrConference reports a conference that cannot be opened, or in which the nation cannot take part.
	ErrConference = errors.New("the nation cannot do this in a peace conference")
	// ErrNoConference reports a conference that does not exist, or whose demands have changed.
	ErrNoConference = errors.New("no such peace conference")
	// ErrDemands reports demands that cost more than the nation has.
	ErrDemands = errors.New("the demands cost too much")
	// ErrConferences reports conferences that do not fit the wars.
	ErrConferences = errors.New("invalid peace conferences")
)

// Demands is what one nation asks of the enemy. The order counts: what does not fit in the end is dropped from the last
// one on, and money is the last.
type Demands struct {
	Provinces []world.ProvinceID
	Money     kernel.Quantity
}

// Masks have a bit for each province of the demands, by its place, and one for the money.
const (
	moneyBit      = 1 << 31
	mostProvinces = 31
)

// party is a nation that takes part, with its demands and what became of them after the last tick.
type party struct {
	nation  world.NationID
	demands Demands
	// agreed is what it would get if the enemy accepted, and silent if the enemy said nothing until the end. Both
	// follow from what only the enemy knows for sure: which provinces it has.
	agreed, silent uint32
	// shown is what all who take part are told that it would get: agreed, if every province were the enemy's.
	shown uint32
}

type conference struct {
	enemy   world.NationID
	end     kernel.Tick // The tick at which silence counts.
	changed kernel.Tick // When anything that the enemy would accept last changed.
	parties []party     // By nation.
}

// refusal is the time after a refusal in which nobody can open another conference on a nation.
type refusal struct {
	enemy world.NationID
	until kernel.Tick
}

// Conferences holds the peace conferences. Create it with [NewConferences]. It is not safe for concurrent use.
type Conferences struct {
	war, length, pause                         kernel.Tick
	least, provinces, province, capital, share int64
	ducats                                     int64
	list                                       []conference // By enemy.
	refusals                                   []refusal    // By enemy.
	revision                                   uint64
	// recognised says whether a Congress recognised the claim of a nation to a province, or is nil. claim is the percentage
	// of the cost that such a province has.
	recognised func(world.NationID, world.ProvinceID) bool
	claim      int64
}

// UseCongress sets who has a claim that a Congress recognised. Until then nobody has.
func (x *Conferences) UseCongress(recognised func(nation world.NationID, province world.ProvinceID) bool) {
	x.recognised = recognised
}

// NewConferences returns no conferences, with the rules in the balance numbers of the content.
func NewConferences(set *content.Set) (*Conferences, error) {
	r := reader{set: set}
	const most = 10_000
	return &Conferences{
		war: r.positiveHours("conference_war_hours"), length: r.positiveHours("conference_hours"),
		pause: r.positiveHours("conference_refused_hours"), least: r.within("conference_balance_minimum", most),
		provinces: r.within("conference_provinces_maximum", mostProvinces),
		province:  r.within("conference_cost_province", most), capital: r.within("conference_cost_capital", most),
		share: r.within("conference_cost_held_percent", 100), ducats: r.within("conference_money_ducats", 1_000_000),
		claim: r.within("congress_claim_percent", 100),
	}, errors.Join(r.problems...)
}

// Revision changes whenever a conference or a refusal may have. It is not part of the state.
func (x *Conferences) Revision() uint64 { return x.revision }

func (x *Conferences) find(enemy world.NationID) (int, bool) {
	return slices.BinarySearchFunc(x.list, enemy, func(c conference, n world.NationID) int { return cmp.Compare(c.enemy, n) })
}

func (x *Conferences) refused(enemy world.NationID) (int, bool) {
	return slices.BinarySearchFunc(x.refusals, enemy, func(r refusal, n world.NationID) int { return cmp.Compare(r.enemy, n) })
}

func (c *conference) party(nation world.NationID) (int, bool) {
	return slices.BinarySearchFunc(c.parties, nation, func(p party, n world.NationID) int { return cmp.Compare(p.nation, n) })
}

// OpenFrom returns the first tick at which a nation can open a conference on an enemy, as far as time goes. It is 0
// without a war between the two.
func (x *Conferences) OpenFrom(wars *Wars, nation, enemy world.NationID) kernel.Tick {
	i, ok := wars.war(nation, enemy)
	if !ok {
		return 0
	}
	from := wars.wars[i].Since + x.war
	if j, ok := x.refused(enemy); ok {
		from = max(from, x.refusals[j].until)
	}
	return from
}

// Open opens a conference on an enemy.
func (x *Conferences) Open(tick kernel.Tick, wars *Wars, nation, enemy world.NationID) error {
	i, open := x.find(enemy)
	from := x.OpenFrom(wars, nation, enemy)
	if open || from == 0 || tick < from || wars.Balance(nation, enemy) < x.least {
		return ErrConference
	}
	x.list = slices.Insert(x.list, i, conference{
		enemy: enemy, end: tick + x.length, changed: tick, parties: []party{{nation: nation}},
	})
	return nil
}

// Demand replaces the demands of a nation. One that is at war with the enemy and has a positive balance joins with it.
// The nation must have reason to think that the provinces are the enemy's, which the caller checks.
func (x *Conferences) Demand(
	tick kernel.Tick, w *world.World, wars *Wars, nation, enemy world.NationID, demands Demands,
) error {
	if int64(len(demands.Provinces)) > x.provinces || demands.Money < 0 {
		return ErrTerms
	}
	for i, id := range demands.Provinces {
		if slices.Contains(demands.Provinces[:i], id) {
			return ErrTerms
		}
	}
	i, ok := x.find(enemy)
	if !ok || !wars.AtWar(nation, enemy) {
		return ErrNoConference
	}
	c := &x.list[i]
	at, takesPart := c.party(nation)
	balance := wars.Balance(nation, enemy)
	if !takesPart && balance <= 0 {
		return ErrConference
	}
	cost := x.moneyCost(demands.Money)
	for _, id := range demands.Provinces {
		cost += x.Cost(w, wars, nation, enemy, id)
	}
	if cost > max(0, balance) {
		return ErrDemands
	}
	if !takesPart {
		c.parties = slices.Insert(c.parties, at, party{nation: nation})
	}
	old := &c.parties[at].demands
	if takesPart && old.Money == demands.Money && slices.Equal(old.Provinces, demands.Provinces) {
		return nil // The same again must not make the answer of the enemy too late.
	}
	*old = Demands{slices.Clone(demands.Provinces), demands.Money}
	c.changed = tick
	return nil
}

// Cost returns the points that a province of an enemy costs a nation.
func (x *Conferences) Cost(w *world.World, wars *Wars, nation, enemy world.NationID, id world.ProvinceID) int64 {
	cost := x.province
	if n, _ := w.Nation(enemy); n.Capital == id {
		cost = x.capital
	}
	if x.recognised != nil && x.recognised(nation, id) {
		return (cost*min(x.claim, x.share) + 99) / 100
	}
	if at, _ := w.Province(id); at.Holder() == nation || slices.Contains(wars.homelands, homeland{nation, id}) {
		cost = (cost*x.share + 99) / 100
	}
	return cost
}

// moneyCost returns the points that an amount of money costs.
func (x *Conferences) moneyCost(money kernel.Quantity) int64 {
	per := x.ducats * ducat
	cost := int64(money) / per
	if int64(money)%per > 0 {
		cost++
	}
	return cost
}

// outcome is one of the ways in which demands are judged.
type outcome uint8

const (
	asShown  outcome = iota // What all who take part are told.
	ifAgreed                // If the enemy accepts now.
	ifSilent                // If the end came now.
)

// judge returns what each party would get.
//
//   - A demand counts only for a province that the enemy has, and after silence only for one that the party occupies.
//   - A province goes to the party that occupies it, else to the one with the higher balance, else to the one that comes
//     first in the match.
//   - What a party gets may cost no more than its balance. Otherwise its last demand that it would get is dropped, and a
//     province in it may go to another.
//   - The enemy keeps one province: that of the last demand of the party that would lose it to all others.
func (x *Conferences) judge(w *world.World, wars *Wars, c *conference, how outcome) []uint32 {
	open := make([]uint32, len(c.parties))
	balance := make([]int64, len(c.parties))
	for i := range c.parties {
		p := &c.parties[i]
		balance[i] = max(0, wars.Balance(p.nation, c.enemy))
		if p.demands.Money > 0 && how != ifSilent {
			open[i] |= moneyBit
		}
		for j, id := range p.demands.Provinces {
			at, _ := w.Province(id)
			if how == asShown || at.Owner == c.enemy && (how == ifAgreed || at.Occupier == p.nation) {
				open[i] |= 1 << j
			}
		}
	}
	holds := func(i int, id world.ProvinceID) bool {
		at, _ := w.Province(id)
		return at.Holder() == c.parties[i].nation
	}
	// before reports whether a party comes before a later one in the match for a province.
	before := func(i, later int, id world.ProvinceID) bool {
		if a, b := holds(i, id), holds(later, id); a != b {
			return a
		}
		return balance[i] >= balance[later]
	}
	for {
		won := slices.Clone(open)
		for i := range c.parties {
			for j, id := range c.parties[i].demands.Provinces {
				for k := range c.parties[:i] {
					l := slices.Index(c.parties[k].demands.Provinces, id)
					if l < 0 || open[i]&(1<<j) == 0 || open[k]&(1<<l) == 0 {
						continue
					}
					if before(k, i, id) {
						won[i] &^= 1 << j
					} else {
						won[k] &^= 1 << l
					}
				}
			}
		}
		fits := true
		for i := range c.parties {
			if x.costOf(w, wars, c, i, won[i]) > balance[i] {
				open[i] &^= lastOf(won[i])
				fits = false
			}
		}
		if fits {
			if how != asShown {
				x.leaveOne(w, c, balance, won)
			}
			return won
		}
	}
}

// costOf returns what the demands of a party in a mask cost.
func (x *Conferences) costOf(w *world.World, wars *Wars, c *conference, i int, mask uint32) int64 {
	p := &c.parties[i]
	var cost int64
	if mask&moneyBit != 0 {
		cost = x.moneyCost(p.demands.Money)
	}
	for j, id := range p.demands.Provinces {
		if mask&(1<<j) != 0 {
			cost += x.Cost(w, wars, p.nation, c.enemy, id)
		}
	}
	return cost
}

// lastOf returns the highest bit of a mask that is not 0, which is that of the last demand.
func lastOf(mask uint32) uint32 {
	last := uint32(moneyBit)
	for mask&last == 0 {
		last >>= 1
	}
	return last
}

// leaveOne takes one province out of what the parties would get, if the enemy would have none left: the last demand of
// the party with the lowest balance, and of equal ones of that which comes last in the match.
func (x *Conferences) leaveOne(w *world.World, c *conference, balance []int64, won []uint32) {
	left := 0
	for p := range w.Provinces() {
		if p.Owner == c.enemy && !p.Sea {
			left++
		}
	}
	last := -1
	for i := range won {
		provinces := won[i] &^ moneyBit
		for m := provinces; m != 0; m &= m - 1 {
			left--
		}
		if provinces != 0 && (last < 0 || balance[i] <= balance[last]) {
			last = i
		}
	}
	if left <= 0 && last >= 0 {
		won[last] &^= lastOf(won[last] &^ moneyBit)
	}
}

// refresh drops the parties that are out, and judges the demands anew. It reports whether anybody is left. A nation is
// out once it has peace with the enemy or is bankrupt.
func (x *Conferences) refresh(
	tick kernel.Tick, w *world.World, wars *Wars, bankrupt func(world.NationID) bool, c *conference,
) bool {
	n := len(c.parties)
	c.parties = slices.DeleteFunc(c.parties, func(p party) bool {
		return !wars.AtWar(p.nation, c.enemy) || bankrupt(p.nation)
	})
	agreed, silent, shown := x.judge(w, wars, c, ifAgreed), x.judge(w, wars, c, ifSilent), x.judge(w, wars, c, asShown)
	changed := len(c.parties) != n
	for i := range c.parties {
		p := &c.parties[i]
		changed = changed || p.agreed != agreed[i]
		p.agreed, p.silent, p.shown = agreed[i], silent[i], shown[i]
	}
	if changed {
		c.changed = tick
	}
	return len(c.parties) > 0
}

// Update brings all conferences up to date. One in which nobody is left lapses. Call it at the end of every tick, after
// [Conferences.Due].
func (x *Conferences) Update(tick kernel.Tick, w *world.World, wars *Wars, bankrupt func(world.NationID) bool) {
	if len(x.list)+len(x.refusals) == 0 {
		return
	}
	x.revision++ // The costs and who gets what may be others now. While there are none, vision has nothing to look at.
	x.refusals = slices.DeleteFunc(x.refusals, func(r refusal) bool { return tick >= r.until })
	for i := 0; i < len(x.list); {
		if x.refresh(tick, w, wars, bankrupt, &x.list[i]) {
			i++
		} else {
			x.list = slices.Delete(x.list, i, i+1)
		}
	}
}

// Award is what one nation gets from a settlement. It has peace with the enemy then, also if it gets nothing.
type Award struct {
	Nation world.NationID
	Demands
}

// Settlement is how a conference ends with peace.
type Settlement struct {
	Enemy  world.NationID
	Awards []Award // By nation.
}

func (c *conference) settlement(mask func(*party) uint32) Settlement {
	s := Settlement{Enemy: c.enemy}
	for i := range c.parties {
		p := &c.parties[i]
		a := Award{Nation: p.nation}
		for j, id := range p.demands.Provinces {
			if mask(p)&(1<<j) != 0 {
				a.Provinces = append(a.Provinces, id)
			}
		}
		if mask(p)&moneyBit != 0 {
			a.Money = p.demands.Money
		}
		s.Awards = append(s.Awards, a)
	}
	return s
}

// Due ends the next conference whose time is over, and returns what silence means. A conference in which nobody is left
// is not returned.
func (x *Conferences) Due(
	tick kernel.Tick, w *world.World, wars *Wars, bankrupt func(world.NationID) bool,
) (Settlement, bool) {
	for {
		i := slices.IndexFunc(x.list, func(c conference) bool { return tick >= c.end })
		if i < 0 {
			return Settlement{}, false
		}
		c := x.list[i]
		x.list = slices.Delete(x.list, i, i+1)
		x.revision++
		if x.refresh(tick, w, wars, bankrupt, &c) {
			return c.settlement(func(p *party) uint32 { return p.silent }), true
		}
	}
}

// Agreed returns what the enemy accepts, if nothing has changed since the revision that it saw: see [Sheet]. It changes
// nothing. End the conference with [Conferences.Close] when all has been carried out.
func (x *Conferences) Agreed(
	tick kernel.Tick, w *world.World, wars *Wars, bankrupt func(world.NationID) bool, enemy world.NationID, revision kernel.Tick,
) (Settlement, error) {
	i, ok := x.find(enemy)
	if !ok {
		return Settlement{}, ErrNoConference
	}
	// Something may have happened earlier in this tick, so it is judged again, on a copy.
	c := x.list[i]
	c.parties = slices.Clone(c.parties)
	left := x.refresh(tick, w, wars, bankrupt, &c)
	if !left || c.changed != revision {
		return Settlement{}, ErrNoConference
	}
	return c.settlement(func(p *party) uint32 { return p.agreed }), nil
}

// Close ends the conference on a nation. After a refusal nobody can open another for a while.
func (x *Conferences) Close(tick kernel.Tick, enemy world.NationID, refuse bool) error {
	i, ok := x.find(enemy)
	if !ok {
		return ErrNoConference
	}
	x.list = slices.Delete(x.list, i, i+1)
	x.revision++
	if !refuse {
		return nil
	}
	r := refusal{enemy, tick + x.pause}
	if j, ok := x.refused(enemy); ok {
		x.refusals[j] = r
	} else {
		x.refusals = slices.Insert(x.refusals, j, r)
	}
	return nil
}

// Sheet is a conference as a nation may know it.
type Sheet struct {
	Enemy world.NationID
	End   kernel.Tick
	// Revision is what [Conferences.Agreed] wants, and 0 for all but the enemy: it also tells of what only the enemy
	// knows.
	Revision kernel.Tick
	Parties  []SheetParty // By nation.
}

// SheetParty is one nation that takes part, with its demands in their order.
type SheetParty struct {
	Nation    world.NationID
	Provinces []SheetProvince
	Money     SheetMoney
}

// SheetProvince is a demand for a province.
type SheetProvince struct {
	Province world.ProvinceID
	Cost     int64
	// Granted says that the nation would get it if the enemy accepted. All but the enemy are told what follows if the
	// province is the enemy's and is not its last. Silent says the same for the end without an answer, and only to the
	// enemy.
	Granted, Silent bool
}

// SheetMoney is a demand for money.
type SheetMoney struct {
	Amount  kernel.Quantity
	Cost    int64
	Granted bool
}

// Sheets returns the conferences that a nation may know of: on itself, and on each nation that it is at war with.
func (x *Conferences) Sheets(w *world.World, wars *Wars, nation world.NationID) []Sheet {
	var list []Sheet
	for _, c := range x.list {
		enemy := c.enemy == nation
		if !enemy && !wars.AtWar(nation, c.enemy) {
			continue
		}
		s := Sheet{Enemy: c.enemy, End: c.end}
		if enemy {
			s.Revision = c.changed
		}
		for _, p := range c.parties {
			granted, silent := p.shown, uint32(0)
			if enemy {
				granted, silent = p.agreed, p.silent
			}
			view := SheetParty{Nation: p.nation, Money: SheetMoney{
				p.demands.Money, x.moneyCost(p.demands.Money), granted&moneyBit != 0,
			}}
			for j, id := range p.demands.Provinces {
				view.Provinces = append(view.Provinces, SheetProvince{
					Province: id, Cost: x.Cost(w, wars, p.nation, c.enemy, id),
					Granted: granted&(1<<j) != 0, Silent: silent&(1<<j) != 0,
				})
			}
			s.Parties = append(s.Parties, view)
		}
		list = append(list, s)
	}
	return list
}

// State implements [kernel.Stateful]. When reading, call [Conferences.Validate] once the wars are there too.
func (x *Conferences) State(c *kernel.Coder) {
	kernel.CodeList(c, &x.list, func(c *kernel.Coder, y *conference) {
		kernel.CodeInt(c, &y.enemy)
		kernel.CodeInt(c, &y.end)
		kernel.CodeInt(c, &y.changed)
		kernel.CodeList(c, &y.parties, func(c *kernel.Coder, p *party) {
			kernel.CodeInt(c, &p.nation)
			kernel.CodeList(c, &p.demands.Provinces, func(c *kernel.Coder, id *world.ProvinceID) { kernel.CodeInt(c, id) })
			kernel.CodeInt(c, &p.demands.Money)
			kernel.CodeInt(c, &p.agreed)
			kernel.CodeInt(c, &p.silent)
			kernel.CodeInt(c, &p.shown)
		})
	})
	kernel.CodeList(c, &x.refusals, func(c *kernel.Coder, r *refusal) {
		kernel.CodeInt(c, &r.enemy)
		kernel.CodeInt(c, &r.until)
	})
}

// Validate checks what was read against the world and the wars. The error wraps ErrConferences.
func (x *Conferences) Validate(w *world.World, wars *Wars) error {
	for i, c := range x.list {
		if !wars.has(c.enemy) || i > 0 && x.list[i-1].enemy >= c.enemy || c.changed < 0 || c.end <= c.changed ||
			len(c.parties) == 0 {
			return fmt.Errorf("%w: one is not possible", ErrConferences)
		}
		for j, p := range c.parties {
			if !wars.AtWar(p.nation, c.enemy) || j > 0 && c.parties[j-1].nation >= p.nation || !x.sensible(w, &p) {
				return fmt.Errorf("%w: demands that are not possible", ErrConferences)
			}
		}
	}
	for i, r := range x.refusals {
		if !wars.has(r.enemy) || r.until <= 0 || i > 0 && x.refusals[i-1].enemy >= r.enemy {
			return fmt.Errorf("%w: a refusal", ErrConferences)
		}
	}
	return nil
}

func (x *Conferences) sensible(w *world.World, p *party) bool {
	n := len(p.demands.Provinces)
	if int64(n) > x.provinces || p.demands.Money < 0 {
		return false
	}
	for i, id := range p.demands.Provinces {
		if at, ok := w.Province(id); !ok || at.Sea || slices.Contains(p.demands.Provinces[:i], id) {
			return false
		}
	}
	all := uint32(1)<<n - 1
	if p.demands.Money > 0 {
		all |= moneyBit
	}
	return (p.agreed|p.silent|p.shown)&^all == 0
}

// MakePeace ends the war between two nations like a treaty of peace does.
func (t *Treaties) MakePeace(
	tick kernel.Tick, ledger *economy.Ledger, relations *Relations, nation, other world.NationID,
) error {
	if err := relations.Record(PeaceSigned, nation, other); err != nil {
		return err
	}
	return t.endWar(tick, ledger, nation, other)
}

// endWar is what a peace means for the war and the treaties of the two.
func (t *Treaties) endWar(tick kernel.Tick, ledger *economy.Ledger, a, b world.NationID) error {
	if err := t.wars.End(tick, a, b); err != nil {
		return err
	}
	return t.dropPeace(ledger, a, b)
}

// PayForPeace moves money from a nation to those that a settlement awards it, all or nothing. It returns ErrCannotPay
// if the nation does not have it, and ErrCredit if it is in default and owes what it has to its lender.
func (t *Treaties) PayForPeace(ledger *economy.Ledger, s Settlement) error {
	var transfers []economy.Transfer
	for _, a := range s.Awards {
		if a.Money > 0 {
			transfers = append(transfers, economy.Transfer{
				From: economy.NationAccount(s.Enemy), To: economy.NationAccount(a.Nation),
				Asset: economy.Money, Amount: a.Money, Reason: economy.Agreement,
			})
		}
	}
	if len(transfers) > 0 && t.InDefault(s.Enemy) {
		return ErrCredit
	}
	return pay(ledger, transfers)
}
