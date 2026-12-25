package military

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// struck marks units as hit and returns those that a rule may move, all on one hex.
func (f *field) struck(units ...world.Unit) []Troop {
	f.Helper()
	for _, u := range units {
		f.m.obtain(u).unrest = 1
	}
	list := f.m.Struck(f.w)
	if list == nil {
		f.Fatal("nobody was hit")
	}
	return list[units[0].Owner-1]
}

// leaves has an army fall back and reports whether it found a refuge.
func (f *field) leaves(army []Troop) bool {
	f.Helper()
	p := f.m.Planner(f.w, f.sight(), f.tick)
	flight := p.Refuge(f.france, [][]Troop{army})
	if flight.Found() {
		p.FallBack(flight)
	}
	f.check()
	return flight.Found()
}

func TestFallBackGoesToTheNearestSafeTown(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	at := slices.IndexFunc(towns, func(h haven) bool { return h.town.Distance(towns[0].town) > 6 && h.town.Distance(f.centre) > 6 })
	unsafe, safe := towns[0], towns[at]
	f.conquer(unsafe.id, f.france)
	f.conquer(safe.id, f.france)
	units := []world.Unit{f.add(f.france, "pikemen", f.centre), f.add(f.france, "archers", f.centre)}
	f.m.SetStance(units[0], world.AggressiveStance)
	enemy := f.add(f.england, "pikemen", unsafe.town.Neighbours()[0])
	f.radius = 100
	f.look()
	army := f.struck(units[0])
	if !f.leaves(army) {
		t.Fatal("it finds no refuge")
	}
	for _, u := range units {
		x := f.m.find(u.ID)
		if x == nil || x.kind != world.OrderMove || x.goal != safe.town || x.routed || x.asked != 0 || len(x.route) == 0 ||
			slices.ContainsFunc(x.route, func(h world.Hex) bool { return near(h, f.at(enemy)) }) {
			t.Fatalf("unit %d has %+v, want to go to %v", u.ID, x, safe.town)
		}
		if !f.m.Obeys(u.ID) {
			t.Error("its player cannot call it back")
		}
	}
	if f.m.find(units[0].ID).stance != world.AggressiveStance {
		t.Error("it lost its stance")
	}
	if f.m.ready[f.france-1] <= f.tick {
		t.Error("the search was free")
	}
	f.until("the army is there", func() bool {
		return !slices.ContainsFunc(units, func(u world.Unit) bool { return f.at(u) != safe.town })
	})
}

func TestFallBackWithoutASafeTown(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	u := f.add(f.france, "pikemen", f.centre)
	f.look()
	if f.leaves(f.struck(u)) || f.kind(u) != world.NoOrder {
		t.Fatal("it leaves for nowhere")
	}
	// Through enemies all around, if there is no other way.
	home := towns[slices.IndexFunc(towns, func(h haven) bool { return f.centre.Distance(h.town) >= 6 })]
	f.conquer(home.id, f.france)
	for _, h := range f.centre.Range(2) {
		if h.Distance(f.centre) == 2 {
			f.add(f.england, "pikemen", h)
		}
	}
	f.look()
	if !f.leaves(f.struck(u)) || f.m.find(u.ID).goal != home.town {
		t.Errorf("it does not break through: %+v", f.m.find(u.ID))
	}
}

// If the town is full, the units stop by it.
func TestFallBackByAFullTown(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	home := towns[0]
	f.conquer(home.id, f.france)
	for range f.m.rules.stackLand - 1 {
		f.add(f.france, "pikemen", home.town)
	}
	units := []world.Unit{f.add(f.france, "pikemen", f.centre), f.add(f.france, "pikemen", f.centre), f.add(f.france, "pikemen", f.centre)}
	f.look()
	if !f.leaves(f.struck(units...)) {
		t.Fatal("it finds no refuge")
	}
	inside := 0
	for _, u := range units {
		x := f.m.find(u.ID)
		if x.goal == home.town {
			inside++
		} else if x.goal.Distance(home.town) != 1 {
			t.Errorf("it stops at %v by the town at %v", x.goal, home.town)
		}
	}
	if inside != 1 {
		t.Errorf("%d go into the town", inside)
	}
	f.until("all are there", func() bool {
		return !slices.ContainsFunc(units, func(u world.Unit) bool { return !near(f.at(u), home.town) || !f.stands(u) })
	})
}

func TestShipsFallBackToHarbour(t *testing.T) {
	t.Parallel()
	f, _ := refuges(t)
	var home world.ProvinceID
	var start world.Hex
	for p := range f.w.Provinces() {
		if h := f.m.rules.harbours[max(p.ID, 1)-1]; !p.Sea && h.exists {
			sea := slices.DeleteFunc(h.hex.Range(3), func(n world.Hex) bool {
				return !f.w.Tile(n).Terrain.IsSea() || n.Distance(h.hex) < 3
			})
			if len(sea) > 0 {
				home, start = p.ID, sea[0]
				break
			}
		}
	}
	f.conquer(home, f.france)
	land := f.add(f.france, "pikemen", f.centre)
	ship := f.add(f.france, "galleys", start)
	f.look()
	list := f.struck(land, ship)
	p := f.m.Planner(f.w, f.sight(), f.tick)
	flight := p.Refuge(f.france, [][]Troop{list[:1], list[1:]})
	if !flight.Found() || len(flight.armies) == 0 {
		t.Fatal("no refuge")
	}
	p.FallBack(flight)
	harbour := f.m.rules.harbours[home-1].hex
	if x := f.m.find(ship.ID); x.goal != harbour {
		t.Fatalf("the ship goes to %v, want %v", x.goal, harbour)
	}
	f.until("it is there", func() bool { return f.at(ship) == harbour })
	if !f.m.Planner(f.w, f.sight(), f.tick).Sheltered(f.struck(ship)[1]) {
		t.Error("the harbour is no shelter")
	}
}

func TestSheltered(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	home := towns[0]
	f.conquer(home.id, f.france)
	in := f.add(f.france, "pikemen", home.town)
	by := f.add(f.france, "pikemen", home.town.Neighbours()[0])
	out := f.add(f.france, "pikemen", f.centre)
	f.radius = 1
	f.look()
	list := f.struck(in, by, out)
	sheltered := func(want ...bool) {
		t.Helper()
		p := f.m.Planner(f.w, f.sight(), f.tick)
		for i, u := range list {
			if got := p.Sheltered(u); got != want[i] {
				t.Errorf("unit %d: %t", i, got)
			}
		}
	}
	sheltered(true, true, false)
	// Only an enemy that is seen makes the town unsafe.
	f.add(f.england, "pikemen", home.town.Neighbours()[3])
	sheltered(true, true, false)
	f.look()
	sheltered(false, false, false)
}

func TestPlannerIsFree(t *testing.T) {
	t.Parallel()
	f := newField(t)
	u := f.add(f.france, "pikemen", f.centre)
	f.look()
	free := func(failed bool) bool { return f.m.Planner(f.w, f.sight(), f.tick).Free(f.france, failed) }
	f.tick = f.m.rules.lookAgain
	if !free(false) || !free(true) {
		t.Error("it may not plan")
	}
	f.tick += RoundTicks
	if !free(false) || free(true) {
		t.Error("after a search for nothing it searches again at once")
	}
	f.m.ready[f.france-1] = f.tick + 1
	if free(false) {
		t.Error("it may plan while it makes up for a search")
	}
	f.m.ready[f.france-1] = 0
	f.send(f.hex(3, 0), u)
	if free(false) {
		t.Error("it may plan before the orders of the player")
	}
	if !f.m.Planner(f.w, f.sight(), f.tick).Free(f.england, false) {
		t.Error("the orders of others hold it up")
	}
}

// Units whose next hex turns out to be closed, or that cannot move, keep what they do.
func TestFallBackThatCannotStart(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	f.conquer(towns[0].id, f.france)
	u := f.add(f.france, "pikemen", f.centre)
	f.look()
	army := f.struck(u)
	p := f.m.Planner(f.w, f.sight(), f.tick)
	flight := p.Refuge(f.france, [][]Troop{army})
	sea := f.find(func(h world.Hex) bool { return f.w.Tile(h).Terrain.IsSea() })
	flight.armies[0].way[1] = sea
	p.FallBack(flight)
	if f.kind(u) != world.NoOrder || !f.stands(u) || f.m.ready[f.france-1] <= kernel.Tick(0) {
		t.Errorf("it does %+v", f.m.find(u.ID))
	}
}
