package vision

import (
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// The list of towns is kept between views, but not when a unit finds another one.
func TestTownsThatAreFound(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	v := New(w, ranges(0), Secret{1})
	before := snapshot(t, v, 1).GetTowns()
	if again := snapshot(t, v, 1).GetTowns(); len(before) == 0 || &again[0] != &before[0] {
		t.Fatal("the towns are listed anew")
	}
	for town := range w.Towns() {
		if v.Level(1, town.Hex) != Unexplored {
			continue
		}
		addUnit(t, w, 1, town.Hex)
		v.Update(1)
		now := snapshot(t, v, 1).GetTowns()
		found := false
		for _, x := range now {
			h, err := world.HexAt(int(x.GetColumn()), int(x.GetRow()))
			found = found || err == nil && h == town.Hex
		}
		if len(now) != len(before)+1 || !found {
			t.Errorf("%d towns, want the new one after %d", len(now), len(before))
		}
		return
	}
	t.Fatal("there is no unknown town")
}
