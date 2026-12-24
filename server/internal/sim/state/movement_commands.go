package state

import (
	"errors"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

var (
	errUnits     = errors.New("the command names no unit or too many")
	errFormation = errors.New("the command names no known formation")
)

// unitList names units by the IDs in the view of the player, each once and in ascending order. An order
// about them takes all or none.
type unitList []uint64

func newUnitList(ids []uint64) (unitList, error) {
	if len(ids) == 0 || len(ids) > military.MaxUnitsPerOrder || slices.Contains(ids, 0) {
		return nil, errUnits
	}
	list := slices.Clone(ids)
	slices.Sort(list)
	return slices.Compact(list), nil
}

// owns gives the same answer for a unit that is missing, out of sight or of another nation.
func (l unitList) owns(s *State, nation world.NationID) bool {
	return !slices.ContainsFunc(l, func(id uint64) bool {
		_, ok := s.ownUnit(nation, id)
		return !ok
	})
}

// units returns the units of a list that the nation owns.
func (l unitList) units(s *State, nation world.NationID) []world.Unit {
	units := make([]world.Unit, len(l))
	for i, id := range l {
		units[i], _ = s.ownUnit(nation, id)
	}
	return units
}

type moveUnits struct {
	unitList
	goal   world.Hex
	manner military.Manner
}

// decodeHex reads a hex that must be on the map.
func decodeHex(column, row uint32) (world.Hex, error) {
	if column >= world.Width || row >= world.Height {
		return world.Hex{}, world.ErrOffMap
	}
	return world.HexAt(int(column), int(row))
}

func decodeMoveUnits(m *pb.MoveUnits) (order, error) {
	list, err := newUnitList(m.GetUnits())
	if err != nil {
		return nil, err
	}
	if _, ok := pb.Formation_name[int32(m.GetFormation())]; !ok {
		return nil, errFormation
	}
	goal, err := decodeHex(m.GetColumn(), m.GetRow())
	manner := military.Manner{Attack: m.GetAttack(), Together: m.GetFormation() == pb.Formation_FORMATION_TOGETHER}
	return moveUnits{list, goal, manner}, err
}

func (o moveUnits) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	return s.Military.Move(s.World, s.sight(), o.units(s, nation), o.goal, o.manner), nil
}

type stopUnits struct{ unitList }

func decodeStopUnits(m *pb.StopUnits) (order, error) {
	list, err := newUnitList(m.GetUnits())
	return stopUnits{list}, err
}

func (o stopUnits) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	units := o.units(s, nation)
	units = slices.DeleteFunc(units, func(u world.Unit) bool { return u.Carrier != 0 })
	if !slices.ContainsFunc(units, func(u world.Unit) bool { return s.Military.Obeys(u.ID) }) {
		return kernel.NotAble, nil
	}
	for _, u := range units {
		s.Military.Halt(u.ID)
	}
	return kernel.Accepted, nil
}
