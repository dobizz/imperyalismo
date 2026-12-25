package state

import (
	"slices"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func waypoint(h world.Hex) *pb.Waypoint {
	return &pb.Waypoint{Column: uint32(h.Col()), Row: uint32(h.Row())} //nolint:gosec // On the map.
}

// chargeCommand is an attack-move.
func chargeCommand(goal world.Hex, units ...uint64) *pb.Command {
	command := marchCommand(goal, units...)
	command.GetMoveUnits().Attack = true
	command.GetMoveUnits().Formation = pb.Formation_FORMATION_TOGETHER
	return command
}

func attackCommand(target uint64, units ...uint64) *pb.Command {
	return &pb.Command{Intention: &pb.Command_AttackUnit{AttackUnit: &pb.AttackUnit{Units: units, Target: target}}}
}

func patrolCommand(points []world.Hex, units ...uint64) *pb.Command {
	m := &pb.PatrolUnits{Units: units}
	for _, h := range points {
		m.Waypoints = append(m.Waypoints, waypoint(h))
	}
	return &pb.Command{Intention: &pb.Command_PatrolUnits{PatrolUnits: m}}
}

func guardCommand(hex world.Hex, units ...uint64) *pb.Command {
	return &pb.Command{Intention: &pb.Command_GuardUnits{
		GuardUnits: &pb.GuardUnits{Units: units, Ward: &pb.GuardUnits_Hex{Hex: waypoint(hex)}},
	}}
}

func escortCommand(ward uint64, units ...uint64) *pb.Command {
	return &pb.Command{Intention: &pb.Command_GuardUnits{
		GuardUnits: &pb.GuardUnits{Units: units, Ward: &pb.GuardUnits_Unit{Unit: ward}},
	}}
}

func stanceCommand(stance pb.Stance, units ...uint64) *pb.Command {
	return &pb.Command{Intention: &pb.Command_SetStance{SetStance: &pb.SetStance{Units: units, Stance: stance}}}
}

func TestOrderCommands(t *testing.T) {
	t.Parallel()
	m := duel(t)
	home := townOf(t, m, 1)
	goal := landNeighbour(t, m, home)
	addUnits(t, m, 1, "pikemen", home, 3)
	addUnits(t, m, 2, "pikemen", home, 1)            // England sees it.
	addUnits(t, m, 2, "pikemen", townOf(t, m, 2), 1) // Nobody else sees it.
	steps(t, m, 1)
	own, visible, theirs := unitIDs(t, m, 1, "england"), unitIDs(t, m, 1, "france"), unitIDs(t, m, 2, "france")
	declare(t, m, 1, 2)

	const (
		ok, malformed = kernel.Accepted, kernel.Malformed
		refused, not  = kernel.InvalidTarget, kernel.NotAble
	)
	var sea world.Hex
	known := m.vision.Vision().Known(1, nil)
	for _, h := range home.Range(10) {
		if terrain, _ := known(h); terrain.IsSea() {
			sea = h
		}
	}
	noFormation := chargeCommand(goal, own...)
	noFormation.GetMoveUnits().Formation = 99
	offMap := patrolCommand([]world.Hex{goal}, own...)
	offMap.GetPatrolUnits().Waypoints[0].Row = world.Height
	guardOffMap := guardCommand(goal, own...)
	guardOffMap.GetGuardUnits().GetHex().Column = world.Width
	noWard := guardCommand(goal, own...)
	noWard.GetGuardUnits().Ward = nil

	kind := func() pb.OrderKind { return ownUnit(t, m, own[0]).GetOrder().GetKind() }
	for _, tt := range []struct {
		name    string
		command *pb.Command
		want    kernel.Result
		kind    pb.OrderKind // Of the first unit afterwards.
	}{
		{"no such formation", noFormation, malformed, 0},
		{"attack with nobody", attackCommand(visible[0]), malformed, 0},
		{"attack nobody", attackCommand(0, own...), malformed, 0},
		{"patrol with nobody", patrolCommand([]world.Hex{goal}), malformed, 0},
		{"patrol without a waypoint", patrolCommand(nil, own...), malformed, 0},
		{"patrol with too many", patrolCommand(make([]world.Hex, military.MaxWaypoints+1), own...), malformed, 0},
		{"patrol off the map", offMap, malformed, 0},
		{"guard with nobody", guardCommand(goal), malformed, 0},
		{"guard off the map", guardOffMap, malformed, 0},
		{"guard nothing", noWard, malformed, 0},
		{"guard itself", escortCommand(own[0], own...), malformed, 0},
		{"stance of nobody", stanceCommand(pb.Stance_STANCE_HOLD), malformed, 0},
		{"no stance", stanceCommand(0, own...), malformed, 0},
		{"no such stance", stanceCommand(99, own...), malformed, 0},

		{"attack a hidden unit", attackCommand(theirs[0], own[0]), refused, 0},
		{"attack a missing unit", attackCommand(12345, own[0]), refused, 0},
		{"attack an own unit", attackCommand(own[1], own[0]), refused, 0},
		{"attack with a foreign unit", attackCommand(visible[0], own[0], visible[0]), refused, 0},
		{"patrol with a foreign unit", patrolCommand([]world.Hex{goal}, visible[0]), refused, 0},
		{"guard a foreign unit", escortCommand(visible[0], own[0]), refused, 0},
		{"guard a missing unit", escortCommand(12345, own[0]), refused, 0},
		{"guard with a foreign unit", escortCommand(own[1], own[0], visible[0]), refused, 0},
		{"stance of a foreign unit", stanceCommand(pb.Stance_STANCE_HOLD, own[0], visible[0]), refused, 0},

		{"patrol in known water", patrolCommand([]world.Hex{goal, sea}, own...), not, 0},
		{"guard known water", guardCommand(sea, own...), not, 0},

		{"attack-move", chargeCommand(goal, own...), ok, pb.OrderKind_ORDER_KIND_ATTACK_MOVE},
		{"attack", attackCommand(visible[0], own...), ok, pb.OrderKind_ORDER_KIND_ATTACK},
		{"patrol", patrolCommand([]world.Hex{goal}, own...), ok, pb.OrderKind_ORDER_KIND_PATROL},
		{"guard a hex", guardCommand(goal, own...), ok, pb.OrderKind_ORDER_KIND_GUARD},
		{"guard a unit", escortCommand(own[1], own[0]), ok, pb.OrderKind_ORDER_KIND_GUARD},
		{"hold", stanceCommand(pb.Stance_STANCE_HOLD, own...), ok, pb.OrderKind_ORDER_KIND_GUARD},
		{"aggressive", stanceCommand(pb.Stance_STANCE_AGGRESSIVE, own...), ok, pb.OrderKind_ORDER_KIND_GUARD},
		{"defensive", stanceCommand(pb.Stance_STANCE_DEFENSIVE, own...), ok, pb.OrderKind_ORDER_KIND_GUARD},
		{"stop", stopCommand(own...), ok, 0},
	} {
		if got := sendAll(t, m, 1, tt.command); !slices.Equal(got, []kernel.Result{tt.want}) {
			t.Errorf("%s: results %v, want %d", tt.name, got, tt.want)
		}
		if got := kind(); got != tt.kind {
			t.Errorf("%s: the unit has order %d, want %d", tt.name, got, tt.kind)
		}
	}
	if stance := ownUnit(t, m, own[0]).GetStance(); stance != pb.Stance_STANCE_DEFENSIVE {
		t.Errorf("stance = %d", stance)
	}
}

func ownUnit(t *testing.T, m *Match, id uint64) *pb.Unit {
	t.Helper()
	units := ownUnits(t, m, 1, "england")
	i := slices.IndexFunc(units, func(u *pb.Unit) bool { return u.GetId() == id })
	if i < 0 {
		t.Fatal("the unit is not in view")
	}
	return units[i]
}

// The whole of task P5-03 in a match: a unit after another one that disappears into fog goes to where it was
// last seen, and leaves it alone when it comes back, with another ID.
func TestTargetDisappearsIntoFog(t *testing.T) {
	t.Parallel()
	m := duel(t)
	w := m.State().World
	home := townOf(t, m, 1)
	// A land hex that England sees, near its own unit.
	seen := landNeighbour(t, m, home)
	addUnits(t, m, 1, "pikemen", home, 1)
	addUnits(t, m, 2, "pikemen", seen, 1)
	steps(t, m, 1)
	var prey world.UnitID
	for u := range w.Units() {
		if u.Hex == seen {
			prey = u.ID
		}
	}
	own, target := unitIDs(t, m, 1, "england"), unitIDs(t, m, 1, "france")
	declare(t, m, 1, 2)
	if got := sendAll(t, m, 1, attackCommand(target[0], own[0])); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	if order := ownUnit(t, m, own[0]).GetOrder(); order.GetTarget() != target[0] || len(order.GetHexes()) != 0 {
		t.Fatalf("order = %v", order)
	}
	// It is gone between two ticks, far away in France.
	if err := w.MoveUnit(prey, townOf(t, m, 2)); err != nil {
		t.Fatal(err)
	}
	steps(t, m, m.Tick()+2)
	want := []uint32{uint32(seen.Row()*world.Width + seen.Col())} //nolint:gosec // On the map.
	order := ownUnit(t, m, own[0]).GetOrder()
	if order.GetKind() != pb.OrderKind_ORDER_KIND_MOVE || !slices.Equal(order.GetHexes(), want) || order.GetTarget() != 0 {
		t.Fatalf("order = %v, want a move to %v", order, want)
	}
	// The old ID is as good as any invented one, also after the unit is back.
	if got := sendAll(t, m, 1, attackCommand(target[0], own[0])); got[0] != kernel.InvalidTarget {
		t.Errorf("results %v for a target in fog", got)
	}
	if err := w.MoveUnit(prey, home); err != nil {
		t.Fatal(err)
	}
	steps(t, m, m.Tick()+1)
	if got := sendAll(t, m, 1, attackCommand(target[0], own[0])); got[0] != kernel.InvalidTarget {
		t.Errorf("results %v for the old ID", got)
	}
	// Away again, so that the two do not fight at home.
	if err := w.MoveUnit(prey, townOf(t, m, 2)); err != nil {
		t.Fatal(err)
	}
	steps(t, m, m.Tick()+4*kernel.Tick(kernel.Economy))
	u := ownUnit(t, m, own[0])
	if u.GetRow()*world.Width+u.GetColumn() != want[0] || u.GetOrder() != nil {
		t.Errorf("the unit is at %d, %d with order %v", u.GetColumn(), u.GetRow(), u.GetOrder())
	}
}

// In peace even aggressive units leave others alone, an order to attack them is refused, and orders survive a
// restart.
func TestPeaceAndRestart(t *testing.T) {
	t.Parallel()
	m := duel(t)
	home := townOf(t, m, 1)
	goal := landNeighbour(t, m, home)
	addUnits(t, m, 1, "pikemen", home, 2)
	addUnits(t, m, 2, "pikemen", goal, 1)
	steps(t, m, 1)
	own, target := unitIDs(t, m, 1, "england"), unitIDs(t, m, 1, "france")
	if got := sendAll(
		t, m, 1, stanceCommand(pb.Stance_STANCE_AGGRESSIVE, own...),
		attackCommand(target[0], own[1]),
		guardCommand(goal, own[1]),
	); !slices.Equal(got, []kernel.Result{kernel.Accepted, kernel.NotAble, kernel.Accepted}) {
		t.Fatal(got)
	}
	restored, err := Restore(snapshot(t, m), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	for _, match := range []*Match{m, restored} {
		steps(t, match, match.Tick()+4*kernel.Tick(kernel.Economy))
		if u := ownUnit(t, match, own[0]); u.GetStep() != nil || u.GetOrder() != nil || u.GetColumn() != uint32(home.Col()) { //nolint:gosec // On the map.
			t.Errorf("a unit in peace: %v", u)
		}
		if u := ownUnit(t, match, own[1]); u.GetColumn() != uint32(goal.Col()) || u.GetRow() != uint32(goal.Row()) || u.GetOrder().GetKind() != pb.OrderKind_ORDER_KIND_GUARD { //nolint:gosec // On the map.
			t.Errorf("a unit on its way: %v", u)
		}
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the matches differ")
	}
}
