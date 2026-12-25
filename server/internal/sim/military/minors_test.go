package military

import (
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
