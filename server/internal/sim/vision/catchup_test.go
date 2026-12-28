package vision

import (
	"math/rand/v2"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

func TestCatchSendsTheMapOnlyOnceUnlessTheViewerIsTooFarBehind(t *testing.T) {
	w, ids := crowd(t)
	v := start(w, ranges(3))
	feed := newFeed(t, v, 1)
	view, changes := feed.Catch()
	if changes != nil || !proto.Equal(view, snapshot(t, v, 1)) {
		t.Fatalf("the first call gives %d hex runs and the changes %v", len(view.GetHexes()), changes != nil)
	}

	step(t, w, ids, 1, 1)
	v.Update(1)
	view, changes = feed.Catch()
	want := snapshot(t, v, 1)
	want.Hexes = nil
	if feed.Tick() != 1 || changes == nil || len(changes.GetNewHexes()) == 0 || len(changes.GetChangedHexes()) == 0 ||
		!proto.Equal(view, want) {
		t.Fatalf("after a step at tick %d: changes %v", feed.Tick(), changes)
	}
	if changes.Units != nil || changes.LastSeenUnits != nil || changes.NewTowns != nil || changes.Economy != nil {
		t.Errorf("the changes hold more than hexes: %v", changes)
	}

	for tick := kernel.Tick(2); feed.sight.log.dropped <= feed.position; tick++ {
		step(t, w, ids, int(tick), 1)
		v.Update(tick)
	}
	view, changes = feed.Catch()
	if changes != nil || !proto.Equal(view, snapshot(t, v, 1)) {
		t.Error("a viewer that is too far behind gets no whole map")
	}
}

// What did not change is not made again. That must not show, neither in the numbers of the units nor in the messages.
func TestCatchTellsTheSameAsAWholeSnapshot(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(8, 8)) //nolint:gosec // Any numbers will do.
	w := worldtest.New()
	var units []world.UnitID
	for i := range 40 {
		units = append(units, addUnit(t, w, world.NationID(i%4+1), at(90+random.IntN(20), 135+random.IntN(15)))) //nolint:gosec // At most 4.
	}
	v, whole := start(w, ranges(2)), start(w, ranges(2))
	feed := newFeed(t, v, 1)
	view, _ := feed.Catch()
	kept := 0
	for tick := kernel.Tick(1); tick <= 60; tick++ {
		before := view.GetUnits()
		switch {
		case tick%3 == 0: // Nothing happens.
		case tick%10 == 0:
			units = append(units, addUnit(t, w, 1, at(100, 140)))
		case tick%7 == 0:
			if err := w.RemoveUnit(units[0]); err != nil {
				t.Fatal(err)
			}
			units = units[1:]
		default:
			skirmish(t, w, random, units[:3])
		}
		for _, s := range whole.nations {
			if s != nil {
				s.shifted = true // So that it looks at every unit.
			}
		}
		v.Update(tick)
		whole.Update(tick)
		view, _ = feed.Catch()
		want := snapshot(t, whole, 1)
		want.Hexes, view.Hexes = nil, nil
		if !proto.Equal(view, want) {
			t.Fatalf("tick %d: the view differs from a whole snapshot", tick)
		}
		for _, u := range view.GetUnits() {
			if slices.Contains(before, u) {
				kept++
			}
		}
		if tick%3 == 0 && !slices.Equal(view.GetUnits(), before) {
			t.Fatalf("tick %d: nothing happened, but the units are made again", tick)
		}
	}
	if kept < 500 {
		t.Errorf("only %d messages were used again", kept)
	}
}
