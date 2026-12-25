package vision

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// The owner of a unit learns its strength and morale. Whoever else sees the unit learns only how many quarters of its
// strength are left, and nothing at all while that stays the same.
func TestStrengthIsForTheOwner(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	addUnit(t, w, 1, at(100, 142))
	unit := addUnit(t, w, 2, at(101, 142))
	if err := w.SetFullStrength(unit, 1000); err != nil {
		t.Fatal(err)
	}
	v := start(w, ranges(3))
	owner, other := connect(t, v, 2), connect(t, v, 1)
	owner.receive(t)
	other.receive(t)
	of := func(nation world.NationID) *pb.Unit {
		id := visibleIDs(t, v, nation)[unit]
		units := snapshot(t, v, nation).GetUnits()
		return units[slices.IndexFunc(units, func(u *pb.Unit) bool { return u.GetId() == id })]
	}
	if own, foreign := of(2), of(1); own.GetStrength() != 1000 || own.Morale == nil || own.GetMorale() != 1000 ||
		own.GetFullStrength() != 1000 || foreign.GetStrength() != 4 || foreign.Morale != nil || foreign.GetFullStrength() != 0 {
		t.Errorf("the owner gets %v, and the other %v", own, foreign)
	}
	for _, tt := range []struct {
		strength, morale kernel.Quantity
		own, foreign     *pb.UnitMove // Nil if nothing changes.
	}{
		{900, 1000, &pb.UnitMove{Strength: 900}, nil},
		{900, 700, &pb.UnitMove{Morale: proto.Uint32(700)}, nil},
		{900, 700, nil, nil},
		{750, 0, &pb.UnitMove{Strength: 750, Morale: proto.Uint32(0)}, &pb.UnitMove{Strength: 3}},
		{1, 0, &pb.UnitMove{Strength: 1}, &pb.UnitMove{Strength: 1}},
	} {
		if err := w.SetStrength(unit, tt.strength); err != nil {
			t.Fatal(err)
		}
		if err := w.SetMorale(unit, tt.morale); err != nil {
			t.Fatal(err)
		}
		v.Update(2)
		for _, side := range []struct {
			nation world.NationID
			c      *connection
			want   *pb.UnitMove
		}{{2, owner, tt.own}, {1, other, tt.foreign}} {
			var want []*pb.UnitMove
			if side.want != nil {
				side.want.Id, side.want.Column, side.want.Row = visibleIDs(t, v, side.nation)[unit], 101, 142
				want = append(want, side.want)
			}
			got := side.c.receive(t).GetMovedUnits()
			if !slices.EqualFunc(got, want, func(a, b *pb.UnitMove) bool { return proto.Equal(a, b) }) {
				t.Errorf("strength %d, morale %d: nation %d gets %v, want %v", tt.strength, tt.morale, side.nation, got, want)
			}
		}
	}
}

// A technology can change the full strength of a unit. Only its owner is told.
func TestFullStrengthIsForTheOwner(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	addUnit(t, w, 1, at(100, 142))
	unit := addUnit(t, w, 2, at(101, 142))
	if err := w.SetFullStrength(unit, 1000); err != nil {
		t.Fatal(err)
	}
	v := start(w, ranges(3))
	owner, other := connect(t, v, 2), connect(t, v, 1)
	owner.receive(t)
	other.receive(t)
	if err := w.SetFullStrength(unit, 1200); err != nil {
		t.Fatal(err)
	}
	v.Update(2)
	if moves := owner.receive(t).GetMovedUnits(); len(moves) != 1 || moves[0].GetFullStrength() != 1200 {
		t.Errorf("the owner gets %v", moves)
	}
	if moves := other.receive(t).GetMovedUnits(); len(moves) != 0 {
		t.Errorf("another gets %v", moves)
	}
}

func TestTargets(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	addUnit(t, w, 1, at(100, 142))
	near, _ := addUnit(t, w, 2, at(101, 142)), addUnit(t, w, 2, at(120, 142))
	v := start(w, ranges(2))
	contacts := slices.Collect(v.Contacts(1))
	count := 0
	for id, c := range v.Targets(1) {
		if count++; id != near || c != contacts[0] {
			t.Errorf("target %d is %+v, want %d and %+v", id, c, near, contacts[0])
		}
	}
	if count != 1 {
		t.Errorf("%d targets", count)
	}
	for range v.Targets(1) {
		break
	}
	for range v.Targets(99) {
		t.Error("a missing nation has targets")
	}
}
