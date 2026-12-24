package state

import (
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// embarkUnits names the units and the ship by the IDs in the view of the player.
type embarkUnits struct {
	unitList
	ship uint64
}

func decodeEmbarkUnits(m *pb.EmbarkUnits) (order, error) {
	list, err := newUnitList(m.GetUnits())
	if err == nil && m.GetShip() == 0 {
		err = errMissing
	}
	return embarkUnits{list, m.GetShip()}, err
}

func (o embarkUnits) owns(s *State, nation world.NationID) bool {
	_, ok := s.ownUnit(nation, o.ship)
	return ok && o.unitList.owns(s, nation)
}

func (o embarkUnits) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	ship, _ := s.ownUnit(nation, o.ship)
	return s.Military.Embark(s.World, s.sight(), o.units(s, nation), ship), nil
}

type disembarkShips struct {
	unitList
	hex world.Hex
}

func decodeDisembarkShips(m *pb.DisembarkShips) (order, error) {
	list, err := newUnitList(m.GetShips())
	if err != nil {
		return nil, err
	}
	hex, err := decodeHex(m.GetColumn(), m.GetRow())
	return disembarkShips{list, hex}, err
}

func (o disembarkShips) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	return s.Military.Disembark(s.World, s.sight(), o.units(s, nation), o.hex), nil
}
