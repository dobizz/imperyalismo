package military

import (
	"iter"
	"maps"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// field is a game in which nations see as they do in a match: what is near their units, as of the end of a
// tick, with a new number for each unit that comes into sight.
type field struct {
	*game
	radius int
	peace  bool
	// allied is nil, as in a match, unless a test sets it.
	allied  func(nation, other world.NationID) bool
	unknown map[world.ProvinceID]bool // Those whose owner nobody has seen.
	last    uint64
	numbers map[world.NationID]map[world.UnitID]uint64
	seen    map[world.NationID][]world.Contact

	france, england world.NationID
	centre          world.Hex // With land all around.
	line            []world.Hex
}

// newField returns a field with a straight line of 13 land hexes, of which the centre is the 7th.
func newField(t *testing.T) *field {
	t.Helper()
	f := &field{game: newLab(t), radius: 4, numbers: map[world.NationID]map[world.UnitID]uint64{}}
	f.france, _ = f.home("france")
	f.england, _ = f.home("england")
	f.centre = f.inland(7)
	f.line = f.hex(-6, 0).Line(f.hex(6, 0))
	return f
}

// hex returns a hex some columns east and rows south of the centre.
func (f *field) hex(east, south int) world.Hex {
	f.Helper()
	h, err := world.HexAt(f.centre.Col()+east, f.centre.Row()+south)
	if err != nil {
		f.Fatal(err)
	}
	return h
}

func (f *field) sight() Sight {
	return Sight{
		Known:    f.all,
		Contacts: func(n world.NationID) iter.Seq[world.Contact] { return slices.Values(f.seen[n]) },
		Hostile:  func(a, b world.NationID) bool { return !f.peace && a != b },
		Allied:   f.allied,
		Owner: func(_ world.NationID, id world.ProvinceID) (world.NationID, bool) {
			p, _ := f.w.Province(id)
			return p.Owner, !f.unknown[id]
		},
	}
}

// look works out what everybody sees now.
func (f *field) look() {
	f.seen = map[world.NationID][]world.Contact{}
	for _, nation := range []world.NationID{f.france, f.england} {
		numbers := map[world.UnitID]uint64{}
		for u := range f.w.Units() {
			visible := false
			for own := range f.w.Units() {
				visible = visible || own.Owner == nation && own.Hex.Distance(u.Hex) <= f.radius
			}
			if u.Owner == nation || !visible {
				continue
			}
			number := f.numbers[nation][u.ID]
			if number == 0 {
				f.last++
				number = f.last
			}
			numbers[u.ID] = number
			f.seen[nation] = append(f.seen[nation], world.Contact{Number: number, Owner: u.Owner, Hex: u.Hex})
		}
		f.numbers[nation] = numbers
	}
}

func (f *field) contact(nation world.NationID, unit world.Unit) world.Contact {
	f.Helper()
	for _, c := range f.seen[nation] {
		if c.Number == f.numbers[nation][unit.ID] {
			return c
		}
	}
	f.Fatalf("unit %d is not seen", unit.ID)
	return world.Contact{}
}

func (f *field) step() {
	f.Helper()
	f.tick++
	if err := f.m.Advance(f.w, f.sight(), f.tick); err != nil {
		f.Fatal(err)
	}
	f.check()
	f.look()
}

func (f *field) run(minutes int) {
	f.Helper()
	for range minutes * int(kernel.Economy) {
		f.step()
	}
}

// until runs until something is so.
func (f *field) until(what string, so func() bool) {
	f.Helper()
	for range 60 * int(kernel.Economy) {
		if so() {
			return
		}
		f.step()
	}
	f.Fatalf("never: %s", what)
}

func (f *field) at(u world.Unit) world.Hex { return f.unit(u.ID).Hex }

func (f *field) put(u world.Unit, h world.Hex) {
	f.Helper()
	if err := f.w.MoveUnit(u.ID, h); err != nil {
		f.Fatal(err)
	}
	f.look()
}

func (f *field) accept(result kernel.Result) {
	f.Helper()
	if result != kernel.Accepted {
		f.Fatalf("result %d", result)
	}
}

func (f *field) kind(u world.Unit) world.OrderKind {
	if x := f.m.find(u.ID); x != nil {
		return x.kind
	}
	return world.NoOrder
}

func (f *field) stands(u world.Unit) bool {
	x := f.m.find(u.ID)
	return x == nil || !x.going()
}

func (f *field) attack(target world.Unit, units ...world.Unit) {
	f.Helper()
	f.accept(f.m.Attack(f.w, f.sight(), units, f.contact(units[0].Owner, target)))
}

func TestAttackFollowsTheTarget(t *testing.T) {
	t.Parallel()
	f := newField(t)
	hunter, prey := f.add(f.france, "lancers", f.hex(-3, 0)), f.add(f.england, "pikemen", f.centre)
	f.peace = true // An order to attack does not ask for it. Whoever gives the order checks that there is war.
	f.look()
	f.attack(prey, hunter)
	f.accept(f.m.Move(f.w, f.sight(), []world.Unit{prey}, f.hex(5, 0), Manner{}))
	f.until("the hunter is with its prey", func() bool { return f.at(hunter) == f.hex(5, 0) })
	f.run(2)
	if f.at(prey) != f.hex(5, 0) || f.at(hunter) != f.at(prey) || f.kind(hunter) != world.OrderAttack {
		t.Errorf("the hunter is at %v with order %d, the prey at %v", f.at(hunter), f.kind(hunter), f.at(prey))
	}
	f.put(prey, f.hex(2, 0)) // It goes on after a rest.
	f.until("the hunter has followed", func() bool { return f.at(hunter) == f.hex(2, 0) })
}

// This is the check of task P5-03: a target that is lost in fog, in every way in which that can happen.
func TestLostTarget(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]func(f *field, prey world.Unit){
		"into fog": func(f *field, prey world.Unit) { f.put(prey, f.hex(0, 14)) },
		"dies": func(f *field, prey world.Unit) {
			if err := f.w.RemoveUnit(prey.ID); err != nil {
				f.Fatal(err)
			}
			f.look()
		},
		"changes owner": func(f *field, _ world.Unit) { f.seen[f.france][0].Owner++ },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newField(t)
			hunter, prey := f.add(f.france, "pikemen", f.hex(-4, 0)), f.add(f.england, "pikemen", f.hex(-1, 0))
			f.look()
			f.attack(prey, hunter)
			f.step()
			f.put(prey, f.centre)
			f.step() // The nation sees it there.
			lose(f, prey)
			f.step()
			if x := f.m.find(hunter.ID); x.kind != world.OrderMove || x.enemy != 0 || x.goal != f.centre {
				t.Fatalf("order %d for enemy %d, to %v instead of %v", x.kind, x.enemy, x.goal, f.centre)
			}
			if name != "dies" {
				f.put(prey, f.hex(1, 1)) // Back in sight, but as another unit. The old order must not know it.
			}
			f.m.SetStance(f.unit(hunter.ID), world.HoldStance)
			f.until("the order is over", func() bool { return f.kind(hunter) == world.NoOrder })
			f.run(2)
			if f.at(hunter) != f.centre {
				t.Errorf("the hunter is at %v, want %v", f.at(hunter), f.centre)
			}
		})
	}
}

func TestAttackRefuses(t *testing.T) {
	t.Parallel()
	f := newField(t)
	land, sea := f.shore()
	army, trader, ship := f.add(f.france, "pikemen", land), f.add(f.france, "merchant_ships", sea), f.add(f.england, "galleys", sea)
	f.look()
	for _, units := range [][]world.Unit{{army}, {trader}, {army, trader}} {
		if got := f.m.Attack(f.w, f.sight(), units, f.contact(f.france, ship)); got != kernel.NotAble || len(f.m.marches) != 0 {
			t.Errorf("Attack() = %d with %d marches", got, len(f.m.marches))
		}
	}
	units := []world.Unit{army}
	for name, got := range map[string]kernel.Result{
		"patrol":     f.m.Patrol(f.w, f.sight(), units, []world.Hex{land, sea}),
		"guard hex":  f.m.GuardHex(f.w, f.sight(), units, sea),
		"guard unit": f.m.GuardUnit(f.w, f.sight(), units, trader),
	} {
		if got != kernel.NotAble || len(f.m.marches) != 0 {
			t.Errorf("%s = %d with %d marches", name, got, len(f.m.marches))
		}
	}
}

// A unit without a way to its target stops.
func TestAttackWithoutAWay(t *testing.T) {
	t.Parallel()
	f := newField(t)
	_, capital := f.home("japan")
	hunter, prey := f.add(f.france, "pikemen", f.centre), f.add(f.england, "pikemen", f.town(capital))
	f.radius = world.Width
	f.look()
	f.attack(prey, hunter)
	f.step()
	if len(f.m.marches) != 0 || f.at(hunter) != f.centre {
		t.Errorf("%d marches", len(f.m.marches))
	}
}

// A far target does not make the unit plan again at each step.
func TestFarTargetsArePlannedSeldom(t *testing.T) {
	t.Parallel()
	f := newField(t)
	f.radius = 100
	hunter, prey := f.add(f.france, "pikemen", f.hex(-6, 0)), f.add(f.england, "pikemen", f.hex(4, 0))
	f.look()
	f.attack(prey, hunter)
	f.step()
	f.put(prey, f.hex(5, 0)) // 1 of 11 hexes.
	f.step()
	if x := f.m.find(hunter.ID); x.aim != f.hex(4, 0) || x.seen != f.hex(5, 0) {
		t.Errorf("after one hex the aim is %v", x.aim)
	}
	f.put(prey, f.hex(6, 0))
	f.step()
	if x := f.m.find(hunter.ID); x.aim != f.hex(6, 0) {
		t.Errorf("after two hexes the aim is %v", x.aim)
	}
}

func TestAttackMove(t *testing.T) {
	t.Parallel()
	f := newField(t)
	goal := f.hex(6, 0)
	army, enemy := f.add(f.france, "lancers", f.hex(-6, 0)), f.add(f.england, "pikemen", f.hex(0, 2))
	f.look()
	f.accept(f.m.Move(f.w, f.sight(), []world.Unit{army}, goal, Manner{Attack: true}))
	f.until("it goes after the enemy", func() bool { return f.m.find(army.ID).enemy != 0 })
	if d := f.at(army).Distance(f.at(enemy)); d > f.m.rules.engageDistance {
		t.Errorf("it noticed the enemy %d hexes away", d)
	}
	f.until("it is with the enemy", func() bool { return f.at(army) == f.at(enemy) })
	f.run(2)
	if f.at(army) != f.at(enemy) || f.kind(army) != world.OrderAttackMove {
		t.Error("it left the enemy")
	}
	f.put(enemy, f.hex(0, 14))
	f.until("the order is over", func() bool { return f.kind(army) == world.NoOrder })
	if f.at(army) != goal {
		t.Errorf("it is at %v, want %v", f.at(army), goal)
	}
}

// Nobody goes after a unit that is not hostile, nor on a plain move, nor does a merchant ship.
func TestWhoDoesNotEngage(t *testing.T) {
	t.Parallel()
	f := newField(t)
	army, other := f.add(f.france, "pikemen", f.centre), f.add(f.england, "pikemen", f.hex(1, 0))
	f.look()
	f.peace = true
	f.accept(f.m.Move(f.w, f.sight(), []world.Unit{army}, f.hex(-2, 0), Manner{Attack: true}))
	f.until("it has arrived in peace", func() bool { return f.at(army) == f.hex(-2, 0) })
	f.peace = false
	f.put(army, f.centre)
	f.m.SetStance(f.unit(other.ID), world.HoldStance)
	f.accept(f.m.Move(f.w, f.sight(), []world.Unit{army}, f.hex(-3, 0), Manner{}))
	for f.kind(army) == world.OrderMove {
		if f.m.find(army.ID).enemy != 0 {
			t.Fatal("a plain move goes after an enemy")
		}
		f.step()
	}
	if f.at(army) != f.hex(-3, 0) {
		t.Error("it has not arrived")
	}

	_, sea := f.shore()
	trader, ship := f.add(f.france, "merchant_ships", sea), f.add(f.england, "galleys", sea)
	f.m.SetStance(ship, world.HoldStance)
	f.look()
	f.run(1)
	if f.m.find(trader.ID) != nil {
		t.Error("a merchant ship attacks")
	}
}

func TestPatrol(t *testing.T) {
	t.Parallel()
	f := newField(t)
	u := f.add(f.france, "lancers", f.centre)
	points := []world.Hex{f.hex(2, 0), f.hex(2, 0), f.hex(2, 2)}
	f.accept(f.m.Patrol(f.w, f.sight(), []world.Unit{u}, points))
	for _, next := range []world.Hex{points[0], points[2], points[0], f.centre, points[0], points[2]} {
		f.until("it reaches the next point", func() bool { return f.at(u) == next })
	}
	// An enemy near the way is followed no further than the leash, and then the patrol goes on from where it
	// left.
	f.until("it is back at the start", func() bool { return f.at(u) == f.centre })
	enemy := f.add(f.england, "pikemen", f.hex(-2, 0))
	f.m.SetStance(enemy, world.HoldStance)
	f.look()
	f.until("it goes after the enemy", func() bool { return f.m.find(u.ID).enemy != 0 })
	left := f.at(u)
	if x := f.m.find(u.ID); !x.away || x.post != left {
		t.Fatalf("it left its way at %v, but knows of %v", left, x.post)
	}
	f.until("it is with the enemy", func() bool { return f.at(u) == f.at(enemy) })
	f.put(enemy, f.hex(-5, 0))
	f.radius = 10
	f.look()
	f.until("it is with the enemy again", func() bool { return f.at(u) == f.hex(-5, 0) })
	f.put(enemy, left.Line(f.hex(-6, 0))[left.Distance(f.hex(-6, 0))])
	f.put(enemy, f.hex(-6, -3)) // Further than the leash from where it left.
	if d := left.Distance(f.at(enemy)); d <= f.m.rules.leashDistance {
		t.Fatalf("the enemy is only %d hexes away", d)
	}
	f.step()
	if f.m.find(u.ID).enemy != 0 {
		t.Fatal("it goes on after the enemy")
	}
	f.until("it is back on its way", func() bool { return !f.m.find(u.ID).away })
	if f.at(u) != left {
		t.Errorf("it is back at %v, but left at %v", f.at(u), left)
	}
	f.until("it patrols", func() bool { return f.at(u) == points[2] })
	// Only another order ends it.
	f.m.Halt(u.ID)
	if len(f.m.marches) != 1 { // That of the enemy, with its stance.
		t.Errorf("%d marches", len(f.m.marches))
	}
	// A patrol of the hex where the unit is means to stay there.
	f.accept(f.m.Patrol(f.w, f.sight(), []world.Unit{f.unit(u.ID)}, []world.Hex{points[2]}))
	if f.kind(u) != world.NoOrder {
		t.Error("it patrols a single hex")
	}
}

func TestGuardUnit(t *testing.T) {
	t.Parallel()
	f := newField(t)
	near, far, ward := f.add(f.france, "lancers", f.hex(1, 0)), f.add(f.france, "lancers", f.hex(-6, 0)), f.add(f.france, "pikemen", f.centre)
	guards := []world.Unit{near, far}
	f.accept(f.m.GuardUnit(f.w, f.sight(), guards, ward))
	f.step()
	if !f.stands(near) || f.stands(far) {
		t.Error("the near one moves, or the far one does not")
	}
	f.send(f.hex(6, 0), ward)
	f.until("the ward has arrived", func() bool { return f.at(ward) == f.hex(6, 0) })
	f.until("the guards have too", func() bool { return f.stands(near) && f.stands(far) })
	f.run(5)
	for _, u := range guards {
		if d := f.at(u).Distance(f.at(ward)); d > f.m.rules.guardDistance || f.kind(u) != world.OrderGuard || !f.stands(u) {
			t.Errorf("unit %d is %d hexes away with order %d", u.ID, d, f.kind(u))
		}
	}
	// It drives an enemy off, and comes back.
	f.m.SetStance(f.unit(far.ID), world.AggressiveStance)
	enemy := f.add(f.england, "pikemen", f.hex(3, 0))
	f.m.SetStance(enemy, world.HoldStance)
	f.look()
	f.until("the guard is with the enemy", func() bool { return f.at(far) == f.at(enemy) })
	f.put(enemy, f.hex(-1, 0)) // 7 hexes from the ward.
	f.run(5)
	if d := f.at(far).Distance(f.at(ward)); d > f.m.rules.guardDistance || f.m.find(far.ID).enemy != 0 {
		t.Errorf("the guard is %d hexes away", d)
	}
	// It ends with the ward, whatever the guard is doing.
	if err := f.w.RemoveUnit(ward.ID); err != nil {
		t.Fatal(err)
	}
	f.step()
	if f.kind(near) != world.NoOrder || f.kind(far) != world.NoOrder {
		t.Error("they guard nothing")
	}
}

// A guard whose enemy is lost near its ward stays where it is.
func TestGuardNearItsWardStays(t *testing.T) {
	t.Parallel()
	f := newField(t)
	guard, ward := f.add(f.france, "pikemen", f.hex(1, 0)), f.add(f.france, "pikemen", f.centre)
	enemy := f.add(f.england, "pikemen", f.hex(2, 0))
	f.m.SetStance(enemy, world.HoldStance)
	f.m.SetStance(ward, world.HoldStance)
	f.look()
	f.accept(f.m.GuardUnit(f.w, f.sight(), []world.Unit{guard}, ward))
	f.until("the guard goes after the enemy", func() bool { return f.m.find(guard.ID).enemy != 0 })
	f.put(enemy, f.hex(0, 14))
	f.step()
	if x := f.m.find(guard.ID); x.enemy != 0 || x.going() || x.kind != world.OrderGuard {
		t.Errorf("%+v", x)
	}
}

func TestGuardHex(t *testing.T) {
	t.Parallel()
	f := newField(t)
	u := f.add(f.france, "lancers", f.hex(-4, 0))
	f.accept(f.m.GuardHex(f.w, f.sight(), []world.Unit{u}, f.centre))
	f.until("it is there", func() bool { return f.at(u) == f.centre })
	enemy := f.add(f.england, "pikemen", f.hex(1, 0))
	f.m.SetStance(enemy, world.HoldStance)
	f.look()
	f.until("it is with the enemy", func() bool { return f.at(u) == f.at(enemy) })
	f.put(enemy, f.hex(2, 0)) // No longer next to the hex that it guards.
	f.until("it is back", func() bool { return f.at(u) == f.centre && f.stands(u) })
	f.run(1)
	if f.kind(u) != world.OrderGuard || f.at(u) != f.centre {
		t.Error("it no longer guards the hex")
	}
}

func TestStances(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		stance   world.Stance
		distance int
		engages  bool
	}{
		{"hold", world.HoldStance, 1, false},
		{"defensive, next to it", world.DefensiveStance, 1, true},
		{"defensive, further", world.DefensiveStance, 2, false},
		{"aggressive", world.AggressiveStance, 3, true},
		{"aggressive, too far", world.AggressiveStance, 4, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newField(t)
			u, enemy := f.add(f.france, "lancers", f.centre), f.add(f.england, "pikemen", f.hex(tt.distance, 0))
			f.m.SetStance(u, tt.stance)
			f.m.SetStance(enemy, world.HoldStance)
			f.look()
			f.run(6)
			if (f.at(u) == f.at(enemy)) != tt.engages {
				t.Fatalf("the unit is at %v, the enemy at %v", f.at(u), f.at(enemy))
			}
			if !tt.engages {
				if f.at(u) != f.centre {
					t.Error("it has moved")
				}
				return
			}
			f.put(enemy, f.hex(-7, 0)) // Out of reach of everything.
			f.until("it is back", func() bool { return f.at(u) == f.centre && f.stands(u) })
			if x := f.m.find(u.ID); x != nil && (x.stance != tt.stance || x.kind != world.NoOrder || x.away) {
				t.Errorf("%+v", x)
			}
		})
	}
}

// The stance counts at once, also for a unit that is after an enemy.
func TestHoldCallsBack(t *testing.T) {
	t.Parallel()
	f := newField(t)
	u, enemy := f.add(f.france, "pikemen", f.centre), f.add(f.england, "pikemen", f.hex(1, 0))
	f.m.SetStance(enemy, world.HoldStance)
	f.look()
	f.until("it is with the enemy", func() bool { return f.at(u) == f.at(enemy) })
	f.m.SetStance(f.unit(u.ID), world.HoldStance)
	f.until("it is back", func() bool { return f.at(u) == f.centre })
	f.run(2)
	if f.at(u) != f.centre {
		t.Error("it left its hex")
	}
	f.m.SetStance(f.unit(u.ID), world.DefensiveStance)
	if f.m.find(u.ID) != nil {
		t.Error("the usual stance is remembered")
	}
}

// The way to an enemy may turn out to be closed. A unit that went by itself then goes back.
func TestStrandedAfterAnEnemy(t *testing.T) {
	t.Parallel()
	f := newField(t)
	u, enemy := f.add(f.france, "pikemen", f.centre), f.add(f.england, "pikemen", f.hex(1, 0))
	f.m.SetStance(enemy, world.HoldStance)
	f.look()
	turn := f.m.turn(f.w, f.sight(), 5)
	for turn.tick = 0; f.m.find(u.ID) == nil; turn.tick++ {
		turn.look()
	}
	turn.stranded(f.m.find(u.ID), u)
	if x := f.m.find(u.ID); x.enemy != 0 || x.goal != f.centre || !x.going() {
		t.Errorf("%+v", x)
	}
	f.step()
}

// Units engage only what they can reach in a straight line, so nobody walks round a bay.
func TestNoEnemyAcrossWater(t *testing.T) {
	t.Parallel()
	f := newField(t)
	land := func(h world.Hex) bool { return !f.w.Tile(h).Terrain.IsSea() }
	var far world.Hex
	here := f.find(func(h world.Hex) bool {
		for _, n := range h.Range(2) {
			if land(h) && land(n) && n.Distance(h) == 2 && !land(h.Line(n)[1]) {
				far = n
				return true
			}
		}
		return false
	})
	u, enemy := f.add(f.france, "pikemen", here), f.add(f.england, "pikemen", far)
	f.m.SetStance(u, world.AggressiveStance)
	f.m.SetStance(enemy, world.HoldStance)
	f.look()
	f.run(1)
	if f.m.find(u.ID).enemy != 0 || f.at(u) != here {
		t.Error("it goes after an enemy on the other bank")
	}
}

// The nearest enemy is found on both sides of the seam of the map, and equals do not depend on the order.
func TestNearestEnemy(t *testing.T) {
	t.Parallel()
	f := newField(t)
	seam := f.find(func(h world.Hex) bool {
		return h.Col() == 0 && h.Row() > 10 && !slices.ContainsFunc(h.Range(3), func(n world.Hex) bool { return !f.w.Tile(n).Terrain.IsSea() })
	})
	ship := f.add(f.france, "galleys", seam)
	west, _ := world.HexAt(-2, seam.Row())
	east, _ := world.HexAt(3, seam.Row())
	turn := f.m.turn(f.w, f.sight(), 0)
	x := &march{stance: world.AggressiveStance}
	enemies := []world.Contact{{Number: 1, Owner: f.england, Hex: east}, {Number: 2, Owner: f.england, Hex: west}}
	if c, ok := turn.nearest(x, ship, enemies); !ok || c.Number != 2 {
		t.Errorf("nearest() = %+v", c)
	}
	if c, ok := turn.nearest(x, ship, enemies[:1]); !ok || c.Number != 1 {
		t.Errorf("nearest() = %+v", c)
	}
}

func (f *field) positions(units []world.Unit) map[world.Hex]int {
	count := map[world.Hex]int{}
	for _, u := range units {
		count[f.at(u)]++
	}
	return count
}

func (f *field) army(kind string, at world.Hex, size int) []world.Unit {
	units := make([]world.Unit, size)
	for i := range units {
		units[i] = f.add(f.france, kind, at)
	}
	return units
}

func TestGroupsSpread(t *testing.T) {
	t.Parallel()
	f := newField(t)
	limit := f.m.rules.stackLand
	units := f.army("lancers", f.hex(-4, 0), 3*limit+1)
	foreign := f.add(f.england, "pikemen", f.centre) // It takes no place, which would tell that it is there.
	f.peace = true
	f.accept(f.m.Move(f.w, f.sight(), units, f.centre, Manner{}))
	goals := map[world.Hex]int{}
	for _, u := range units {
		goals[f.m.find(u.ID).goal]++
	}
	f.until("all have arrived", func() bool { return len(f.m.marches) == 0 })
	count := f.positions(units)
	if !maps.Equal(count, goals) || count[f.centre] != limit || len(count) != 4 || f.at(foreign) != f.centre {
		t.Errorf("they stand at %v, and were sent to %v", count, goals)
	}
	for h, n := range count {
		if h.Distance(f.centre) > 1 || n > limit {
			t.Errorf("%d units at %v", n, h)
		}
	}
	// The same order again moves nobody to another hex. One more unit gets the next free place.
	f.accept(f.m.Move(f.w, f.sight(), units[:limit], f.at(units[0]), Manner{}))
	last := f.add(f.france, "lancers", f.hex(-1, 0))
	f.accept(f.m.Move(f.w, f.sight(), []world.Unit{last}, f.centre, Manner{}))
	f.until("the last has arrived", func() bool { return f.kind(last) == world.NoOrder })
	for h, n := range f.positions(append(units, last)) {
		if n > limit {
			t.Errorf("%d units at %v", n, h)
		}
	}
}

// Ships have a limit of their own, and keep to the water.
func TestFleetsSpread(t *testing.T) {
	t.Parallel()
	f := newField(t)
	_, sea := f.shore()
	fleet := f.army("galleys", sea, f.m.rules.stackSea+1)
	f.accept(f.m.Move(f.w, f.sight(), fleet, sea, Manner{}))
	f.until("all have arrived", func() bool { return len(f.m.marches) == 0 })
	if count := f.positions(fleet); count[sea] != f.m.rules.stackSea || len(count) != 2 {
		t.Errorf("they are at %v", count)
	}
}

// What comes to a hex that has filled up in the meantime goes on, and what is there stays.
func TestFullHexes(t *testing.T) {
	t.Parallel()
	f := newField(t)
	u := f.add(f.france, "lancers", f.hex(-3, 0))
	f.send(f.centre, u)
	f.step()
	recruits := f.army("pikemen", f.centre, f.m.rules.stackLand+2)
	f.until("it has arrived", func() bool { return f.kind(u) == world.NoOrder })
	if d := f.at(u).Distance(f.centre); d != 1 || f.positions(recruits)[f.centre] != len(recruits) {
		t.Errorf("it is %d hexes away", d)
	}
	// A unit may be stopped there. Recruits that are about to leave take no place, until they are halted.
	f.send(f.hex(5, 0), recruits...)
	f.send(f.centre, f.unit(u.ID))
	for _, r := range recruits {
		f.m.Halt(r.ID)
	}
	f.until("it is on the full hex", func() bool { return f.at(u) == f.centre })
	if f.kind(u) != world.OrderMove {
		t.Error("it does not go on")
	}
	f.m.Halt(u.ID)
	f.run(1)
	if f.at(u) != f.centre {
		t.Error("a stopped unit went on")
	}
}

// If there is no free hex, the ordered one is as good as any.
func TestNoRoom(t *testing.T) {
	t.Parallel()
	f := newField(t)
	f.m.rules.stackLand = 1
	units := f.army("pikemen", f.centre, 3)
	island := func(world.NationID) world.Knowledge {
		return func(h world.Hex) (world.Terrain, bool) { return world.Plains, h == f.centre }
	}
	turn := f.m.turn(f.w, Sight{Known: island}, 1)
	if goals := turn.deal(units, f.centre); !slices.Equal(goals, []world.Hex{f.centre, f.centre, f.centre}) {
		t.Errorf("deal() = %v", goals)
	}
	if !turn.full(nil, units[0]) || turn.moveOn(&march{}, units[0]) {
		t.Error("a unit goes on although there is nowhere to go")
	}
}

func TestFormations(t *testing.T) {
	t.Parallel()
	f := newField(t)
	limit := f.m.rules.stackLand
	start := f.hex(-6, 0)
	var units []world.Unit
	for _, kind := range []string{"catapults", "archers", "lancers", "pikemen"} {
		units = append(units, f.army(kind, start, limit)...)
	}
	f.accept(f.m.Move(f.w, f.sight(), units, f.centre, Manner{Together: true}))
	arrived := map[world.UnitID]kernel.Tick{}
	f.until("all have arrived", func() bool {
		for _, u := range units {
			if _, ok := arrived[u.ID]; !ok && f.kind(u) == world.NoOrder {
				arrived[u.ID] = f.tick
			}
		}
		return len(arrived) == len(units)
	})
	distance := map[string]int{} // The sum for each kind.
	for _, u := range units {
		distance[u.Type] += start.Distance(f.at(u))
	}
	if distance["pikemen"] < distance["lancers"] || distance["lancers"] < distance["archers"] || distance["archers"] < distance["catapults"] ||
		distance["pikemen"] == distance["catapults"] {
		t.Errorf("distances from the start: %v", distance)
	}
	// Lancers alone would be there in a third of the time of the catapults.
	first, last := slices.Min(slices.Collect(maps.Values(arrived))), slices.Max(slices.Collect(maps.Values(arrived)))
	if first*3 < last*2 {
		t.Errorf("the first arrived at %d and the last at %d", first, last)
	}
	// Loose units do not wait.
	fast, slow := f.unit(units[2*limit].ID), f.unit(units[0].ID)
	f.accept(f.m.Move(f.w, f.sight(), []world.Unit{fast, slow}, start, Manner{}))
	f.until("the fast one is there", func() bool { return f.at(fast) == start })
	if f.at(slow).Distance(start) < 3 {
		t.Error("they came together")
	}
}

// Every kind of order goes on after a restart exactly as without one.
func TestSavedOrdersCarryOn(t *testing.T) {
	t.Parallel()
	f := newField(t)
	units := f.army("lancers", f.centre, 6)
	enemy := f.add(f.england, "pikemen", f.hex(3, 1))
	f.look()
	f.attack(enemy, units[0])
	f.accept(f.m.Patrol(f.w, f.sight(), units[1:2], []world.Hex{f.hex(-2, 0), f.hex(-2, 3)}))
	f.accept(f.m.GuardHex(f.w, f.sight(), units[2:3], f.hex(0, 3)))
	f.accept(f.m.GuardUnit(f.w, f.sight(), units[3:4], units[1]))
	f.accept(f.m.Move(f.w, f.sight(), units[4:5], f.hex(5, 0), Manner{Attack: true, Together: true}))
	f.m.SetStance(units[5], world.AggressiveStance)
	f.run(2)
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
	restored, err := New(f.w)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.DecodeState(save(f.m), restored); err != nil {
		t.Fatal(err)
	}
	if err := restored.Validate(f.w, f.l); err != nil || !slices.Equal(save(restored), save(f.m)) {
		t.Fatalf("the restored orders differ: %v", err)
	}
	kinds := map[world.OrderKind]bool{}
	var orders []world.Order
	for o := range restored.Orders() {
		orders = append(orders, o)
		kinds[o.Kind] = true
	}
	if len(orders) < 6 || !kinds[world.OrderAttack] || !kinds[world.OrderPatrol] || !kinds[world.OrderGuard] ||
		!kinds[world.OrderAttackMove] || !kinds[world.NoOrder] || orders[0].Enemy == 0 || orders[3].Ward != units[1].ID ||
		orders[2].Goal != f.hex(0, 3) || len(orders[1].Points) != 3 || orders[5].Stance != world.AggressiveStance {
		t.Errorf("orders = %+v", orders)
	}
	for range restored.Orders() {
		break // Whoever reads them may stop.
	}
}

// Before version 4 each order was a simple move and its fields were only those of the way.
func TestReadsOrdersOfVersion3(t *testing.T) {
	t.Parallel()
	f := newField(t)
	u := f.add(f.france, "pikemen", f.centre)
	f.send(f.hex(3, 0), u)
	f.step()
	loop, err := kernel.NewLoop([]byte(someSeed), f.m)
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	old, err := New(f.w)
	if err != nil {
		t.Fatal(err)
	}
	// The order is at the end: the stance, the kind, the pace, the post in two varints, and 11 more empty values, and what version 6 added about a rout.
	size := 0
	sizer, err := kernel.NewLoop([]byte(someSeed), orderOnly{f.m.find(u.ID)})
	if err != nil {
		t.Fatal(err)
	}
	alone, err := kernel.EncodeState(sizer)
	if err != nil {
		t.Fatal(err)
	}
	none, err := kernel.NewLoop([]byte(someSeed), orderOnly{})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := kernel.EncodeState(none)
	if err != nil {
		t.Fatal(err)
	}
	size = len(alone) - len(empty)
	if _, err := kernel.DecodeOldState(3, data[:len(data)-size], old); err != nil {
		t.Fatal(err)
	}
	if err := old.Validate(f.w, f.l); err != nil {
		t.Fatal(err)
	}
	if got, want := old.find(u.ID), f.m.find(u.ID); got.kind != want.kind || got.post != want.post || got.stance != want.stance ||
		!slices.Equal(got.route, want.route) {
		t.Errorf("read %+v, want %+v", got, want)
	}
}

type orderOnly struct{ march *march }

func (o orderOnly) State(c *kernel.Coder) {
	if o.march != nil {
		codeOrder(c, o.march)
		codeRout(c, o.march)
	}
}

// Nations that see no enemy cost nothing, and nobody needs to say who is hostile.
func TestNoContacts(t *testing.T) {
	t.Parallel()
	f := newField(t)
	u := f.add(f.france, "pikemen", f.centre)
	f.send(f.hex(1, 0), u)
	f.tick++
	sight := Sight{Known: f.all, Hostile: func(_, _ world.NationID) bool { return true }}
	if err := f.m.Advance(f.w, sight, f.tick); err != nil || f.kind(u) != world.OrderMove {
		t.Errorf("Advance() = %v", err)
	}
}
