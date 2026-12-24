package economy

import (
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func TestSupplyBases(t *testing.T) {
	t.Parallel()
	g := newGame(t, someSeed)
	// count returns how many provinces of a nation are connected, and how many of those have an open port.
	count := func(nation world.NationID) (connected, ports int) {
		bases := g.e.SupplyBases(g.w)
		for p := range g.w.Provinces() {
			b := bases[p.ID-1]
			if p.Owner == nation && b.Connected {
				connected++
			}
			if p.Owner == nation && b.Port {
				ports++
			}
		}
		return connected, ports
	}
	var seafarer world.Nation
	for n := range g.w.Nations() {
		if _, ports := count(n.ID); ports > 1 && seafarer.ID == 0 {
			seafarer = n
		}
	}
	connected, ports := count(seafarer.ID)
	if seafarer.ID == 0 || connected < ports {
		t.Fatalf("no nation starts with ports: %d of %d", ports, connected)
	}
	bases := g.e.SupplyBases(g.w)
	for p := range g.w.Provinces() {
		if p.Owner == seafarer.ID && bases[p.ID-1].Port && p.ID != seafarer.Capital {
			g.e.SetBlockade(g.w, p.ID, true)
			break
		}
	}
	if after, open := count(seafarer.ID); after >= connected || open >= ports {
		t.Errorf("with a blockade: %d connected and %d ports, were %d and %d", after, open, connected, ports)
	}
	// Without its capital a nation has one base: the province that its trade goes from.
	if err := g.w.SetOwner(seafarer.Capital, 0); err != nil {
		t.Fatal(err)
	}
	if after, _ := count(seafarer.ID); after != 1 {
		t.Errorf("without the capital %d provinces are bases", after)
	}
	bases = g.e.SupplyBases(g.w)
	for p := range g.w.Provinces() {
		if p.Owner == seafarer.ID {
			if !bases[p.ID-1].Connected {
				t.Errorf("the first province %d is not the base", p.ID)
			}
			break
		}
		if p.Owner == 0 && bases[p.ID-1].Connected {
			t.Errorf("province %d of nobody is a base", p.ID)
		}
	}
}

func TestRationAndDraw(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, _ := g.home("venice")
	g.give(nation, "grain", 1000)
	g.give(nation, "fish", 1000)
	g.give(nation, "gunpowder", 100)
	for _, tt := range []struct {
		draw    func() (bool, error)
		covered bool
		left    kernel.Quantity
		asset   Asset
	}{
		{func() (bool, error) { return g.e.Ration(g.l, nation, 1500) }, true, 500, "grain"},
		{func() (bool, error) { return g.e.Ration(g.l, nation, 501) }, false, 0, "grain"},
		{func() (bool, error) { return g.e.Draw(g.l, nation, "gunpowder", 40) }, true, 60, "gunpowder"},
		{func() (bool, error) { return g.e.Draw(g.l, nation, "gunpowder", 61) }, false, 0, "gunpowder"},
	} {
		covered, err := tt.draw()
		if err != nil || covered != tt.covered || g.has(nation, tt.asset) != tt.left {
			t.Errorf("covered = %t, %v, %d left of %s", covered, err, g.has(nation, tt.asset), tt.asset)
		}
		g.check()
	}
	food := g.l.Flow(MilitaryStock, "grain") + g.l.Flow(MilitaryStock, "fish")
	if food != 2000 || g.l.Flow(MilitaryStock, "gunpowder") != 100 {
		t.Errorf("the army used %d of food and %d of powder", food, g.l.Flow(MilitaryStock, "gunpowder"))
	}
}
