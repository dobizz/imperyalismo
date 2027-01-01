package military

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/effects"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrState reports a military state that breaks its own rules, such as recruits without their cost.
var ErrState = errors.New("invalid military state")

// highestPrice is far more than technologies can add to the cost of a unit, in percent.
const highestPrice = 10_000

// Military holds the recruitment queue of every province. Create it with [New]. It is not safe for
// concurrent use.
//
// Methods take the world, the economy and the ledger that belong to it. An error from one that changes
// something means that the state can no longer be trusted.
type Military struct {
	rules *rules
	// nations holds the rules for each nation, at the position ID - 1, with what its technologies change. They
	// follow from what it knows. See [Military.SetEffects].
	nations []*rules
	// provinces holds every land province and sea zone at the position ID - 1. Those at sea stay empty.
	provinces []province
	// lastEscrow is the newest ID of a recruitment account.
	lastEscrow uint32

	// marches holds the units that have an order, are on a way or have another stance than the usual one, in
	// the order of their IDs.
	marches []march
	// lastAsked counts the orders that needed a way.
	lastAsked uint64
	// ready holds for each nation, at the position ID - 1, the tick from which it may search ways again.
	ready []kernel.Tick
	// finder is only the working memory of path searches. No result depends on earlier ones.
	finder *world.Pathfinder
	// sieges holds how far the sieges of towns have got, by province and then besieger.
	sieges []siege
	// blockades holds who has command of the water at which harbour, by province and then blockader.
	blockades []blockade
	// shortages holds the units that are short of supply or still recover from it, in the order of their IDs.
	shortages []shortage
	// areas holds for each nation, at the position ID - 1, how far its supply reaches by land and by sea. It
	// follows from what the nation has and knows, and is kept only to save work. See [Military.area].
	areas [][2]supplyArea

	// felled is what the last round of combat brought down, until [Military.TakeFelled]. It is not part of the state.
	felled []Felled
	// struck is the same for who struck whom in that round, until [Military.TakeStrikes].
	struck []Strike
	// ended is the same for the units that are gone, until [Military.TakeEnded].
	ended []Ended

	// revision is not part of the state. See [Military.Revision].
	revision uint64

	// chance is the secret that the luck of every strike comes from. See [Military.SetChance].
	chance [chanceSize]byte
}

type province struct {
	queue     []recruits
	last      uint32         // The newest ID in the queue, even if it is gone.
	recruiter world.NationID // The nation that gave the orders.
}

// New returns the military without recruits, with the rules in the content of the world.
func New(w *world.World) (*Military, error) {
	r, err := newRules(w)
	if err != nil {
		return nil, err
	}
	var nations world.NationID
	for n := range w.Nations() {
		nations = max(nations, n.ID)
	}
	return &Military{
		rules: r, nations: slices.Repeat([]*rules{r}, int(nations)), provinces: make([]province, len(r.harbours)),
		ready: make([]kernel.Tick, nations), finder: &world.Pathfinder{}, areas: make([][2]supplyArea, nations),
	}, nil
}

// SetEffects makes the technologies of a nation count, from now on. Call it whenever they change, and for
// every nation of a match that was read. Units that exist or are ordered stay, whatever they need, and recruits
// in training keep their cost and time.
func (m *Military) SetEffects(w *world.World, id world.NationID, fx *effects.Effects) {
	if id > 0 && int(id) <= len(m.nations) {
		m.nations[id-1] = m.rules.with(fx, w.Content())
		m.revision++
	}
}

// rulesOf returns the rules for a nation.
func (m *Military) rulesOf(id world.NationID) *rules {
	if id == 0 || int(id) > len(m.nations) {
		return m.rules
	}
	return m.nations[id-1]
}

// province returns the state of a province, or nil if there is none with this ID.
func (m *Military) province(id world.ProvinceID) *province {
	if id == 0 || int(id) > len(m.provinces) {
		return nil
	}
	return &m.provinces[id-1]
}

// Run is the economy tick. It comes after that of the economy, so the people eat before the armies, recruits
// get what production, buildings, taxes and upkeep have left, ships in port are repaired with what is left then,
// and morale follows from whether the nation could
// pay just now. A new unit costs upkeep and draws supplies from the next economy tick on.
func (m *Military) Run(w *world.World, e *economy.Economy, l *economy.Ledger, sight Sight) error {
	insolvent := map[world.NationID]bool{} // For lookup only.
	for n := range w.Nations() {
		insolvent[n.ID] = e.Finances(l, n.ID).Stage >= economy.Insolvent
	}
	hungry, err := m.supply(w, e, l, sight)
	if err != nil {
		return fmt.Errorf("supply: %w", err)
	}
	if err := m.train(w, e, l, insolvent); err != nil {
		return fmt.Errorf("recruitment: %w", err)
	}
	// Before the morale, which ends the rest of units that were hit.
	if err := m.repair(w, e, l, sight, insolvent); err != nil {
		return fmt.Errorf("repair: %w", err)
	}
	return m.pay(w, insolvent, hungry, sight)
}

// pay changes the morale of the military units: it falls while their nation cannot pay them, and while they are
// short of supply, by what hungry says. Otherwise it rises, unless they were hit a short while ago or have not
// recovered from a shortage. It rises faster at home. A unit that has none left routs.
func (m *Military) pay(
	w *world.World, insolvent map[world.NationID]bool, hungry map[world.UnitID]kernel.Quantity,
	sight Sight,
) error {
	for u := range w.Units() {
		rested := true
		if x := m.find(u.ID); x != nil && x.unrest > 0 {
			x.unrest--
			rested = false
		}
		var morale kernel.Quantity
		loss := hungry[u.ID]
		if insolvent[u.Owner] {
			loss += m.rules.moraleLoss
		}
		switch {
		case loss > 0:
			morale = max(u.Morale-loss, 0)
		case !rested || u.Morale == world.FullMorale || m.stage(u.ID) != world.Supplied:
			continue
		default:
			gain := m.rules.moraleAway
			if atHome(w, u, m.rules.movers[u.Type].naval || u.Carrier != 0, &sight) {
				gain = m.rules.moraleHome
			}
			morale = min(u.Morale+gain, world.FullMorale)
		}
		if morale == u.Morale || !m.rules.military(u.Type) {
			continue
		}
		if err := w.SetMorale(u.ID, morale); err != nil {
			return err
		}
		u.Morale = morale
		m.rout(u)
	}
	m.drop()
	return nil
}

// Disband removes a military unit for good. Its people become laborers of the province in which it stands,
// if its nation owns that, and otherwise of the province of the nation whose town is nearest. The goods
// that it was made of are lost.
//
// The result is NotAble for a civilian unit, for a unit aboard, for a ship with units aboard, and for a nation
// without a province, where nobody could take the people in.
func (m *Military) Disband(w *world.World, e *economy.Economy, u world.Unit) (kernel.Result, error) {
	kind, ok := m.rules.find(u.Type)
	if !ok || u.Carrier != 0 || load(w, u.ID) > 0 {
		return kernel.NotAble, nil
	}
	home := homeOf(w, u)
	if home == 0 {
		return kernel.NotAble, nil
	}
	if err := e.Discharge(home, m.rules.units[kind].people); err != nil {
		return 0, err
	}
	m.bury(u.ID)
	m.ended = append(m.ended, Ended{u.ID, Disbanded})
	return kernel.Accepted, w.RemoveUnit(u.ID)
}

// EndReason says how a unit went. The numbers are those of pb.UnitEnd.
type EndReason uint8

// The ways in which a unit can go.
const (
	// Fell is a unit that lost its last strength in a fight.
	Fell EndReason = iota + 1
	// Starved is one that lost it because it was out of supply for too long.
	Starved
	// Disbanded is one that its nation sent home.
	Disbanded
	// WentDown is one that was aboard a ship that is gone.
	WentDown
)

// Ended is a unit that is gone, and why.
type Ended struct {
	Unit world.UnitID
	Why  EndReason
}

// TakeEnded returns the units that are gone since the last call, by unit, and forgets them. It leaves out those of a nation
// that is gone itself.
func (m *Military) TakeEnded() []Ended {
	list := m.ended
	m.ended = nil
	slices.SortFunc(list, func(a, b Ended) int { return cmp.Compare(a.Unit, b.Unit) })
	return list
}

// Dismiss removes every unit of a nation that is gone. Nobody takes their people in, and nobody is left to be told why.
func (m *Military) Dismiss(w *world.World, nation world.NationID) error {
	var units []world.UnitID
	for u := range w.Units() {
		if u.Owner == nation {
			units = append(units, u.ID)
		}
	}
	for _, id := range units {
		if err := m.remove(w, id, 0); err != nil {
			return err
		}
	}
	return nil
}

// Inherit gives every unit of a nation that is gone to its heir. They stay where they are, with those aboard, and lose
// their orders. Who goes after one of them goes after a unit of the heir now.
func (m *Military) Inherit(w *world.World, nation, heir world.NationID) error {
	var units []world.UnitID
	for u := range w.Units() {
		if u.Owner == nation {
			units = append(units, u.ID)
		}
	}
	for _, id := range units {
		m.forget(id)
		if err := w.SetUnitOwner(id, heir); err != nil {
			return err
		}
		u, _ := w.Unit(id)
		m.rout(u) // One without morale goes on fleeing.
	}
	var own []world.UnitID
	for i := range m.marches {
		if x := &m.marches[i]; x.enemyOwner == nation {
			if x.owner == heir {
				own = append(own, x.unit)
			} else {
				x.enemyOwner = heir
			}
		}
	}
	for _, id := range own {
		m.Halt(id)
	}
	m.EndSiegesBy(nation)
	return nil
}

// homeOf returns the province in which the people of a unit settle, or 0 if its nation has none. An occupied
// province takes them only if the nation has no other.
func homeOf(w *world.World, u world.Unit) world.ProvinceID {
	here := w.Tile(u.Hex).Province
	var home, occupied world.ProvinceID
	nearest := math.MaxInt
	for p := range w.Provinces() {
		if p.Owner != u.Owner {
			continue
		}
		if p.Occupier != 0 {
			if occupied == 0 {
				occupied = p.ID
			}
			continue
		}
		if p.ID == here {
			return here
		}
		town, _ := w.Town(p.Town)
		if d := town.Hex.Distance(u.Hex); d < nearest {
			home, nearest = p.ID, d
		}
	}
	return cmp.Or(home, occupied)
}

// HandOver ends the recruitment in a province that gets another owner, or none: the people go home, and the
// nation that ordered the units gets the refund, as when it cancels them. Units stay.
func (m *Military) HandOver(e *economy.Economy, l *economy.Ledger, id world.ProvinceID) error {
	return m.dropForeignOrders(e, l, id, 0)
}

// State implements [kernel.Stateful]. Read into a value from [New] for the same world, and call
// [Military.Validate] afterwards.
func (m *Military) State(c *kernel.Coder) {
	for i := range m.provinces {
		p := &m.provinces[i]
		kernel.CodeList(c, &p.queue, func(c *kernel.Coder, r *recruits) {
			kernel.CodeInt(c, &r.kind)
			kernel.CodeInt(c, &r.id)
			kernel.CodeInt(c, &r.done)
			kernel.CodeInt(c, &r.escrow)
		})
		kernel.CodeInt(c, &p.last)
		kernel.CodeInt(c, &p.recruiter)
	}
	kernel.CodeInt(c, &m.lastEscrow)
	if c.Since(3) {
		m.codeMarches(c)
	}
	m.codePrices(c)
}

// codePrices codes what version 4 added: the price and time of the units in training. Before that no technology
// had an effect.
func (m *Military) codePrices(c *kernel.Coder) {
	for i := range m.provinces {
		for j := range m.provinces[i].queue {
			r := &m.provinces[i].queue[j]
			if c.Since(4) {
				kernel.CodeInt(c, &r.price)
				kernel.CodeInt(c, &r.time)
			} else if r.escrow != 0 && r.kind >= 0 && r.kind < len(m.rules.units) {
				r.price, r.time = 100, m.rules.units[r.kind].time
			}
		}
	}
}

// StateSupply codes what version 7 added to the military. It is not a part of [Military.State], so that the
// parts before it keep their places.
func (m *Military) StateSupply(c *kernel.Coder) {
	kernel.CodeList(c, &m.shortages, func(c *kernel.Coder, x *shortage) {
		kernel.CodeInt(c, &x.unit)
		kernel.CodeInt(c, &x.ticks)
		c.Bool(&x.dry)
	})
}

// Validate checks everything that the rules rely on, for a military that was read. The error wraps
// ErrState.
func (m *Military) Validate(w *world.World, l *economy.Ledger) error {
	paid := map[uint32]bool{} // For lookup only.
	for p := range w.Provinces() {
		if err := m.validateProvince(w, l, p, paid); err != nil {
			return fmt.Errorf("%w: province %d: %w", ErrState, p.ID, err)
		}
	}
	for _, a := range l.Accounts() {
		if a.Kind() == economy.KindRecruitment && !paid[a.ID()] {
			return fmt.Errorf("%w: money for a unit that nobody recruits", ErrState)
		}
	}
	if err := m.validateAboard(w); err != nil {
		return fmt.Errorf("%w: %w", ErrState, err)
	}
	if err := m.validateShortages(w); err != nil {
		return fmt.Errorf("%w: %w", ErrState, err)
	}
	if err := m.validateMarches(w); err != nil {
		return fmt.Errorf("%w: %w", ErrState, err)
	}
	if err := m.validateSieges(w); err != nil {
		return fmt.Errorf("%w: %w", ErrState, err)
	}
	if err := m.validateBlockades(w); err != nil {
		return fmt.Errorf("%w: %w", ErrState, err)
	}
	return nil
}

func (m *Military) validateProvince(w *world.World, l *economy.Ledger, at world.Province, paid map[uint32]bool) error {
	p := m.province(at.ID)
	if len(p.queue) == 0 {
		return nil
	}
	if _, ok := w.Nation(p.recruiter); !ok || at.Sea {
		return errors.New("recruits of nobody")
	}
	if len(p.queue) > m.rules.queueLimit {
		return errors.New("too many recruits")
	}
	for i, r := range p.queue {
		if r.id == 0 || r.id > p.last || p.position(r.id) != i {
			return errors.New("a queue has a wrong ID")
		}
		if r.kind < 0 || r.kind >= len(m.rules.units) || m.rulesOf(p.recruiter).units[r.kind].locked ||
			m.rules.units[r.kind].naval && !m.rules.harbours[at.ID-1].exists {
			return errors.New("recruits for a unit that is not possible there")
		}
		if err := m.validateRecruits(l, r, paid); err != nil {
			return err
		}
	}
	return nil
}

// validateRecruits checks the progress of a training and that its account holds exactly its cost.
func (m *Military) validateRecruits(l *economy.Ledger, r recruits, paid map[uint32]bool) error {
	rule := &m.rules.units[r.kind]
	if r.escrow == 0 {
		if r.done != 0 || r.price != 0 || r.time != 0 {
			return errors.New("a training that nobody has paid for")
		}
		return nil
	}
	if r.done < 0 || r.done >= r.time || r.price < 0 || r.price > highestPrice {
		return errors.New("a training with impossible progress or price")
	}
	if paid[r.escrow] || r.escrow > m.lastEscrow {
		return errors.New("a training with a wrong account")
	}
	paid[r.escrow] = true
	cost, held := rule.priced(r.price), 0
	for asset, q := range l.Balances(economy.RecruitmentAccount(r.escrow)) {
		if !slices.Contains(cost, amount{asset, q}) {
			return errors.New("a training with the wrong amount set aside")
		}
		held++
	}
	if held != len(cost) {
		return errors.New("a training that is not paid in full")
	}
	return nil
}
