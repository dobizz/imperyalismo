package military

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// spreadLimit is how many hexes a search for free ones looks at. It is a limit on the work, not a rule: 400
// units of one order need 40 hexes.
const spreadLimit = 2000

// crowd counts the units of one nation that stand on a hex or are on their way to stand there. It is for
// lookup only. Foreign units are never in it, so that it says nothing about them.
type crowd map[place]int

type place struct {
	hex   world.Hex
	naval bool
}

// stand returns where a unit stands or will stand. ok is false for one that will not: a patrol only passes
// its waypoints. x is nil for a unit without an order.
func stand(x *march, u world.Unit) (at world.Hex, ok bool) {
	switch {
	case x == nil || !x.going():
		return u.Hex, true
	case x.kind == world.OrderPatrol && x.enemy == 0 || x.kind == world.OrderEmbark:
		return world.Hex{}, false
	}
	return x.goal, true
}

// crowd returns that of a nation. It is counted once in a turn, when something needs it.
func (t *turn) crowd(nation world.NationID) crowd {
	c := t.crowds[nation-1]
	if c != nil {
		return c
	}
	c = crowd{}
	i := 0
	for u := range t.w.Units() {
		if u.Owner != nation || u.Carrier != 0 {
			continue
		}
		for i < len(t.marches) && t.marches[i].unit < u.ID {
			i++
		}
		var x *march
		if i < len(t.marches) && t.marches[i].unit == u.ID {
			x = &t.marches[i]
		}
		if at, ok := stand(x, u); ok {
			c[place{at, t.rulesOf(u.Owner).movers[u.Type].naval}]++
		}
	}
	t.crowds[nation-1] = c
	return c
}

// count adds a unit to its crowd, or takes it out with -1. A crowd that nobody has needed is counted later.
func (t *turn) count(x *march, u world.Unit, by int) {
	if at, ok := stand(x, u); ok && t.crowds[u.Owner-1] != nil {
		t.crowds[u.Owner-1][place{at, t.rulesOf(u.Owner).movers[u.Type].naval}] += by
	}
}

// full reports whether a unit is on a hex that has its limit of units without it.
func (t *turn) full(x *march, u world.Unit) bool {
	naval := t.rulesOf(u.Owner).movers[u.Type].naval
	others := t.crowd(u.Owner)[place{u.Hex, naval}]
	if at, ok := stand(x, u); ok && at == u.Hex {
		others--
	}
	return others >= t.rules.stackLimit(naval)
}

func (r *rules) stackLimit(naval bool) int {
	if naval {
		return r.stackSea
	}
	return r.stackLand
}

// vacancy is a hex with room for more units.
type vacancy struct {
	hex  world.Hex
	room int
}

// vacancies returns the hexes nearest to a hex that together have room for some units, nearest first, and no
// more room than that. It goes from hex to hex over what the units can enter as far as their nation knows, so
// all of them are connected. There are fewer if it finds no more.
func (t *turn) vacancies(nation world.NationID, naval bool, around world.Hex, units int) []vacancy {
	known, costs, taken := t.known(nation), t.rules.costs(mover{naval: naval}), t.crowd(nation)
	if !enterable(known, costs, around) {
		return nil
	}
	limit := t.rules.stackLimit(naval)
	var free []vacancy
	queue := []world.Hex{around}
	seen := map[world.Hex]bool{around: true} // For lookup only.
	for i := 0; i < len(queue) && units > 0; i++ {
		if room := min(limit-taken[place{queue[i], naval}], units); room > 0 {
			free = append(free, vacancy{queue[i], room})
			units -= room
		}
		for _, next := range queue[i].Neighbours() {
			if len(queue) < spreadLimit && !seen[next] && enterable(known, costs, next) {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return free
}

func enterable(known world.Knowledge, costs *world.Costs, h world.Hex) bool {
	return enterCost(known, costs, h) > 0
}

func enterCost(known world.Knowledge, costs *world.Costs, h world.Hex) uint16 {
	terrain, passable := known(h)
	if !passable {
		return 0
	}
	return costs[terrain]
}

// deal gives each unit of one nation the hex where it will stand if all are sent to one. As many as may
// stand there get the hex itself, and the others the nearest free ones. Of the hexes that are needed, those
// furthest from where the units come from are the front: infantry gets these, and then come cavalry, ranged
// units and artillery. Units that cannot enter the hex, or for which there is no room, get the hex itself.
func (t *turn) deal(units []world.Unit, around world.Hex) []world.Hex {
	t.crowd(units[0].Owner)
	goals := make([]world.Hex, len(units))
	for i := range units {
		goals[i] = around
	}
	for _, naval := range []bool{false, true} {
		var group []int // Positions in units.
		for i, u := range units {
			if t.rulesOf(u.Owner).movers[u.Type].naval == naval {
				group = append(group, i)
			}
		}
		if len(group) == 0 {
			continue
		}
		from := units[slices.MinFunc(group, func(a, b int) int {
			return cmp.Compare(units[a].Hex.Distance(around), units[b].Hex.Distance(around))
		})].Hex
		// The places that they have now are free for the others of the group.
		for _, i := range group {
			t.count(t.find(units[i].ID), units[i], -1)
		}
		free := t.vacancies(units[group[0]].Owner, naval, around, len(group))
		for _, i := range group {
			t.count(t.find(units[i].ID), units[i], 1)
		}
		slices.SortStableFunc(free, func(a, b vacancy) int { return cmp.Compare(from.Distance(b.hex), from.Distance(a.hex)) })
		slices.SortStableFunc(group, func(a, b int) int {
			return cmp.Compare(t.rules.movers[units[a].Type].rank, t.rules.movers[units[b].Type].rank) // The same for all nations.
		})
		for _, i := range group {
			if len(free) == 0 {
				break
			}
			goals[i] = free[0].hex
			if free[0].room--; free[0].room == 0 {
				free = free[1:]
			}
		}
	}
	return goals
}

// dealOne is deal for a single unit.
func (t *turn) dealOne(u world.Unit, around world.Hex) world.Hex {
	return t.deal([]world.Unit{u}, around)[0]
}
