package vision

import (
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

func TestWhoIsAboard(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	scout := addUnit(t, w, 1, far)
	ship := addUnit(t, w, 2, at(101, 142))
	passenger := addUnit(t, w, 2, at(101, 142))
	v := start(w, ranges(3))
	viewer, owner := connect(t, v, 1), connect(t, v, 2)
	viewer.receive(t)
	owner.receive(t)
	before := visibleIDs(t, v, 1)[passenger]
	own := visibleIDs(t, v, 2)
	if before == 0 {
		t.Fatal("the player does not see the unit that is to board")
	}

	if err := w.Board(passenger, ship); err != nil {
		t.Fatal(err)
	}
	v.Update(1)
	delta := viewer.receive(t)
	if got := delta.GetRemovedUnits(); len(got) != 1 || got[0] != before || len(delta.GetMovedUnits()) != 0 {
		t.Errorf("of a unit that boards others are told %v", delta)
	}
	if _, seen := visibleIDs(t, v, 1)[passenger]; seen {
		t.Error("others see who is aboard")
	}
	if delta := owner.receive(t); len(delta.GetMovedUnits()) != 1 || delta.GetMovedUnits()[0].Aboard == nil ||
		delta.GetMovedUnits()[0].GetAboard() != own[ship] {
		t.Errorf("of a unit that boards its owner is told %v", delta)
	}
	aboard := 0
	for _, u := range snapshot(t, v, 2).GetUnits() {
		if u.GetId() == own[passenger] && u.GetAboard() == own[ship] {
			aboard++
		} else if u.GetAboard() != 0 {
			t.Errorf("unit %v is aboard", u)
		}
	}
	if aboard != 1 {
		t.Error("the owner does not know which ship its unit is aboard")
	}
	// Nobody is stopped by a unit that is aboard, and nobody remembers it.
	v.Known(1, func(world.NationID) bool { return true })
	moveUnit(t, w, scout, at(150, 142))
	v.Update(2)
	viewer.receive(t)
	if got := snapshot(t, v, 1).GetLastSeenUnits(); len(got) != 1 {
		t.Errorf("the player remembers %v, want the ship alone", got)
	}

	moveUnit(t, w, scout, far)
	v.Update(3)
	viewer.receive(t)
	if err := w.Land(passenger, at(102, 142)); err != nil {
		t.Fatal(err)
	}
	v.Update(4)
	viewer.receive(t)
	if after := visibleIDs(t, v, 1)[passenger]; after == 0 || after == before {
		t.Errorf("a unit that has landed is %x, and was %x before it boarded", after, before)
	}
	if delta := owner.receive(t); delta != nil {
		moved := false
		for _, m := range delta.GetMovedUnits() {
			moved = moved || m.GetId() == own[passenger] && m.Aboard != nil && m.GetAboard() == 0
		}
		if !moved {
			t.Errorf("of a unit that lands its owner is told %v", delta)
		}
	}
}
