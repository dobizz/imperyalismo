package military

import (
	"cmp"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// haven is a province with a town that units of France can walk to from the centre of the field.
type haven struct {
	id   world.ProvinceID
	town world.Hex
	cost int64 // Of the way from the centre.
}

// refuges takes every province from France and returns the field with those that it can walk to, nearest first.
func refuges(t *testing.T) (*field, []haven) {
	t.Helper()
	f := newField(t)
	for p := range f.w.Provinces() {
		if p.Owner == f.france {
			f.conquer(p.ID, 0)
		}
	}
	var finder world.Pathfinder
	var list []haven
	for p := range f.w.Provinces() {
		if p.Sea {
			continue
		}
		town := f.town(p.ID)
		if d := f.centre.Distance(town); d < 2 || d > 40 {
			continue
		}
		if path, err := finder.Find(f.centre, town, f.all(f.france), &f.m.rules.land); err == nil {
			list = append(list, haven{p.ID, town, path.Cost})
		}
	}
	slices.SortFunc(list, func(a, b haven) int { return cmp.Compare(a.cost, b.cost) })
	if len(list) < 2 {
		t.Fatal("the field has no towns near it")
	}
	return f, list
}

// broken makes units of the field rout.
func (f *field) broken(units ...world.Unit) {
	f.Helper()
	for _, u := range units {
		if err := f.w.SetMorale(u.ID, 0); err != nil {
			f.Fatal(err)
		}
	}
	f.m.RoutBroken(f.w)
	f.look()
}

func (f *field) morale(u world.Unit, morale kernel.Quantity) {
	f.Helper()
	if err := f.w.SetMorale(u.ID, morale); err != nil {
		f.Fatal(err)
	}
}

// flight returns what a routed unit does.
func (f *field) flight(u world.Unit) march {
	f.Helper()
	x := f.m.find(u.ID)
	if x == nil || !x.routed {
		f.Fatalf("unit %d does not flee", u.ID)
	}
	return *x
}

// near reports whether a hex is on or next to one of the others.
func near(h world.Hex, others ...world.Hex) bool {
	return slices.ContainsFunc(others, func(o world.Hex) bool { return h.Distance(o) <= 1 })
}

func TestRoutFleesToTheNearestTown(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	near, far := towns[0], towns[len(towns)-1]
	f.conquer(near.id, f.france)
	f.conquer(far.id, f.france)
	u := f.add(f.france, "pikemen", f.centre)
	f.look()
	f.m.SetStance(u, world.AggressiveStance)
	f.send(f.hex(3, 0), u)
	f.broken(u)
	if f.m.Obeys(u.ID) || f.kind(u) != world.NoOrder {
		t.Fatal("the unit keeps its order")
	}
	f.step()
	if x := f.flight(u); x.haven != near.town || x.goal != near.town || x.dash || x.route[len(x.route)-1] != near.town {
		t.Fatalf("it flees to %v by %v, want %v", x.haven, x.route, near.town)
	}
	// Morale that is back on the way does not rally it.
	f.morale(u, world.FullMorale)
	f.run(1)
	if f.at(u) != near.town && f.m.Obeys(u.ID) {
		t.Fatal("it rallied halfway")
	}
	f.morale(u, f.m.rules.rally-1)
	f.until("it is in the town", func() bool { return f.at(u) == near.town })
	f.run(1)
	if f.m.Obeys(u.ID) {
		t.Fatal("it rallied with little morale")
	}
	f.morale(u, f.m.rules.rally)
	f.step()
	if !f.m.Obeys(u.ID) || f.at(u) != near.town {
		t.Fatal("it did not rally in the town")
	}
	if x := f.m.find(u.ID); x == nil || x.stance != world.AggressiveStance || x.haven != (world.Hex{}) || x.sheltered {
		t.Errorf("after the rally: %+v", x)
	}
}

func TestRoutAvoidsABlockedRoute(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	// A town that is far enough to have a way to block.
	at := slices.IndexFunc(towns, func(h haven) bool { return f.centre.Distance(h.town) >= 6 })
	home := towns[at]
	f.conquer(home.id, f.france)
	u := f.add(f.france, "pikemen", f.centre)
	f.radius = 1
	f.look()
	f.broken(u)
	f.step()
	open := f.flight(u).route
	in := open[3] // A hex on the way that is well away from both ends.

	// An enemy that the nation does not see changes nothing.
	g := f.add(f.england, "pikemen", in)
	f.look()
	x := f.m.find(u.ID)
	x.due = 0
	f.step()
	if got := f.flight(u); !slices.Equal(got.route, open) || got.haven != home.town {
		t.Fatalf("a hidden enemy changed the way from %v to %v", open, got.route)
	}

	// Once it is seen, the unit goes round it.
	f.radius = 8
	f.look()
	f.until("it looks", func() bool { return !slices.Equal(f.flight(u).route, open) })
	got := f.flight(u)
	if got.haven != home.town || got.dash || slices.ContainsFunc(got.route, func(h world.Hex) bool { return near(h, in) }) {
		t.Fatalf("it goes %v past the enemy at %v", got.route, in)
	}

	// Ringed by enemies, there is no safe way, and it goes through them. It does not search again and again.
	for _, h := range f.at(u).Range(2) {
		if h.Distance(f.at(u)) == 2 && !f.w.Tile(h).Terrain.IsSea() {
			f.add(f.england, "pikemen", h)
		}
	}
	f.look()
	f.until("it dashes", func() bool { return f.flight(u).dash })
	due := f.flight(u).due
	for range lookEvery {
		f.step()
	}
	if got := f.flight(u); got.haven != home.town || len(got.route) == 0 || got.due != due {
		t.Fatalf("it flees by %+v", got)
	}

	// An enemy by the town leaves no safe town, so it stands, and looks again later.
	f.put(g, home.town)
	f.until("it gives up", func() bool { return !f.flight(u).sheltered })
	if x := f.flight(u); x.going() || x.dash || x.haven != (world.Hex{}) {
		t.Fatalf("it goes on: %+v", x)
	}
}

func TestRoutLeavesAThreatenedTown(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	first := towns[0]
	second := towns[slices.IndexFunc(towns, func(h haven) bool { return h.town.Distance(first.town) > 8 })]
	f.conquer(first.id, f.france)
	f.conquer(second.id, f.france)
	u := f.add(f.france, "pikemen", first.town)
	f.radius = 3
	f.look()
	f.broken(u)
	f.step()
	if x := f.flight(u); x.haven != first.town || x.going() {
		t.Fatalf("it leaves the town where it stands: %+v", x)
	}
	f.add(f.england, "pikemen", first.town.Neighbours()[0])
	f.look()
	f.until("it leaves", func() bool { return f.flight(u).haven == second.town })
}

func TestRoutFleesToAnAlliedTown(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	venice, _ := f.home("venice")
	allied, own := towns[0], towns[len(towns)-1]
	f.conquer(allied.id, venice)
	f.conquer(own.id, f.france)
	u := f.add(f.france, "pikemen", f.centre)
	f.look()
	f.broken(u)
	goes := func(to world.Hex, why string) {
		t.Helper()
		f.m.find(u.ID).due = 0
		f.step()
		if got := f.flight(u).haven; got != to {
			t.Errorf("%s it flees to %v, want %v", why, got, to)
		}
	}
	goes(own.town, "without an ally")
	f.allied = func(a, b world.NationID) bool { return a == f.france && b == venice }
	goes(allied.town, "with an ally")
	f.unknown = map[world.ProvinceID]bool{allied.id: true}
	goes(own.town, "not knowing of the town of its ally")
}

func TestRoutWithoutATownStands(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	u := f.add(f.france, "pikemen", f.centre)
	f.look()
	f.broken(u)
	f.run(1)
	if x := f.flight(u); x.sheltered || x.going() || f.at(u) != f.centre {
		t.Fatalf("without a town it does %+v at %v", x, f.at(u))
	}
	// A town that becomes its own is found later.
	f.conquer(towns[0].id, f.france)
	f.run(1)
	if x := f.flight(u); x.haven != towns[0].town {
		t.Fatalf("it flees to %v, want %v", x.haven, towns[0].town)
	}
	// Without one again, it rallies where it stands as soon as it has the morale.
	f.conquer(towns[0].id, 0)
	f.m.find(u.ID).due = 0
	f.step()
	f.morale(u, f.m.rules.rally)
	f.step()
	if !f.m.Obeys(u.ID) {
		t.Error("it does not rally")
	}
}

func TestRoutGoesByAFullTown(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	home := towns[0]
	f.conquer(home.id, f.france)
	for range f.m.rules.stackLand {
		f.add(f.france, "pikemen", home.town)
	}
	units := []world.Unit{f.add(f.france, "pikemen", f.centre), f.add(f.france, "pikemen", home.town)}
	f.look()
	f.broken(units...)
	f.step()
	for _, u := range units {
		if x := f.flight(u); x.haven != home.town || x.goal.Distance(home.town) != 1 {
			t.Errorf("it stops at %v by the full town at %v", x.goal, home.town)
		}
	}
	f.until("they are there", func() bool {
		return !slices.ContainsFunc(units, func(u world.Unit) bool { return f.at(u) != f.flight(u).goal })
	})
}

// With an enemy next to the free hex, a unit makes do with the full town.
func TestRoutKeepsOutOfReachByAFullTown(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	home := towns[0]
	f.conquer(home.id, f.france)
	for range f.m.rules.stackLand {
		f.add(f.france, "pikemen", home.town)
	}
	for _, h := range home.town.Range(2) {
		if h.Distance(home.town) == 2 {
			f.add(f.england, "pikemen", h)
		}
	}
	u := f.add(f.france, "pikemen", f.centre)
	f.radius = 100
	f.look()
	f.broken(u)
	f.step()
	if x := f.flight(u); x.haven != home.town || x.goal != home.town {
		t.Errorf("it stops at %v, want the town at %v", x.goal, home.town)
	}
}

func TestRoutedShipsFleeToHarbour(t *testing.T) {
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
	u := f.add(f.france, "galleys", start)
	f.look()
	f.broken(u)
	f.step()
	harbour := f.m.rules.harbours[home-1].hex
	if x := f.flight(u); x.haven != harbour {
		t.Fatalf("it flees to %v, want %v", x.haven, harbour)
	}
	f.until("it is there", func() bool { return f.at(u) == harbour })
}

func TestRoutedUnitsObeyNothing(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	f.conquer(towns[0].id, f.france)
	u := f.add(f.france, "pikemen", f.centre)
	free := f.add(f.france, "pikemen", f.hex(1, 0))
	enemy := f.add(f.england, "pikemen", f.hex(3, 0))
	f.look()
	f.broken(u)
	f.step()
	before := f.flight(u)
	both := []world.Unit{u, free}
	for name, order := range map[string]func([]world.Unit) kernel.Result{
		"move":    func(l []world.Unit) kernel.Result { return f.m.Move(f.w, f.sight(), l, f.hex(2, 0), Manner{}) },
		"attack":  func(l []world.Unit) kernel.Result { return f.m.Attack(f.w, f.sight(), l, f.contact(f.france, enemy)) },
		"patrol":  func(l []world.Unit) kernel.Result { return f.m.Patrol(f.w, f.sight(), l, []world.Hex{f.hex(2, 0)}) },
		"guard":   func(l []world.Unit) kernel.Result { return f.m.GuardHex(f.w, f.sight(), l, f.hex(2, 0)) },
		"follow":  func(l []world.Unit) kernel.Result { return f.m.GuardUnit(f.w, f.sight(), l, enemy) },
		"nothing": func([]world.Unit) kernel.Result { return kernel.NotAble },
	} {
		if got := order([]world.Unit{u}); got != kernel.NotAble {
			t.Errorf("%s: a routed unit gets %d", name, got)
		}
		if name != "nothing" && name != "follow" && order(both) != kernel.Accepted {
			t.Errorf("%s: the others do not obey", name)
		}
	}
	f.m.Halt(u.ID)
	if got := f.flight(u); got.goal != before.goal || !got.going() || got.kind != world.NoOrder {
		t.Errorf("an order changed the flight to %+v", got)
	}
	for o := range f.m.Orders() {
		if o.Unit == u.ID && !o.Routed {
			t.Error("the orders do not say that it is routed")
		}
	}
}

// A routed unit neither strikes nor goes after anybody, but it can be hit.
func TestRoutInCombat(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	west, east := a.pair(world.Plains)
	broken, other := a.add(a.france, "pikemen", west), a.add(a.england, "pikemen", east)
	a.set(broken, broken.Strength, 1)
	a.round()
	if a.m.Obeys(broken.ID) || !a.m.Obeys(other.ID) {
		t.Fatal("the unit does not rout, or both do")
	}
	before, struck := a.left(broken), a.left(other)
	for range 2 {
		a.step()
		a.round()
	}
	if a.left(broken) >= before {
		t.Error("a routed unit cannot be hit")
	}
	if a.left(other) != struck {
		t.Error("a routed unit strikes")
	}
	if x := a.m.find(broken.ID); x.enemy != 0 || x.unrest != a.m.rules.unrest {
		t.Errorf("after the fight it does %+v", x)
	}
}

func TestOnlyFightersRout(t *testing.T) {
	t.Parallel()
	f := newField(t)
	_, sea := f.shore()
	merchant := f.add(f.france, "merchant_ships", sea)
	f.broken(merchant)
	if !f.m.Obeys(merchant.ID) {
		t.Error("a merchant ship routs")
	}
}

// Morale comes back faster at home and not at all right after a hit.
func TestMoraleComesBack(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	france, capital := g.home("france")
	venice, lagoon := g.home("venice")
	land, sea := g.shore()
	coast := g.w.Tile(land).Province
	g.conquer(coast, france)
	add := func(kind string, at world.Hex) world.UnitID {
		id := g.add(france, kind, at).ID
		if err := g.w.SetMorale(id, 100); err != nil {
			t.Fatal(err)
		}
		return id
	}
	home, away := add("pikemen", g.town(capital)), add("pikemen", g.town(lagoon))
	ship := add("galleys", sea)
	open := g.find(func(h world.Hex) bool {
		return g.w.Tile(h).Terrain.IsSea() && !slices.ContainsFunc(h.Neighbours(), func(n world.Hex) bool {
			return !g.w.Tile(n).Terrain.IsSea()
		})
	})
	distant := add("galleys", open)
	hit := add("pikemen", g.town(capital))
	g.m.obtain(g.unit(hit)).unrest = 1
	pay := func(sight Sight, want map[world.UnitID]kernel.Quantity) {
		t.Helper()
		if err := g.m.pay(g.w, map[world.NationID]bool{}, nil, sight); err != nil {
			t.Fatal(err)
		}
		for id, morale := range want {
			if got := g.unit(id).Morale; got != morale {
				t.Errorf("morale of unit %d is %d, want %d", id, got, morale)
			}
		}
	}
	pay(Sight{}, map[world.UnitID]kernel.Quantity{home: 200, away: 134, ship: 200, distant: 134, hit: 100})
	allies := Sight{
		Allied: func(a, b world.NationID) bool { return a == france && b == venice },
		Owner: func(_ world.NationID, id world.ProvinceID) (world.NationID, bool) {
			p, _ := g.w.Province(id)
			return p.Owner, true
		},
	}
	pay(allies, map[world.UnitID]kernel.Quantity{home: 300, away: 234, ship: 300, distant: 168, hit: 200})
	// A town of the ally that the nation knows to be occupied is no home, and one that it does not know is.
	if err := g.w.Occupy(lagoon, france, 1); err != nil {
		t.Fatal(err)
	}
	pay(allies, map[world.UnitID]kernel.Quantity{away: 334})
	allies.Occupier = func(_ world.NationID, id world.ProvinceID) world.NationID {
		p, _ := g.w.Province(id)
		return p.Occupier
	}
	pay(allies, map[world.UnitID]kernel.Quantity{away: 368})
	if g.m.find(hit) != nil {
		t.Error("a unit that has rested is still remembered")
	}
}

func TestRetreatIsSaved(t *testing.T) {
	t.Parallel()
	f, towns := refuges(t)
	f.conquer(towns[0].id, f.france)
	u := f.add(f.france, "pikemen", f.centre)
	f.look()
	f.broken(u)
	f.step()
	f.m.find(u.ID).unrest = 1
	loop, err := kernel.NewLoop([]byte(someSeed), f.m)
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	read, err := New(f.w)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.DecodeState(data, read); err != nil {
		t.Fatal(err)
	}
	if err := read.Validate(f.w, f.l); err != nil {
		t.Fatal(err)
	}
	got, want := read.find(u.ID), f.flight(u)
	if !got.routed || !got.sheltered || got.haven != want.haven || got.due != want.due || got.unrest != 1 ||
		!slices.Equal(got.route, want.route) {
		t.Errorf("read %+v, want %+v", got, want)
	}

	for name, damage := range map[string]func(*march){
		"a long unrest":       func(x *march) { x.unrest = f.m.rules.unrest + 1 },
		"a negative unrest":   func(x *march) { x.unrest = -1 },
		"an order":            func(x *march) { x.kind = world.OrderMove },
		"an enemy":            func(x *march) { x.enemy, x.enemyOwner = 1, f.england },
		"a town without rout": func(x *march) { x.routed = false },
		"a town not found":    func(x *march) { x.sheltered = false },
		"a time before 0":     func(x *march) { x.due = -1 },
	} {
		damaged := *f.m.find(u.ID)
		damage(f.m.find(u.ID))
		if err := f.m.Validate(f.w, f.l); err == nil {
			t.Errorf("a flight with %s is valid", name)
		}
		*f.m.find(u.ID) = damaged
	}
	other := f.add(f.france, "merchant_ships", f.centre)
	f.m.obtain(other).routed = true
	if err := f.m.Validate(f.w, f.l); err == nil {
		t.Error("a merchant ship may flee")
	}
}

// A routed unit that finds its next hex closed looks for another way in the next tick, not in the queue for orders.
func TestRoutFindsTheWayClosed(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	france, _ := g.home("france")
	land, sea := g.shore()
	back := land.Neighbours()[slices.IndexFunc(land.Neighbours(), func(n world.Hex) bool { return !g.w.Tile(n).Terrain.IsSea() })]
	u := g.add(france, "pikemen", back)
	x := g.m.obtain(u)
	x.routed, x.sheltered, x.haven, x.goal = true, true, sea, sea
	x.route, x.from, x.to, x.due = []world.Hex{land, sea}, 1, 2, 1000
	closed, err := g.m.step(g.w, x, 10)
	if err != nil || !closed || x.due != 11 || x.asked != 0 || x.going() {
		t.Errorf("step() = %t, %v with %+v", closed, err, x)
	}
}
