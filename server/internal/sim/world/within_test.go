package world_test

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Within reaches exactly the hexes that the cheapest way from one of the sources gets to within the limit.
func TestWithin(t *testing.T) {
	t.Parallel()
	start, _ := world.HexAt(world.Width-1, 40) // By the seam.
	other, _ := world.HexAt(6, 44)
	known := func(h world.Hex) (world.Terrain, bool) {
		switch {
		case (h.Col()*7+h.Row()*3)%5 == 0:
			return world.Hills, true
		case (h.Col()+h.Row())%11 == 0:
			return world.Mountains, false
		}
		return world.Plains, true
	}
	costs := &world.Costs{world.Plains: 100, world.Hills: 200, world.Mountains: 300}
	const limit = 700
	var finder world.Pathfinder
	asked, reached := map[world.Hex]int{}, map[world.Hex]bool{}
	var order []world.Hex
	finder.Within([]world.Hex{start, other, start}, limit, func(h world.Hex) (world.Terrain, bool) {
		asked[h]++
		return known(h)
	}, costs, func(h world.Hex) {
		reached[h] = true
		order = append(order, h)
	})
	if finder.Expanded() != len(order) || len(order) != len(reached) || !slices.Equal(order[:2], []world.Hex{start, other}) &&
		!slices.Equal(order[:2], []world.Hex{other, start}) {
		t.Errorf("%d hexes in order, %d reached, %d expanded", len(order), len(reached), finder.Expanded())
	}
	for h, n := range asked {
		if n != 1 {
			t.Fatalf("asked %d times about %v", n, h)
		}
	}
	for row := 20; row < 65; row++ {
		for col := -20; col < 26; col++ {
			h, err := world.HexAt((col+world.Width)%world.Width, row)
			if err != nil {
				t.Fatal(err)
			}
			want := false
			for _, source := range []world.Hex{start, other} {
				path, err := finder.Find(source, h, known, costs)
				want = want || err == nil && path.Cost <= limit
			}
			if reached[h] != want {
				t.Errorf("%v: reached = %t, want %t", h, reached[h], want)
			}
		}
	}
	// Without sources, nothing is reached.
	finder.Within(nil, limit, known, costs, func(h world.Hex) { t.Errorf("reached %v", h) })
}
