package vision

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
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
