package trial

import (
	"slices"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

func TestGrowth(t *testing.T) {
	t.Parallel()
	var g Growth
	see := func(minute int64, over uint32, unrest uint32, provinces ...string) {
		e := &pb.Economy{Governance: &pb.Governance{OverextensionPercent: over}}
		for _, p := range provinces {
			e.Provinces = append(e.Provinces, &pb.ProvinceEconomy{Province: p, Unrest: unrest})
		}
		g.see(&pb.ViewSnapshot{Tick: uint32(minute * int64(kernel.Economy)), Economy: e}) //nolint:gosec // Small.
	}
	const day = 24 * 60
	see(0, 0, 0, "a", "b")
	see(0, 99, 99) // The same minute does not count twice.
	see(day, 10, 4, "a", "b", "c")
	see(day+1, 30, 8, "a", "d")
	see(2*day, 20, 6, "a", "b")
	if want := []Day{{3, 10, 4}, {2, 20, 6}}; !slices.Equal(g.Days, want) {
		t.Errorf("days %+v, want %+v", g.Days, want)
	}
	if g.Gained != 3 || g.Dropped != 3 || g.Most != 3 {
		t.Errorf("growth %+v", g)
	}
}
