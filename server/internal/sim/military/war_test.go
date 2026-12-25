package military

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Peace ends the sieges and the orders to attack between the two nations, and nothing of others.
func TestEndHostilities(t *testing.T) {
	t.Parallel()
	g := newWar(t)
	army, third := g.armies[0], g.armies[1]
	owner, other := g.owner(g.plain), g.owner(g.walled)
	g.at(army, "lancers", g.plain, 0)
	g.at(third, "lancers", g.walled, 0)
	g.tickSieges(1)
	g.m.EndHostilities(g.w, owner, army) // In either order.
	if _, ok := g.siege(g.plain, army); ok {
		t.Error("the siege goes on")
	}
	if _, ok := g.siege(g.walled, third); !ok {
		t.Error("another siege ended")
	}
	// The siege of an occupied town is against the occupier, not the owner.
	g.occupy(g.walled, army)
	g.tickSieges(1)
	g.m.EndHostilities(g.w, third, other)
	if _, ok := g.siege(g.walled, third); !ok {
		t.Error("the siege of the occupier ended with peace with the owner")
	}
	g.m.EndHostilities(g.w, third, army)
	if _, ok := g.siege(g.walled, third); ok {
		t.Error("the siege of the occupier goes on")
	}
}

// Whoever takes a town from its occupier and is not at war with the owner gives the province back.
func TestTownTakenFromTheOccupierGoesHome(t *testing.T) {
	t.Parallel()
	g := newWar(t)
	g.m.rules.siege.town = 5
	first, second := g.armies[0], g.armies[1]
	owner := g.owner(g.plain)
	g.occupy(g.plain, first)
	g.at(second, "lancers", g.plain, 0)
	sight := g.sight()
	sight.Hostile = func(a, b world.NationID) bool { return a == second && b == first || a == first && b == second }
	for range 40 {
		g.tick++
		if err := g.m.Besiege(g.w, sight, g.tick); err != nil {
			t.Fatal(err)
		}
	}
	if p, _ := g.w.Province(g.plain); p.Occupier != 0 || p.Owner != owner {
		t.Errorf("occupied by %d, owned by %d", p.Occupier, p.Owner)
	}
}

// Without a war anywhere, nobody is hostile, and nothing is looked for.
func TestPeacefulSight(t *testing.T) {
	t.Parallel()
	g := newWar(t)
	army := g.armies[0]
	g.at(army, "lancers", g.plain, 0)
	sight := g.sight()
	sight.Peaceful = true
	if sight.hostile(army, g.owner(g.plain)) {
		t.Error("hostile in peace")
	}
	if err := g.m.Besiege(g.w, sight, 1); err != nil || len(slices.Collect(g.m.Sieges())) != 0 {
		t.Errorf("sieges in peace: %v, %v", slices.Collect(g.m.Sieges()), err)
	}
	if err := g.m.Fight(g.w, sight, 0); err != nil {
		t.Error(err)
	}
}

// Peace ends the orders to attack between the two nations, in either order, and no others.
func TestEndHostilitiesEndsAttacks(t *testing.T) {
	t.Parallel()
	f := newField(t)
	hunter, prey := f.add(f.france, "lancers", f.hex(-3, 0)), f.add(f.england, "pikemen", f.centre)
	f.look()
	f.attack(prey, hunter)
	other, _ := f.home("ming_china")
	f.m.EndHostilities(f.w, f.france, other)
	if f.kind(hunter) != world.OrderAttack {
		t.Fatalf("order %d after peace with another", f.kind(hunter))
	}
	f.m.EndHostilities(f.w, f.england, f.france)
	if f.kind(hunter) != world.NoOrder {
		t.Errorf("order %d after peace", f.kind(hunter))
	}
}
