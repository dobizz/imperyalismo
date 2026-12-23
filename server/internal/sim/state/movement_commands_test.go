package state

import (
	"slices"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func marchCommand(goal world.Hex, units ...uint64) *pb.Command {
	return &pb.Command{Intention: &pb.Command_MoveUnits{MoveUnits: &pb.MoveUnits{
		Units: units, Column: uint32(goal.Col()), Row: uint32(goal.Row()), //nolint:gosec // On the map.
	}}}
}

func stopCommand(units ...uint64) *pb.Command {
	return &pb.Command{Intention: &pb.Command_StopUnits{StopUnits: &pb.StopUnits{Units: units}}}
}

// landNeighbour returns a land hex next to a hex.
func landNeighbour(t *testing.T, m *Match, h world.Hex) world.Hex {
	t.Helper()
	for _, n := range h.Neighbours() {
		if !m.State().World.Tile(n).Terrain.IsSea() {
			return n
		}
	}
	t.Fatal("no land")
	return world.Hex{}
}

func ownUnits(t *testing.T, m *Match, seat kernel.Seat, nation string) []*pb.Unit {
	t.Helper()
	view, ok := m.View(seat)
	if !ok {
		t.Fatal("no view")
	}
	var units []*pb.Unit
	for _, u := range view.GetUnits() {
		if u.GetOwner() == nation {
			units = append(units, u)
		}
	}
	return units
}

func TestMoveAndStopCommands(t *testing.T) {
	t.Parallel()
	m := duel(t)
	home := townOf(t, m, 1)
	goal := landNeighbour(t, m, home)
	addUnits(t, m, 1, "pikemen", home, 2)
	addUnits(t, m, 2, "pikemen", home, 1)            // England sees it.
	addUnits(t, m, 2, "pikemen", townOf(t, m, 2), 1) // Nobody else sees it.
	steps(t, m, 1)
	own, visible, theirs := unitIDs(t, m, 1, "england"), unitIDs(t, m, 1, "france"), unitIDs(t, m, 2, "france")
	tooMany := make([]uint64, military.MaxUnitsPerOrder+1)
	for i := range tooMany {
		tooMany[i] = own[0]
	}
	offMap := marchCommand(goal, own...)
	offMap.GetMoveUnits().Column = world.Width
	below := marchCommand(goal, own...)
	below.GetMoveUnits().Row = world.Height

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
	for _, tt := range []struct {
		name    string
		command *pb.Command
		want    kernel.Result
	}{
		{"no units", marchCommand(goal), malformed},
		{"unit 0", marchCommand(goal, 0), malformed},
		{"too many", marchCommand(goal, tooMany...), malformed},
		{"off the map", offMap, malformed},
		{"below the map", below, malformed},
		{"stop nothing", stopCommand(), malformed},
		{"foreign", marchCommand(goal, visible[0]), refused},
		{"hidden", marchCommand(goal, theirs[0]), refused},
		{"missing", marchCommand(goal, 12345), refused},
		{"one foreign among own", marchCommand(goal, own[0], visible[0]), refused},
		{"stop a foreign unit", stopCommand(visible[0]), refused},
		{"stop a missing unit", stopCommand(12345), refused},
		{"into known water", marchCommand(sea, own...), not},
		{"move", marchCommand(goal, own[0], own[0]), ok},
		{"repeat", marchCommand(goal, own[0]), ok},
		{"stop a unit that stands", stopCommand(own[1]), ok},
		{"as many as allowed", stopCommand(tooMany[1:]...), ok},
	} {
		if tt.name == "stop a unit that stands" {
			u := ownUnits(t, m, 1, "england")
			i := slices.IndexFunc(u, func(u *pb.Unit) bool { return u.GetId() == own[0] })
			if u[i].GetStep().GetColumn() != uint32(goal.Col()) || len(u[i].GetRoute().GetHexes()) != 1 { //nolint:gosec // On the map.
				t.Fatalf("the unit is not on its way: %v", u[i])
			}
		}
		if got := sendAll(t, m, 1, tt.command); !slices.Equal(got, []kernel.Result{tt.want}) {
			t.Errorf("%s: results %v, want %d", tt.name, got, tt.want)
		}
	}
	// The other nation sees no step of a unit that it did not order, nor any route.
	for _, u := range ownUnits(t, m, 2, "england") {
		if u.GetRoute() != nil {
			t.Errorf("France sees a route: %v", u)
		}
	}
	// The stop ended the march, and a new order runs to the end.
	for _, u := range ownUnits(t, m, 1, "england") {
		if u.GetStep() != nil || u.GetRoute() != nil {
			t.Errorf("still on its way: %v", u)
		}
	}
	if got := sendAll(t, m, 1, marchCommand(goal, own...)); got[0] != ok {
		t.Fatal(got)
	}
	restored, err := Restore(snapshot(t, m), realContent())
	if err != nil {
		t.Fatal(err)
	}
	for _, match := range []*Match{m, restored} {
		steps(t, match, match.Tick()+3*kernel.Tick(kernel.Economy))
		for _, u := range ownUnits(t, match, 1, "england") {
			if u.GetColumn() != uint32(goal.Col()) || u.GetRow() != uint32(goal.Row()) || u.GetStep() != nil { //nolint:gosec // On the map.
				t.Errorf("not there: %v", u)
			}
		}
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the matches differ")
	}
}
