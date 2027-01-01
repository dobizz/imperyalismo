package military

import (
	"cmp"
	"fmt"
	"iter"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// arena is a game in which everybody sees everybody. Contacts are numbered by unit ID, or as labels says.
type arena struct {
	*field
	labels  map[world.UnitID]uint64
	hostile func(a, b world.NationID) bool
}

func newArena(t *testing.T) *arena {
	t.Helper()
	return &arena{newField(t), nil, func(_, _ world.NationID) bool { return true }}
}

func (a *arena) number(u world.UnitID) uint64 {
	if a.labels != nil {
		return a.labels[u]
	}
	return uint64(u)
}

func (a *arena) sight() Sight {
	targets := func(n world.NationID) iter.Seq2[world.UnitID, world.Contact] {
		return func(yield func(world.UnitID, world.Contact) bool) {
			for u := range a.w.Units() {
				if u.Owner != n && !yield(u.ID, world.Contact{Number: a.number(u.ID), Owner: u.Owner, Hex: u.Hex}) {
					return
				}
			}
		}
	}
	return Sight{
		Known: a.all, Hostile: a.hostile, Targets: targets,
		Contacts: func(n world.NationID) iter.Seq[world.Contact] {
			return func(yield func(world.Contact) bool) {
				for _, c := range targets(n) {
					if !yield(c) {
						return
					}
				}
			}
		},
	}
}

// seed gives the match other luck.
func (a *arena) seed(n int) {
	a.Helper()
	random, err := kernel.NewStream(fmt.Appendf(nil, "the seed of luck %d", n), ChanceStream)
	if err != nil {
		a.Fatal(err)
	}
	if err := a.m.SetChance(random); err != nil {
		a.Fatal(err)
	}
}

// round runs a round of combat without any movement.
func (a *arena) round() {
	a.Helper()
	a.tick += RoundTicks - a.tick%RoundTicks
	if err := a.m.Fight(a.w, a.sight(), a.tick); err != nil {
		a.Fatal(err)
	}
}

// step runs a tick of movement and combat.
func (a *arena) step() {
	a.Helper()
	a.tick++
	if err := a.m.Advance(a.w, a.sight(), a.tick); err != nil {
		a.Fatal(err)
	}
	if err := a.m.Fight(a.w, a.sight(), a.tick); err != nil {
		a.Fatal(err)
	}
	a.check()
}

// post adds a unit that holds its hex.
func (a *arena) post(owner world.NationID, kind string, at world.Hex) world.Unit {
	a.Helper()
	u := a.add(owner, kind, at)
	a.m.SetStance(u, world.HoldStance)
	return u
}

// left returns the strength that a unit has, which is 0 if it is gone.
func (a *arena) left(u world.Unit) kernel.Quantity {
	now, _ := a.w.Unit(u.ID)
	return now.Strength
}

func (a *arena) harmed(u world.Unit) bool { return a.left(u) < u.Strength }

func (a *arena) set(u world.Unit, strength, morale kernel.Quantity) world.Unit {
	a.Helper()
	if err := a.w.SetStrength(u.ID, strength); err != nil {
		a.Fatal(err)
	}
	if err := a.w.SetMorale(u.ID, morale); err != nil {
		a.Fatal(err)
	}
	return a.unit(u.ID)
}

// stands reports whether a unit is still there and has not routed.
func (a *arena) stands(u world.Unit) bool { return a.left(u) > 0 && a.m.Obeys(u.ID) }

// duel lets two units fight until one is gone or routs, and returns how many rounds that took.
func (a *arena) duel(first, second world.Unit) (rounds int) {
	a.Helper()
	for a.stands(first) && a.stands(second) {
		if rounds++; rounds > 2000 {
			a.Fatalf("%s and %s fight for ever", first.Type, second.Type)
		}
		a.round()
	}
	return rounds
}

// clear removes every unit.
func (a *arena) clear() {
	a.Helper()
	for u := range a.w.Units() {
		a.m.forget(u.ID)
		if err := a.w.RemoveUnit(u.ID); err != nil {
			a.Fatal(err)
		}
	}
}

// pair returns two neighbouring hexes of the same terrain.
func (a *arena) pair(terrain world.Terrain) (world.Hex, world.Hex) {
	a.Helper()
	is := func(h world.Hex) bool { return a.w.Tile(h).Terrain == terrain }
	h := a.find(func(h world.Hex) bool { return is(h) && is(h.Neighbours()[0]) })
	return h, h.Neighbours()[0]
}

// classes has one unit of every class.
var classes = []string{"pikemen", "archers", "lancers", "catapults", "galleys", "merchant_ships"}

// What a fresh unit of 10 strength does to another that stands on open ground, without luck. The rows strike and the
// columns are hit, in the order of classes.
func TestMatchups(t *testing.T) {
	t.Parallel()
	want := [][]kernel.Quantity{
		{60, 60, 90, 45, 0, 0},
		{90, 60, 45, 60, 0, 0},
		{45, 90, 60, 90, 0, 0},
		{90, 60, 45, 60, 0, 0},
		{0, 0, 0, 0, 60, 120},
		{0, 0, 0, 0, 0, 0},
	}
	r, err := newRules(newLab(t).w)
	if err != nil {
		t.Fatal(err)
	}
	for i, striker := range classes {
		for j, target := range classes {
			from, _ := r.find(striker)
			at, _ := r.find(target)
			got := kernel.Quantity(0)
			if matchup := r.units[from].against[at]; matchup > 0 {
				fresh := world.Unit{Strength: 10_000, FullStrength: 10_000, Morale: world.FullMorale}
				got = r.combat.hit(fresh, matchup, 100, 100, 100)
			}
			if got != want[i][j] {
				t.Errorf("%s hit %s for %d, want %d", striker, target, got, want[i][j])
			}
		}
	}
}

// Whole fights between every pair of classes that fight: first as they are in 1500, then as if all had a strength of
// 10. A round is a second.
func TestGoldenFights(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	land, next := a.pair(world.Plains)
	sea, off := a.pair(world.Ocean)
	var got []string
	for _, equal := range []bool{false, true} {
		for i, first := range classes {
			for _, second := range classes[i:] {
				x, y := land, next
				if a.m.rules.movers[first].naval {
					x, y = sea, off
				}
				if a.m.rules.movers[second].naval != a.m.rules.movers[first].naval || first == "merchant_ships" {
					continue
				}
				a.clear()
				a.seed(1)
				a.tick = 0
				one, other := a.post(a.france, first, x), a.post(a.england, second, y)
				if equal {
					for _, u := range []world.Unit{one, other} {
						if err := a.w.SetFullStrength(u.ID, 10_000); err != nil {
							t.Fatal(err)
						}
					}
				}
				rounds := a.duel(one, other)
				got = append(got, fmt.Sprintf("%s %s: %d s, %d %d", first, second, rounds, a.left(one), a.left(other)))
			}
		}
	}
	if !slices.Equal(got, goldenFights) {
		t.Error("the fights went differently. If that is meant, this is the new table:")
		for _, line := range got {
			t.Errorf("\t%q,", line)
		}
	}
}

var goldenFights = []string{
	"pikemen pikemen: 167 s, 3880 4092",
	"pikemen archers: 143 s, 3867 2984",
	"pikemen lancers: 139 s, 3768 7535",
	"pikemen catapults: 65 s, 3531 10170",
	"archers archers: 169 s, 3079 3251",
	"archers lancers: 40 s, 2673 14095",
	"archers catapults: 83 s, 2835 9555",
	"lancers lancers: 168 s, 5760 6067",
	"lancers catapults: 65 s, 12707 4240",
	"catapults catapults: 169 s, 4601 4845",
	"galleys galleys: 166 s, 4257 3895",
	"galleys merchant_ships: 33 s, 10000 0",

	"pikemen pikemen: 167 s, 3880 4092",
	"pikemen archers: 92 s, 3594 6676",
	"pikemen lancers: 89 s, 7495 3581",
	"pikemen catapults: 85 s, 3567 7670",
	"archers archers: 167 s, 3880 4092",
	"archers lancers: 85 s, 3567 7670",
	"archers catapults: 167 s, 3880 4092",
	"lancers lancers: 167 s, 3880 4092",
	"lancers catapults: 89 s, 7495 3581",
	"catapults catapults: 167 s, 3880 4092",
	"galleys galleys: 166 s, 4257 3895",
	"galleys merchant_ships: 83 s, 10000 0",
}

// This is the check of task P5-04. It takes 1,000 fights in which nothing but luck differs, then with the units added
// in the other order, and then with the nations changed round.
func TestEvenFights(t *testing.T) {
	t.Parallel()
	const fights = 1000
	for _, tt := range []struct {
		name                  string
		otherFirst, exchanged bool
	}{{"as they are", false, false}, {"other unit first", true, false}, {"other nation first", false, true}, {"both", true, true}} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			a := newArena(t)
			west, east := a.pair(world.Plains)
			one, two := a.france, a.england
			if tt.exchanged {
				one, two = two, one
			}
			wins, losses, rounds, shortest, longest := 0, 0, 0, 1<<30, 0
			for n := range fights {
				a.clear()
				a.seed(n)
				var first, second world.Unit
				if tt.otherFirst {
					second = a.post(two, "pikemen", east)
				}
				first = a.post(one, "pikemen", west)
				if !tt.otherFirst {
					second = a.post(two, "pikemen", east)
				}
				took := a.duel(first, second)
				rounds, shortest, longest = rounds+took, min(shortest, took), max(longest, took)
				switch {
				case a.stands(first):
					wins++
				case a.stands(second):
					losses++
				}
			}
			t.Logf("won %d, lost %d, both gone %d; %d s on average, from %d to %d",
				wins, losses, fights-wins-losses, rounds/fights, shortest, longest)
			// A fight in which both are gone or rout in the same round counts as half a win for each.
			share := 2*wins + fights - wins - losses
			if wins+losses < fights*95/100 || share*100 < 47*2*fights || share*100 > 53*2*fights {
				t.Errorf("won %d and lost %d of %d fights", wins, losses, fights)
			}
			if shortest < 120 || longest > 240 {
				t.Errorf("they took %d to %d seconds, want 2 to 4 minutes", shortest, longest)
			}
		})
	}
}

// Without war nobody is harmed, not even by an order to attack. Combat takes place every fifth tick.
func TestOnlyHostileUnitsFight(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	x, y := a.pair(world.Plains)
	ours, theirs := a.add(a.france, "pikemen", x), a.add(a.england, "pikemen", y)
	hostile := a.hostile
	for name, peace := range map[string]func(world.NationID, world.NationID) bool{
		"nobody says who is": nil, "nobody is": func(_, _ world.NationID) bool { return false },
	} {
		a.hostile = peace
		contact := world.Contact{Number: uint64(theirs.ID), Owner: a.england, Hex: y}
		a.accept(a.m.Attack(a.w, a.sight(), []world.Unit{ours}, contact))
		for range 400 {
			a.step()
		}
		if a.harmed(ours) || a.harmed(theirs) || a.at(ours) != y {
			t.Errorf("%s hostile: %+v and %+v", name, a.unit(ours.ID), a.unit(theirs.ID))
		}
	}
	a.hostile = hostile
	for a.tick%RoundTicks != 0 {
		a.tick++
	}
	for tick := range kernel.Tick(RoundTicks) {
		before := a.left(theirs)
		if err := a.m.Fight(a.w, a.sight(), a.tick+tick); err != nil {
			t.Fatal(err)
		}
		if fought := a.left(theirs) < before; fought != (tick == 0) {
			t.Errorf("tick %d: fought %t", a.tick+tick, fought)
		}
	}
	// Nobody fights what the nation does not see.
	before := a.left(theirs)
	sight := a.sight()
	sight.Targets = nil
	if err := a.m.Fight(a.w, sight, a.tick); err != nil || a.left(theirs) != before {
		t.Errorf("fought without a target: %v", err)
	}
	// Hostility has a direction.
	ours, theirs = a.unit(ours.ID), a.unit(theirs.ID)
	a.hostile = func(n, _ world.NationID) bool { return n == a.france }
	a.round()
	if a.harmed(ours) || !a.harmed(theirs) {
		t.Error("the wrong side struck")
	}
}

func TestWhoStrikes(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	plain, near := a.pair(world.Plains)
	sea, off := a.pair(world.Ocean)
	shore, water := a.shore()
	away := plain.Range(2)[0]
	for _, tt := range []struct {
		name           string
		kind, other    string
		at, there      world.Hex
		change         func(world.Unit)
		strikes, taken bool // Whether the first unit strikes, and whether it is hit.
	}{
		{"same hex", "pikemen", "pikemen", plain, plain, nil, true, true},
		{"next hex", "pikemen", "pikemen", plain, near, nil, true, true},
		{"two hexes away", "pikemen", "pikemen", plain, away, nil, false, false},
		{"on a move", "pikemen", "pikemen", plain, near, func(u world.Unit) { a.send(away, u) }, false, true},
		{"on an attack-move", "pikemen", "pikemen", plain, near, func(u world.Unit) {
			a.accept(a.m.Move(a.w, a.sight(), []world.Unit{u}, away, Manner{Attack: true}))
		}, true, true},
		{"on a patrol", "pikemen", "pikemen", plain, near, func(u world.Unit) {
			a.accept(a.m.Patrol(a.w, a.sight(), []world.Unit{u}, []world.Hex{away}))
		}, true, true},
		{"holding", "pikemen", "pikemen", plain, near, func(u world.Unit) { a.m.SetStance(u, world.HoldStance) }, true, true},
		{"ships", "galleys", "galleys", sea, off, nil, true, true},
		{"merchant ship", "merchant_ships", "galleys", sea, off, nil, false, true},
		{"two merchant ships", "merchant_ships", "merchant_ships", sea, off, nil, false, false},
		{"land and sea", "archers", "galleys", shore, water, nil, false, false},
	} {
		a.clear()
		first, second := a.add(a.france, tt.kind, tt.at), a.add(a.england, tt.other, tt.there)
		if tt.change != nil {
			tt.change(first)
		}
		a.round()
		if a.harmed(second) != tt.strikes || a.harmed(first) != tt.taken || a.at(first) != tt.at {
			t.Errorf("%s: strikes %t and is hit %t, want %t and %t", tt.name, a.harmed(second), a.harmed(first), tt.strikes, tt.taken)
		}
	}
}

// Holding units never leave their hex, whoever strikes them.
func TestHoldStrikesFromItsHex(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	x, y := a.pair(world.Plains)
	ours, theirs := a.post(a.france, "pikemen", x), a.post(a.england, "pikemen", y)
	for range 300 {
		a.step()
	}
	if a.at(ours) != x || a.at(theirs) != y || !a.harmed(ours) || !a.harmed(theirs) {
		t.Errorf("%+v and %+v", a.unit(ours.ID), a.unit(theirs.ID))
	}
}

func TestChoiceOfTarget(t *testing.T) {
	t.Parallel()
	centre, err := world.HexAt(100, 50)
	if err != nil {
		t.Fatal(err)
	}
	next := centre.Neighbours() // East first, then north-east.
	at := func(h world.Hex, kind int, strength kernel.Quantity, number uint64) foe {
		return foe{&world.Unit{Hex: h, Strength: strength, FullStrength: 1000}, index(h), number, kind}
	}
	against := []int64{100, 150, 0}
	for _, tt := range []struct {
		name  string
		enemy uint64
		near  []foe
		want  uint64 // 0 for none.
	}{
		{"nobody", 0, nil, 0},
		{"one that it cannot harm", 1, []foe{at(centre, 2, 1000, 1)}, 0},
		{"the best matchup", 0, []foe{at(centre, 0, 100, 1), at(next[0], 1, 1000, 2)}, 2},
		{"its enemy", 1, []foe{at(next[0], 1, 1000, 2), at(next[1], 0, 1000, 1)}, 1},
		{"its enemy is out of reach", 9, []foe{at(next[0], 0, 1000, 1), at(next[1], 1, 1000, 2)}, 2},
		{"the weakest", 0, []foe{at(centre, 0, 1000, 1), at(next[0], 0, 700, 2)}, 2},
		{"only quarters show", 0, []foe{at(next[0], 0, 760, 1), at(centre, 0, 1000, 2)}, 2},
		{"the nearest", 0, []foe{at(next[0], 0, 1000, 1), at(centre, 0, 1000, 2)}, 2},
		{"the one furthest north", 0, []foe{at(next[0], 0, 1000, 1), at(next[1], 0, 1000, 2)}, 2},
		{"the one seen first", 0, []foe{at(next[0], 0, 1000, 5), at(next[0], 0, 1000, 4)}, 4},
	} {
		for range 2 {
			if best, matchup := choose(centre, tt.enemy, against, tt.near); best.number != tt.want || (matchup > 0) != (tt.want != 0) {
				t.Errorf("%s: chose %d with matchup %d, want %d", tt.name, best.number, matchup, tt.want)
			}
			slices.Reverse(tt.near)
		}
	}
}

// Rough ground helps whoever stands on it, but nobody who is on the way or goes after somebody.
func TestCover(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	loss := func(terrain world.Terrain, order func(u, enemy world.Unit)) kernel.Quantity {
		a.clear()
		a.tick = 0
		x, _ := a.pair(terrain)
		// Both on one hex, so that the terrain does not change the luck of any other.
		ours, theirs := a.add(a.france, "pikemen", x), a.post(a.england, "pikemen", x)
		if order != nil {
			order(ours, theirs)
		}
		a.round()
		return ours.Strength - a.left(ours)
	}
	march := func(u, _ world.Unit) { a.send(u.Hex.Neighbours()[0], u) }
	chase := func(u, enemy world.Unit) {
		a.accept(a.m.Attack(a.w, a.sight(), []world.Unit{u}, world.Contact{Number: uint64(enemy.ID), Owner: enemy.Owner, Hex: enemy.Hex}))
		a.m.find(u.ID).halt() // It is there.
	}
	standing, marching, chasing := loss(world.Hills, nil), loss(world.Hills, march), loss(world.Hills, chase)
	if chasing != marching || standing != marching*75/100 {
		t.Errorf("on hills one loses %d standing, %d on the way and %d after an enemy", standing, marching, chasing)
	}
	if standing, marching := loss(world.Plains, nil), loss(world.Plains, march); standing != marching {
		t.Errorf("on plains one loses %d standing and %d on the way", standing, marching)
	}
}

// Worn and discouraged units deal less, but never nothing.
func TestStrengthAndMoraleCount(t *testing.T) {
	t.Parallel()
	r := &newLab(t).m.rules.combat
	hit := func(strength, morale kernel.Quantity) kernel.Quantity {
		return r.hit(world.Unit{Strength: strength, FullStrength: 10_000, Morale: morale}, 100, 100, 100, 100)
	}
	for _, tt := range []struct{ strength, morale, want kernel.Quantity }{
		{10_000, 1000, 60}, {5000, 1000, 45}, {1, 1000, 30}, {10_000, 500, 45}, {10_000, 0, 30}, {1, 0, 15},
	} {
		if got := hit(tt.strength, tt.morale); got != tt.want {
			t.Errorf("strength %d and morale %d deal %d, want %d", tt.strength, tt.morale, got, tt.want)
		}
	}
	if got := r.hit(world.Unit{Strength: 1, FullStrength: 1}, 1, 1, 100, 1); got != 1 {
		t.Errorf("the weakest strike deals %d, want 1", got)
	}
	strongest := world.Unit{Strength: world.MaxStrength, FullStrength: world.MaxStrength, Morale: world.FullMorale}
	wild := *r
	wild.rate = maxDamage
	if got := wild.hit(strongest, maxMatchup, 100, 100, 199); got != 19_900_000 {
		t.Errorf("the strongest strike deals %d", got)
	}
	u := world.Unit{Strength: 10_000, FullStrength: 10_000, Morale: 1000}
	for lost, want := range map[kernel.Quantity]kernel.Quantity{0: 1000, 1: 999, 1000: 850, 6000: 100, 9000: 0} {
		if got := r.demoralized(u, lost); got != want {
			t.Errorf("morale after losing %d is %d, want %d", lost, got, want)
		}
	}
}

// A unit without strength is gone at once, and everything that refers to it copes.
func TestFallenUnits(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	x, y := a.pair(world.Plains)
	ward := a.set(a.post(a.england, "pikemen", y), 1, 0)
	guard := a.add(a.england, "pikemen", y)
	a.accept(a.m.GuardUnit(a.w, a.sight(), []world.Unit{guard}, ward))
	hunter := a.add(a.france, "lancers", x)
	a.accept(a.m.Attack(a.w, a.sight(), []world.Unit{hunter}, world.Contact{Number: uint64(ward.ID), Owner: a.england, Hex: y}))
	for a.tick < RoundTicks {
		a.step()
	}
	if _, ok := a.w.Unit(ward.ID); ok || a.m.find(ward.ID) != nil {
		t.Fatal("the unit is still there")
	}
	a.step()
	if a.kind(guard) != world.NoOrder {
		t.Errorf("the guard has the order %d", a.kind(guard))
	}
	if x := a.m.find(hunter.ID); x != nil && x.enemy == uint64(ward.ID) {
		t.Error("the hunter still goes after it")
	}
	for range 300 {
		a.step()
	}
	// Two units can bring each other down in one round.
	a.clear()
	one, other := a.set(a.post(a.france, "pikemen", x), 1, 0), a.set(a.post(a.england, "pikemen", y), 1, 0)
	if a.duel(one, other) != 1 || a.left(one) != 0 || a.left(other) != 0 {
		t.Error("one of them survived")
	}
	// A target may be gone before the round begins.
	a.clear()
	a.post(a.france, "pikemen", x)
	gone := a.post(a.england, "pikemen", y)
	sight := a.sight()
	targets := sight.Targets
	sight.Targets = func(n world.NationID) iter.Seq2[world.UnitID, world.Contact] {
		return func(yield func(world.UnitID, world.Contact) bool) {
			if n == a.france {
				yield(gone.ID, world.Contact{Number: 1, Owner: a.england, Hex: y})
				return
			}
			targets(n)(yield)
		}
	}
	a.m.forget(gone.ID)
	if err := a.w.RemoveUnit(gone.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.m.Fight(a.w, sight, 5); err != nil {
		t.Error(err)
	}
}

type outcome struct {
	owner            world.NationID
	kind             string
	at               int
	strength, morale kernel.Quantity
}

func (a *arena) outcomes(within ...world.Hex) (list []outcome) {
	for u := range a.w.Units() {
		if slices.Contains(within, u.Hex) {
			list = append(list, outcome{u.Owner, u.Type, index(u.Hex), u.Strength, u.Morale})
		}
	}
	slices.SortFunc(list, func(a, b outcome) int {
		return cmp.Or(cmp.Compare(a.owner, b.owner), cmp.Compare(a.at, b.at), cmp.Compare(a.kind, b.kind),
			cmp.Compare(a.strength, b.strength), cmp.Compare(a.morale, b.morale))
	})
	return list
}

// A battle goes the same way whatever the order in which the units were made, and whatever else happens elsewhere.
func TestOrderDoesNotMatter(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	x, y := a.pair(world.Plains)
	type fighter struct {
		owner    world.NationID
		kind     string
		at       world.Hex
		strength kernel.Quantity
	}
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // A repeatable test.
	var armies []fighter
	for range 20 {
		f := fighter{a.france, []string{"pikemen", "archers", "lancers"}[random.IntN(3)], x, 1000 + kernel.Quantity(random.Int64N(7000))}
		if random.IntN(2) == 0 {
			f.owner, f.at = a.england, y
		}
		armies = append(armies, f)
	}
	battle := func(order []int, elsewhere bool) []outcome {
		a.clear()
		a.tick, a.labels = 0, map[world.UnitID]uint64{}
		if elsewhere {
			for range 5 {
				a.labels[a.post(a.france, "pikemen", a.centre).ID] = 1000
				a.labels[a.post(a.england, "pikemen", a.hex(1, 0)).ID] = 1000
			}
		}
		for _, i := range order {
			f := armies[i]
			u := a.set(a.post(f.owner, f.kind, f.at), f.strength, world.FullMorale)
			a.labels[u.ID] = uint64(i + 1) //nolint:gosec // Few.
		}
		for range 30 {
			a.round()
		}
		return a.outcomes(x, y)
	}
	order := random.Perm(len(armies))
	want := battle(order, false)
	if len(want) == len(armies) || len(want) == 0 {
		t.Fatalf("%d units are left, so this proves little", len(want))
	}
	for range 5 {
		if got := battle(random.Perm(len(armies)), false); !slices.Equal(got, want) {
			t.Fatalf("another order gives %v, want %v", got, want)
		}
	}
	if got := battle(order, true); !slices.Equal(got, want) {
		t.Errorf("with a fight elsewhere it ends with %v, want %v", got, want)
	}
	a.seed(1)
	if got := battle(order, false); slices.Equal(got, want) {
		t.Error("luck changes nothing")
	}
}

// A technology makes the units stronger that are made after it is learned.
func TestTechnologyChangesStrength(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, _ := g.home("ming_china")
	at := g.inland(1)
	raise := func(kind string) world.Unit {
		id, err := g.m.AddUnit(g.w, nation, kind, at)
		if err != nil {
			t.Fatal(err)
		}
		return g.unit(id)
	}
	var tech content.TechRef
	percent := int64(0)
	for key, x := range realContent().Techs.All() {
		for _, e := range x.Effects {
			if e.Stat == content.StatStrength && e.Class == content.ClassInfantry {
				tech, percent = content.TechRef(key), e.Percent
			}
		}
	}
	before := raise("pikemen")
	g.learn(nation, tech)
	after := raise("pikemen")
	want := before.Strength * kernel.Quantity(100+percent) / 100
	if percent == 0 || after.Strength != want || after.FullStrength != want || g.unit(before.ID) != before {
		t.Errorf("a unit has %d, and %d with %s", before.Strength, after.Strength, tech)
	}
	if err := g.w.SetStrength(after.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := g.m.Refresh(g.w); err != nil {
		t.Fatal(err)
	}
	if g.unit(before.ID).Strength != want || g.unit(after.ID).Strength != want {
		t.Error("the units of an old match are not as strong as new ones")
	}
	if _, err := g.m.AddUnit(g.w, nation, "dragon", at); err == nil {
		t.Error("a unit of no type was added")
	}
}

func TestSecretOfLuck(t *testing.T) {
	t.Parallel()
	m := newLab(t).m
	if m.HasChance() {
		t.Error("luck comes from nowhere")
	}
	if err := m.SetChance(new(kernel.Stream)); err == nil || m.HasChance() {
		t.Error("a stream without a seed was accepted")
	}
	if m.SetChanceFrom(kernel.Hash{1}); !m.HasChance() {
		t.Error("no luck from a hash")
	}
}

// Fleets fight by the numbers in content/balance/military.yaml, as "Navy" in docs/design/gameplay.md says: an even
// duel of warships takes a few minutes, the better ship wins quickly, a merchant ship soon sinks and does not strike
// back, and ships and armies cannot harm each other.
func TestNavalPace(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	sea, next := a.pair(world.Ocean)
	land, shore := a.pair(world.Plains)
	a.seed(1)
	for _, tt := range []struct {
		first, second     string
		least, most       int // Rounds, which are seconds.
		firstWins, sunken bool
	}{
		{"galleys", "galleys", 150, 200, false, false},
		{"frigates", "frigates", 150, 200, false, false},
		{"galleons", "galleys", 25, 60, true, false},
		{"ships_of_the_line", "galleys", 20, 40, true, false},
		{"galleys", "merchant_ships", 25, 45, true, true},
	} {
		a.clear()
		first, second := a.post(a.france, tt.first, sea), a.post(a.england, tt.second, next)
		rounds := 0
		for a.left(first) > 0 && a.left(second) > 0 && a.m.Obeys(first.ID) && a.m.Obeys(second.ID) && rounds < 1000 {
			a.round()
			rounds++
		}
		t.Logf("%s and %s: %d rounds", tt.first, tt.second, rounds)
		if rounds < tt.least || rounds > tt.most {
			t.Errorf("%s and %s fight %d rounds", tt.first, tt.second, rounds)
		}
		if tt.firstWins && a.left(first) == 0 || tt.sunken && a.left(second) > 0 {
			t.Errorf("%s and %s: %d and %d left", tt.first, tt.second, a.left(first), a.left(second))
		}
		if tt.second == "merchant_ships" && a.left(first) != first.Strength {
			t.Error("a merchant ship strikes")
		}
	}
	a.clear()
	army, ship := a.post(a.france, "catapults", land), a.post(a.england, "galleys", shore)
	a.round()
	if a.left(army) != army.Strength || a.left(ship) != ship.Strength {
		t.Error("ships and armies harm each other")
	}
}

// Whoever struck a unit in the round in which it fell brought it down, if the owner of the unit saw what struck.
func TestFelled(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	venice, _ := a.home("venice")
	hexes := a.line[4:]
	victim := a.post(a.france, "pikemen", hexes[1])
	a.set(victim, 1, world.FullMorale)
	a.post(a.england, "musketeers", hexes[0])
	a.post(a.england, "musketeers", hexes[0])
	a.post(venice, "musketeers", hexes[2])
	sight := a.sight()
	all := sight.Targets
	sight.Targets = func(n world.NationID) iter.Seq2[world.UnitID, world.Contact] {
		return func(yield func(world.UnitID, world.Contact) bool) {
			for id, c := range all(n) {
				if (n != a.france || c.Owner != venice) && !yield(id, c) { // The victim does not see the third nation.
					return
				}
			}
		}
	}
	if err := a.m.Fight(a.w, sight, RoundTicks); err != nil {
		t.Fatal(err)
	}
	want := []Felled{{victim.ID, "pikemen", a.france, a.england}}
	if got := a.m.TakeFelled(); !slices.Equal(got, want) {
		t.Errorf("felled %v, want %v", got, want)
	}
	if len(a.m.TakeFelled()) != 0 {
		t.Error("told twice")
	}
}

// A round says once who struck whom, as the units stood before it, and without the forts. What fell is told with its reason.
func TestStrikesOfARound(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	_, id := a.home("france")
	town := a.town(id)
	first, second := a.post(a.england, "musketeers", town), a.post(a.england, "musketeers", town)
	victim := a.set(a.post(a.france, "pikemen", town), 1, world.FullMorale)
	sight := a.sight()
	sight.Fortified = func(p world.ProvinceID) bool { return p == id }
	sight.Owner = func(world.NationID, world.ProvinceID) (world.NationID, bool) { return a.france, true }
	sight.Occupier = func(world.NationID, world.ProvinceID) world.NationID { return 0 }
	if err := a.m.Fight(a.w, sight, RoundTicks); err != nil {
		t.Fatal(err)
	}
	got := a.m.TakeStrikes()
	if len(got) != 3 || got[0].Unit != first.ID || got[1] != (Strike{second.ID, victim.ID}) || got[0].Target != victim.ID || got[2].Unit != victim.ID {
		t.Errorf("the strikes are %v", got)
	}
	if want := []Ended{{victim.ID, Fell}}; !slices.Equal(a.m.TakeEnded(), want) {
		t.Errorf("want %v", want)
	}
	if len(a.m.TakeStrikes())+len(a.m.TakeEnded()) != 0 {
		t.Error("told twice")
	}
}

// A fort counts for whoever holds its town, if the owner of the unit knows who that is.
func TestFelledByFort(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		occupier, owner string // As the owner of the unit knows them.
		want            int
	}{
		"the owner holds it": {"", "france", 1}, "the occupier holds it": {"france", "venice", 1},
		"another held it when it was last seen": {"", "venice", 0}, "nothing is known": {"", "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newArena(t)
			_, id := a.home("france")
			victim := a.post(a.england, "pikemen", a.town(id))
			a.set(victim, 1, world.FullMorale)
			sight := a.sight()
			sight.Fortified = func(p world.ProvinceID) bool { return p == id }
			if tt.owner != "" {
				nation := func(key string) (n world.NationID) {
					if key != "" {
						n, _ = a.home(key)
					}
					return n
				}
				sight.Occupier = func(world.NationID, world.ProvinceID) world.NationID { return nation(tt.occupier) }
				sight.Owner = func(world.NationID, world.ProvinceID) (world.NationID, bool) { return nation(tt.owner), true }
			}
			if err := a.m.Fight(a.w, sight, RoundTicks); err != nil {
				t.Fatal(err)
			}
			if _, alive := a.w.Unit(victim.ID); alive || len(a.m.TakeFelled()) != tt.want {
				t.Errorf("alive %t, want %d felled", alive, tt.want)
			}
		})
	}
}
