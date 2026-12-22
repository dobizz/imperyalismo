package world

import (
	"math"
	"slices"
	"testing"
)

// After 2^32 searches the counter starts again, and nodes from the first ones must not look new.
func TestSearchCounterWraps(t *testing.T) {
	costs := &Costs{Plains: 1}
	open := func(Hex) (Terrain, bool) { return Plains, true }
	wall := func(h Hex) (Terrain, bool) { return Plains, h != at(1, 0) }

	finder := &Pathfinder{}
	if _, err := finder.Find(at(0, 0), at(2, 0), open, costs); err != nil { // Search 1.
		t.Fatal(err)
	}
	finder.search = math.MaxUint32
	path, err := finder.Find(at(0, 0), at(2, 0), wall, costs) // Search 1 again.
	if err != nil || slices.Contains(path.Hexes, at(1, 0)) {
		t.Errorf("path = %v, %v; it uses what an old search knew", path, err)
	}
}
