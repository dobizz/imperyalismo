package military

import (
	"errors"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// all knows the whole map as it is.
func (g *game) all(world.NationID) world.Knowledge {
	return func(h world.Hex) (world.Terrain, bool) { return g.w.Tile(h).Terrain, true }
}

// nothing knows no terrain at all.
func nothing(world.NationID) world.Knowledge {
	return func(world.Hex) (world.Terrain, bool) { return world.UnknownTerrain, true }
}

// near knows the hexes next to the units of a nation, and nothing else.
func (g *game) near(id world.NationID) world.Knowledge {
	return func(h world.Hex) (world.Terrain, bool) {
		for u := range g.w.Units() {
			if u.Owner == id && u.Hex.Distance(h) <= 1 {
				return g.w.Tile(h).Terrain, true
			}
		}
		return world.UnknownTerrain, true
	}
}

func (g *game) add(owner world.NationID, kind string, at world.Hex) world.Unit {
	g.Helper()
	id, err := g.w.AddUnit(owner, kind, at)
	if err != nil {
		g.Fatal(err)
	}
	return g.unit(id)
}

func (g *game) unit(id world.UnitID) world.Unit {
	g.Helper()
	u, ok := g.w.Unit(id)
	if !ok {
		g.Fatalf("no unit %d", id)
	}
	return u
}

func (g *game) send(goal world.Hex, units ...world.Unit) {
	g.Helper()
	if result := g.m.Move(g.w, Sight{Known: g.all}, units, goal, Manner{}); result != kernel.Accepted {
		g.Fatalf("Move() = %d", result)
	}
}

// advance runs the next tick of movement and checks the state.
func (g *game) advance(known func(world.NationID) world.Knowledge) {
	g.Helper()
	g.tick++
	if err := g.m.Advance(g.w, Sight{Known: known}, g.tick); err != nil {
		g.Fatal(err)
	}
	g.check()
}

func (g *game) marches() []world.March { return slices.Collect(g.m.Marches()) }

// find returns the first hex of the map that fits.
func (g *game) find(fits func(world.Hex) bool) world.Hex {
	g.Helper()
	for row := range world.Height {
		for col := range world.Width {
			if h, _ := world.HexAt(col, row); fits(h) {
				return h
			}
		}
	}
	g.Fatal("no such hex")
	return world.Hex{}
}

// inland returns a hex with only land within a radius.
func (g *game) inland(radius int) world.Hex {
	g.Helper()
	return g.find(func(h world.Hex) bool {
		return h.Row() > 30 && !slices.ContainsFunc(h.Range(radius), func(n world.Hex) bool { return g.w.Tile(n).Terrain.IsSea() }) &&
			len(h.Range(radius)) == 1+3*radius*(radius+1)
	})
}

// shore returns a land hex and a sea hex next to it.
func (g *game) shore() (land, sea world.Hex) {
	g.Helper()
	land = g.find(func(h world.Hex) bool {
		return !g.w.Tile(h).Terrain.IsSea() && slices.ContainsFunc(h.Neighbours(), func(n world.Hex) bool {
			return g.w.Tile(n).Terrain.IsSea()
		})
	})
	for _, n := range land.Neighbours() {
		if g.w.Tile(n).Terrain.IsSea() {
			sea = n
		}
	}
	return land, sea
}

// A unit takes the time for each hex that its speed and the terrain ask for.
func TestUnitMarches(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, _ := g.home("france")
	start := g.inland(6)
	goal := start.Range(5)[len(start.Range(5))-1]
	u := g.add(nation, "pikemen", start)
	g.send(goal, u)
	if len(g.marches()) != 0 {
		t.Fatal("a unit is on a step before its way is planned")
	}
	g.advance(g.all)
	first := g.marches()[0]
	if first.From != 1 || len(first.Route) < 5 || first.Route[len(first.Route)-1] != goal {
		t.Fatalf("march = %+v", first)
	}
	due := first.From
	for _, next := range first.Route {
		cost := g.m.rules.land[g.w.Tile(next).Terrain]
		due += (kernel.Tick(kernel.Economy)*kernel.Tick(cost) + 99) / 100 // Speed 1000.
		if got := g.marches()[0]; got.Route[0] != next || got.To != due {
			t.Fatalf("tick %d: march = %+v, want to reach %v at %d", g.tick, got, next, due)
		}
		for g.tick < due {
			if g.unit(u.ID).Hex == next {
				t.Fatalf("tick %d: there too early", g.tick)
			}
			g.advance(g.all)
		}
		if g.unit(u.ID).Hex != next {
			t.Fatalf("tick %d: not there", g.tick)
		}
	}
	if len(g.marches()) != 0 || len(g.m.marches) != 0 {
		t.Error("the order is not over")
	}
}

func TestMoveRefuses(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, _ := g.home("france")
	land, sea := g.shore()
	army, ship, civilian := g.add(nation, "pikemen", land), g.add(nation, "galleys", sea), g.add(nation, "pikemen", land)
	civilian.Type = "no such type"
	var open world.Hex // Another sea hex, next to the ship.
	for _, n := range sea.Neighbours() {
		if g.w.Tile(n).Terrain.IsSea() {
			open = n
		}
	}
	for _, tt := range []struct {
		name  string
		units []world.Unit
		goal  world.Hex
		want  kernel.Result
	}{
		{"army into the sea", []world.Unit{army}, sea, kernel.NotAble},
		{"ship onto land", []world.Unit{ship}, land, kernel.NotAble},
		{"a unit that cannot move", []world.Unit{civilian}, land, kernel.NotAble},
		{"one of them can", []world.Unit{army, ship}, open, kernel.Accepted},
	} {
		name := tt.name
		if got := g.m.Move(g.w, Sight{Known: g.all}, tt.units, tt.goal, Manner{}); got != tt.want {
			t.Errorf("%s: Move() = %d, want %d", name, got, tt.want)
		}
		if tt.want == kernel.NotAble && len(g.m.marches) != 0 {
			t.Errorf("%s: something has changed", name)
		}
	}
	// The one that cannot get there stops, and the other sails.
	g.advance(g.all)
	if got := g.marches(); len(got) != 1 || got[0].Unit != ship.ID || got[0].Route[0] != open {
		t.Errorf("marches = %+v", got)
	}
	// Beyond the explored map nothing is known to be closed.
	if got := g.m.Move(g.w, Sight{Known: nothing}, []world.Unit{army}, sea, Manner{}); got != kernel.Accepted {
		t.Errorf("Move() into the unknown = %d", got)
	}
}

// A new order replaces the old one. A unit that goes on to the same hex keeps what it has done of its step.
func TestNewOrders(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, _ := g.home("france")
	start := g.inland(6)
	line := start.Line(start.Range(5)[len(start.Range(5))-1])
	u := g.add(nation, "pikemen", start)
	// Every hex is unknown, so that ways are straight and the terrain makes no difference to them.
	g.send(line[3], u)
	g.advance(nothing)
	begun := g.marches()[0]
	g.advance(nothing)
	g.send(line[3], u)
	g.send(line[5], u)
	g.advance(nothing)
	if got := g.marches()[0]; got.Route[0] != begun.Route[0] || got.From != begun.From || got.To != begun.To {
		t.Errorf("the same next hex: %+v, was %+v", got, begun)
	}
	g.send(start.Range(5)[0], u) // The other way.
	g.advance(nothing)
	if got := g.marches()[0]; got.From != g.tick {
		t.Errorf("another next hex: %+v at tick %d", got, g.tick)
	}
	g.m.Halt(u.ID)
	g.m.Halt(u.ID)
	g.advance(nothing)
	if len(g.marches()) != 0 || g.unit(u.ID).Hex != start {
		t.Error("the unit has not stopped where it was")
	}
	// An order to the own hex stops too.
	g.send(line[3], u)
	g.advance(nothing)
	g.send(start, u)
	g.advance(nothing)
	if len(g.marches()) != 0 || len(g.m.marches) != 0 {
		t.Error("an order to the own hex does not stop the unit")
	}
}

// A repeated order that still waits keeps its turn.
func TestRepeatedOrderKeepsItsTurn(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, _ := g.home("france")
	start := g.inland(4)
	first, second := g.add(nation, "pikemen", start), g.add(nation, "pikemen", start)
	goal := start.Range(3)[0]
	g.send(goal, first)
	g.send(goal, second)
	asked := g.m.marches[0].asked
	g.send(goal, first)
	if g.m.marches[0].asked != asked || g.m.lastAsked != 2 {
		t.Errorf("asked = %d of %d", g.m.marches[0].asked, g.m.lastAsked)
	}
}

// A unit plans again when it learns that the next hex is closed, and stops if there is no way.
func TestClosedHexes(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, _ := g.home("france")
	// A land hex, and two hexes further a sea hex, over a land hex.
	var start, sea world.Hex
	start = g.find(func(h world.Hex) bool {
		if g.w.Tile(h).Terrain.IsSea() {
			return false
		}
		for _, far := range h.Range(2) {
			if far.Distance(h) == 2 && g.w.Tile(far).Terrain.IsSea() && !g.w.Tile(h.Line(far)[1]).Terrain.IsSea() {
				sea = far
				return true
			}
		}
		return false
	})
	// Knowing nothing of the sea, the unit walks until it stands next to it.
	for name, known := range map[string]func(world.NationID) world.Knowledge{"never learns": nothing, "learns": g.near} {
		u := g.add(nation, "pikemen", start)
		if result := g.m.Move(g.w, Sight{Known: nothing}, []world.Unit{u}, sea, Manner{}); result != kernel.Accepted {
			t.Fatalf("%s: Move() = %d", name, result)
		}
		g.advance(known)
		if len(g.marches()) == 0 {
			t.Fatalf("%s: no way", name)
		}
		for range 10 * kernel.Tick(kernel.Economy) {
			g.advance(known)
		}
		if at := g.unit(u.ID).Hex; len(g.m.marches) != 0 || g.w.Tile(at).Terrain.IsSea() || at == start {
			t.Errorf("%s: the unit is at %v with %d marches", name, at, len(g.m.marches))
		}
		if err := g.w.RemoveUnit(u.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// A nation learns what its units see at the end of a tick, after they have moved. A unit that sees no further
// than the next hex still finds its way around water that it did not know of.
func TestWayAroundWhatIsSeenLate(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, _ := g.home("france")
	var explored map[world.Hex]bool // For lookup only.
	known := func(world.NationID) world.Knowledge {
		return func(h world.Hex) (world.Terrain, bool) {
			if explored[h] {
				return g.w.Tile(h).Terrain, true
			}
			return world.UnknownTerrain, true
		}
	}
	land := func(h world.Hex) bool { return !g.w.Tile(h).Terrain.IsSea() }
	surprised := 0 // Units that came to water on their way.
	for row := 30; row < 120 && surprised < 5; row += 2 {
		for col := 0; col < world.Width && surprised < 5; col += 5 {
			start, _ := world.HexAt(col, row)
			goal, _ := world.HexAt(col+4, row)
			if !land(start) || !land(goal) || land(start.Line(goal)[2]) {
				continue
			}
			if way, err := g.m.finder.Find(start, goal, g.all(nation), &g.m.rules.land); err != nil || len(way.Hexes) > 8 {
				continue
			}
			explored = map[world.Hex]bool{}
			u := g.add(nation, "pikemen", start)
			look := func() {
				for _, h := range g.unit(u.ID).Hex.Range(1) {
					explored[h] = true
				}
			}
			look()
			if result := g.m.Move(g.w, Sight{Known: known}, []world.Unit{u}, goal, Manner{}); result != kernel.Accepted {
				t.Fatalf("Move() = %d", result)
			}
			wet := false
			for range 100 * kernel.Tick(kernel.Economy) {
				g.advance(known)
				look()
				i, marching := g.m.march(u.ID)
				if !marching {
					break
				}
				wet = wet || len(g.m.marches[i].route) == 0
			}
			if at := g.unit(u.ID).Hex; at != goal {
				t.Errorf("the unit from %v to %v stopped at %v", start, goal, at)
			}
			if wet {
				surprised++
			}
			if err := g.w.RemoveUnit(u.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if surprised < 5 {
		t.Errorf("only %d units came to water that they did not know of", surprised)
	}
}

// Ships keep to the water.
func TestShipsSail(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, _ := g.home("france")
	start := g.find(func(h world.Hex) bool {
		return h.Row() > 30 && !slices.ContainsFunc(h.Range(4), func(n world.Hex) bool { return !g.w.Tile(n).Terrain.IsSea() })
	})
	goal := start.Range(3)[0]
	u := g.add(nation, "galleys", start)
	g.send(goal, u)
	g.advance(g.all)
	for g.tick < 10*kernel.Tick(kernel.Economy) && len(g.m.marches) > 0 {
		g.advance(g.all)
		if !g.w.Tile(g.unit(u.ID).Hex).Terrain.IsSea() {
			t.Fatal("the ship is on land")
		}
	}
	if g.unit(u.ID).Hex != goal {
		t.Error("the ship has not arrived")
	}
}

// Searches have a budget for each nation, so many orders spread over ticks, in the order in which they were
// given, and hold nobody else up.
func TestSearchBudget(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	france, capital := g.home("france")
	england, york := g.home("england")
	// No land unit gets there, so the search visits all of the continent.
	_, japan := g.home("japan")
	var units []world.Unit
	for range 3 {
		units = append(units, g.add(france, "pikemen", g.town(capital)))
	}
	other := g.add(england, "pikemen", g.town(york))
	slices.Reverse(units) // Their turn is by the order, not by the ID.
	g.send(g.town(japan), units...)
	near := g.town(york).Neighbours()[0]
	for _, n := range g.town(york).Neighbours() {
		if !g.w.Tile(n).Terrain.IsSea() {
			near = n
		}
	}
	g.send(near, other)

	g.advance(g.all)
	if got := g.marches(); len(got) != 1 || got[0].Unit != other.ID {
		t.Fatalf("marches = %+v: the other nation waits", got)
	}
	var waiting []world.UnitID
	for _, x := range g.m.marches {
		if x.asked > 0 {
			waiting = append(waiting, x.unit)
		}
	}
	// The IDs were reversed, so the unit with the highest has been searched.
	if !slices.Equal(waiting, []world.UnitID{units[2].ID, units[1].ID}) {
		t.Fatalf("waiting = %v", waiting)
	}
	ready := g.m.ready[france-1]
	if ready < g.tick+2 {
		t.Fatalf("ready at %d at tick %d", ready, g.tick)
	}
	for g.tick < ready-1 {
		g.advance(g.all)
		if len(g.m.marches) != 3 {
			t.Fatal("a search ran before the budget allowed it")
		}
	}
	g.advance(g.all)
	if len(g.m.marches) != 2 {
		t.Errorf("%d marches after the second search", len(g.m.marches))
	}
}

// Long searches of one nation delay nobody else, whichever of the two has its turn first.
func TestSearchesOfOthersCostNothing(t *testing.T) {
	t.Parallel()
	for busy, quiet := range map[string]string{"france": "ottoman_empire", "ottoman_empire": "france"} {
		t.Run(busy, func(t *testing.T) {
			t.Parallel()
			g := newLab(t)
			_, japan := g.home("japan") // Out of reach, so the search visits the whole continent.
			nation, capital := g.home(busy)
			g.send(g.town(japan), g.add(nation, "pikemen", g.town(capital)))
			other, home := g.home(quiet)
			at := g.town(home)
			land := slices.IndexFunc(at.Neighbours(), func(h world.Hex) bool { return !g.w.Tile(h).Terrain.IsSea() })
			unit := g.add(other, "pikemen", at)
			g.send(at.Neighbours()[land], unit)
			g.advance(g.all)
			if g.m.ready[nation-1] < g.tick+2 {
				t.Fatal("the search was short, so this tests nothing")
			}
			if !slices.ContainsFunc(g.marches(), func(x world.March) bool { return x.Unit == unit.ID }) {
				t.Errorf("the unit of %s waits for the searches of %s", quiet, busy)
			}
		})
	}
}

func TestOrdersEndWithTheUnit(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, _ := g.home("france")
	other, _ := g.home("england")
	start := g.inland(4)
	gone, taken, disbanded := g.add(nation, "pikemen", start), g.add(nation, "pikemen", start), g.add(nation, "pikemen", start)
	g.send(start.Range(3)[0], gone, taken, disbanded)
	g.advance(g.all)
	if err := g.w.RemoveUnit(gone.ID); err != nil {
		t.Fatal(err)
	}
	i, _ := g.m.march(taken.ID)
	g.m.marches[i].owner = other // As if the unit had changed hands.
	g.tick++
	if err := g.m.Advance(g.w, Sight{Known: g.all}, g.tick); err != nil {
		t.Fatal(err)
	}
	if len(g.m.marches) != 1 {
		t.Fatalf("%d marches", len(g.m.marches))
	}
	if result, err := g.m.Disband(g.w, g.e, disbanded); err != nil || result != kernel.Accepted || len(g.m.marches) != 0 {
		t.Errorf("Disband() = %d, %v with %d marches", result, err, len(g.m.marches))
	}
}

func TestSavedMarchesCarryOn(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, _ := g.home("france")
	start := g.inland(5)
	on, waiting := g.add(nation, "pikemen", start), g.add(nation, "pikemen", start)
	g.send(start.Range(4)[0], on)
	g.advance(g.all)
	g.send(start.Range(4)[1], waiting)
	save := func(m *Military) []byte {
		loop, err := kernel.NewLoop([]byte(someSeed), m)
		if err != nil {
			t.Fatal(err)
		}
		data, err := kernel.EncodeState(loop)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	data := save(g.m)
	load := func(data []byte) (*Military, error) {
		m, err := New(g.w)
		if err != nil {
			t.Fatal(err)
		}
		_, err = kernel.DecodeState(data, m)
		return m, err
	}
	restored, err := load(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.Validate(g.w, g.l); err != nil || !slices.Equal(save(restored), data) {
		t.Errorf("the restored marches differ: %v", err)
	}
	// Version 2 had no marches.
	loop, err := kernel.NewLoop([]byte(someSeed), g.m)
	if err != nil {
		t.Fatal(err)
	}
	old, err := New(g.w)
	if err != nil {
		t.Fatal(err)
	}
	saved := g.m.marches
	g.m.marches, g.m.lastAsked = nil, 0
	current, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	g.m.marches = saved
	size := 1 + len(g.m.ready) // The empty list, and a byte for each ready tick and the count of orders.
	if _, err := kernel.DecodeOldState(2, current[:len(current)-size-1], old); err != nil || len(old.marches) != 0 {
		t.Errorf("DecodeOldState(2) = %v", err)
	}
	// A hex off the map is refused.
	bad := slices.Clone(data)
	i, _ := restored.march(on.ID)
	restored.marches[i].goal = world.Hex{}
	blank := save(restored)
	for at := range bad {
		if at < len(blank) && bad[at] != blank[at] {
			bad[at] = 0xff
			break
		}
	}
	if _, err := load(bad); err == nil {
		t.Error("a hex off the map was accepted")
	}
}

func TestValidateMarches(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(g *game){
		"out of order":      func(g *game) { slices.Reverse(g.m.marches) },
		"twice":             func(g *game) { g.m.marches[1] = g.m.marches[0] },
		"no unit":           func(g *game) { g.m.marches[1].unit = 999 },
		"wrong owner":       func(g *game) { g.m.marches[0].owner++ },
		"order not given":   func(g *game) { g.m.marches[1].asked = 9 },
		"no order":          func(g *game) { g.m.marches[1].asked = 0 },
		"nothing to do":     func(g *game) { g.m.marches[1].end() },
		"no stance":         func(g *game) { g.m.marches[0].stance = 0 },
		"no such order":     func(g *game) { g.m.marches[0].kind = world.OrderKinds },
		"negative pace":     func(g *game) { g.m.marches[0].pace = -1 },
		"way of no order":   func(g *game) { g.m.marches[0].kind = world.NoOrder },
		"away on a move":    func(g *game) { g.m.marches[0].away = true },
		"enemy of nobody":   func(g *game) { g.m.marches[0].kind, g.m.marches[0].enemy = world.OrderAttack, 1 },
		"attack on nothing": func(g *game) { g.m.marches[0].kind = world.OrderAttack },
		"move at an enemy":  func(g *game) { g.m.marches[0].enemy, g.m.marches[0].enemyOwner = 1, g.m.marches[0].owner+1 },
		"patrol of nowhere": func(g *game) { g.m.marches[0].kind = world.OrderPatrol },
		"points of a move":  func(g *game) { g.m.marches[0].points = make([]world.Hex, 2) },
		"no such leg": func(g *game) {
			g.m.marches[0].kind, g.m.marches[0].points, g.m.marches[0].leg = world.OrderPatrol, make([]world.Hex, 2), 2
		},
		"ward of a move":     func(g *game) { g.m.marches[0].ward = 99 },
		"guard of itself":    func(g *game) { g.m.marches[0].kind, g.m.marches[0].ward = world.OrderGuard, g.m.marches[0].unit },
		"ticks without step": func(g *game) { g.m.marches[1].to = 5 },
		"step without ticks": func(g *game) { g.m.marches[0].to = g.m.marches[0].from },
		"negative ticks":     func(g *game) { g.m.marches[0].from = -1 },
		"route to elsewhere": func(g *game) { g.m.marches[0].goal = world.Hex{} },
		"gap":                func(g *game) { g.m.marches[0].route = g.m.marches[0].route[1:] },
	} {
		g := newLab(t)
		nation, _ := g.home("france")
		start := g.inland(5)
		on, waiting := g.add(nation, "pikemen", start), g.add(nation, "pikemen", start)
		g.send(start.Range(4)[0], on)
		g.advance(g.all)
		g.send(start.Range(4)[1], waiting)
		g.check()
		damage(g)
		if err := g.m.Validate(g.w, g.l); !errors.Is(err, ErrState) {
			t.Errorf("%s: Validate() = %v, want ErrState", name, err)
		}
	}
}

func TestTerrainCosts(t *testing.T) {
	t.Parallel()
	land, sea, err := TerrainCosts(realContent())
	if err != nil {
		t.Fatal(err)
	}
	for terrain := range world.Terrain(world.TerrainCount) {
		unknown := terrain == world.UnknownTerrain
		if (land[terrain] > 0) == terrain.IsSea() && !unknown || (sea[terrain] > 0) != (terrain.IsSea() || unknown) {
			t.Errorf("%s: land %d, sea %d", terrain, land[terrain], sea[terrain])
		}
	}
	empty, err := content.Load(fstest.MapFS{})
	if err != nil {
		t.Skipf("no empty content: %v", err)
	}
	if _, _, err := TerrainCosts(empty); !errors.Is(err, ErrBalance) {
		t.Errorf("TerrainCosts() without numbers = %v", err)
	}
}
