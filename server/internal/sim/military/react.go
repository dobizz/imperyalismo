package military

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const (
	// lookEvery is how many ticks pass between two looks of a nation for hostile units near its own. The
	// nations take turns.
	lookEvery = 5
	// farther is how much of the distance a unit that is followed has to move before the way is planned
	// again: one part in this many. So a long way is planned seldom, and one to a unit nearby at each step.
	farther = 8
)

// track lets units go after those that they attack or guard, and gives up what is lost. Only the hexes on
// which the nation sees an enemy count: one that is out of sight cannot be found any more, not even when it
// comes back, because it then has another number.
func (t *turn) track() {
	wanted := make([][]uint64, len(t.ready)) // By nation ID less 1: the numbers of enemies.
	for i := range t.marches {
		if x := &t.marches[i]; x.enemy != 0 {
			wanted[x.owner-1] = append(wanted[x.owner-1], x.enemy)
		}
	}
	found := make([][]world.Contact, len(wanted)) // At the positions of wanted. Those not found are zero.
	for n := range wanted {
		if len(wanted[n]) == 0 {
			continue
		}
		slices.Sort(wanted[n])
		wanted[n] = slices.Compact(wanted[n])
		found[n] = make([]world.Contact, len(wanted[n]))
		for c := range t.sight.contacts(world.NationID(n + 1)) { //nolint:gosec // At most the number of nations.
			if at, ok := slices.BinarySearch(wanted[n], c.Number); ok {
				found[n][at] = c
			}
		}
	}
	for i := range t.marches {
		x := &t.marches[i]
		if x.enemy == 0 && x.ward == 0 || x.kind == world.OrderEmbark {
			continue
		}
		u, _ := t.w.Unit(x.unit) // It exists, or step would have cleared the march.
		var ward world.Unit
		if x.ward != 0 {
			var ok bool
			if ward, ok = t.w.Unit(x.ward); !ok || ward.Owner != x.owner || ward.Carrier != 0 {
				x.end()
				continue
			}
		}
		if x.enemy != 0 {
			at, _ := slices.BinarySearch(wanted[x.owner-1], x.enemy)
			c := found[x.owner-1][at]
			if c.Owner == x.enemyOwner && t.pursues(x, u, c) {
				x.seen = c.Hex
				t.approach(x, u, c.Hex)
				continue
			}
			t.giveUp(x, u)
		}
		if x.ward != 0 && u.Hex.Distance(ward.Hex) > t.rules.guardDistance {
			t.approach(x, u, ward.Hex)
		}
	}
}

// approach sends a unit to one that it follows, unless it is there or on a way that is still good enough.
func (t *turn) approach(x *march, u world.Unit, to world.Hex) {
	moved := x.aim.Distance(to)
	if moved == 0 || x.going() && moved*farther < u.Hex.Distance(to) {
		return
	}
	x.aim = to
	t.send(x, u, t.dealOne(u, to))
}

// giveUp ends the pursuit of an enemy. A unit that was ordered to attack goes to where its nation last saw
// the enemy. Others go back to what they were doing.
func (t *turn) giveUp(x *march, u world.Unit) {
	attack := x.kind == world.OrderAttack
	x.enemy, x.enemyOwner = 0, 0
	switch {
	case attack:
		x.kind = world.OrderMove
		x.post = t.dealOne(u, x.seen)
	case x.ward != 0: // It stands where it is if that is near enough.
		x.halt()
		x.aim = u.Hex
		return
	}
	t.send(x, u, x.post)
}

// reach returns how near an enemy has to be to a unit that goes after it by itself, 0 for never, and how far
// it may be from the place or the way of the unit.
func (t *turn) reach(x *march) (engage, leash int) {
	switch x.kind {
	case world.OrderMove, world.OrderAttack, world.OrderEmbark, world.OrderDisembark:
		return 0, 0
	case world.OrderAttackMove, world.OrderPatrol:
		return t.rules.engageDistance, t.rules.leashDistance
	}
	switch x.stance {
	case world.HoldStance:
		return 0, 0
	case world.AggressiveStance:
		return t.rules.engageDistance, t.rules.leashDistance
	}
	if x.ward != 0 {
		return 1, 1 + t.rules.guardDistance
	}
	return 1, 1
}

// anchor returns the hex from which the leash of a unit is measured: that of the unit it guards, or its place,
// or where it left its way. Units that only pass by have none, and then it is their own hex.
func (t *turn) anchor(x *march, u world.Unit) world.Hex {
	switch {
	case x.ward != 0:
		ward, _ := t.w.Unit(x.ward) // It exists, or track would have ended the order.
		return ward.Hex
	case x.kind == world.OrderGuard || x.away:
		return x.post
	}
	return u.Hex
}

// pursues reports whether a unit goes on after an enemy that its nation sees.
func (t *turn) pursues(x *march, u world.Unit, c world.Contact) bool {
	if x.kind == world.OrderAttack {
		return true
	}
	_, leash := t.reach(x)
	return leash > 0 && t.anchor(x, u).Distance(c.Hex) <= leash && t.sight.hostile(x.owner, c.Owner)
}

// look finds hostile units for those that go after them by themselves. A nation that sees no hostile unit
// costs nothing, and for the others each unit looks only at those near it.
func (t *turn) look() {
	if t.sight.Peaceful {
		return
	}
	hostile := make([][]world.Contact, len(t.ready)) // By nation ID less 1, by row and column.
	seen := false
	for n := range hostile {
		id := world.NationID(n + 1) //nolint:gosec // At most the number of nations.
		if (t.tick+kernel.Tick(n))%lookEvery != 0 || !t.hasEnemies(id) {
			continue
		}
		for c := range t.sight.contacts(id) {
			if t.sight.hostile(id, c.Owner) {
				hostile[n] = append(hostile[n], c)
			}
		}
		slices.SortFunc(hostile[n], func(a, b world.Contact) int {
			if a.Hex != b.Hex {
				return index(a.Hex) - index(b.Hex)
			}
			return cmp.Compare(a.Number, b.Number)
		})
		seen = seen || len(hostile[n]) > 0
	}
	if !seen {
		return
	}
	type meeting struct {
		unit  world.Unit
		enemy world.Contact
	}
	var meetings []meeting // Carried out later, because that adds marches.
	idle := march{stance: world.DefensiveStance}
	i := 0
	for u := range t.w.Units() {
		moves := t.rulesOf(u.Owner).movers[u.Type]
		if u.Carrier != 0 || len(hostile[u.Owner-1]) == 0 || !moves.fights || moves.speed <= 0 {
			continue
		}
		for i < len(t.marches) && t.marches[i].unit < u.ID {
			i++
		}
		x := &idle
		if i < len(t.marches) && t.marches[i].unit == u.ID {
			x = &t.marches[i]
		}
		if x.enemy != 0 || x.routed {
			continue
		}
		if c, ok := t.nearest(x, u, hostile[u.Owner-1]); ok {
			meetings = append(meetings, meeting{u, c})
		}
	}
	for _, m := range meetings {
		x := t.obtain(m.unit)
		if !x.away && (x.kind == world.NoOrder || x.kind == world.OrderPatrol) {
			x.away, x.post = true, m.unit.Hex
		}
		x.enemy, x.enemyOwner, x.seen, x.aim = m.enemy.Number, m.enemy.Owner, m.enemy.Hex, m.enemy.Hex
		t.send(x, m.unit, t.dealOne(m.unit, m.enemy.Hex))
	}
}

func (t *turn) hasEnemies(nation world.NationID) bool {
	for n := range t.ready {
		if t.sight.hostile(nation, world.NationID(n+1)) { //nolint:gosec // At most the number of nations.
			return true
		}
	}
	return false
}

// nearest returns the enemy that a unit goes after: the nearest one within its reach and leash, to which it can
// go in a straight line. Among equals it is the one furthest north, then west. The straight line keeps units
// from going a long way round to an enemy on the other bank, and makes a search for a way unnecessary.
func (t *turn) nearest(x *march, u world.Unit, enemies []world.Contact) (best world.Contact, ok bool) {
	engage, leash := t.reach(x)
	if engage == 0 {
		return best, false
	}
	anchor := t.anchor(x, u)
	shortest := engage + 1
	for row := max(0, u.Hex.Row()-engage); row <= min(world.Height-1, u.Hex.Row()+engage); row++ {
		// The map wraps, so the columns may be two stretches, from first to last.
		first, last := u.Hex.Col()-engage, u.Hex.Col()+engage
		for _, shift := range [3]int{-world.Width, 0, world.Width} {
			from, to := max(0, first+shift), min(world.Width-1, last+shift)
			if from > to {
				continue
			}
			at, _ := slices.BinarySearchFunc(enemies, row*world.Width+from, func(c world.Contact, i int) int {
				return cmp.Compare(index(c.Hex), i)
			})
			for ; at < len(enemies) && index(enemies[at].Hex) <= row*world.Width+to; at++ {
				c := enemies[at]
				d := u.Hex.Distance(c.Hex)
				if d < shortest && anchor.Distance(c.Hex) <= leash && t.direct(u, c.Hex) {
					best, ok, shortest = c, true, d
				}
			}
		}
	}
	return best, ok
}

// direct reports whether a unit can go to a hex in a straight line, as far as its nation knows.
func (t *turn) direct(u world.Unit, to world.Hex) bool {
	return t.canEnter(u, u.Hex.Line(to)[1:]...)
}

func index(h world.Hex) int { return h.Row()*world.Width + h.Col() }

// arrive says what a unit does that has come to where it was going. One that would stand on a full hex goes
// on to the nearest free one.
func (t *turn) arrive(x *march, u world.Unit) {
	switch {
	case ferrying(x.kind): // [turn.ferry] takes it from here.
	case x.enemy != 0: // It stays with the enemy.
	case x.kind == world.OrderPatrol:
		if x.away {
			x.away = false
		} else {
			x.turnAt()
		}
		t.send(x, u, x.points[x.leg])
	case t.full(x, u) && t.moveOn(x, u):
	case x.kind == world.OrderGuard:
	default:
		x.end()
	}
}

// moveOn sends a unit from a full hex to the nearest free one, and reports whether there is one.
func (t *turn) moveOn(x *march, u world.Unit) bool {
	free := t.dealOne(u, u.Hex)
	if free == u.Hex {
		return false
	}
	x.post = free
	t.send(x, u, free)
	return true
}

// stranded says what a unit does that has no way to where it should go. One that went after an enemy by
// itself goes back to what it was doing. For any other the order ends, and it stays where it is.
func (t *turn) stranded(x *march, u world.Unit) {
	x.halt()
	if x.enemy != 0 && x.kind != world.OrderAttack {
		t.giveUp(x, u)
		return
	}
	x.end()
}
