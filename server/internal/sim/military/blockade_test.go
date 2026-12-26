package military

import (
	"iter"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The time that a blockade takes in the balance.
const blockadeTicks = 60 * 5

// coast is a war around one harbour, whose owner is hostile to everybody in armies, who are hostile to each other only
// if the test says so.
type coast struct {
	*war
	port    world.ProvinceID
	harbour world.Hex
	home    world.NationID
	feuds   map[[2]world.NationID]bool
}

func newCoast(t *testing.T) *coast {
	t.Helper()
	g := &coast{war: newWar(t), feuds: map[[2]world.NationID]bool{}}
	g.port = g.plain
	if !g.m.rules.harbours[g.port-1].exists {
		t.Fatal("no harbour")
	}
	g.harbour, g.home = g.m.rules.harbours[g.port-1].hex, g.owner(g.port)
	for _, a := range g.armies {
		g.feud(a, g.home)
	}
	return g
}

func (g *coast) feud(a, b world.NationID) {
	g.feuds[[2]world.NationID{a, b}], g.feuds[[2]world.NationID{b, a}] = true, true
}

func (g *coast) peace(a, b world.NationID) {
	g.feuds[[2]world.NationID{a, b}], g.feuds[[2]world.NationID{b, a}] = false, false
}

func (g *coast) sight() Sight {
	return Sight{Hostile: func(a, b world.NationID) bool { return g.feuds[[2]world.NationID{a, b}] }}
}

// ship puts a ship a number of hexes away from the harbour, at sea.
func (g *coast) ship(owner world.NationID, kind string, away int) world.UnitID {
	g.Helper()
	for row := range world.Height {
		for col := range world.Width {
			h, _ := world.HexAt(col, row)
			if h.Distance(g.harbour) != away || !g.w.Tile(h).Terrain.IsSea() {
				continue
			}
			id, err := g.m.AddUnit(g.w, owner, kind, h)
			if err != nil {
				g.Fatal(err)
			}
			return id
		}
	}
	g.Fatal("no sea there")
	return 0
}

// wait runs the blockades for some ticks and returns who blockades the harbour then.
func (g *coast) wait(ticks kernel.Tick) (by []world.NationID) {
	g.Helper()
	for range ticks {
		g.tick++
		g.m.Blockade(g.w, g.sight(), g.tick)
	}
	g.check()
	for b := range g.m.Blockades() {
		if b.Province == g.port {
			by = append(by, b.Blockader)
		}
	}
	if g.m.Blockaded(g.port) != (len(by) > 0) {
		g.Error("Blockaded and Blockades do not agree")
	}
	return by
}

func (g *coast) want(when string, got []world.NationID, want ...world.NationID) {
	g.Helper()
	if !slices.Equal(got, want) {
		g.Errorf("%s: blockaded by %v, want %v", when, got, want)
	}
}

func TestBlockadeTakesItsTime(t *testing.T) {
	t.Parallel()
	g := newCoast(t)
	a := g.armies[0]
	id := g.ship(a, "galleons", 1)
	g.want("before the time is up", g.wait(blockadeTicks))
	g.want("in time", g.wait(RoundTicks), a)
	g.want("later", g.wait(10*blockadeTicks), a)
	// A moment away starts it anew.
	if err := g.w.RemoveUnit(id); err != nil {
		t.Fatal(err)
	}
	g.want("without a fleet", g.wait(RoundTicks))
	g.ship(a, "galleons", 0)
	g.want("a new fleet", g.wait(blockadeTicks))
	g.want("a new fleet in time", g.wait(RoundTicks), a)
}

func TestWhoCanBlockade(t *testing.T) {
	t.Parallel()
	all := kernel.Tick(blockadeTicks + 2*RoundTicks)
	for name, tt := range map[string]struct {
		set  func(g *coast)
		want func(g *coast) []world.NationID
	}{
		"a fleet that is too far away": {set: func(g *coast) { g.ship(g.armies[0], "galleons", 2) }},
		"ships that carry goods":       {set: func(g *coast) { g.ship(g.armies[0], "merchant_ships", 0) }},
		"a fleet in peace": {set: func(g *coast) {
			g.peace(g.armies[0], g.home)
			g.ship(g.armies[0], "galleons", 0)
		}},
		"the owner":             {set: func(g *coast) { g.ship(g.home, "galleons", 0) }},
		"as many ships of both": {set: func(g *coast) { g.ship(g.armies[0], "galleons", 0); g.ship(g.home, "galleons", 1) }},
		"more than the owner": {
			set: func(g *coast) {
				g.ship(g.armies[0], "galleons", 0)
				g.ship(g.armies[0], "carracks", 1)
				g.ship(g.home, "galleons", 1)
			},
			want: func(g *coast) []world.NationID { return g.armies[:1] },
		},
		"a transport of the owner does not break it": {
			set:  func(g *coast) { g.ship(g.armies[0], "galleons", 0); g.ship(g.home, "merchant_ships", 0) },
			want: func(g *coast) []world.NationID { return g.armies[:1] },
		},
		"a third nation that is at war with nobody there": {
			set: func(g *coast) {
				g.peace(g.armies[1], g.home)
				g.ship(g.armies[0], "galleons", 0)
				g.ship(g.armies[1], "galleons", 0)
				g.ship(g.armies[1], "galleons", 1)
			},
			want: func(g *coast) []world.NationID { return g.armies[:1] },
		},
		"two that are no enemies": {
			set: func(g *coast) { g.ship(g.armies[0], "galleons", 0); g.ship(g.armies[1], "galleons", 0) },
			want: func(g *coast) []world.NationID {
				return slices.Sorted(slices.Values(g.armies[:2]))
			},
		},
		"two enemies of each other": {set: func(g *coast) {
			g.feud(g.armies[0], g.armies[1])
			g.ship(g.armies[0], "galleons", 0)
			g.ship(g.armies[1], "galleons", 0)
		}},
		"a fleet that flees": {set: func(g *coast) {
			id := g.ship(g.armies[0], "galleons", 0)
			if err := g.w.SetMorale(id, 0); err != nil {
				g.Fatal(err)
			}
			g.m.RoutBroken(g.w)
		}},
		"the occupier of the town": {set: func(g *coast) {
			g.occupy(g.port, g.armies[0])
			g.ship(g.armies[0], "galleons", 0)
		}},
		"another than the occupier": {
			set: func(g *coast) {
				g.occupy(g.port, g.armies[0])
				g.ship(g.armies[1], "galleons", 0)
			},
			want: func(g *coast) []world.NationID { return g.armies[1:2] },
		},
		"a land without an owner": {set: func(g *coast) {
			if err := g.w.SetOwner(g.port, 0); err != nil {
				g.Fatal(err)
			}
			g.ship(g.armies[0], "galleons", 0)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newCoast(t)
			tt.set(g)
			var want []world.NationID
			if tt.want != nil {
				want = tt.want(g)
			}
			g.want(name, g.wait(all), want...)
		})
	}
}

func TestBlockadesEnd(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(g *coast){
		"peace":       func(g *coast) { g.m.EndHostilities(g.w, g.home, g.armies[0]) },
		"a new owner": func(g *coast) { g.m.EndSieges(g.port) },
		"a fall":      func(g *coast) { g.m.EndSiegesBy(g.armies[0]) },
		"an heir": func(g *coast) {
			if err := g.m.Inherit(g.w, g.armies[0], g.armies[1]); err != nil {
				g.Fatal(err)
			}
		},
		"no war at all": func(g *coast) { g.m.Blockade(g.w, Sight{Hostile: g.sight().Hostile, Peaceful: true}, 5*RoundTicks) },
		"no wars known": func(g *coast) { g.m.Blockade(g.w, Sight{}, 5*RoundTicks) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newCoast(t)
			g.ship(g.armies[0], "galleons", 0)
			g.want("before", g.wait(blockadeTicks+RoundTicks), g.armies[0])
			if end(g); len(slices.Collect(g.m.Blockades())) != 0 || len(g.m.blockades) != 0 {
				t.Error("it goes on")
			}
		})
	}
	g := newCoast(t)
	g.ship(g.armies[0], "galleons", 0)
	g.wait(blockadeTicks + RoundTicks)
	g.m.EndHostilities(g.w, g.home, g.armies[1])
	g.m.EndSiegesBy(g.armies[1])
	if !g.m.Blockaded(g.port) || g.m.Blockaded(0) || g.m.Blockaded(9999) {
		t.Error("the peace of others ends it, or there is one where there is none")
	}
	for range g.m.Blockades() {
		break
	}
}

// Whoever commands the water takes the cargo of its enemies there, and the strongest of several.
func TestCaptor(t *testing.T) {
	t.Parallel()
	g := newCoast(t)
	a, b, c := g.armies[0], g.armies[1], g.armies[2]
	g.ship(b, "galleons", 0)
	g.ship(a, "galleons", 1)
	round := func() *Raiders {
		t.Helper()
		g.tick += RoundTicks
		r := g.m.Blockade(g.w, g.sight(), g.tick-g.tick%RoundTicks)
		if r == nil {
			t.Fatal("no raiders")
		}
		return r
	}
	if got := round().Captor(g.home, g.harbour); got != min(a, b) {
		t.Errorf("of equal ones it is %d", got)
	}
	g.ship(max(a, b), "galleons", 0)
	r := round()
	if got := r.Captor(g.home, g.harbour); got != max(a, b) {
		t.Errorf("the captor is %d and not the strongest", got)
	}
	if got := r.Captor(c, g.harbour); got != 0 {
		t.Errorf("%d raids a nation that it is not at war with", got)
	}
	if got := r.Captor(g.home, g.town(g.port)); got != 0 {
		t.Errorf("%d raids on land", got)
	}
	for range 3 { // An escort.
		g.ship(g.home, "galleons", 0)
	}
	if got := round().Captor(g.home, g.harbour); got != 0 {
		t.Errorf("%d raids an escorted cargo", got)
	}
	if g.m.Blockade(g.w, g.sight(), RoundTicks+1) != nil {
		t.Error("raids between two rounds")
	}
}

func TestWitnessed(t *testing.T) {
	t.Parallel()
	g := newCoast(t)
	a, b := g.armies[0], g.armies[1]
	near, far := g.ship(a, "galleons", 1), g.ship(a, "galleons", 4)
	seen := world.UnitID(0)
	sight := g.sight()
	r := func() *Raiders { return g.m.Blockade(g.w, sight, RoundTicks) }
	if r().Witnessed(g.home, a, g.harbour) {
		t.Error("seen without eyes")
	}
	sight.Targets = func(world.NationID) iter.Seq2[world.UnitID, world.Contact] {
		return func(yield func(world.UnitID, world.Contact) bool) {
			u, _ := g.w.Unit(seen)
			yield(seen, world.Contact{Number: 1, Owner: u.Owner, Hex: u.Hex})
		}
	}
	for name, tt := range map[string]struct {
		unit world.UnitID
		of   world.NationID
		want bool
	}{
		"the raider": {near, a, true}, "another ship of it": {far, a, false}, "nobody": {0, a, false}, "somebody else": {near, b, false},
	} {
		if seen = tt.unit; r().Witnessed(g.home, tt.of, g.harbour) != tt.want {
			t.Errorf("%s: want %v", name, tt.want)
		}
	}
}

func TestValidateBlockades(t *testing.T) {
	t.Parallel()
	g := newCoast(t)
	sea := world.ProvinceID(0)
	inland := world.ProvinceID(0)
	for p := range g.w.Provinces() {
		if p.Sea {
			sea = p.ID
		} else if !g.m.rules.harbours[p.ID-1].exists {
			inland = p.ID
		}
	}
	good := blockade{g.port, g.armies[0], 5}
	for name, list := range map[string][]blockade{
		"twice":         {good, good},
		"at sea":        {{sea, g.armies[0], 5}},
		"inland":        {{inland, g.armies[0], 5}},
		"nowhere":       {{9999, g.armies[0], 5}},
		"by nobody":     {{g.port, 999, 5}},
		"by its owner":  {{g.port, g.home, 5}},
		"too long":      {{g.port, g.armies[0], blockadeTicks + 1}},
		"negative time": {{g.port, g.armies[0], -1}},
	} {
		g.m.blockades = list
		if g.m.Validate(g.w, g.l) == nil {
			t.Errorf("%s: valid", name)
		}
	}
	g.m.blockades = []blockade{good}
	g.check()
}
