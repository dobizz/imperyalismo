package state

import (
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is what the rules about units do in a match, and how their commands are read. No rule adds, removes or
// moves a unit at once, so what is worked out here holds for all rules of a tick.

func (w *standingWorld) Borders(nation world.NationID) []world.ProvinceID {
	return w.s.Military.Borders(w.s.World, w.s.sight(), nation)
}

func (w *standingWorld) Garrison(nation world.NationID, province world.ProvinceID, unit string) int {
	if w.garrisons == nil {
		w.garrisons = military.Garrisons(w.s.World)
	}
	return w.garrisons[military.Post{Nation: nation, Province: province, Unit: unit}]
}

func (w *standingWorld) Muster(nation world.NationID, province world.ProvinceID, unit string) military.Muster {
	return w.s.Military.Muster(w.s.Economy, nation, province, unit)
}

// Recruit goes the way of the command RecruitUnit, and then says that a rule asked for it.
func (w *standingWorld) Recruit(nation world.NationID, province world.ProvinceID, unit string) (kernel.Result, error) {
	p, _ := w.s.World.Province(province)
	command := recruitUnit{p.Key, unit}
	if !command.owns(w.s, nation) {
		return kernel.InvalidTarget, nil
	}
	result, err := command.apply(w.s, w.tick, nil, nation)
	if err == nil && result == kernel.Accepted {
		w.s.Military.BindRecruit(province)
	}
	return result, err
}

func (w *standingWorld) Troops(nation world.NationID) []military.Troop {
	if w.troops == nil {
		w.troops = w.s.Military.Troops(w.s.World)
	}
	return w.troops[nation-1]
}

func (w *standingWorld) SetStance(units []military.Troop, stance world.Stance) {
	for _, u := range units {
		w.s.Military.SetStance(u.Unit, stance)
	}
}

func (w *standingWorld) Struck(nation world.NationID) []military.Troop {
	if !w.looked {
		w.struck, w.looked = w.s.Military.Struck(w.s.World), true
	}
	if w.struck == nil {
		return nil
	}
	return w.struck[nation-1]
}

// plan returns the planner of this tick.
func (w *standingWorld) plan() *military.Planner {
	if w.planner == nil {
		w.planner = w.s.Military.Planner(w.s.World, w.s.sight(), w.tick)
	}
	return w.planner
}

func (w *standingWorld) MayPlan(nation world.NationID, failed bool) bool {
	return w.plan().Free(nation, failed)
}

func (w *standingWorld) Sheltered(u military.Troop) bool { return w.plan().Sheltered(u) }

func (w *standingWorld) Refuge(nation world.NationID, armies [][]military.Troop) (found bool, leave func()) {
	flight := w.plan().Refuge(nation, armies)
	return flight.Found(), func() { w.plan().FallBack(flight) }
}

func recruitRule(m *pb.RecruitRule) (ruleMaker, error) {
	if m.GetUnit() == "" || m.GetCount() == 0 || (m.GetProvince() == "") != m.GetBorders() {
		return nil, errMissing
	}
	if m.GetCount() > orders.MaxRecruits {
		return nil, errTooMany
	}
	rule := orders.Recruit{Unit: m.GetUnit(), Count: uint8(m.GetCount())} //nolint:gosec // See above.
	return func(id world.ProvinceID) orders.Rule {
		placed := rule
		placed.Province = id
		return &placed
	}, nil
}

// decodeScope reads the units of a rule. It leaves out their province, which is not known yet.
func decodeScope(m *pb.UnitScope) (orders.Scope, error) {
	switch m.GetBranch() {
	case pb.UnitBranch_UNIT_BRANCH_LAND:
		return orders.Scope{Branch: orders.Land}, nil
	case pb.UnitBranch_UNIT_BRANCH_SEA:
		return orders.Scope{Branch: orders.Navy}, nil
	}
	if m.GetProvince() == "" {
		return orders.Scope{}, errMissing
	}
	return orders.Scope{}, nil
}

func stanceRule(m *pb.StanceRule) (ruleMaker, error) {
	scope, err := decodeScope(m.GetScope())
	if err != nil {
		return nil, err
	}
	stance, err := decodeStance(m.GetStance())
	return func(id world.ProvinceID) orders.Rule {
		return &orders.Stance{Scope: orders.Scope{Branch: scope.Branch, Province: id}, Stance: stance}
	}, err
}

func fallBackRule(m *pb.FallBackRule) (ruleMaker, error) {
	if m.GetStrengthPercent() > orders.MaxFallBack {
		return nil, errTooMany
	}
	scope, err := decodeScope(m.GetScope())
	percent := uint8(m.GetStrengthPercent()) //nolint:gosec // See above.
	return func(id world.ProvinceID) orders.Rule {
		return &orders.FallBack{Scope: orders.Scope{Branch: scope.Branch, Province: id}, Percent: percent}
	}, err
}
