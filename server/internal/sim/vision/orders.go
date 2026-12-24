package vision

import (
	"cmp"
	"iter"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Orders says what units were told to do.
type Orders interface {
	// Orders iterates over the units that have an order or another stance than the usual one, in the order
	// of their IDs.
	Orders() iter.Seq[world.Order]
}

// readOrders notes the order of each unit that has one. The units come from [observe] and are in the order of
// their IDs.
func (v *Vision) readOrders(units []source) {
	if v.books.Orders == nil {
		return
	}
	i := 0
	for o := range v.books.Orders.Orders() {
		for i < len(units) && units[i].ID < o.Unit {
			i++
		}
		if i < len(units) && units[i].ID == o.Unit {
			units[i].order = o
		}
	}
}

// task is what a player may know of the order of a unit: all of it for an own unit, and nothing for
// others, for which it is zero.
type task struct {
	stance world.Stance
	kind   world.OrderKind
	goal   int32 // The index of the hex, for a move and for guarding a hex.
	placed bool  // Whether there is a goal.
	target uint64
	points []world.Hex
	routed bool
}

func (a *task) equal(b *task) bool {
	return a.kind == b.kind && a.goal == b.goal && a.placed == b.placed && a.target == b.target && slices.Equal(a.points, b.points)
}

// taskOf returns what a nation may know of the order of a unit that it sees. The target is the serial number
// that the nation has for it, or 0 if it does not see it any more.
func (v *Vision) taskOf(u *source, s *sight, nation world.NationID) task {
	if u.Owner != nation {
		return task{}
	}
	o := &u.order
	t := task{stance: o.Stance, kind: o.Kind, points: o.Points, routed: o.Routed}
	switch {
	case o.Kind == world.OrderAttack:
		t.target = o.Enemy
	case o.Ward != 0:
		at, ok := slices.BinarySearchFunc(v.state.units, o.Ward, func(u source, id world.UnitID) int { return cmp.Compare(u.ID, id) })
		if ok {
			t.target = s.serials[at]
		}
	case o.Kind != world.NoOrder && o.Kind != world.OrderPatrol:
		t.goal, t.placed = indexOf(o.Goal), true
	}
	return t
}

// viewOrder returns nil for a unit without an order.
func (v *Vision) viewOrder(nation world.NationID, t *task) *pb.UnitOrder {
	if t.kind == world.NoOrder {
		return nil
	}
	order := &pb.UnitOrder{Kind: pb.OrderKind(t.kind)}
	if t.placed {
		order.Hexes = []uint32{uint32(t.goal)} //nolint:gosec // Never negative.
	}
	for _, h := range t.points {
		order.Hexes = append(order.Hexes, uint32(indexOf(h))) //nolint:gosec // Never negative.
	}
	if t.target != 0 {
		order.Target = v.issuer.id(nation, t.target)
	}
	return order
}

// changeTask adds what has changed about the order of a unit to its move.
func (v *Vision) changeTask(move *pb.UnitMove, nation world.NationID, old, now *task) {
	if now.stance != old.stance {
		move.Stance = pb.Stance(now.stance)
	}
	if now.routed != old.routed {
		move.Routed = proto.Bool(now.routed)
	}
	if !now.equal(old) {
		if move.Order = v.viewOrder(nation, now); move.Order == nil {
			move.Order = &pb.UnitOrder{} // Takes the order away.
		}
	}
}
