package state

import (
	"errors"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

var errUnits = errors.New("the command names no unit or too many")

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
	goal world.Hex
}

func decodeMoveUnits(m *pb.MoveUnits) (order, error) {
	list, err := newUnitList(m.GetUnits())
	if err != nil {
		return nil, err
	}
	if m.GetColumn() >= world.Width || m.GetRow() >= world.Height {
		return nil, world.ErrOffMap
	}
	goal, err := world.HexAt(int(m.GetColumn()), int(m.GetRow()))
	return moveUnits{list, goal}, err
}

func (o moveUnits) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	return s.Military.Move(s.known(nation), o.units(s, nation), o.goal), nil
}

type stopUnits struct{ unitList }

func decodeStopUnits(m *pb.StopUnits) (order, error) {
	list, err := newUnitList(m.GetUnits())
	return stopUnits{list}, err
}

func (o stopUnits) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	for _, u := range o.units(s, nation) {
		s.Military.Halt(u.ID)
	}
	return kernel.Accepted, nil
}
