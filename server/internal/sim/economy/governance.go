package economy

import (
	"math"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The rules of this file are in the Governance section of docs/design/gameplay.md, and the numbers in
// content/balance/governance.yaml.

// Load is the administrative load of a province, in points, by what it comes from. Each part is rounded down.
type Load struct {
	Base, Population, Distance, New, Culture int64
}

// Total returns the whole load of the province.
func (l Load) Total() int64 { return l.Base + l.Population + l.Distance + l.New + l.Culture }

// Governance is how a nation copes with its provinces.
type Governance struct {
	// Load and Capacity are in points.
	Load, Capacity int64
	// Overextension is by how much the load exceeds the capacity, in percent of it, rounded down.
	Overextension int64
	// TaxEfficiency and ArmyUpkeep are the percentages of the taxes that come in, and of the upkeep of soldiers
	// and ships that goes out.
	TaxEfficiency, ArmyUpkeep int64
}

// mostOverextension is far beyond anything that a match can reach. It keeps the arithmetic in range.
const mostOverextension = 1_000_000

// judge returns what a load means for a nation with a capacity, which is at least 1.
func (b *balance) judge(load, capacity int64) Governance {
	over, err := kernel.Quantity(max(0, load-capacity)).Scale(100, capacity)
	o := int64(over)
	if err != nil || o > mostOverextension {
		o = mostOverextension
	}
	return Governance{
		Load: load, Capacity: capacity, Overextension: o,
		TaxEfficiency: max(b.leastTaxEfficiency, 100-o),
		ArmyUpkeep:    100 + o/b.overextensionPerUpkeep,
	}
}

// unrestRate returns by how many points an hour the unrest of a nation rises.
func (b *balance) unrestRate(g Governance) int64 { return g.Overextension / b.overextensionPerUnrest }

// stir returns the unrest of a province after an hour: it rises by the rate, or falls if nothing raises it. It
// stays from 0 to the unrest of a rebellion.
func (b *balance) stir(unrest, rate int64) int64 {
	if rate == 0 {
		return max(0, unrest-b.unrestDecay)
	}
	return min(b.rebellion, unrest+rate)
}

// accepts reports whether the people of a province are content to be ruled by the nation, whatever their
// culture is. For now only its own main culture is. Institutions may widen this.
func (e *Economy) accepts(nation world.NationID, id world.ProvinceID) bool {
	return e.rules.cultures[id-1] == e.rules.nationCultures[nation]
}

// load returns the load of an owned province. The way to it must be known, see links.
func (e *Economy) load(owner world.NationID, id world.ProvinceID) Load {
	b := &e.rules.balance
	p := &e.provinces[id-1]
	l := Load{
		Base:       b.loadProvince,
		Population: int64(p.population()/kernel.One) * b.loadPopulation,
		Distance:   e.network.lengths[id-1] / (100 * b.loadDistanceHexes),
	}
	if p.acquired != 0 {
		l.New = b.loadNew
	}
	if !e.accepts(owner, id) {
		l.Culture = b.loadCulture
	}
	return l
}

// administration returns how every nation copes, by position in Economy.nations, and the load of every
// province, by position. Provinces without an owner have none.
func (e *Economy) administration(w *world.World) ([]Governance, []Load) {
	e.links(w) // For the ways to the capitals.
	load, seats := make([]int64, len(e.nations)), make([]int64, len(e.nations))
	provinces := make([]Load, len(e.provinces))
	occupied := e.occupied(w)
	for i, owner := range e.owners(w) {
		n, ok := e.position(owner)
		if !ok {
			continue
		}
		provinces[i] = e.load(owner, world.ProvinceID(i+1)) //nolint:gosec // At most the number of provinces.
		load[n] += provinces[i].Total()
		for _, b := range e.provinces[i].buildings {
			// The load of an occupied province stays, but its seats serve nobody.
			if e.rules.buildings[b.kind].governor && !occupied[i] {
				seats[n]++
			}
		}
	}
	list := make([]Governance, len(e.nations))
	for i := range e.nations {
		b := &e.nations[i].rules.balance
		list[i] = b.judge(load[i], max(1, b.capacityBase+seats[i]*b.capacityPerSeat))
	}
	return list, provinces
}

// Governance returns how a nation copes with its provinces. It is zero if there is no such nation.
func (e *Economy) Governance(w *world.World, id world.NationID) Governance {
	i, ok := e.position(id)
	if !ok {
		return Governance{}
	}
	list, _ := e.administration(w)
	return list[i]
}

// Unrest returns the unrest of a province, from 0 to the unrest of a rebellion.
func (e *Economy) Unrest(id world.ProvinceID) int {
	if p := e.province(id); p != nil {
		return int(p.unrest)
	}
	return 0
}

// SetUnrest sets the unrest of a land province with an owner, short of a rebellion. Only the rules may call it,
// such as a spy who incites it: no command of a player does. It reports whether there is such a province.
func (e *Economy) SetUnrest(w *world.World, id world.ProvinceID, unrest int) bool {
	if at, ok := w.Province(id); !ok || at.Owner == 0 {
		return false
	}
	e.province(id).unrest = uint8(min(max(int64(unrest), 0), e.rules.balance.rebellion-1)) //nolint:gosec // At most 100.
	e.revision++
	return true
}

// Agitate moves the unrest of every province by one hour and returns those that rebel now, which the caller
// takes from their owners. It is part of the governance tick.
//
// A nation loses at most one province at a time, the one with the greatest load, and of equal ones that with the
// lowest ID, because each loss lowers the load. The others wait just below a rebellion, and so does its
// capital, which never rebels. A nation that is bankrupt is left alone, and so is an occupied province, whose
// unrest stands still.
func (e *Economy) Agitate(w *world.World) []world.ProvinceID {
	e.revision++
	nations, loads := e.administration(w)
	rebels := make([]world.ProvinceID, len(e.nations)) // By position in Economy.nations, 0 for none.
	occupied := e.occupied(w)
	for i, owner := range e.owners(w) {
		n, ok := e.position(owner)
		if !ok || occupied[i] || e.nations[n].bankrupt {
			continue
		}
		b := &e.nations[n].rules.balance
		p := &e.provinces[i]
		unrest := b.stir(int64(p.unrest), b.unrestRate(nations[n]))
		p.unrest = uint8(min(unrest, b.rebellion-1)) //nolint:gosec // The rules limit it to 100.
		nation, _ := w.Nation(owner)
		id := world.ProvinceID(i + 1) //nolint:gosec // At most the number of provinces.
		if unrest < b.rebellion || id == nation.Capital {
			continue
		}
		if rebels[n] == 0 || loads[i].Total() > loads[rebels[n]-1].Total() {
			rebels[n] = id
		}
	}
	return slices.DeleteFunc(rebels, func(id world.ProvinceID) bool { return id == 0 })
}

// HandOver ends what the economy holds for the owner of a land province that gets another one, or none with 0:
// its queue, training and survey, and a move of its capital there. Their cost goes back as when they are cancelled. The
// people and buildings stay, and the new owner starts without unrest. The tick is the current one.
//
// It does not change the owner in the world. Use State.Cede in package state, which does all of it.
func (e *Economy) HandOver(l *Ledger, id world.ProvinceID, to world.NationID, tick kernel.Tick) error {
	e.revision++
	p := e.province(id)
	if err := e.cancelOrders(l, p); err != nil {
		return err
	}
	for i := range e.nations {
		if e.nations[i].move.to == id {
			if err := e.CancelCapitalMove(l, e.nations[i].id); err != nil {
				return err
			}
		}
	}
	p.builder, p.runs, p.worker, p.unrest, p.acquired = 0, nil, 0, 0, 0
	if to == 0 { // Nobody's stockpile has to feed them now.
		p.hunger, p.unfed, p.wanting = 0, 0, 0
	} else {
		p.acquired = tick
	}
	return nil
}

// settleIn ends the newness of the provinces that their owners have had long enough.
func (e *Economy) settleIn(tick kernel.Tick) {
	for i := range e.provinces {
		if p := &e.provinces[i]; p.acquired != 0 && tick-p.acquired >= e.rules.balance.newFor {
			p.acquired = 0
		}
	}
}

// StateGovernance codes the unrest of provinces and when their owners got them, which version 6 of the state
// added. It is apart from [Economy.State] because it comes after what version 5 added.
func (e *Economy) StateGovernance(c *kernel.Coder) {
	for i := range e.provinces {
		p := &e.provinces[i]
		kernel.CodeInt(c, &p.unrest)
		kernel.CodeInt(c, &p.acquired)
	}
}

// startSeats gives a new nation the governor's seats that it needs to not be overextended, as far as its
// provinces have room. They go one per province and round, the capital first and then by ID, at first only where
// another slot stays free.
func (e *Economy) startSeats(w *world.World, n world.Nation) {
	seat := slices.IndexFunc(e.rules.buildings, func(r buildingRule) bool { return r.governor })
	if seat < 0 || e.nation(n.ID).rules.buildings[seat].locked {
		return
	}
	g := e.Governance(w, n.ID)
	own := ownedBy(w, n)
	missing := g.Load - g.Capacity
	perSeat := e.nation(n.ID).rules.balance.capacityPerSeat
	for _, spare := range []int{1, 0} {
		for added := true; added && missing > 0 && perSeat > 0; {
			added = false
			for _, id := range own {
				p := &e.provinces[id-1]
				if missing > 0 && len(p.buildings)+spare < e.rules.balance.slots && e.suits(id, seat) {
					e.startBuilding(id, seat)
					missing -= perSeat
					added = true
				}
			}
		}
	}
}

// ownedBy returns the provinces of a nation, the capital first and then by ID.
func ownedBy(w *world.World, n world.Nation) []world.ProvinceID {
	own := []world.ProvinceID{n.Capital}
	for p := range w.Provinces() {
		if p.Owner == n.ID && p.ID != n.Capital {
			own = append(own, p.ID)
		}
	}
	return own
}

// scaleUp returns a percentage of an amount that is not negative, rounded up.
func scaleUp(q kernel.Quantity, percent int64) (kernel.Quantity, error) {
	down, err := (-q).Scale(percent, 100)
	if down == math.MinInt64 {
		return 0, kernel.ErrOverflow
	}
	return -down, err
}
