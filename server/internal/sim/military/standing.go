package military

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is what the standing orders ask about recruitment and stances, see "Standing orders" in
// docs/design/gameplay.md. What they need to fall back is in fallback.go.

// Muster is how the recruitment of a province stands for a type of unit, for its owner.
type Muster struct {
	// Waiting is how many units of the type are in the queue.
	Waiting int
	// Room is how many more units the queue takes, and Hands for how many of the type the province still has people,
	// at most Room.
	Room, Hands int
	// Inland is set for a ship if the province has no coast, and Locked if the nation lacks a technology.
	Inland, Locked bool
	Cost           []economy.Amount // Of one unit.
	// First describes the entry at the front of the queue.
	First struct {
		// Paid is set once its cost is set aside, and Ruled if a standing order asked for it.
		Paid, Ruled bool
		Cost        []economy.Amount
		// Manned is set if the province has the people for it.
		Manned bool
	}
}

// Muster looks at a type of unit in a land province. What an earlier owner ordered does not count, because it is
// cancelled with the next order.
func (m *Military) Muster(e *economy.Economy, owner world.NationID, id world.ProvinceID, unit string) Muster {
	kind, ok := m.rules.find(unit)
	p := m.province(id)
	if !ok || p == nil {
		return Muster{Locked: true}
	}
	units := m.rulesOf(owner).units
	rule := &units[kind]
	r := Muster{
		Room: m.rules.queueLimit, Inland: rule.naval && !m.rules.harbours[id-1].exists, Locked: rule.locked,
		Cost: listed(rule.priced(rule.price)),
	}
	needed := kernel.Quantity(0) // The people of those that are not paid.
	if p.recruiter == owner && len(p.queue) > 0 {
		r.Room = max(0, r.Room-len(p.queue))
		for _, x := range p.queue {
			if x.kind == kind {
				r.Waiting++
			}
			if x.escrow == 0 {
				needed += units[x.kind].people
			}
		}
		first := p.queue[0]
		next := &units[first.kind]
		r.First.Paid, r.First.Ruled, r.First.Cost = first.escrow != 0, first.ruled, listed(next.priced(next.price))
		r.First.Manned = e.CanEnlist(id, next.people)
	}
	for r.Hands < r.Room && e.CanEnlist(id, needed+rule.people*kernel.Quantity(r.Hands+1)) {
		r.Hands++
	}
	return r
}

// BindRecruit says that a standing order asked for the newest entry in the queue of a province, so that the reserves
// bind it. Call it directly after [Military.Recruit] has accepted the entry.
func (m *Military) BindRecruit(id world.ProvinceID) {
	queue := m.province(id).queue
	queue[len(queue)-1].ruled = true
	m.revision++
}

// Commit adds what the units will take that rules have ordered for a nation and that are not paid yet to a list in
// the order of the assets, and returns the list.
func (m *Military) Commit(w *world.World, nation world.NationID, list []economy.Amount) []economy.Amount {
	units := m.rulesOf(nation).units
	for p := range w.Provinces() {
		if at := m.province(p.ID); p.Owner == nation && at.recruiter == nation {
			for _, x := range at.queue {
				if !x.ruled || x.escrow != 0 {
					continue
				}
				for _, c := range units[x.kind].priced(units[x.kind].price) {
					list = economy.AddTo(list, c.asset, c.amount)
				}
			}
		}
	}
	return list
}

// StateRuled codes which entries of the recruitment queues standing orders asked for, which version 11 of the state
// added.
func (m *Military) StateRuled(c *kernel.Coder) {
	for i := range m.provinces {
		for j := range m.provinces[i].queue {
			c.Bool(&m.provinces[i].queue[j].ruled)
		}
	}
}

// Post is a type of unit of a nation in a province.
type Post struct {
	Nation   world.NationID
	Province world.ProvinceID
	Unit     string
}

// Garrisons counts the units of every nation by province. A unit at sea, or aboard a ship there, counts for each land
// province next to its hex. The map is for lookup only.
func Garrisons(w *world.World) map[Post]int {
	list := map[Post]int{}
	for u := range w.Units() {
		if at := w.Tile(u.Hex); !at.Terrain.IsSea() {
			list[Post{u.Owner, at.Province, u.Type}]++
			continue
		}
		var coasts []world.ProvinceID
		for _, h := range u.Hex.Neighbours() {
			if at := w.Tile(h); !at.Terrain.IsSea() && !slices.Contains(coasts, at.Province) {
				coasts = append(coasts, at.Province)
				list[Post{u.Owner, at.Province, u.Type}]++
			}
		}
	}
	return list
}

// Borders returns the provinces of a nation that touch by land one that it last saw another nation hold which is not
// its ally, in ID order.
func (m *Military) Borders(w *world.World, sight Sight, nation world.NationID) []world.ProvinceID {
	var list []world.ProvinceID
	for p := range w.Provinces() {
		if p.Owner == nation && slices.ContainsFunc(m.rules.touching[p.ID-1], func(id world.ProvinceID) bool {
			return sight.strangerHolds(nation, id)
		}) {
			list = append(list, p.ID)
		}
	}
	return list
}

// Troop is a military unit that is not aboard a ship, as the standing orders of its nation see it.
type Troop struct {
	Unit world.Unit
	// Province is that of its hex, which at sea is a sea zone.
	Province world.ProvinceID
	Naval    bool
	Stance   world.Stance
	// Hit is set if it was hit a short while ago, and Leaving if it has a plain order to move, or one to go aboard or
	// ashore.
	Hit, Leaving bool
}

// Troops returns the military units of every nation that are not aboard, by nation ID less 1 and then in ID order.
// Merchant ships and civilians are not among them.
func (m *Military) Troops(w *world.World) [][]Troop {
	return m.troops(w, func(world.Unit, *march) bool { return true })
}

// troops returns the Troops that fit. The march is nil for a unit that has none.
func (m *Military) troops(w *world.World, fits func(world.Unit, *march) bool) [][]Troop {
	list := make([][]Troop, len(m.ready))
	i := 0
	for u := range w.Units() {
		for i < len(m.marches) && m.marches[i].unit < u.ID {
			i++
		}
		var x *march
		if i < len(m.marches) && m.marches[i].unit == u.ID {
			x = &m.marches[i]
		}
		moves := m.rules.movers[u.Type]
		if u.Carrier != 0 || !moves.fights || !fits(u, x) {
			continue
		}
		t := Troop{Unit: u, Province: w.Tile(u.Hex).Province, Naval: moves.naval, Stance: world.DefensiveStance}
		if x != nil {
			t.Stance, t.Hit = x.stance, x.unrest > 0
			t.Leaving = x.kind == world.OrderMove || ferrying(x.kind)
		}
		list[u.Owner-1] = append(list[u.Owner-1], t)
	}
	return list
}
