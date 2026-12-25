package military

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// A unit without morale routs: it flees to the nearest safe town of its nation or of an ally, and takes no orders
// until it has rallied. See "Rout and rally" in docs/design/gameplay.md. All that it decides follows from what its
// nation sees and knows.

// rout makes a unit without morale break off. Merchant ships and civilians never do, and a unit aboard does only
// once it is on land.
func (m *Military) rout(u world.Unit) {
	if u.Morale > 0 || u.Carrier != 0 || !m.rules.movers[u.Type].fights {
		return
	}
	if x := m.obtain(u); !x.routed {
		x.end()
		x.routed = true
	}
}

// RoutBroken makes every unit without morale rout. It is for a match from before units did that.
func (m *Military) RoutBroken(w *world.World) {
	for u := range w.Units() {
		m.rout(u)
	}
}

// Obeys reports whether a unit takes orders, which a routed one does not. One that is aboard takes none either,
// which the caller sees from [world.Unit.Carrier].
func (m *Military) Obeys(unit world.UnitID) bool {
	x := m.find(unit)
	return x == nil || !x.routed
}

// obedient returns the units that take orders.
func (m *Military) obedient(units []world.Unit) []world.Unit {
	return slices.DeleteFunc(slices.Clone(units), func(u world.Unit) bool { return u.Carrier != 0 || !m.Obeys(u.ID) })
}

// rally ends a rout.
func (x *march) rally() {
	x.routed, x.sheltered, x.dash, x.haven, x.due = false, false, false, world.Hex{}, 0
}

// atHome reports whether a unit is where its morale comes back fast: a land unit in a province of its nation or of
// an ally, and a ship next to the coast of one. An occupied province is home to nobody. For the land of others, what
// counts is what the nation knows, so that its morale does not tell it of an occupation that it has not seen.
func atHome(w *world.World, u world.Unit, naval bool, sight *Sight) bool {
	friendly := func(h world.Hex) bool {
		p, _ := w.Province(w.Tile(h).Province) // Every hex has one.
		if p.Owner == u.Owner {
			return p.Occupier == 0
		}
		return !p.Sea && sight.allyRules(u.Owner, p.ID)
	}
	if !naval {
		return friendly(u.Hex)
	}
	return slices.ContainsFunc(u.Hex.Neighbours(), friendly) // The sea belongs to nobody.
}

// dangers returns the hexes on or next to hostile units that a nation sees, or nil if there are none. It is for
// lookup only, and worked out once in a turn.
func (t *turn) dangers(nation world.NationID) map[world.Hex]bool {
	if t.perils == nil {
		t.perils = make([]map[world.Hex]bool, len(t.ready))
	}
	if danger := t.perils[nation-1]; danger != nil {
		return danger
	}
	danger := map[world.Hex]bool{}
	if t.hasEnemies(nation) {
		for c := range t.sight.contacts(nation) {
			if !t.sight.hostile(nation, c.Owner) {
				continue
			}
			danger[c.Hex] = true
			for _, h := range c.Hex.Neighbours() {
				danger[h] = true
			}
		}
	}
	t.perils[nation-1] = danger
	return danger
}

// retreat lets routed units rally, and finds a way for those that need a new one. A nation looks for the dangers to
// those on their way every [lookEvery] ticks.
//
// The searches do not count against the budget for the ways of orders: a hidden unit that flees must not delay the
// units that others see. All units of a nation share one search, so there is little to limit.
func (t *turn) retreat() {
	var waiting [][]int // By nation ID less 1: positions in marches.
	for i := range t.marches {
		x := &t.marches[i]
		if !x.routed {
			continue
		}
		u, _ := t.w.Unit(x.unit) // It exists, or step would have cleared the march.
		arrived := x.sheltered && !x.going() && u.Hex == x.goal
		switch {
		case x.due == 0: // It has not looked for a way yet, or what it found no longer holds.
		case !x.going() && (arrived || !x.sheltered) && u.Morale >= t.rules.rally:
			x.rally()
			continue
		case x.sheltered && (t.tick+kernel.Tick(x.owner))%lookEvery == 0 && t.threatened(x):
			x.due = 0
		case arrived || t.tick < x.due:
			continue
		}
		if waiting == nil {
			waiting = make([][]int, len(t.ready))
		}
		waiting[x.owner-1] = append(waiting[x.owner-1], i)
	}
	for n, queue := range waiting {
		if len(queue) > 0 {
			t.flee(world.NationID(n+1), queue) //nolint:gosec // At most the number of nations.
		}
	}
}

// threatened reports whether the town of a routed unit is not safe any more, or its way is blocked. A unit that
// found no safe way goes on however dangerous it is.
func (t *turn) threatened(x *march) bool {
	danger := t.dangers(x.owner)
	return danger[x.haven] || danger[x.goal] ||
		!x.dash && slices.ContainsFunc(x.route, func(h world.Hex) bool { return danger[h] })
}

// flee finds the way for routed units of one nation.
func (t *turn) flee(nation world.NationID, queue []int) {
	danger, known := t.dangers(nation), t.known(nation)
	safer := avoiding(known, danger)
	for _, naval := range []bool{false, true} {
		var group []int // Positions in marches.
		var starts []world.Hex
		for _, i := range queue {
			u, _ := t.w.Unit(t.marches[i].unit) // As above.
			if t.rules.movers[u.Type].naval == naval {
				group, starts = append(group, i), append(starts, u.Hex)
			}
		}
		if len(group) == 0 {
			continue
		}
		ways, dash, _ := t.escape(nation, naval, t.safeHavens(nation, naval), starts)
		for i, at := range group {
			way := safer
			if dash[i] {
				way = known
			}
			t.takeFlight(&t.marches[at], ways[i], way, danger, dash[i])
		}
	}
}

// safeHavens returns the havens of a nation that are out of danger, as far as it sees.
func (t *turn) safeHavens(nation world.NationID, naval bool) []world.Hex {
	danger := t.dangers(nation)
	return slices.DeleteFunc(t.havens(nation, naval), func(h world.Hex) bool { return danger[h] })
}

// escape returns for each of some hexes the way to the nearest of some towns, one that avoids every danger if there
// is one. dash is true for a way that does not, and a way is nil if there is none at all. spent is what the searches
// cost.
func (t *turn) escape(
	nation world.NationID, naval bool, towns, starts []world.Hex,
) (ways [][]world.Hex, dash []bool, spent int) {
	danger, known, costs := t.dangers(nation), t.known(nation), t.rules.costs(mover{naval: naval})
	ways = t.finder.Nearest(towns, starts, avoiding(known, danger), costs)
	spent, dash = t.finder.Expanded(), make([]bool, len(starts))
	var lost []int // Positions in starts.
	var from []world.Hex
	for i, way := range ways {
		if way == nil && len(danger) > 0 {
			lost, from = append(lost, i), append(from, starts[i])
		}
	}
	if len(lost) > 0 { // They take what way there is.
		for i, way := range t.finder.Nearest(towns, from, known, costs) {
			ways[lost[i]], dash[lost[i]] = way, way != nil
		}
		spent += t.finder.Expanded()
	}
	return ways, dash, spent
}

// avoiding returns the map as a nation knows it, without the dangerous hexes.
func avoiding(known world.Knowledge, danger map[world.Hex]bool) world.Knowledge {
	if len(danger) == 0 {
		return known
	}
	return func(h world.Hex) (world.Terrain, bool) {
		terrain, passable := known(h)
		return terrain, passable && !danger[h]
	}
}

// havens returns the towns that the units of a nation can flee to, or for ships the hexes where new ones appear at
// those towns: its own that are not occupied, by land those that it occupies, and those of the provinces that it
// last saw an ally hold.
func (t *turn) havens(nation world.NationID, naval bool) []world.Hex {
	var havens []world.Hex
	for p := range t.w.Provinces() {
		own := p.Owner == nation && p.Occupier == 0 || !naval && p.Occupier == nation
		if p.Sea || !own && (p.Owner == nation || !t.sight.allyHolds(nation, p.ID)) {
			continue
		}
		if !naval {
			town, _ := t.w.Town(p.Town) // Every land province has one.
			havens = append(havens, town.Hex)
		} else if harbour := t.rules.harbours[p.ID-1]; harbour.exists {
			havens = append(havens, harbour.hex)
		}
	}
	return havens
}

// takeFlight sends a routed unit along a way to a town, and on to the nearest free hex by it if the town is full.
// Without a way, it stays where it is. way is the map that the way was planned on.
func (t *turn) takeFlight(x *march, path []world.Hex, way world.Knowledge, danger map[world.Hex]bool, dash bool) {
	// All of a nation look again in the same tick, so that one search serves them.
	x.due = (t.tick/t.rules.lookAgain+1)*t.rules.lookAgain + kernel.Tick(x.owner)
	u, _ := t.w.Unit(x.unit) // It exists, or step would have cleared the march.
	moves := t.rulesOf(u.Owner).movers[u.Type]
	costs := t.rules.costs(moves)
	stay := func() {
		t.count(x, u, -1)
		x.halt()
		x.sheltered, x.dash, x.haven = false, false, world.Hex{}
		t.count(x, u, 1)
	}
	if path == nil || moves.speed <= 0 {
		stay()
		return
	}
	town := path[len(path)-1]
	path = t.lodge(path, t.dealOne(u, town), way, danger, costs)
	goal := path[len(path)-1]
	route := path[1:]
	// As in search, only the next hex is checked against the real terrain.
	if len(route) > 0 && costs[t.w.Tile(route[0]).Terrain] == 0 {
		stay()
		return
	}
	t.count(x, u, -1)
	defer t.count(x, u, 1)
	x.goal, x.haven, x.sheltered, x.dash = goal, town, true, dash
	if len(route) == 0 {
		x.halt()
		return
	}
	t.start(x, moves, route)
}

// lodge changes a way to a town so that it ends at the hex where the unit is to stand by it, if that is not in danger
// and can be reached. way is the map that it was planned on.
func (t *turn) lodge(
	path []world.Hex, goal world.Hex, way world.Knowledge, danger map[world.Hex]bool, costs *world.Costs,
) []world.Hex {
	town := path[len(path)-1]
	if goal == town || danger[goal] {
		return path
	}
	if at := slices.Index(path, goal); at >= 0 {
		return path[:at+1]
	}
	on, err := t.finder.Find(town, goal, way, costs)
	if err != nil {
		return path
	}
	return slices.Concat(path, on.Hexes[1:])
}

// start puts a unit on a route that is planned already. One that goes on in the same direction keeps what it has done
// of its step.
func (t *turn) start(x *march, moves mover, route []world.Hex) {
	if len(x.route) == 0 || x.route[0] != route[0] {
		x.from, x.to = t.tick, t.tick+duration(moves.speed, t.rules.costs(moves)[t.w.Tile(route[0]).Terrain])
	}
	x.asked, x.route = 0, route
}
