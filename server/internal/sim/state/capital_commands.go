package state

import (
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

type moveCapital struct{ province string }

func decodeMoveCapital(m *pb.MoveCapital) (order, error) {
	if m.GetProvince() == "" {
		return nil, errMissing
	}
	return moveCapital{m.GetProvince()}, nil
}

func (o moveCapital) owns(s *State, nation world.NationID) bool {
	_, ok := ownProvince(s, nation, o.province)
	return ok
}

func (o moveCapital) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	id, _ := ownProvince(s, nation, o.province)
	return s.Economy.MoveCapital(s.World, nation, id), nil
}

type cancelCapitalMove struct{}

func (cancelCapitalMove) owns(s *State, nation world.NationID) bool {
	return s.Economy.MovingCapital(nation) != 0
}

func (cancelCapitalMove) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	return kernel.Accepted, s.Economy.CancelCapitalMove(s.Ledger, nation)
}
