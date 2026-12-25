package vision

import (
	"iter"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

type supplies []world.Supply

func (s *supplies) SupplyStages() iter.Seq[world.Supply] { return slices.Values(*s) }

// The owner of a unit learns its supply stage, also when it is supplied again. Nobody else learns anything.
func TestSupplyIsForTheOwner(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	addUnit(t, w, 1, at(100, 142))
	unit := addUnit(t, w, 2, at(101, 142))
	v := start(w, ranges(3))
	stages := &supplies{}
	v.books.Supplies = stages
	owner, other := connect(t, v, 2), connect(t, v, 1)
	owner.receive(t)
	other.receive(t)
	of := func(nation world.NationID) *pb.Unit {
		id := visibleIDs(t, v, nation)[unit]
		units := snapshot(t, v, nation).GetUnits()
		return units[slices.IndexFunc(units, func(u *pb.Unit) bool { return u.GetId() == id })]
	}
	stage := func(s pb.SupplyStage) *pb.SupplyStage { return s.Enum() }
	for _, tt := range []struct {
		stages supplies
		sent   *pb.SupplyStage // Nil if nothing changes.
		whole  pb.SupplyStage
		dry    *bool // The same.
	}{
		{nil, nil, 0, nil},
		{supplies{{Unit: unit, Stage: world.OnRations}}, stage(1), pb.SupplyStage_SUPPLY_STAGE_RATIONS, nil},
		{supplies{{Unit: unit, Stage: world.OnRations}}, nil, pb.SupplyStage_SUPPLY_STAGE_RATIONS, nil},
		{supplies{{Unit: unit, Stage: world.StarvingUnit}}, stage(3), pb.SupplyStage_SUPPLY_STAGE_STARVING, nil},
		{nil, stage(0), 0, nil},
		{supplies{{Unit: unit, Dry: true}}, nil, 0, proto.Bool(true)},
		{supplies{{Unit: unit, Stage: world.OnRations, Dry: true}}, stage(1), pb.SupplyStage_SUPPLY_STAGE_RATIONS, nil},
		{nil, stage(0), 0, proto.Bool(false)},
	} {
		*stages = tt.stages
		v.Update(2)
		var want []*pb.UnitMove
		if tt.sent != nil || tt.dry != nil {
			want = []*pb.UnitMove{{Id: visibleIDs(t, v, 2)[unit], Column: 101, Row: 142, Supply: tt.sent, LacksGoods: tt.dry}}
		}
		got := owner.receive(t).GetMovedUnits()
		if !slices.EqualFunc(got, want, func(a, b *pb.UnitMove) bool { return proto.Equal(a, b) }) {
			t.Errorf("stages %v: the owner gets %v, want %v", tt.stages, got, want)
		}
		if moves := other.receive(t).GetMovedUnits(); len(moves) != 0 {
			t.Errorf("stages %v: another gets %v", tt.stages, moves)
		}
		if of(2).GetSupply() != tt.whole || of(1).GetSupply() != 0 ||
			of(2).GetLacksGoods() != (len(tt.stages) > 0 && tt.stages[0].Dry) || of(1).GetLacksGoods() {
			t.Errorf("stages %v: snapshots give %v and %v", tt.stages, of(2), of(1))
		}
	}
}
