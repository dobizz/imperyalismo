package vision

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// The owner of a unit learns its order and stance. Whoever else sees the unit learns nothing, not even that
// something has changed.
func TestOrdersAreForTheOwner(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	watcher := addUnit(t, w, 1, at(100, 142))
	unit, ward := addUnit(t, w, 2, at(101, 142)), addUnit(t, w, 2, at(102, 142))
	v := start(w, ranges(3))
	orders := &fakeOrders{}
	v.books.Orders = orders
	v.Update(1)
	owner, other := connect(t, v, 2), connect(t, v, 1)
	owner.receive(t)
	other.receive(t)
	ids := visibleIDs(t, v, 2)
	index := func(h world.Hex) uint32 { return uint32(indexOf(h)) } //nolint:gosec // Never negative.
	contact, ok := v.Contact(2, ids[watcher])
	if !ok {
		t.Fatal("the watcher is not in sight")
	}
	a, b := at(100, 140), at(103, 140)
	for _, tt := range []struct {
		name   string
		order  world.Order
		want   *pb.UnitOrder // Nil if it does not change.
		stance pb.Stance     // 0 if it does not change.
	}{
		{"stance", world.Order{Stance: world.HoldStance}, nil, pb.Stance_STANCE_HOLD},
		{
			"move",
			world.Order{Stance: world.HoldStance, Kind: world.OrderMove, Goal: a},
			&pb.UnitOrder{Kind: pb.OrderKind_ORDER_KIND_MOVE, Hexes: []uint32{index(a)}}, 0,
		},
		{
			"attack-move",
			world.Order{Stance: world.HoldStance, Kind: world.OrderAttackMove, Goal: a},
			&pb.UnitOrder{Kind: pb.OrderKind_ORDER_KIND_ATTACK_MOVE, Hexes: []uint32{index(a)}}, 0,
		},
		{
			"attack",
			world.Order{Stance: world.HoldStance, Kind: world.OrderAttack, Enemy: contact.Number},
			&pb.UnitOrder{Kind: pb.OrderKind_ORDER_KIND_ATTACK, Target: ids[watcher]}, 0,
		},
		{
			"patrol",
			world.Order{Stance: world.HoldStance, Kind: world.OrderPatrol, Points: []world.Hex{a, b}},
			&pb.UnitOrder{Kind: pb.OrderKind_ORDER_KIND_PATROL, Hexes: []uint32{index(a), index(b)}}, 0,
		},
		{
			"guard a hex",
			world.Order{Stance: world.HoldStance, Kind: world.OrderGuard, Goal: b},
			&pb.UnitOrder{Kind: pb.OrderKind_ORDER_KIND_GUARD, Hexes: []uint32{index(b)}}, 0,
		},
		{
			"guard a unit",
			world.Order{Stance: world.AggressiveStance, Kind: world.OrderGuard, Ward: ward},
			&pb.UnitOrder{Kind: pb.OrderKind_ORDER_KIND_GUARD, Target: ids[ward]}, pb.Stance_STANCE_AGGRESSIVE,
		},
		{
			"guard a unit that is gone",
			world.Order{Stance: world.AggressiveStance, Kind: world.OrderGuard, Ward: 999},
			&pb.UnitOrder{Kind: pb.OrderKind_ORDER_KIND_GUARD}, 0,
		},
		{"the same again", world.Order{Stance: world.AggressiveStance, Kind: world.OrderGuard, Ward: 999}, nil, 0},
		{"over", world.Order{Stance: world.DefensiveStance}, &pb.UnitOrder{}, pb.Stance_STANCE_DEFENSIVE},
	} {
		tt.order.Unit = unit
		orders.set(tt.order)
		v.Update(2)
		var want []*pb.UnitMove
		if tt.want != nil || tt.stance != 0 {
			want = []*pb.UnitMove{{Id: ids[unit], Column: 101, Row: 142, Order: tt.want, Stance: tt.stance}}
		}
		if got := owner.receive(t).GetMovedUnits(); !slices.EqualFunc(got, want, func(a, b *pb.UnitMove) bool { return proto.Equal(a, b) }) {
			t.Errorf("%s: the owner gets %v, want %v", tt.name, got, want)
		}
		if got := other.receive(t).GetMovedUnits(); len(got) > 0 {
			t.Errorf("%s: the other gets %v", tt.name, got)
		}
	}
}

// Only the owner learns that a unit routs, and that it has rallied.
func TestRoutIsForTheOwner(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	addUnit(t, w, 1, at(100, 142))
	unit := addUnit(t, w, 2, at(101, 142))
	v := start(w, ranges(3))
	orders := &fakeOrders{}
	v.books.Orders = orders
	v.Update(1)
	owner, other := connect(t, v, 2), connect(t, v, 1)
	owner.receive(t)
	other.receive(t)
	id := visibleIDs(t, v, 2)[unit]
	for _, routed := range []bool{true, false} {
		orders.set(world.Order{Unit: unit, Stance: world.DefensiveStance, Routed: routed})
		v.Update(2)
		want := &pb.UnitMove{Id: id, Column: 101, Row: 142, Routed: proto.Bool(routed)}
		if got := owner.receive(t).GetMovedUnits(); len(got) != 1 || !proto.Equal(got[0], want) {
			t.Errorf("the owner gets %v, want %v", got, want)
		}
		if got := other.receive(t).GetMovedUnits(); len(got) > 0 {
			t.Errorf("the other gets %v", got)
		}
		for nation, sees := range map[world.NationID]bool{2: routed, 1: false} {
			view, _ := v.Snapshot(nation)
			for _, u := range view.GetUnits() {
				if u.GetColumn() == 101 && u.GetRouted() != sees {
					t.Errorf("nation %d sees %v", nation, u)
				}
			}
		}
	}
}

func TestContacts(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	own := addUnit(t, w, 1, at(100, 142))
	near, far := addUnit(t, w, 2, at(101, 142)), addUnit(t, w, 2, at(120, 142))
	v := start(w, ranges(2))
	contacts := slices.Collect(v.Contacts(1))
	if len(contacts) != 1 || contacts[0].Hex != at(101, 142) || contacts[0].Owner != 2 || contacts[0].Number == 0 {
		t.Fatalf("contacts = %+v", contacts)
	}
	ids := visibleIDs(t, v, 1)
	if c, ok := v.Contact(1, ids[near]); !ok || c != contacts[0] {
		t.Errorf("Contact() = %+v", c)
	}
	theirs := visibleIDs(t, v, 2)
	for name, id := range map[string]uint64{"own": ids[own], "out of sight": theirs[far], "as others name it": theirs[near], "missing": 5} {
		if c, ok := v.Contact(1, id); ok || c != (world.Contact{}) {
			t.Errorf("%s: Contact() = %+v", name, c)
		}
	}
	if len(slices.Collect(v.Contacts(99))) != 0 {
		t.Error("a missing nation sees units")
	}
	for range v.Contacts(1) {
		break
	}
	// Whoever comes back is somebody else.
	moveUnit(t, w, near, at(120, 142))
	v.Update(1)
	moveUnit(t, w, near, at(101, 142))
	v.Update(2)
	if again := slices.Collect(v.Contacts(1)); len(again) != 1 || again[0].Number == contacts[0].Number {
		t.Errorf("contacts = %+v, was %+v", again, contacts)
	}
}
