package state

import (
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

type prospect struct{ province string }

func decodeProspect(m *pb.ProspectProvince) (order, error) {
	if m.GetProvince() == "" {
		return nil, errMissing
	}
	return prospect{m.GetProvince()}, nil
}

func (o prospect) owns(s *State, nation world.NationID) bool {
	_, ok := ownProvince(s, nation, o.province)
	return ok
}

func (o prospect) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	id, _ := ownProvince(s, nation, o.province)
	return s.Economy.ProspectProvince(s.Ledger, nation, id)
}

type cancelProspecting struct{ province string }

func decodeCancelProspecting(m *pb.CancelProspecting) (order, error) {
	if m.GetProvince() == "" {
		return nil, errMissing
	}
	return cancelProspecting{m.GetProvince()}, nil
}

func (o cancelProspecting) owns(s *State, nation world.NationID) bool {
	id, ok := ownProvince(s, nation, o.province)
	return ok && s.Economy.Prospecting(nation, id)
}

func (o cancelProspecting) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	id, _ := ownProvince(s, nation, o.province)
	return kernel.Accepted, s.Economy.CancelProspecting(s.Ledger, id)
}
