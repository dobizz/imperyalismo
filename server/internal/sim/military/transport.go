package military

import (
	"cmp"
	"errors"
	"iter"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Land units cross water aboard ships. A unit that is aboard has the ship in [world.Unit.Carrier] and is on its hex.
// It is not on the map for anybody: it takes no place on a hex, sees nothing, does not fight and takes no orders.
// See "Navy" in docs/design/gameplay.md.

// ferrying reports whether an order is about going aboard or ashore.
func ferrying(kind world.OrderKind) bool {
	return kind == world.OrderEmbark || kind == world.OrderDisembark
}

// load returns how many units are aboard a ship.
func load(w *world.World, ship world.UnitID) int {
	n := 0
	for u := range w.Units() {
		if u.Carrier == ship {
			n++
		}
	}
	return n
}

// loads returns how many units are aboard each ship that has some. It is for lookup only.
func loads(w *world.World) map[world.UnitID]int {
	list := map[world.UnitID]int{}
	for u := range w.Units() {
		if u.Carrier != 0 {
			list[u.Carrier]++
		}
	}
	return list
}

// passengers iterates over the units that are aboard a ship, in the order of their IDs.
func passengers(w *world.World, ship world.UnitID) iter.Seq[world.Unit] {
	return func(yield func(world.Unit) bool) {
		for u := range w.Units() {
			if u.Carrier == ship && !yield(u) {
				return
			}
		}
	}
}

// remove takes a unit off the world for good, and forgets about it. A ship takes all who are aboard with it, and
// their people. Every unit that falls or starves goes this way, and those of a nation that is gone, for which there is no
// reason. One that is gone already is left.
func (m *Military) remove(w *world.World, unit world.UnitID, why EndReason) error {
	if _, ok := w.Unit(unit); !ok {
		return nil
	}
	for u := range passengers(w, unit) {
		m.bury(u.ID)
		if why != 0 {
			m.ended = append(m.ended, Ended{u.ID, WentDown})
		}
	}
	m.bury(unit)
	if why != 0 {
		m.ended = append(m.ended, Ended{unit, why})
	}
	return w.RemoveUnit(unit)
}

// shore returns the hex of land next to a ship that is nearest to a unit and that it could enter as far as its
// nation knows, and whether there is one.
func (t *turn) shore(u world.Unit, ship world.Hex) (world.Hex, bool) {
	return t.nearestNextTo(u, ship, func(world.Hex) bool { return true })
}

// nearestNextTo returns the hex next to another that is nearest to a unit, that it could enter as far as its nation
// knows and that fits. Of several it is the one furthest north and then west.
func (t *turn) nearestNextTo(u world.Unit, at world.Hex, fits func(world.Hex) bool) (best world.Hex, ok bool) {
	for _, h := range at.Neighbours() {
		if !t.canEnter(u, h) && h != u.Hex || !fits(h) {
			continue
		}
		if !ok || cmp.Or(cmp.Compare(u.Hex.Distance(h), u.Hex.Distance(best)), cmp.Compare(index(h), index(best))) < 0 {
			best, ok = h, true
		}
	}
	return best, ok
}

// Embark orders land units of one nation aboard a ship of that nation. They walk to a hex next to it and board
// after a short while. Ships among them and units that are aboard are left out.
//
// The result is NotAble if the ship carries none or is full, or if none of the units is one that is next to it or,
// as far as the nation knows, could walk there.
func (m *Military) Embark(w *world.World, sight Sight, units []world.Unit, ship world.Unit) kernel.Result {
	t := m.turn(w, sight, 0)
	if room := m.rules.movers[ship.Type].carries; load(w, ship.ID) >= room {
		return kernel.NotAble
	}
	type going struct {
		unit  world.Unit
		shore world.Hex
	}
	var list []going
	for _, u := range m.obedient(units) {
		if m.rules.movers[u.Type].naval {
			continue
		}
		if at, ok := t.shore(u, ship.Hex); ok && (u.Hex.Distance(ship.Hex) == 1 || t.canEnter(u, at)) {
			list = append(list, going{u, at})
		}
	}
	if len(list) == 0 {
		return kernel.NotAble
	}
	for _, g := range list {
		x := t.give(g.unit, world.OrderEmbark)
		x.ward = ship.ID
		if g.unit.Hex.Distance(ship.Hex) == 1 {
			x.post = g.unit.Hex
			x.halt()
			continue
		}
		x.post = g.shore
		t.order(x, g.unit, g.shore)
	}
	return kernel.Accepted
}

// Disembark orders ships of one nation to land who is aboard them. They sail to the sea hexes next to a hex of
// land, and their passengers go ashore there after a short while. Ships without passengers are left out.
//
// The result is NotAble if none of the ships has any, or if the nation knows that the hex is water or that no
// ship can lie next to it.
func (m *Military) Disembark(w *world.World, sight Sight, ships []world.Unit, at world.Hex) kernel.Result {
	t := m.turn(w, sight, 0)
	aboard := loads(w)
	ships = slices.DeleteFunc(m.obedient(ships), func(u world.Unit) bool { return aboard[u.ID] == 0 })
	if len(ships) == 0 {
		return kernel.NotAble
	}
	nation := ships[0].Owner
	terrain, _ := t.known(nation)(at)
	water := func(h world.Hex) bool { return enterable(t.known(nation), &m.rules.sea, h) }
	if terrain != world.UnknownTerrain && terrain.IsSea() || !slices.ContainsFunc(at.Neighbours(), water) {
		return kernel.NotAble
	}
	taken := t.crowd(nation)
	for _, u := range ships {
		x := t.give(u, world.OrderDisembark)
		x.post = at
		if u.Hex.Distance(at) == 1 {
			t.count(x, u, -1)
			x.halt()
			t.count(x, u, 1)
			continue
		}
		t.count(x, u, -1) // Its old place is free.
		to, ok := t.nearestNextTo(u, at, func(h world.Hex) bool { return taken[place{h, true}] < m.rules.stackSea })
		if !ok { // All are full, so it goes to one of them all the same.
			to, ok = t.nearestNextTo(u, at, func(world.Hex) bool { return true })
		}
		t.count(x, u, 1)
		if ok {
			t.order(x, u, to)
		} else {
			x.end() // It cannot enter any of them, such as a ship without a speed.
		}
	}
	return kernel.Accepted
}

// landing is a ship that lands its passengers in this tick.
type landing struct {
	ship world.Unit
	at   world.Hex
}

// ferry carries out the orders to go aboard and ashore, for the units that have got where they were going.
func (t *turn) ferry() error {
	var aboard map[world.UnitID]int // Counted when something needs it.
	var landings []landing
	for i := range t.marches {
		x := &t.marches[i]
		if !ferrying(x.kind) {
			continue
		}
		if aboard == nil {
			aboard = loads(t.w)
		}
		u, _ := t.w.Unit(x.unit) // It exists, or step would have cleared the march.
		if x.kind == world.OrderDisembark {
			if t.unload(x, u, aboard[u.ID]) {
				landings = append(landings, landing{u, x.post})
				x.end()
			}
			continue
		}
		if err := t.board(x, u, aboard); err != nil {
			return err
		}
	}
	// Afterwards, because a unit that routs on landing adds a march.
	for _, l := range landings {
		if err := t.land(l); err != nil {
			return err
		}
	}
	return nil
}

// board moves a unit on towards the ship that it was ordered aboard, and puts it on it when it has waited next to
// it for long enough. The order ends if the ship is gone or full, or if there is no land next to it any more.
func (t *turn) board(x *march, u world.Unit, aboard map[world.UnitID]int) error {
	ship, ok := t.w.Unit(x.ward)
	if !ok || ship.Owner != x.owner || aboard[ship.ID] >= t.rules.movers[ship.Type].carries {
		x.end()
		return nil
	}
	if !x.going() && u.Hex.Distance(ship.Hex) == 1 {
		switch {
		case x.due == 0:
			x.due = t.tick + t.rules.embark
		case t.tick >= x.due:
			t.count(x, u, -1)
			x.end()
			aboard[ship.ID]++
			return t.w.Board(u.ID, ship.ID)
		}
		return nil
	}
	x.due = 0
	if x.going() && x.post.Distance(ship.Hex) == 1 {
		return nil
	}
	at, found := t.shore(u, ship.Hex) // The ship has moved.
	if !found {
		x.end()
		return nil
	}
	x.post = at
	t.send(x, u, at)
	return nil
}

// unload reports whether a ship is to land its passengers now. It waits next to the hex for a while first.
func (t *turn) unload(x *march, u world.Unit, aboard int) bool {
	switch {
	case aboard == 0:
		x.end()
	case x.going():
		x.due = 0
	case u.Hex.Distance(x.post) != 1 || t.w.Tile(x.post).Terrain.IsSea():
		x.end() // What the nation had not explored turned out to be water.
	case x.due == 0:
		x.due = t.tick + t.rules.disembark
	default:
		return t.tick >= x.due
	}
	return false
}

// land puts the passengers of a ship ashore: on the hex that they were sent to, and if that has its limit of units,
// on the nearest free hexes of the same land. Those for whom there is no room stay aboard.
func (t *turn) land(l landing) error {
	ashore := slices.Collect(passengers(t.w, l.ship.ID))
	if len(ashore) == 0 {
		return nil
	}
	taken := t.crowd(l.ship.Owner)
	queue := []world.Hex{l.at}
	seen := map[world.Hex]bool{l.at: true} // For lookup only.
	for i := 0; i < len(queue) && len(ashore) > 0; i++ {
		for ; len(ashore) > 0 && taken[place{queue[i], false}] < t.rules.stackLand; ashore = ashore[1:] {
			u := ashore[0]
			if err := t.w.Land(u.ID, queue[i]); err != nil {
				return err
			}
			taken[place{queue[i], false}]++
			u.Carrier, u.Hex = 0, queue[i]
			t.rout(u)
		}
		for _, next := range queue[i].Neighbours() {
			if len(queue) < spreadLimit && !seen[next] && t.rules.land[t.w.Tile(next).Terrain] > 0 {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return nil
}

// validateAboard checks that only land units are aboard, on ships that have room for them.
func (m *Military) validateAboard(w *world.World) error {
	aboard := map[world.UnitID]int{} // For lookup only.
	for u := range w.Units() {
		if u.Carrier == 0 {
			continue
		}
		ship, ok := w.Unit(u.Carrier)
		aboard[u.Carrier]++
		if !ok || m.rules.movers[u.Type].naval || aboard[u.Carrier] > m.rules.movers[ship.Type].carries {
			return errors.New("a unit is aboard what cannot carry it")
		}
	}
	return nil
}
