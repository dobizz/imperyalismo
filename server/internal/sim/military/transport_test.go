package military

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// port is a field on a coast: a hex of land, the water next to it, and nations at peace.
type port struct {
	*field
	land, sea world.Hex
}

func newPort(t *testing.T) *port {
	t.Helper()
	p := &port{field: newField(t)}
	p.peace = true
	// A coast with room on both sides.
	dry := func(h world.Hex) bool { return !p.w.Tile(h).Terrain.IsSea() }
	p.land = p.find(func(h world.Hex) bool {
		if !dry(h) || len(slices.DeleteFunc(h.Range(2), func(n world.Hex) bool { return !dry(n) })) < 8 {
			return false
		}
		return slices.ContainsFunc(h.Neighbours(), func(n world.Hex) bool {
			return !dry(n) && len(slices.DeleteFunc(n.Range(4), dry)) > 25
		})
	})
	at := slices.IndexFunc(p.land.Neighbours(), func(n world.Hex) bool {
		return !dry(n) && len(slices.DeleteFunc(n.Range(4), dry)) > 25
	})
	p.sea = p.land.Neighbours()[at]
	return p
}

// offshore returns water that is a distance from the hex of water at the coast, and has no land next to it if it can.
func (p *port) offshore(distance int) world.Hex {
	p.Helper()
	for _, h := range p.sea.Range(distance) {
		open := !slices.ContainsFunc(append(h.Neighbours(), h), func(n world.Hex) bool { return !p.w.Tile(n).Terrain.IsSea() })
		if h.Distance(p.sea) == distance && open {
			if _, err := p.m.finder.Find(p.sea, h, p.all(p.france), &p.m.rules.sea); err == nil {
				return h
			}
		}
	}
	p.Fatalf("no open water at %d", distance)
	return world.Hex{}
}

func (p *port) carrier(u world.Unit) world.UnitID { return p.unit(u.ID).Carrier }

func (p *port) embark(ship world.Unit, units ...world.Unit) kernel.Result {
	p.Helper()
	list := make([]world.Unit, len(units))
	for i, u := range units {
		list[i] = p.unit(u.ID)
	}
	return p.m.Embark(p.w, p.sight(), list, p.unit(ship.ID))
}

func (p *port) disembark(at world.Hex, ships ...world.Unit) kernel.Result {
	p.Helper()
	list := make([]world.Unit, len(ships))
	for i, u := range ships {
		list[i] = p.unit(u.ID)
	}
	return p.m.Disembark(p.w, p.sight(), list, at)
}

// load puts units aboard without an order.
func (p *port) load(ship world.Unit, units ...world.Unit) {
	p.Helper()
	for _, u := range units {
		if err := p.w.Board(u.ID, ship.ID); err != nil {
			p.Fatal(err)
		}
	}
	p.look()
}

func TestEmbark(t *testing.T) {
	t.Parallel()
	p := newPort(t)
	ship := p.add(p.france, "merchant_ships", p.sea)
	near := p.add(p.france, "pikemen", p.land)
	far := p.add(p.france, "archers", p.inlandOf(p.land, 3))
	p.accept(p.embark(ship, near, far, ship))
	if p.kind(near) != world.OrderEmbark || p.kind(far) != world.OrderEmbark || p.kind(ship) != world.NoOrder {
		t.Fatalf("orders %d, %d and %d", p.kind(near), p.kind(far), p.kind(ship))
	}
	for range p.m.rules.embark {
		p.step()
	}
	if p.carrier(near) != 0 {
		t.Fatal("it boards at once")
	}
	p.step()
	if p.carrier(near) != ship.ID || p.at(near) != p.sea || p.kind(near) != world.NoOrder {
		t.Fatalf("aboard %d at %v with order %d", p.carrier(near), p.at(near), p.kind(near))
	}
	p.until("the other one is aboard", func() bool { return p.carrier(far) == ship.ID })
	if p.at(far) != p.sea {
		t.Errorf("it is at %v", p.at(far))
	}
}

// inlandOf returns land that is a distance from a hex and has a way there.
func (p *port) inlandOf(from world.Hex, distance int) world.Hex {
	p.Helper()
	for _, h := range from.Range(distance) {
		if h.Distance(from) == distance && !p.w.Tile(h).Terrain.IsSea() {
			if _, err := p.m.finder.Find(h, from, p.all(p.france), &p.m.rules.land); err == nil {
				return h
			}
		}
	}
	p.Fatalf("no land at %d", distance)
	return world.Hex{}
}

func TestEmbarkRefuses(t *testing.T) {
	t.Parallel()
	p := newPort(t)
	ship := p.add(p.france, "merchant_ships", p.sea)
	warship := p.add(p.france, "galleys", p.sea)
	full := p.add(p.france, "junks", p.sea)
	p.load(full, p.add(p.france, "pikemen", p.sea), p.add(p.france, "pikemen", p.sea))
	lost := p.add(p.france, "merchant_ships", p.offshore(4))
	man := p.add(p.france, "pikemen", p.land)
	routed := p.add(p.france, "pikemen", p.land)
	p.broken(routed)
	aboard := p.add(p.france, "pikemen", p.sea)
	p.load(ship, aboard)
	for name, result := range map[string]kernel.Result{
		"a ship without room for any": p.embark(warship, man),
		"a full ship":                 p.embark(full, man),
		"a ship far from any land":    p.embark(lost, man),
		"only ships":                  p.embark(ship, warship),
		"only a routed unit":          p.embark(ship, routed),
		"only one that is aboard":     p.embark(ship, aboard),
		"a unit as the ship":          p.embark(man, man),
	} {
		if result != kernel.NotAble {
			t.Errorf("%s: result %d", name, result)
		}
	}
	if p.kind(man) != world.NoOrder {
		t.Error("a refused order changed something")
	}
}

// Those aboard a ship that is gone went down with it, however it went, and nobody hears of the units of a nation that is gone.
func TestReasonsOfAShipWithUnits(t *testing.T) {
	t.Parallel()
	for _, why := range []EndReason{Fell, Starved, 0} {
		p := newPort(t)
		ship := p.add(p.france, "junks", p.sea)
		man := p.add(p.france, "pikemen", p.sea)
		p.load(ship, man)
		if err := p.m.remove(p.w, ship.ID, why); err != nil {
			t.Fatal(err)
		}
		want := []Ended{{ship.ID, why}, {man.ID, WentDown}}
		if why == 0 {
			want = nil
		}
		if got := p.m.TakeEnded(); !slices.Equal(got, want) {
			t.Errorf("%v, want %v", got, want)
		}
	}
}

func TestEmbarkEnds(t *testing.T) {
	t.Parallel()
	start := func() (*port, world.Unit, world.Unit) {
		p := newPort(t)
		ship := p.add(p.france, "junks", p.sea)
		man := p.add(p.france, "pikemen", p.inlandOf(p.land, 2))
		p.accept(p.embark(ship, man))
		return p, ship, man
	}
	t.Run("another order", func(t *testing.T) {
		p, _, man := start()
		p.m.Halt(man.ID)
		p.run(2)
		if p.carrier(man) != 0 || p.kind(man) != world.NoOrder {
			t.Error("it boards all the same")
		}
	})
	t.Run("the ship is gone", func(t *testing.T) {
		p, ship, man := start()
		if err := p.m.remove(p.w, ship.ID, Fell); err != nil {
			t.Fatal(err)
		}
		p.run(1)
		if p.kind(man) != world.NoOrder {
			t.Error("the order stays")
		}
	})
	t.Run("the ship is full", func(t *testing.T) {
		p, ship, man := start()
		p.load(ship, p.add(p.france, "pikemen", p.sea), p.add(p.france, "pikemen", p.sea))
		p.step()
		if p.kind(man) != world.NoOrder {
			t.Error("the order stays")
		}
	})
	t.Run("the ship is out of reach", func(t *testing.T) {
		p, ship, man := start()
		p.put(ship, p.offshore(4))
		p.step()
		if p.kind(man) != world.NoOrder || p.carrier(man) != 0 {
			t.Error("the order stays")
		}
	})
	t.Run("the ship moves along the coast", func(t *testing.T) {
		p, ship, man := start()
		next := slices.IndexFunc(p.sea.Neighbours(), func(n world.Hex) bool {
			return p.w.Tile(n).Terrain.IsSea() && slices.ContainsFunc(n.Neighbours(), func(h world.Hex) bool {
				return !p.w.Tile(h).Terrain.IsSea() && h.Distance(p.sea) > 1
			})
		})
		if next < 0 {
			t.Skip("no such coast")
		}
		p.until("it waits to board", func() bool { return p.m.find(man.ID).due != 0 })
		p.put(ship, p.sea.Neighbours()[next])
		p.until("it is aboard", func() bool { return p.carrier(man) == ship.ID })
	})
	t.Run("routed while it walks", func(t *testing.T) {
		p, _, man := start()
		p.broken(man)
		if p.kind(man) != world.NoOrder {
			t.Error("it goes on to the ship")
		}
	})
}

// Units that walk to a ship do not stand anywhere, and passengers take no place, so others can be sent there.
func TestPassengersTakeNoPlace(t *testing.T) {
	t.Parallel()
	p := newPort(t)
	ship := p.add(p.france, "merchant_ships", p.sea)
	p.load(ship, p.army("pikemen", p.sea, 5)...)
	crowd := p.m.turn(p.w, p.sight(), 0).crowd(p.france)
	if crowd[place{p.sea, false}] != 0 || crowd[place{p.sea, true}] != 1 {
		t.Errorf("crowds %d of land and %d of ships", crowd[place{p.sea, false}], crowd[place{p.sea, true}])
	}
}

// A unit aboard sees to nothing but its supply: it takes no orders, cannot be disbanded, and does not rout there.
func TestAboard(t *testing.T) {
	t.Parallel()
	p := newPort(t)
	ship := p.add(p.france, "junks", p.sea)
	man := p.add(p.france, "pikemen", p.land)
	free := p.add(p.france, "archers", p.land)
	guard := p.add(p.france, "lancers", p.inlandOf(p.land, 3))
	p.accept(p.m.GuardUnit(p.w, p.sight(), []world.Unit{p.unit(guard.ID)}, p.unit(man.ID)))
	p.load(ship, man)
	p.step()
	if p.kind(guard) != world.NoOrder {
		t.Error("the guard of one that has gone aboard goes on")
	}
	one := []world.Unit{p.unit(man.ID)}
	for name, result := range map[string]kernel.Result{
		"move":      p.m.Move(p.w, p.sight(), one, p.land, Manner{}),
		"patrol":    p.m.Patrol(p.w, p.sight(), one, []world.Hex{p.land}),
		"guard hex": p.m.GuardHex(p.w, p.sight(), one, p.land),
		"guard it":  p.m.GuardUnit(p.w, p.sight(), []world.Unit{p.unit(free.ID)}, p.unit(man.ID)),
	} {
		if result != kernel.NotAble {
			t.Errorf("%s: result %d", name, result)
		}
	}
	p.morale(man, 0)
	p.m.rout(p.unit(man.ID))
	p.m.RoutBroken(p.w)
	if !p.m.Obeys(man.ID) {
		t.Error("it routs aboard")
	}
	for _, u := range []world.Unit{man, ship} {
		if result, err := p.m.Disband(p.w, p.e, p.unit(u.ID)); err != nil || result != kernel.NotAble {
			t.Errorf("disband %s: %d, %v", u.Type, result, err)
		}
	}
	p.check()
}

func TestDisembark(t *testing.T) {
	t.Parallel()
	p := newPort(t)
	ship := p.add(p.france, "merchant_ships", p.offshore(4))
	empty := p.add(p.france, "merchant_ships", p.sea)
	men := p.army("pikemen", p.unit(ship.ID).Hex, 5)
	p.load(ship, men...)
	p.morale(men[0], 0)
	// Eight stand on the hex already, so two of the five find room there and the others next to it.
	p.army("archers", p.land, 8)
	p.accept(p.disembark(p.land, ship, empty))
	if p.kind(empty) != world.NoOrder || p.kind(ship) != world.OrderDisembark {
		t.Fatalf("orders %d and %d", p.kind(empty), p.kind(ship))
	}
	p.until("it is at the coast", func() bool { return p.at(ship).Distance(p.land) == 1 && p.m.find(ship.ID).due != 0 })
	arrived := p.tick
	p.until("they are ashore", func() bool { return p.carrier(men[4]) == 0 })
	if waited := p.tick - arrived; waited != p.m.rules.disembark {
		t.Errorf("they took %d ticks to land", waited)
	}
	there := 0
	for i, u := range men {
		at := p.at(u)
		if p.w.Tile(at).Terrain.IsSea() || at.Distance(p.land) > 2 || p.carrier(u) != 0 {
			t.Errorf("unit %d is at %v", i, at)
		}
		if at == p.land {
			there++
		}
	}
	if there != 2 || p.kind(ship) != world.NoOrder {
		t.Errorf("%d on the hex, and order %d", there, p.kind(ship))
	}
	if p.m.Obeys(men[0].ID) || !p.m.Obeys(men[1].ID) {
		t.Error("only the one without morale routs, once it is ashore")
	}
}

func TestDisembarkAtOnce(t *testing.T) {
	t.Parallel()
	p := newPort(t)
	ship := p.add(p.france, "junks", p.sea)
	man := p.add(p.france, "pikemen", p.sea)
	p.load(ship, man)
	p.accept(p.disembark(p.land, ship))
	p.until("it is ashore", func() bool { return p.carrier(man) == 0 })
	if p.at(man) != p.land || p.at(ship) != p.sea {
		t.Errorf("the unit is at %v and the ship at %v", p.at(man), p.at(ship))
	}
}

func TestDisembarkRefuses(t *testing.T) {
	t.Parallel()
	p := newPort(t)
	ship := p.add(p.france, "merchant_ships", p.sea)
	empty := p.add(p.france, "merchant_ships", p.sea)
	p.load(ship, p.add(p.france, "pikemen", p.sea))
	inland := p.find(func(h world.Hex) bool {
		return !slices.ContainsFunc(append(h.Neighbours(), h), func(n world.Hex) bool { return p.w.Tile(n).Terrain.IsSea() })
	})
	routed := p.add(p.france, "galleons", p.sea)
	p.load(routed, p.add(p.france, "pikemen", p.sea))
	p.morale(routed, 0)
	p.m.obtain(p.unit(routed.ID)).routed = true
	for name, result := range map[string]kernel.Result{
		"no passengers": p.disembark(p.land, empty),
		"water":         p.disembark(p.offshore(3), ship),
		"inland":        p.disembark(inland, ship),
		"a routed ship": p.disembark(p.land, routed),
	} {
		if result != kernel.NotAble {
			t.Errorf("%s: result %d", name, result)
		}
	}
}

// Ships that find the water by the coast full still go to it, and a later order replaces that to land.
func TestDisembarkByAFullCoast(t *testing.T) {
	t.Parallel()
	p := newPort(t)
	water := slices.DeleteFunc(p.land.Neighbours(), func(h world.Hex) bool { return !p.w.Tile(h).Terrain.IsSea() })
	for _, h := range water {
		p.army("galleys", h, p.m.rules.stackSea)
	}
	ship := p.add(p.france, "junks", p.offshore(3))
	man := p.add(p.france, "pikemen", p.unit(ship.ID).Hex)
	p.load(ship, man)
	p.accept(p.disembark(p.land, ship))
	p.until("it is ashore", func() bool { return p.carrier(man) == 0 })
	p.load(ship, man)
	p.accept(p.disembark(p.land, ship))
	p.m.Halt(ship.ID)
	p.run(2)
	if p.carrier(man) != ship.ID {
		t.Error("it lands although the order was stopped")
	}
}

// A ship that sinks in battle takes its passengers and their people with it.
func TestSinkingLosesPassengers(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	sea, next := a.pair(world.Ocean)
	ship := a.post(a.france, "merchant_ships", sea)
	enemy := a.post(a.england, "galleys", next)
	man := a.add(a.france, "pikemen", sea)
	if err := a.w.Board(man.ID, ship.ID); err != nil {
		t.Fatal(err)
	}
	a.m.SetStance(a.unit(man.ID), world.AggressiveStance)
	a.step()
	a.round()
	if a.left(man) != man.Strength || a.left(enemy) != enemy.Strength {
		t.Error("a passenger strikes or is struck")
	}
	for rounds := 0; a.left(ship) > 0; rounds++ {
		if rounds > 1000 {
			t.Fatal("it never sinks")
		}
		a.round()
	}
	for _, u := range []world.Unit{ship, man} {
		if _, ok := a.w.Unit(u.ID); ok {
			t.Errorf("the %s are still there", u.Type)
		}
	}
	if a.m.find(man.ID) != nil {
		t.Error("something is left of the passenger")
	}
	a.check()
}

// A ship that starves takes its passengers with it, also those who starve in the same tick.
func TestStarvingShipSinks(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	sea := d.find(func(h world.Hex) bool {
		return d.w.Tile(h).Terrain.IsSea() && h.Distance(d.town) > 20
	})
	ship := d.stored("junks", sea)
	strong, weak := d.stored("pikemen", sea), d.stored("pikemen", sea)
	for _, id := range []world.UnitID{strong, weak} {
		if err := d.w.Board(id, ship); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.w.SetStrength(weak, 1); err != nil {
		t.Fatal(err)
	}
	for _, id := range []world.UnitID{ship, strong, weak} {
		d.m.shortages = append(d.m.shortages, shortage{unit: id, ticks: d.m.rules.supply.starveTicks})
	}
	d.minute()
	if _, ok := d.w.Unit(weak); ok {
		t.Fatal("a starving passenger lives")
	}
	if u := d.unit(strong); u.Strength >= u.FullStrength {
		t.Error("a passenger does not starve")
	}
	if err := d.w.SetStrength(ship, 1); err != nil {
		t.Fatal(err)
	}
	d.minute()
	for _, id := range []world.UnitID{ship, strong} {
		if _, ok := d.w.Unit(id); ok {
			t.Errorf("unit %d is still there", id)
		}
	}
	if len(d.m.shortages) != 0 {
		t.Errorf("shortages %v", d.m.shortages)
	}
}

// Passengers draw supply where their ship is, and are paid like all others.
func TestPassengerSupply(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	d.mapped = true
	sea := d.find(func(h world.Hex) bool { return d.w.Tile(h).Terrain.IsSea() && h.Distance(d.town) > 30 })
	ship := d.stored("junks", sea)
	man := d.stored("pikemen", sea)
	if err := d.w.Board(man, ship); err != nil {
		t.Fatal(err)
	}
	d.give(d.france, "grain", 1_000_000)
	d.minute()
	if d.m.stage(man) != world.OnRations || d.m.stage(ship) != world.OnRations {
		t.Errorf("far out at sea they are %d and %d", d.m.stage(man), d.m.stage(ship))
	}
	if d.has(d.france, "grain") != 1_000_000 {
		t.Error("they ate out of reach")
	}
}

func TestAboardIsChecked(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(p *port, ship, man world.Unit){
		"a ship on a ship": func(p *port, ship, _ world.Unit) { p.load(ship, p.add(p.france, "galleys", p.sea)) },
		"too many": func(p *port, ship, _ world.Unit) {
			p.load(ship, p.add(p.france, "pikemen", p.sea), p.add(p.france, "pikemen", p.sea))
		},
		"an order": func(p *port, _, man world.Unit) { p.m.obtain(p.unit(man.ID)).kind = world.OrderGuard },
	} {
		p := newPort(t)
		ship := p.add(p.france, "junks", p.sea)
		man := p.add(p.france, "pikemen", p.sea)
		p.load(ship, man)
		p.check()
		damage(p, ship, man)
		if err := p.m.Validate(p.w, p.l); err == nil {
			t.Errorf("%s passes", name)
		}
	}
}
