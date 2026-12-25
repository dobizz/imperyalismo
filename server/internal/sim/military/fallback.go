package military

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// A standing order can make units fall back that were attacked and are weak. They get a plain order to move to where a
// routed unit would flee, by the way that it would take. See "Standing orders" in docs/design/gameplay.md.

// Struck returns the units that stand on a hex where one of their nation was hit a short while ago, by nation ID less 1
// and then in ID order. Routed units are not among them and do not count as hit. It is nil if there are none, and costs
// next to nothing then.
func (m *Military) Struck(w *world.World) [][]Troop {
	type stack struct {
		nation world.NationID
		hex    world.Hex
	}
	hit := map[stack]bool{} // For lookup only.
	for i := range m.marches {
		if x := &m.marches[i]; x.unrest > 0 && !x.routed {
			if u, ok := w.Unit(x.unit); ok {
				hit[stack{u.Owner, u.Hex}] = true
			}
		}
	}
	if len(hit) == 0 {
		return nil
	}
	return m.troops(w, func(u world.Unit, x *march) bool {
		return hit[stack{u.Owner, u.Hex}] && (x == nil || !x.routed)
	})
}

// Planner finds out where units can fall back to in one tick. It keeps what it has worked out, so nothing but the
// planner itself may move units while it is in use.
type Planner struct {
	turn  *turn
	safe  [2][][]world.Hex // Safe havens by land and sea, by nation ID less 1.
	asked [2][]bool
}

// Planner returns the planner for a tick.
func (m *Military) Planner(w *world.World, sight Sight, tick kernel.Tick) *Planner {
	p := &Planner{turn: m.turn(w, sight, tick)}
	for i := range p.safe {
		p.safe[i], p.asked[i] = make([][]world.Hex, len(m.ready)), make([]bool, len(m.ready))
	}
	return p
}

// Free reports whether a nation may plan ways now: it has no search to make up for, and none of its orders waits for
// one, because those come first. If a search has just found nothing, the next one is as late as that of a routed unit.
func (p *Planner) Free(nation world.NationID, failed bool) bool {
	t := p.turn
	return t.tick >= t.ready[nation-1] && (!failed || t.tick%t.rules.lookAgain < RoundTicks) &&
		!slices.ContainsFunc(t.marches, func(x march) bool { return x.owner == nation && x.asked > 0 })
}

func (p *Planner) havens(nation world.NationID, naval bool) []world.Hex {
	branch := 0
	if naval {
		branch = 1
	}
	if !p.asked[branch][nation-1] {
		p.asked[branch][nation-1] = true
		p.safe[branch][nation-1] = p.turn.safeHavens(nation, naval)
	}
	return p.safe[branch][nation-1]
}

// Sheltered reports whether a unit is on or next to a hex where units of its nation can flee to and that is safe, as
// far as the nation sees.
func (p *Planner) Sheltered(u Troop) bool {
	return slices.ContainsFunc(p.havens(u.Unit.Owner, u.Naval), func(h world.Hex) bool { return h.Distance(u.Unit.Hex) <= 1 })
}

// Flight is how some armies can fall back.
type Flight struct {
	nation world.NationID
	armies []column
	spent  int // What the searches for it cost.
}

// column is an army that falls back.
type column struct {
	units []Troop
	way   []world.Hex // To the town.
	dash  bool        // It is not safe.
}

// Found reports whether any army has somewhere to go.
func (f *Flight) Found() bool { return len(f.armies) > 0 }

// Refuge finds for armies of one nation the nearest safe town and the way to it, as for routed units. The units of an
// army are all on one hex. It changes nothing.
func (p *Planner) Refuge(nation world.NationID, armies [][]Troop) *Flight {
	f := &Flight{nation: nation}
	for _, naval := range []bool{false, true} {
		var group [][]Troop
		var starts []world.Hex
		for _, a := range armies {
			if a[0].Naval == naval {
				group, starts = append(group, a), append(starts, a[0].Unit.Hex)
			}
		}
		if len(group) == 0 {
			continue
		}
		ways, dash, spent := p.turn.escape(nation, naval, p.havens(nation, naval), starts)
		f.spent += spent
		for i, way := range ways {
			if len(way) > 1 {
				f.armies = append(f.armies, column{group[i], way, dash[i]})
			}
		}
	}
	return f
}

// FallBack gives the armies of a flight a plain order to move, on the way that was found for them. If the town is
// full, some stop at the nearest free hexes. The nation pays for the search with its budget for planning ways.
// It returns how many units leave.
func (p *Planner) FallBack(f *Flight) (leaving int) {
	t := p.turn
	danger, known := t.dangers(f.nation), t.known(f.nation)
	for _, a := range f.armies {
		way, units := known, make([]world.Unit, 0, len(a.units))
		if !a.dash {
			way = avoiding(known, danger)
		}
		for _, u := range a.units {
			units = append(units, u.Unit)
		}
		goals := t.deal(units, a.way[len(a.way)-1])
		for i, u := range units {
			moves := t.rulesOf(u.Owner).movers[u.Type]
			costs := t.rules.costs(moves)
			path := t.lodge(a.way, goals[i], way, danger, costs)
			// As in search, only the next hex is checked against the real terrain.
			if len(path) < 2 || moves.speed <= 0 || costs[t.w.Tile(path[1]).Terrain] == 0 {
				continue
			}
			x := t.obtain(u)
			t.count(x, u, -1)
			x.clear()
			goal := path[len(path)-1]
			x.kind, x.goal, x.post = world.OrderMove, goal, goal
			t.start(x, moves, path[1:])
			t.count(x, u, 1)
			leaving++
		}
	}
	t.ready[f.nation-1] = t.tick + kernel.Tick(max(1, (f.spent+searchBudget-1)/searchBudget))
	return leaving
}
