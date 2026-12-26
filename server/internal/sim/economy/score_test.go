package economy

import (
	"math"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Only the people that the nation feeds want anything, and only artisans and masters want luxuries.
func TestSupplies(t *testing.T) {
	t.Parallel()
	g := newGame(t, someSeed)
	nation, capital := g.home("ming_china")
	enemy, _ := g.home("japan")
	other := g.provincesOf(nation, capital)
	for i, id := range append([]world.ProvinceID{capital}, other...) {
		p := g.e.province(id)
		p.laborers, p.artisans, p.masters = 0, 0, 0
		switch i {
		case 0:
			p.laborers, p.artisans, p.masters = 5000, 2000, 1000
		case 1:
			p.laborers = 7000
		}
	}
	supply := func() Supply {
		t.Helper()
		list, err := g.e.Supplies(g.w, g.l)
		if err != nil {
			t.Fatal(err)
		}
		for i, x := range list {
			if i > 0 && list[i-1].Nation >= x.Nation {
				t.Error("the nations are out of order")
			}
			if x.Nation == nation {
				return x
			}
		}
		t.Fatal("the nation has no supply")
		return Supply{}
	}
	before := supply()
	b := &g.e.rules.balance
	pleasure := 2*b.luxuriesPerArtisan + b.luxuriesPerMaster
	if before.FoodWanted != 15_000 || before.LuxuryWanted != pleasure || pleasure <= 0 {
		t.Errorf("wants %+v", before)
	}
	g.give(nation, "grain", 3000)
	g.give(nation, "fish", 400)
	g.give(nation, "silk", 50)
	g.give(nation, "iron", 9000)
	if x := supply(); x.Food != before.Food+3400 || x.Luxuries != before.Luxuries+50 {
		t.Errorf("has %+v, had %+v", x, before)
	}
	g.occupy(other[0], enemy)
	if x := supply(); x.FoodWanted != 8000 {
		t.Errorf("with an occupied province it wants %+v", x)
	}
	g.give(nation, "grain", math.MaxInt64/2)
	g.give(nation, "fish", math.MaxInt64/2+10_000)
	if _, err := g.e.Supplies(g.w, g.l); err == nil {
		t.Error("the sum of the food has no overflow")
	}
}

func TestScoreOfMissingProvinces(t *testing.T) {
	t.Parallel()
	g := newGame(t, someSeed)
	for _, id := range []world.ProvinceID{0, 60_000} {
		g.e.Built(id, nil)
		if nation, accounts := g.e.Unfinished(id); nation != 0 || accounts != nil || g.e.Coastal(id) {
			t.Errorf("province %d is there", id)
		}
	}
}
