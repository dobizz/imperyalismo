package military

import (
	"errors"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func TestCheapestInfantry(t *testing.T) {
	g := newLab(t)
	kind := g.m.CheapestInfantry()
	best, ok := g.w.Content().Units.Get(kind)
	if !ok || best.Class != content.ClassInfantry || len(best.Requires) != 0 {
		t.Fatalf("%q is %+v", kind, best)
	}
	for key, u := range g.w.Content().Units.All() {
		if u.Class == content.ClassInfantry && len(u.Requires) == 0 && u.Cost.Money < best.Cost.Money {
			t.Errorf("%s is cheaper than %s", key, kind)
		}
	}
	if got := (&Military{rules: &rules{}}).CheapestInfantry(); got != "" {
		t.Errorf("without units it is %q", got)
	}
}

func TestDismissAndBesieged(t *testing.T) {
	g := newWar(t)
	g.at(g.armies[0], "pikemen", g.plain, 0)
	g.at(g.armies[0], "pikemen", g.plain, 1)
	g.at(g.armies[1], "pikemen", g.capital, 6)
	g.tickSieges(5)
	if !g.m.Besieged(g.plain) || g.m.Besieged(g.walled) {
		t.Error("the wrong towns are besieged")
	}
	if err := g.m.Dismiss(g.w, g.armies[0]); err != nil {
		t.Fatal(err)
	}
	for u := range g.w.Units() {
		if u.Owner == g.armies[0] {
			t.Errorf("unit %d is left", u.ID)
		}
	}
	g.tickSieges(1)
	if len(g.unitsOf(g.armies[1])) != 1 {
		t.Error("the units of others are gone too")
	}
}

func (g *war) unitsOf(owner world.NationID) (list []world.UnitID) {
	for u := range g.w.Units() {
		if u.Owner == owner {
			list = append(list, u.ID)
		}
	}
	return list
}

// Nation 0 of the armies ends and nation 1 gets its units, one of them routed and one aboard a ship.
func TestInheritUnits(t *testing.T) {
	g := newWar(t)
	gone, heir, third := g.armies[0], g.armies[1], g.armies[2]
	besieger := g.at(gone, "pikemen", g.plain, 0)
	broken := g.at(gone, "pikemen", g.plain, 1)
	hunter := g.at(heir, "pikemen", g.walled, 0)
	other := g.at(third, "pikemen", g.walled, 1)
	guard := g.at(third, "pikemen", g.capital, 2)
	g.tickSieges(5)
	if !g.m.Besieged(g.plain) {
		t.Fatal("no siege")
	}
	if err := g.w.SetMorale(broken.ID, 0); err != nil {
		t.Fatal(err)
	}
	g.m.obtain(besieger).kind = world.OrderMove
	for _, u := range []world.Unit{hunter, other} {
		x := g.m.obtain(u)
		x.kind, x.enemy, x.enemyOwner = world.OrderAttack, 7, gone
	}
	x := g.m.obtain(guard)
	x.kind, x.enemy, x.enemyOwner = world.OrderAttack, 8, heir
	if err := g.m.Inherit(g.w, gone, heir); err != nil {
		t.Fatal(err)
	}
	if len(g.unitsOf(gone)) != 0 || len(g.unitsOf(heir)) != 3 || g.m.Besieged(g.plain) {
		t.Error("the units or the siege are left")
	}
	if g.m.find(besieger.ID) != nil || g.m.find(hunter.ID) != nil {
		t.Error("an order is left")
	}
	if x := g.m.find(broken.ID); x == nil || !x.routed || x.owner != heir {
		t.Errorf("the broken unit has %+v", x)
	}
	for _, u := range []world.Unit{other, guard} {
		if x := g.m.find(u.ID); x == nil || x.enemyOwner != heir {
			t.Errorf("unit %d has %+v", u.ID, x)
		}
	}
	if err := g.m.validateMarches(g.w); err != nil {
		t.Error(err)
	}
	if err := g.m.Inherit(g.w, heir, 99); !errors.Is(err, world.ErrNoNation) {
		t.Errorf("to nobody: %v", err)
	}
}
