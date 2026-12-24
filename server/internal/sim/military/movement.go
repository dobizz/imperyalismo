package military

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const (
	// MaxUnitsPerOrder is the most units that one order to move or stop may name. That keeps the command well
	// below [kernel.MaxPayload].
	MaxUnitsPerOrder = 400

	// searchBudget is how many hexes the path searches of one nation may expand in a tick. A search is never
	// cut short, so a longer one makes the nation wait for as many ticks as it used up. Each nation has its
	// own budget, so that how soon a unit moves says nothing about the orders of others. It is not a rule of
	// the game, only a limit on the work: with 16 nations it is about 3 ms a tick.
	searchBudget = 2000
	// speedScale turns a speed, in thousandths of a hex per economy tick, and a cost in percent into ticks.
	speedScale = int64(kernel.Economy) * 1000 / 100
)

// mover is how a type of unit moves.
type mover struct {
	speed int64 // In thousandths of a hex per economy tick. 0 cannot move.
	naval bool
}

// TerrainCosts returns what land units and ships pay to enter each terrain, in percent of the easiest one.
// The cost of [world.UnknownTerrain] is what a way is planned with beyond the explored map.
func TerrainCosts(set *content.Set) (land, sea world.Costs, err error) {
	var problems []error
	cost := func(costs *world.Costs, terrain world.Terrain, key string) {
		p, ok := set.Balance.Get(key)
		if !ok || p.Value < 1 || p.Value > 1000 {
			problems = append(problems, fmt.Errorf("%w: %s must be from 1 to 1000", ErrBalance, key))
			return
		}
		costs[terrain] = uint16(p.Value) //nolint:gosec // At most 1000.
	}
	for terrain := world.Plains; terrain < world.TerrainCount; terrain++ {
		costs := &land
		if terrain.IsSea() {
			costs = &sea
		}
		cost(costs, terrain, "move_cost_"+terrain.String())
	}
	cost(&land, world.UnknownTerrain, "move_cost_unknown_land")
	cost(&sea, world.UnknownTerrain, "move_cost_unknown_sea")
	return land, sea, errors.Join(problems...)
}

// march is the order of a unit and its way there.
type march struct {
	unit  world.UnitID
	owner world.NationID
	goal  world.Hex
	// asked says when the way has to be planned: searches of a nation run in this order. It is 0 once the
	// route leads to the goal.
	asked uint64
	// route holds the hexes still to enter. It is empty while the unit waits for its first way. Its elements
	// never change, because vision keeps slices of it.
	route []world.Hex
	// from and to are the ticks of the step to route[0], and 0 without a route.
	from, to kernel.Tick
}

func (m *Military) march(unit world.UnitID) (int, bool) {
	return slices.BinarySearchFunc(m.marches, unit, func(a march, id world.UnitID) int { return cmp.Compare(a.unit, id) })
}

// Move orders units of one nation to a hex, in place of their earlier orders. The ways are planned by
// [Military.Advance]. A unit that is already there stops.
//
// known is what the owner knows of the map. The result is NotAble if it says that none of the units could
// ever enter the hex, and then nothing has changed.
func (m *Military) Move(known world.Knowledge, units []world.Unit, goal world.Hex) kernel.Result {
	terrain, _ := known(goal)
	if !slices.ContainsFunc(units, func(u world.Unit) bool {
		moves := m.rules.movers[u.Type]
		return moves.speed > 0 && m.rules.costs(moves)[terrain] > 0
	}) {
		return kernel.NotAble
	}
	for _, u := range units {
		i, ok := m.march(u.ID)
		if !ok {
			m.marches = slices.Insert(m.marches, i, march{unit: u.ID, owner: u.Owner})
		}
		order := &m.marches[i]
		if order.asked == 0 || order.goal != goal { // Repeating a waiting order keeps its turn.
			m.lastAsked++
			order.goal, order.asked = goal, m.lastAsked
		}
	}
	return kernel.Accepted
}

// Halt ends the order of a unit, which stays on its hex.
func (m *Military) Halt(unit world.UnitID) {
	if i, ok := m.march(unit); ok {
		m.marches = slices.Delete(m.marches, i, i+1)
	}
}

// Marches iterates over the units that are on a step, in the order of their IDs.
func (m *Military) Marches() iter.Seq[world.March] {
	return func(yield func(world.March) bool) {
		for i := range m.marches {
			x := &m.marches[i]
			if len(x.route) > 0 && !yield(world.March{Unit: x.unit, From: x.from, To: x.to, Route: x.route}) {
				return
			}
		}
	}
}

// Advance runs one tick of movement: units that have finished a step enter their next hex, and ways are
// planned for new orders. known gives what a nation knows of the map, which is all that a way depends on.
func (m *Military) Advance(w *world.World, known func(world.NationID) world.Knowledge, tick kernel.Tick) error {
	var halted []world.UnitID // Units that found their next hex closed.
	for i := range m.marches {
		closed, err := m.step(w, &m.marches[i], tick)
		if err != nil {
			return err
		}
		if closed {
			halted = append(halted, m.marches[i].unit)
		}
	}
	m.drop()
	m.plan(w, known, tick, halted)
	m.drop()
	return nil
}

// drop removes the marches that are over, which are those without a route and without a way to plan.
func (m *Military) drop() {
	m.marches = slices.DeleteFunc(m.marches, func(x march) bool { return len(x.route) == 0 && x.asked == 0 })
}

// step moves a unit whose step is over, and begins the next one. It reports whether the next hex is closed.
func (m *Military) step(w *world.World, x *march, tick kernel.Tick) (closed bool, err error) {
	u, ok := w.Unit(x.unit)
	if !ok || u.Owner != x.owner { // It is gone or captured, so the order is too.
		*x = march{unit: x.unit}
		return false, nil
	}
	if len(x.route) == 0 || tick < x.to {
		return false, nil
	}
	next := x.route[0]
	if err := w.MoveUnit(x.unit, next); err != nil {
		return false, err
	}
	x.route, x.from, x.to = x.route[1:], 0, 0
	if len(x.route) == 0 {
		return false, nil
	}
	moves := m.rules.movers[u.Type]
	if cost := m.rules.costs(moves)[w.Tile(x.route[0]).Terrain]; cost > 0 {
		x.from, x.to = tick, tick+duration(moves, cost)
		return false, nil
	}
	// The unit stands next to the hex, so its nation is about to see that it is closed. Plan again with that in
	// the next tick.
	x.route = nil
	if x.asked == 0 {
		m.lastAsked++
		x.asked = m.lastAsked
	}
	return true, nil
}

// duration returns how long a step takes, at least one tick.
func duration(moves mover, cost uint16) kernel.Tick {
	return kernel.Tick(max(1, (speedScale*int64(cost)+moves.speed-1)/moves.speed))
}

// plan searches ways for the orders that wait, nation by nation and each as far as its budget goes. Units
// that were halted in this tick wait for the next one: their nation sees what is in the way only at the end
// of this one, so a way planned now would lead there again.
func (m *Military) plan(
	w *world.World, known func(world.NationID) world.Knowledge, tick kernel.Tick, halted []world.UnitID,
) {
	waiting := make([][]int, len(m.ready)) // By nation ID less 1: positions in marches.
	for i := range m.marches {
		if x := &m.marches[i]; x.asked > 0 && !slices.Contains(halted, x.unit) {
			waiting[x.owner-1] = append(waiting[x.owner-1], i)
		}
	}
	for n, queue := range waiting {
		if len(queue) == 0 || tick < m.ready[n] {
			continue
		}
		slices.SortStableFunc(queue, func(a, b int) int { return cmp.Compare(m.marches[a].asked, m.marches[b].asked) })
		knowledge := known(world.NationID(n + 1)) //nolint:gosec // At most the number of nations.
		spent := 0
		for _, i := range queue {
			if spent >= searchBudget {
				break
			}
			spent += m.search(w, knowledge, &m.marches[i], tick)
		}
		m.ready[n] = tick + kernel.Tick((spent+searchBudget-1)/searchBudget)
	}
}

// search plans the way of one march and returns what that cost. A unit without a way stops.
func (m *Military) search(w *world.World, known world.Knowledge, x *march, tick kernel.Tick) int {
	u, _ := w.Unit(x.unit) // It exists, or step would have cleared the march.
	moves := m.rules.movers[u.Type]
	costs := m.rules.costs(moves)
	path, err := m.finder.Find(u.Hex, x.goal, known, costs)
	spent := max(1, m.finder.Expanded())
	x.asked = 0
	// The real terrain is checked only for the next hex, which the nation knows: it is next to its unit.
	if err != nil || len(path.Hexes) < 2 || moves.speed <= 0 || costs[w.Tile(path.Hexes[1]).Terrain] == 0 {
		x.route, x.from, x.to = nil, 0, 0
		return spent
	}
	next := path.Hexes[1]
	// A unit that goes on in the same direction keeps what it has done of its step.
	if len(x.route) == 0 || x.route[0] != next {
		x.from, x.to = tick, tick+duration(moves, costs[w.Tile(next).Terrain])
	}
	x.route = path.Hexes[1:]
	return spent
}

func (r *rules) costs(moves mover) *world.Costs {
	if moves.naval {
		return &r.sea
	}
	return &r.land
}

// codeMarches is the part of the state about movement.
func (m *Military) codeMarches(c *kernel.Coder) {
	kernel.CodeInt(c, &m.lastAsked)
	for i := range m.ready {
		kernel.CodeInt(c, &m.ready[i])
	}
	kernel.CodeList(c, &m.marches, func(c *kernel.Coder, x *march) {
		kernel.CodeInt(c, &x.unit)
		kernel.CodeInt(c, &x.owner)
		codeHex(c, &x.goal)
		kernel.CodeInt(c, &x.asked)
		kernel.CodeList(c, &x.route, codeHex)
		kernel.CodeInt(c, &x.from)
		kernel.CodeInt(c, &x.to)
	})
}

func codeHex(c *kernel.Coder, h *world.Hex) {
	col, row := h.Col(), h.Row()
	kernel.CodeInt(c, &col)
	kernel.CodeInt(c, &row)
	if !c.Reading() || c.Err() != nil {
		return
	}
	read, err := world.HexAt(col, row)
	if err != nil || read.Col() != col {
		c.Fail("a hex is off the map")
		return
	}
	*h = read
}

func (m *Military) validateMarches(w *world.World) error {
	for i, x := range m.marches {
		u, ok := w.Unit(x.unit)
		switch {
		case i > 0 && x.unit <= m.marches[i-1].unit:
			return errors.New("marches out of order")
		case !ok || u.Owner != x.owner || x.owner == 0 || int(x.owner) > len(m.ready):
			return fmt.Errorf("a march of a unit that is not there: %d", x.unit)
		case x.asked > m.lastAsked || x.asked == 0 && len(x.route) == 0:
			return fmt.Errorf("unit %d marches without an order", x.unit)
		case len(x.route) == 0 && (x.from != 0 || x.to != 0) || len(x.route) > 0 && (x.from < 0 || x.to <= x.from):
			return fmt.Errorf("unit %d has a step with wrong ticks", x.unit)
		case x.asked == 0 && x.route[len(x.route)-1] != x.goal:
			return fmt.Errorf("the route of unit %d ends elsewhere", x.unit)
		}
		at := u.Hex
		for _, h := range x.route {
			if at.Distance(h) != 1 {
				return fmt.Errorf("the route of unit %d has a gap", x.unit)
			}
			at = h
		}
	}
	return nil
}
