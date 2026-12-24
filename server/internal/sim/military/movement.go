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
	// fights is false for civilians and transports, which never go after anybody by themselves.
	fights bool
	// rank is its place in a formation, from 0 at the front.
	rank int
	// carries is how many land units a ship can have aboard.
	carries int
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

// march is the order and the stance of a unit, and its way.
type march struct {
	unit  world.UnitID
	owner world.NationID
	goal  world.Hex // Where the way leads.
	// asked says when the way has to be planned: searches of a nation run in this order. It is 0 once the
	// route leads to the goal.
	asked uint64
	// route holds the hexes still to enter. It is empty while the unit waits for its first way. Its elements
	// never change, because vision keeps slices of it.
	route []world.Hex
	// from and to are the ticks of the step to route[0], and 0 without a route.
	from, to kernel.Tick

	stance world.Stance
	kind   world.OrderKind
	// pace is the speed of the slowest unit of the group, or 0 for the own one.
	pace int64
	// post is where the unit belongs: the hex where it will stand after a move, the one that it guards, or the
	// one where it stood or left its patrol before it went after an enemy. In the last case, away is true
	// until it is back.
	post world.Hex
	away bool
	// enemy is the number of the unit that it goes after, as in [world.Contact], or 0. It never says which
	// unit that is on the server, so that no rule can look it up there. seen is where the nation last saw it.
	enemy      uint64
	enemyOwner world.NationID
	seen       world.Hex
	// aim is the hex of the enemy or ward for which the goal was chosen.
	aim world.Hex
	// points holds the hexes of a patrol. Its elements never change either. leg is the position of the next one,
	// and back is true on the way back.
	points []world.Hex
	leg    int
	back   bool
	// ward is the unit that it guards, or 0 if it guards a hex.
	ward world.UnitID

	// routed is true for a unit without morale that flees and takes no orders, see retreat.go. It has no order.
	// sheltered is true if it has found a town to flee to, haven is that town, and dash is true if no way to it
	// is safe. goal is where it stops by the town.
	routed, sheltered, dash bool
	haven                   world.Hex
	// due is when it looks for a way again, or 0 if it has to now.
	due kernel.Tick
	// unrest is how many more economy ticks the morale of a unit that was hit does not come back.
	unrest int64
}

// going reports whether the unit has or waits for a way.
func (x *march) going() bool { return x.asked > 0 || len(x.route) > 0 }

// over reports whether nothing is left to remember about the unit.
func (x *march) over() bool {
	return !x.routed && x.unrest == 0 && !x.going() && x.kind == world.NoOrder && x.enemy == 0 &&
		(x.stance == 0 || x.stance == world.DefensiveStance)
}

// halt takes away the way of the unit, but not its order.
func (x *march) halt() { x.asked, x.route, x.from, x.to = 0, nil, 0, 0 }

// clear takes away the order of the unit, but neither its way nor its stance.
func (x *march) clear() {
	*x = march{
		unit: x.unit, owner: x.owner, stance: x.stance, goal: x.goal, asked: x.asked, route: x.route, from: x.from, to: x.to,
		unrest: x.unrest,
	}
}

// end takes away both.
func (x *march) end() {
	x.halt()
	x.clear()
}

// turnAt chooses the next point of a patrol, and turns back at both ends.
func (x *march) turnAt() {
	if x.leg == 0 || x.leg == len(x.points)-1 {
		x.back = x.leg != 0
	}
	if x.back {
		x.leg--
	} else {
		x.leg++
	}
}

// speed returns how fast the unit goes now. It keeps the pace of its group except after an enemy.
func (x *march) speed(moves mover) int64 {
	if x.pace > 0 && x.enemy == 0 {
		return min(x.pace, moves.speed)
	}
	return moves.speed
}

func (m *Military) march(unit world.UnitID) (int, bool) {
	return slices.BinarySearchFunc(m.marches, unit, func(a march, id world.UnitID) int { return cmp.Compare(a.unit, id) })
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

// Advance runs one tick of movement: units that have finished a step enter their next hex, they notice
// others, and ways are planned. All that they decide depends only on what their nation knows and sees, which
// is as of the end of the tick before.
func (m *Military) Advance(w *world.World, sight Sight, tick kernel.Tick) error {
	t := m.turn(w, sight, tick)
	var halted []world.UnitID // Units that found their next hex closed.
	for i := range m.marches {
		x := &m.marches[i]
		standing := !x.going()
		closed, err := m.step(w, x, tick)
		if err != nil {
			return err
		}
		if closed {
			halted = append(halted, x.unit)
		}
		if !standing && !x.going() && x.stance != 0 && !x.routed { // Without a stance the unit is gone.
			u, _ := w.Unit(x.unit) // It has just moved.
			t.arrive(x, u)
		}
	}
	m.drop()
	t.track()
	if err := t.ferry(); err != nil {
		return err
	}
	t.look()
	t.retreat()
	t.plan(halted)
	m.drop()
	return nil
}

// drop removes the marches that are over.
func (m *Military) drop() {
	m.marches = slices.DeleteFunc(m.marches, func(x march) bool { return x.over() })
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
	moves := m.rulesOf(u.Owner).movers[u.Type]
	if cost := m.rules.costs(moves)[w.Tile(x.route[0]).Terrain]; cost > 0 {
		x.from, x.to = tick, tick+duration(x.speed(moves), cost)
		return false, nil
	}
	// The unit stands next to the hex, so its nation is about to see that it is closed. Plan again with that in
	// the next tick.
	x.route = nil
	if x.routed {
		x.due = tick + 1
	} else if x.asked == 0 {
		m.lastAsked++
		x.asked = m.lastAsked
	}
	return true, nil
}

// duration returns how long a step takes, at least one tick.
func duration(speed int64, cost uint16) kernel.Tick {
	return kernel.Tick(max(1, (speedScale*int64(cost)+speed-1)/speed))
}

// plan searches ways for the orders that wait, nation by nation and each as far as its budget goes. Units
// that were halted in this tick wait for the next one: their nation sees what is in the way only at the end
// of this one, so a way planned now would lead there again.
func (t *turn) plan(halted []world.UnitID) {
	waiting := make([][]int, len(t.ready)) // By nation ID less 1: positions in marches.
	for i := range t.marches {
		if x := &t.marches[i]; x.asked > 0 && !slices.Contains(halted, x.unit) {
			waiting[x.owner-1] = append(waiting[x.owner-1], i)
		}
	}
	for n, queue := range waiting {
		if len(queue) == 0 || t.tick < t.ready[n] {
			continue
		}
		slices.SortStableFunc(queue, func(a, b int) int { return cmp.Compare(t.marches[a].asked, t.marches[b].asked) })
		spent := 0
		for _, i := range queue {
			if spent >= searchBudget {
				break
			}
			spent += t.search(&t.marches[i])
		}
		t.ready[n] = t.tick + kernel.Tick((spent+searchBudget-1)/searchBudget)
	}
}

// search plans the way of one march and returns what that cost.
func (t *turn) search(x *march) int {
	u, _ := t.w.Unit(x.unit) // It exists, or step would have cleared the march.
	moves := t.rulesOf(u.Owner).movers[u.Type]
	costs := t.rules.costs(moves)
	path, err := t.finder.Find(u.Hex, x.goal, t.known(x.owner), costs)
	spent := max(1, t.finder.Expanded())
	if err == nil && len(path.Hexes) == 1 {
		x.halt()
		t.arrive(x, u)
		return spent
	}
	// The real terrain is checked only for the next hex, which the nation knows: it is next to its unit.
	if err != nil || moves.speed <= 0 || costs[t.w.Tile(path.Hexes[1]).Terrain] == 0 {
		t.stranded(x, u)
		return spent
	}
	x.asked = 0
	next := path.Hexes[1]
	// A unit that goes on in the same direction keeps what it has done of its step.
	if len(x.route) == 0 || x.route[0] != next {
		x.from, x.to = t.tick, t.tick+duration(x.speed(moves), costs[t.w.Tile(next).Terrain])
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
		if c.Since(4) {
			codeOrder(c, x)
		} else { // Every order was a simple move.
			x.stance, x.kind, x.post = world.DefensiveStance, world.OrderMove, x.goal
		}
		if c.Since(6) {
			codeRout(c, x)
		}
	})
}

func codeOrder(c *kernel.Coder, x *march) {
	kernel.CodeInt(c, &x.stance)
	kernel.CodeInt(c, &x.kind)
	kernel.CodeInt(c, &x.pace)
	codeHex(c, &x.post)
	c.Bool(&x.away)
	kernel.CodeInt(c, &x.enemy)
	kernel.CodeInt(c, &x.enemyOwner)
	codeHex(c, &x.seen)
	codeHex(c, &x.aim)
	kernel.CodeList(c, &x.points, codeHex)
	kernel.CodeInt(c, &x.leg)
	c.Bool(&x.back)
	kernel.CodeInt(c, &x.ward)
}

func codeRout(c *kernel.Coder, x *march) {
	c.Bool(&x.routed)
	c.Bool(&x.sheltered)
	c.Bool(&x.dash)
	codeHex(c, &x.haven)
	kernel.CodeInt(c, &x.due)
	kernel.CodeInt(c, &x.unrest)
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
		if ok && u.Carrier != 0 && (x.going() || x.kind != world.NoOrder || x.enemy != 0 || x.routed) {
			return fmt.Errorf("unit %d has an order while it is aboard", x.unit)
		}
		switch {
		case i > 0 && x.unit <= m.marches[i-1].unit:
			return errors.New("marches out of order")
		case !ok || u.Owner != x.owner || x.owner == 0 || int(x.owner) > len(m.ready):
			return fmt.Errorf("a march of a unit that is not there: %d", x.unit)
		case x.asked > m.lastAsked:
			return fmt.Errorf("unit %d waits for a way that nobody asked for", x.unit)
		case len(x.route) == 0 && (x.from != 0 || x.to != 0) || len(x.route) > 0 && (x.from < 0 || x.to <= x.from):
			return fmt.Errorf("unit %d has a step with wrong ticks", x.unit)
		case x.asked == 0 && len(x.route) > 0 && x.route[len(x.route)-1] != x.goal:
			return fmt.Errorf("the route of unit %d ends elsewhere", x.unit)
		}
		if err := m.validateRout(&x, u); err != nil {
			return fmt.Errorf("unit %d %w", x.unit, err)
		}
		if err := m.validateOrder(&x); err != nil {
			return fmt.Errorf("unit %d %w", x.unit, err)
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

func (m *Military) validateRout(x *march, u world.Unit) error {
	switch {
	case x.unrest < 0 || x.unrest > m.rules.unrest:
		return errors.New("is restless for too long")
	case x.routed && !m.rules.movers[u.Type].fights:
		return errors.New("flees but never fights")
	case !x.routed && (x.sheltered || x.dash || x.haven != world.Hex{} || x.due != 0 && !ferrying(x.kind)):
		return errors.New("flees without a rout")
	case x.due < 0 || !x.sheltered && (x.dash || x.haven != world.Hex{}):
		return errors.New("flees to no town in a wrong way")
	}
	return nil
}

func (m *Military) validateOrder(x *march) error {
	patrol, idle := x.kind == world.OrderPatrol, x.kind == world.NoOrder
	if x.routed { // It goes without an order.
		if !x.stance.Valid() || !idle || x.enemy != 0 || x.enemyOwner != 0 || x.asked != 0 || x.pace != 0 || x.away ||
			x.ward != 0 || len(x.points) != 0 || x.leg != 0 || x.back {
			return errors.New("has an order while it flees")
		}
		return nil
	}
	switch {
	case !x.stance.Valid() || x.kind >= world.OrderKinds || x.pace < 0:
		return errors.New("has an order that does not exist")
	case x.over():
		return errors.New("has a march without an order")
	case !x.going() && x.enemy == 0 && (x.kind == world.OrderMove || x.kind == world.OrderAttackMove || patrol || x.away):
		return errors.New("has an order to go but no way")
	case x.away && !idle && !patrol || idle && !x.away && (x.going() || x.enemy != 0):
		return errors.New("is away from nothing")
	case (x.enemy == 0) != (x.enemyOwner == 0) || x.enemyOwner == x.owner || int(x.enemyOwner) > len(m.ready):
		return errors.New("goes after a unit of nobody")
	case x.enemy == 0 && x.kind == world.OrderAttack || x.enemy != 0 && x.kind == world.OrderMove:
		return errors.New("attacks nothing, or by an order to move")
	case patrol && (len(x.points) < 2 || len(x.points) > MaxWaypoints+1) || !patrol && (len(x.points) > 0 || x.leg != 0 || x.back):
		return errors.New("has a patrol with the wrong number of points")
	case patrol && (x.leg < 0 || x.leg >= len(x.points)):
		return errors.New("is on a leg that its patrol does not have")
	case x.ward != 0 && x.kind != world.OrderGuard && x.kind != world.OrderEmbark || x.ward == x.unit:
		return errors.New("guards a unit by another order, or itself")
	case x.kind == world.OrderEmbark && x.ward == 0 || ferrying(x.kind) && (x.enemy != 0 || x.pace != 0):
		return errors.New("boards nothing, or goes after a unit on the way to a ship")
	}
	return nil
}
