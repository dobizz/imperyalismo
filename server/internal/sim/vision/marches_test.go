package vision

import (
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// What a player learns of the way of a unit: all of it for an own unit, and for another the step only while
// the player sees where it leads.
func TestWhatIsSeenOfAWay(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	// Units see 2 hexes. The watcher sees up to column 102.
	addUnit(t, w, 1, at(100, 142))
	marcher := addUnit(t, w, 2, at(102, 142))
	v := start(w, ranges(2))
	marches := &fakeMarches{routes: map[world.UnitID]world.March{}}
	v.books.Marches = marches
	owner, watcher := connect(t, v, 2), connect(t, v, 1)
	owner.receive(t)
	watcher.receive(t)
	id := func(nation world.NationID) uint64 { return visibleIDs(t, v, nation)[marcher] }
	set := func(route ...world.Hex) {
		if len(route) == 0 {
			delete(marches.routes, marcher)
		} else {
			marches.routes[marcher] = world.March{Unit: marcher, From: 1, To: 9, Route: route}
		}
		v.Update(1)
	}
	moved := func(name string, c *connection, want *pb.UnitMove) {
		t.Helper()
		delta := c.receive(t)
		var got *pb.UnitMove
		for _, m := range delta.GetMovedUnits() {
			if m.GetId() == id(c.feed.nation) {
				got = m
			}
		}
		if !proto.Equal(got, want) {
			t.Errorf("%s: nation %d got %v, want %v", name, c.feed.nation, got, want)
		}
	}
	index := func(h world.Hex) uint32 { return uint32(h.Row()*world.Width + h.Col()) } //nolint:gosec // Below 54,000.
	stepTo := func(h world.Hex) *pb.UnitStep {
		return &pb.UnitStep{Column: uint32(h.Col()), Row: uint32(h.Row()), FromTick: 1, ToTick: 9} //nolint:gosec // Small.
	}
	ownMove := func(step *pb.UnitStep, route *pb.UnitRoute) *pb.UnitMove {
		return &pb.UnitMove{Id: id(2), Column: 102, Row: 142, Step: step, Route: route}
	}
	seenMove := func(step *pb.UnitStep) *pb.UnitMove {
		return &pb.UnitMove{Id: id(1), Column: 102, Row: 142, Step: step}
	}

	// Away from the watcher, out of its sight.
	away := []world.Hex{at(103, 142), at(104, 142)}
	set(away...)
	moved("out of sight", owner, ownMove(stepTo(away[0]), &pb.UnitRoute{Hexes: []uint32{index(away[0]), index(away[1])}}))
	moved("out of sight", watcher, nil)
	// Towards the watcher.
	near := at(101, 142)
	set(near)
	moved("in sight", owner, ownMove(stepTo(near), &pb.UnitRoute{Hexes: []uint32{index(near)}}))
	moved("in sight", watcher, seenMove(stepTo(near)))
	// A new connection learns the same from a snapshot.
	for _, nation := range []world.NationID{1, 2} {
		for _, u := range snapshot(t, v, nation).GetUnits() {
			if u.GetId() != id(nation) {
				continue
			}
			if !proto.Equal(u.GetStep(), stepTo(near)) || (u.GetRoute() != nil) != (nation == 2) {
				t.Errorf("nation %d: %v", nation, u)
			}
		}
	}
	set()
	moved("stopped", owner, ownMove(nil, &pb.UnitRoute{}))
	moved("stopped", watcher, seenMove(nil))
}
