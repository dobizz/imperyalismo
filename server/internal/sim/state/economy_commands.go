package state

import (
	"errors"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

var (
	errMissing = errors.New("the command lacks a value")
	errTooMany = errors.New("the command asks for too much")
)

// ownProvince returns the province with a key, if the nation owns it. It does not say whether a province
// is missing or foreign.
func ownProvince(s *State, nation world.NationID, key string) (world.ProvinceID, bool) {
	for p := range s.World.Provinces() {
		if p.Key == key {
			return p.ID, p.Owner == nation
		}
	}
	return 0, false
}

type queueBuilding struct {
	province, building string
	good               economy.Asset
}

func decodeQueueBuilding(m *pb.QueueBuilding) (order, error) {
	if m.GetProvince() == "" || m.GetBuilding() == "" {
		return nil, errMissing
	}
	return queueBuilding{m.GetProvince(), m.GetBuilding(), economy.Asset(m.GetGood())}, nil
}

func (o queueBuilding) owns(s *State, nation world.NationID) bool {
	_, ok := ownProvince(s, nation, o.province)
	return ok
}

func (o queueBuilding) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	id, _ := ownProvince(s, nation, o.province)
	return s.Economy.QueueBuilding(s.World, s.Ledger, nation, id, o.building, o.good)
}

// construction is an entry of a construction queue.
type construction struct {
	province string
	entry    uint32
}

func newConstruction(province string, entry uint32) (construction, error) {
	if province == "" || entry == 0 {
		return construction{}, errMissing
	}
	return construction{province, entry}, nil
}

func (o construction) owns(s *State, nation world.NationID) bool {
	id, ok := ownProvince(s, nation, o.province)
	return ok && s.Economy.Queued(nation, id, o.entry)
}

type moveConstruction struct {
	construction
	position uint32
}

func decodeMoveConstruction(m *pb.MoveConstruction) (order, error) {
	c, err := newConstruction(m.GetProvince(), m.GetConstruction())
	return moveConstruction{c, m.GetPosition()}, err
}

func (o moveConstruction) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	id, _ := ownProvince(s, nation, o.province)
	s.Economy.MoveInQueue(id, o.entry, int(o.position))
	return kernel.Accepted, nil
}

type cancelConstruction struct{ construction }

func decodeCancelConstruction(m *pb.CancelConstruction) (order, error) {
	c, err := newConstruction(m.GetProvince(), m.GetConstruction())
	return cancelConstruction{c}, err
}

func (o cancelConstruction) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	id, _ := ownProvince(s, nation, o.province)
	return kernel.Accepted, s.Economy.CancelBuilding(s.Ledger, id, o.entry)
}

type trainWorkers struct {
	province          string
	artisans, masters uint16
}

func decodeTrainWorkers(m *pb.TrainWorkers) (order, error) {
	if m.GetProvince() == "" {
		return nil, errMissing
	}
	if max(m.GetArtisans(), m.GetMasters()) > economy.MaxTraining {
		return nil, errTooMany
	}
	return trainWorkers{m.GetProvince(), uint16(m.GetArtisans()), uint16(m.GetMasters())}, nil //nolint:gosec // See above.
}

func (o trainWorkers) owns(s *State, nation world.NationID) bool {
	_, ok := ownProvince(s, nation, o.province)
	return ok
}

func (o trainWorkers) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	id, _ := ownProvince(s, nation, o.province)
	return kernel.Accepted, s.Economy.Train(s.Ledger, nation, id, o.artisans, o.masters)
}
