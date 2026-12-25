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
	errTarget    = errors.New("the command names no target")
	errWaypoints = errors.New("a patrol needs from 1 to 8 waypoints")
	errWard      = errors.New("the command names nothing to guard, or a unit that guards itself")
	errStance    = errors.New("the command names no stance")
)

type attackUnit struct {
	unitList
	target uint64
}

func decodeAttackUnit(m *pb.AttackUnit) (order, error) {
	list, err := newUnitList(m.GetUnits())
	if err == nil && m.GetTarget() == 0 {
		err = errTarget
	}
	return attackUnit{list, m.GetTarget()}, err
}

// owns gives the same answer for a target that is missing, out of sight or the nation's own.
func (o attackUnit) owns(s *State, nation world.NationID) bool {
	_, ok := s.vision.Vision().Contact(nation, o.target)
	return ok && o.unitList.owns(s, nation)
}

// apply refuses a target of a nation at peace. Its owner can be seen, so the answer tells nothing.
func (o attackUnit) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	target, _ := s.vision.Vision().Contact(nation, o.target)
	if !s.hostile(nation, target.Owner) {
		return kernel.NotAble, nil
	}
	return s.Military.Attack(s.World, s.sight(), o.units(s, nation), target), nil
}

type patrolUnits struct {
	unitList
	waypoints []world.Hex
}

func decodePatrolUnits(m *pb.PatrolUnits) (order, error) {
	list, err := newUnitList(m.GetUnits())
	if err != nil {
		return nil, err
	}
	if n := len(m.GetWaypoints()); n < 1 || n > military.MaxWaypoints {
		return nil, errWaypoints
	}
	waypoints := make([]world.Hex, len(m.GetWaypoints()))
	for i, w := range m.GetWaypoints() {
		if waypoints[i], err = decodeHex(w.GetColumn(), w.GetRow()); err != nil {
			return nil, err
		}
	}
	return patrolUnits{list, waypoints}, nil
}

func (o patrolUnits) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	return s.Military.Patrol(s.World, s.sight(), o.units(s, nation), o.waypoints), nil
}

// guardUnits is about a unit if ward is not 0, and otherwise about a hex.
type guardUnits struct {
	unitList
	ward uint64
	hex  world.Hex
}

func decodeGuardUnits(m *pb.GuardUnits) (order, error) {
	list, err := newUnitList(m.GetUnits())
	if err != nil {
		return nil, err
	}
	o := guardUnits{unitList: list, ward: m.GetUnit()}
	if m.GetHex() != nil {
		o.hex, err = decodeHex(m.GetHex().GetColumn(), m.GetHex().GetRow())
		return o, err
	}
	if o.ward == 0 || slices.Contains(list, o.ward) {
		return nil, errWard
	}
	return o, nil
}

func (o guardUnits) owns(s *State, nation world.NationID) bool {
	if o.ward != 0 {
		if _, ok := s.ownUnit(nation, o.ward); !ok {
			return false
		}
	}
	return o.unitList.owns(s, nation)
}

func (o guardUnits) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	if o.ward == 0 {
		return s.Military.GuardHex(s.World, s.sight(), o.units(s, nation), o.hex), nil
	}
	ward, _ := s.ownUnit(nation, o.ward)
	return s.Military.GuardUnit(s.World, s.sight(), o.units(s, nation), ward), nil
}

type setStance struct {
	unitList
	stance world.Stance
}

func decodeSetStance(m *pb.SetStance) (order, error) {
	list, err := newUnitList(m.GetUnits())
	if err != nil {
		return nil, err
	}
	stance, err := decodeStance(m.GetStance())
	if err != nil {
		return nil, err
	}
	return setStance{list, stance}, nil
}

func decodeStance(sent pb.Stance) (world.Stance, error) {
	switch sent {
	case pb.Stance_STANCE_HOLD:
		return world.HoldStance, nil
	case pb.Stance_STANCE_DEFENSIVE:
		return world.DefensiveStance, nil
	case pb.Stance_STANCE_AGGRESSIVE:
		return world.AggressiveStance, nil
	}
	return 0, errStance
}

func (o setStance) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	units := slices.DeleteFunc(o.units(s, nation), func(u world.Unit) bool { return u.Carrier != 0 })
	if len(units) == 0 {
		return kernel.NotAble, nil
	}
	for _, u := range units {
		s.Military.SetStance(u, o.stance)
	}
	return kernel.Accepted, nil
}
