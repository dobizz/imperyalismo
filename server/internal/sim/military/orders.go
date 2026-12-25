package military

import (
	"iter"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// MaxWaypoints is the most waypoints of a patrol, besides the hex where it begins.
const MaxWaypoints = 8

// Sight is what the nations know, and how they stand to each other. Everything that a unit decides follows
// from that of its own nation.
type Sight struct {
	// Known gives the map as a nation knows it.
	Known func(world.NationID) world.Knowledge
	// Contacts gives the foreign units that a nation sees, in any order. Without it nobody sees any.
	Contacts func(world.NationID) iter.Seq[world.Contact]
	// Hostile says whether the second nation is hostile to the first. Without it none is.
	Hostile func(nation, other world.NationID) bool
	// Peaceful says that no nation is hostile to another, so that nothing needs to be looked for.
	Peaceful bool
	// Allied says whether the second nation is an ally of the first. Without it none is.
	Allied func(nation, other world.NationID) bool
	// Owner gives who owned a province when a nation last saw any of it, and whether it has. It is asked for
	// the towns of allies, and without it none has one.
	Owner func(world.NationID, world.ProvinceID) (world.NationID, bool)
	// Occupier gives who occupied the town of a province when a nation last saw it, or 0. It is asked like Owner,
	// and without it no town is occupied.
	Occupier func(world.NationID, world.ProvinceID) world.NationID
	// Fortified says whether a fort stands in a province, for forts and sieges. Without it none does.
	Fortified func(world.ProvinceID) bool
	// Targets gives the units behind the contacts of a nation, for combat alone. Whatever a unit decides must
	// follow from the contact, and not from what else the server knows of the unit. Without it nobody fights.
	Targets func(world.NationID) iter.Seq2[world.UnitID, world.Contact]
}

func (s *Sight) contacts(nation world.NationID) iter.Seq[world.Contact] {
	if s.Contacts == nil {
		return func(func(world.Contact) bool) {}
	}
	return s.Contacts(nation)
}

func (s *Sight) hostile(nation, other world.NationID) bool {
	return !s.Peaceful && s.Hostile != nil && nation != other && s.Hostile(nation, other)
}

// holder returns the other nation that a nation last saw hold the town of a province, as its owner or as the occupier,
// or 0 if it knows of none.
func (s *Sight) holder(nation world.NationID, id world.ProvinceID) world.NationID {
	if s.Owner == nil {
		return 0
	}
	holder, known := s.Owner(nation, id)
	if !known {
		holder = 0
	}
	if s.Occupier != nil {
		if occupier := s.Occupier(nation, id); occupier != 0 {
			holder = occupier
		}
	}
	if holder == nation {
		return 0
	}
	return holder
}

// allyHolds reports whether a nation knows an ally to hold the town of a province.
func (s *Sight) allyHolds(nation world.NationID, id world.ProvinceID) bool {
	if s.Allied == nil {
		return false
	}
	holder := s.holder(nation, id)
	return holder != 0 && s.Allied(nation, holder)
}

// strangerHolds reports whether a nation knows another one that is not its ally to hold the town of a province.
func (s *Sight) strangerHolds(nation world.NationID, id world.ProvinceID) bool {
	holder := s.holder(nation, id)
	return holder != 0 && (s.Allied == nil || !s.Allied(nation, holder))
}

// allyRules reports whether a nation knows an ally to own a province whose town nobody occupies.
func (s *Sight) allyRules(nation world.NationID, id world.ProvinceID) bool {
	return s.allyHolds(nation, id) && (s.Occupier == nil || s.Occupier(nation, id) == 0)
}

// turn is one tick of movement or one command. It keeps what is worked out only once in it.
type turn struct {
	*Military
	w         *world.World
	sight     Sight
	tick      kernel.Tick
	knowledge []world.Knowledge // By nation ID less 1. Nil until it is needed, like the crowds.
	crowds    []crowd
	perils    []map[world.Hex]bool // By nation ID less 1, see [turn.dangers].
}

func (m *Military) turn(w *world.World, sight Sight, tick kernel.Tick) *turn {
	return &turn{
		Military: m, w: w, sight: sight, tick: tick,
		knowledge: make([]world.Knowledge, len(m.ready)), crowds: make([]crowd, len(m.ready)),
	}
}

func (t *turn) known(nation world.NationID) world.Knowledge {
	k := &t.knowledge[nation-1]
	if *k == nil {
		*k = t.sight.Known(nation)
	}
	return *k
}

// Manner is how a group moves.
type Manner struct {
	// Attack makes the units go after hostile units that come near on the way.
	Attack bool
	// Together makes all go at the speed of the slowest.
	Together bool
}

// able reports whether any of the units could ever enter all of the hexes, as far as their nation knows.
func (t *turn) able(units []world.Unit, hexes ...world.Hex) bool {
	return slices.ContainsFunc(units, func(u world.Unit) bool { return t.canEnter(u, hexes...) })
}

func (t *turn) canEnter(u world.Unit, hexes ...world.Hex) bool {
	moves := t.rulesOf(u.Owner).movers[u.Type]
	return moves.speed > 0 && !slices.ContainsFunc(hexes, func(h world.Hex) bool {
		return !enterable(t.known(u.Owner), t.rules.costs(moves), h)
	})
}

// Move orders units of one nation to a hex, in place of their earlier orders. The ways are planned by
// [Military.Advance]. A unit that is already there stops. If there are too many units to stand on the hex,
// some get one near it: see [turn.deal].
//
// The result is NotAble if, as far as the nation knows, none of the units could ever enter the hex. This is
// so for all orders to a place, and then nothing has changed.
func (m *Military) Move(w *world.World, sight Sight, units []world.Unit, goal world.Hex, how Manner) kernel.Result {
	units = m.obedient(units)
	t := m.turn(w, sight, 0)
	if !t.able(units, goal) {
		return kernel.NotAble
	}
	kind := world.OrderMove
	if how.Attack {
		kind = world.OrderAttackMove
	}
	pace := int64(0)
	for _, u := range units {
		if speed := m.rulesOf(u.Owner).movers[u.Type].speed; how.Together && t.canEnter(u, goal) && (pace == 0 || speed < pace) {
			pace = speed
		}
	}
	goals := t.deal(units, goal)
	for i, u := range units {
		x := t.give(u, kind)
		x.pace, x.post = pace, goals[i]
		t.order(x, u, goals[i])
	}
	return kernel.Accepted
}

// Attack sends units of one nation after a unit that the nation sees. The result is NotAble if none of them
// fights and could enter the hex of the target.
func (m *Military) Attack(w *world.World, sight Sight, units []world.Unit, target world.Contact) kernel.Result {
	units = m.obedient(units)
	t := m.turn(w, sight, 0)
	if !slices.ContainsFunc(units, func(u world.Unit) bool {
		return m.rulesOf(u.Owner).movers[u.Type].fights && t.canEnter(u, target.Hex)
	}) {
		return kernel.NotAble
	}
	goals := t.deal(units, target.Hex)
	for i, u := range units {
		x := t.give(u, world.OrderAttack)
		x.enemy, x.enemyOwner, x.seen, x.aim = target.Number, target.Owner, target.Hex, target.Hex
		t.order(x, u, goals[i])
	}
	return kernel.Accepted
}

// Patrol sends units of one nation from where each of them is along some waypoints and back, again and again.
// A unit that has no other hex to go to stops.
func (m *Military) Patrol(w *world.World, sight Sight, units []world.Unit, waypoints []world.Hex) kernel.Result {
	units = m.obedient(units)
	t := m.turn(w, sight, 0)
	if !t.able(units, waypoints...) {
		return kernel.NotAble
	}
	for _, u := range units {
		points := slices.Compact(slices.Concat([]world.Hex{u.Hex}, waypoints))
		if len(points) == 1 {
			m.Halt(u.ID)
			continue
		}
		x := t.give(u, world.OrderPatrol)
		x.points, x.leg = points, 1
		t.order(x, u, points[1])
	}
	return kernel.Accepted
}

// GuardHex sends units of one nation to a hex, where they stay.
func (m *Military) GuardHex(w *world.World, sight Sight, units []world.Unit, hex world.Hex) kernel.Result {
	units = m.obedient(units)
	t := m.turn(w, sight, 0)
	if !t.able(units, hex) {
		return kernel.NotAble
	}
	goals := t.deal(units, hex)
	for i, u := range units {
		x := t.give(u, world.OrderGuard)
		x.post = goals[i]
		t.order(x, u, goals[i])
	}
	return kernel.Accepted
}

// GuardUnit makes units of one nation follow another one of that nation, which must not be among them.
func (m *Military) GuardUnit(w *world.World, sight Sight, units []world.Unit, ward world.Unit) kernel.Result {
	units = m.obedient(units)
	t := m.turn(w, sight, 0)
	if ward.Carrier != 0 || !t.able(units, ward.Hex) {
		return kernel.NotAble
	}
	goals := t.deal(units, ward.Hex)
	for i, u := range units {
		x := t.give(u, world.OrderGuard)
		x.ward, x.aim = ward.ID, ward.Hex
		if u.Hex.Distance(ward.Hex) > m.rules.guardDistance {
			t.order(x, u, goals[i])
		} else {
			x.halt()
		}
	}
	return kernel.Accepted
}

// SetStance says what a unit does by itself from now on. Its order goes on.
func (m *Military) SetStance(u world.Unit, stance world.Stance) {
	x := m.obtain(u)
	x.stance = stance
	if x.over() {
		m.forget(u.ID)
	}
}

// Halt ends the order of a unit, which stays on its hex, also if that is full. It keeps its stance. A routed unit
// goes on.
func (m *Military) Halt(unit world.UnitID) {
	if x := m.find(unit); x != nil && !x.routed {
		x.end()
		if x.over() {
			m.forget(unit)
		}
	}
}

// Orders iterates over the units that have an order or another stance than the usual one, in the order of
// their IDs.
func (m *Military) Orders() iter.Seq[world.Order] {
	return func(yield func(world.Order) bool) {
		for i := range m.marches {
			x := &m.marches[i]
			o := world.Order{Unit: x.unit, Stance: x.stance, Kind: x.kind, Points: x.points, Ward: x.ward, Routed: x.routed}
			switch x.kind {
			case world.OrderAttack:
				o.Enemy = x.enemy
			case world.OrderMove, world.OrderAttackMove, world.OrderGuard, world.OrderDisembark:
				o.Goal = x.post // It means nothing if there is a ward.
			}
			if !yield(o) {
				return
			}
		}
	}
}

// find returns the march of a unit, or nil. It is valid until marches come or go.
func (m *Military) find(unit world.UnitID) *march {
	if i, ok := m.march(unit); ok {
		return &m.marches[i]
	}
	return nil
}

// obtain returns the march of a unit, a new one if it has none.
func (m *Military) obtain(u world.Unit) *march {
	i, ok := m.march(u.ID)
	if !ok {
		m.marches = slices.Insert(m.marches, i, march{unit: u.ID, owner: u.Owner, stance: world.DefensiveStance})
	}
	return &m.marches[i]
}

// forget drops the march of a unit: its order, stance and way. The unit may live on, so what else is known of it stays.
func (m *Military) forget(unit world.UnitID) {
	if i, ok := m.march(unit); ok {
		m.marches = slices.Delete(m.marches, i, i+1)
	}
}

// bury forgets all about a unit that is gone for good.
func (m *Military) bury(unit world.UnitID) {
	m.forget(unit)
	if i, ok := m.shortage(unit); ok {
		m.shortages = slices.Delete(m.shortages, i, i+1)
	}
}

// give replaces the order of a unit. The way that it is on stays until the next is planned.
func (m *Military) give(u world.Unit, kind world.OrderKind) *march {
	x := m.obtain(u)
	x.clear()
	x.kind = kind
	return x
}

// order sends a unit to a hex for a command of its player, which puts it at the end of the queue for
// planning. Repeating a waiting order keeps its turn.
func (t *turn) order(x *march, u world.Unit, goal world.Hex) {
	if x.goal != goal {
		x.asked = 0
	}
	t.send(x, u, goal)
}

// send makes a unit go to a hex. If it waits for a way already, it keeps its turn.
func (t *turn) send(x *march, u world.Unit, goal world.Hex) {
	t.count(x, u, -1)
	x.goal = goal
	if x.asked == 0 {
		t.lastAsked++
		x.asked = t.lastAsked
	}
	t.count(x, u, 1)
}
