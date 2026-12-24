package world_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// rough is a field of random terrain with holes, which is the same for the same seed.
func rough(seed uint64) world.Knowledge {
	return func(h world.Hex) (world.Terrain, bool) {
		n := rand.New(rand.NewPCG(seed, uint64(h.Row()*world.Width+h.Col()))).IntN(10) //nolint:gosec // Positive.
		return []world.Terrain{world.Plains, world.Forest, world.Hills}[n%3], n > 1
	}
}

// The one search from all goals must agree with a search for each pair: the same cost, and of equally cheap goals the
// one furthest north and then west.
func TestNearestAgreesWithFind(t *testing.T) {
	t.Parallel()
	costs := world.Costs{world.Plains: 100, world.Forest: 150, world.Hills: 200}
	var finder world.Pathfinder
	for seed := range uint64(30) {
		random := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // The same ways for the same seed.
		near := func() world.Hex {
			h, err := world.HexAt(random.IntN(24)-12, 60+random.IntN(20)) // Across the seam.
			if err != nil {
				t.Fatal(err)
			}
			return h
		}
		known := rough(seed)
		var goals, starts []world.Hex
		for range 1 + random.IntN(5) {
			goals = append(goals, near())
		}
		for range 5 {
			starts = append(starts, near())
		}
		starts = append(starts, goals[0], starts[0])
		ways := finder.Nearest(goals, starts, known, &costs)
		if finder.Expanded() == 0 && slices.ContainsFunc(ways, func(w []world.Hex) bool { return w != nil }) {
			t.Fatal("a search that cost nothing")
		}
		ordered := slices.SortedFunc(slices.Values(goals), func(a, b world.Hex) int {
			return (a.Row()*world.Width + a.Col()) - (b.Row()*world.Width + b.Col())
		})
		for i, start := range starts {
			best, want, found := int64(0), world.Hex{}, false
			for _, goal := range ordered {
				_, passable := known(goal)
				path, err := finder.Find(start, goal, known, &costs)
				if passable && err == nil && (!found || path.Cost < best) {
					best, want, found = path.Cost, goal, true
				}
			}
			way := ways[i]
			if !found {
				if way != nil {
					t.Fatalf("seed %d: a way %v where there is none", seed, way)
				}
				continue
			}
			if way == nil || way[0] != start || way[len(way)-1] != want {
				t.Fatalf("seed %d: way %v from %v, want one to %v", seed, way, start, want)
			}
			cost := int64(0)
			for j, h := range way[1:] {
				terrain, passable := known(h)
				if !passable || h.Distance(way[j]) != 1 {
					t.Fatalf("seed %d: the way %v cannot be gone", seed, way)
				}
				cost += int64(costs[terrain])
			}
			if cost != best {
				t.Fatalf("seed %d: a way of cost %d, want %d", seed, cost, best)
			}
		}
	}
}

func TestNearestWithoutGoals(t *testing.T) {
	t.Parallel()
	var finder world.Pathfinder
	ways := finder.Nearest(nil, []world.Hex{{}}, rough(1), &world.Costs{world.Plains: 100})
	if len(ways) != 1 || ways[0] != nil || finder.Expanded() != 0 {
		t.Errorf("Nearest() = %v", ways)
	}
}
