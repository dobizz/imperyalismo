package state

import (
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

type recruitUnit struct{ province, unit string }

func decodeRecruitUnit(m *pb.RecruitUnit) (order, error) {
	if m.GetProvince() == "" || m.GetUnit() == "" {
		return nil, errMissing
	}
	return recruitUnit{m.GetProvince(), m.GetUnit()}, nil
}

func (o recruitUnit) owns(s *State, nation world.NationID) bool {
	_, ok := ownProvince(s, nation, o.province)
	return ok
}

func (o recruitUnit) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	id, _ := ownProvince(s, nation, o.province)
	return s.Military.Recruit(s.Economy, s.Ledger, nation, id, o.unit)
}

// recruitment is an entry of a recruitment queue.
type recruitment struct {
	province string
	entry    uint32
}

func newRecruitment(province string, entry uint32) (recruitment, error) {
	if province == "" || entry == 0 {
		return recruitment{}, errMissing
	}
	return recruitment{province, entry}, nil
}

func (o recruitment) owns(s *State, nation world.NationID) bool {
	id, ok := ownProvince(s, nation, o.province)
	return ok && s.Military.Queued(nation, id, o.entry)
}

type moveRecruitment struct {
	recruitment
	position uint32
}

func decodeMoveRecruitment(m *pb.MoveRecruitment) (order, error) {
	r, err := newRecruitment(m.GetProvince(), m.GetRecruitment())
	return moveRecruitment{r, m.GetPosition()}, err
}

func (o moveRecruitment) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	id, _ := ownProvince(s, nation, o.province)
	s.Military.MoveInQueue(id, o.entry, int(o.position))
	return kernel.Accepted, nil
}

type cancelRecruitment struct{ recruitment }

func decodeCancelRecruitment(m *pb.CancelRecruitment) (order, error) {
	r, err := newRecruitment(m.GetProvince(), m.GetRecruitment())
	return cancelRecruitment{r}, err
}

func (o cancelRecruitment) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	id, _ := ownProvince(s, nation, o.province)
	return kernel.Accepted, s.Military.Cancel(s.Economy, s.Ledger, id, o.entry)
}

// disbandUnit names the unit by the ID in the view of the player.
type disbandUnit struct{ unit uint64 }

func decodeDisbandUnit(m *pb.DisbandUnit) (order, error) {
	if m.GetUnit() == 0 {
		return nil, errMissing
	}
	return disbandUnit{m.GetUnit()}, nil
}

func (o disbandUnit) owns(s *State, nation world.NationID) bool {
	_, ok := s.ownUnit(nation, o.unit)
	return ok
}

func (o disbandUnit) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	u, _ := s.ownUnit(nation, o.unit)
	return s.Military.Disband(s.World, s.Economy, u)
}
