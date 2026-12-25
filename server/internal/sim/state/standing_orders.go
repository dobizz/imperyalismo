package state

import (
	"strings"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// standingWorld is what the standing orders see of a match and do in it. It knows nothing of who is connected.
type standingWorld struct {
	s    *State
	tick kernel.Tick
}

// runStanding comes directly after the commands.
func runStanding(s *State, tick kernel.Tick, _ *kernel.Stream) error {
	return s.Standing.Run(standingWorld{s, tick}, tick)
}

func (w standingWorld) Held(nation world.NationID, asset economy.Asset) kernel.Quantity {
	return w.s.Ledger.Balance(economy.NationAccount(nation), asset)
}

func (w standingWorld) Committed(nation world.NationID) []economy.Amount {
	return w.s.Economy.Committed(w.s.World, nation)
}

func (w standingWorld) Tenure(nation world.NationID, province world.ProvinceID) orders.Tenure {
	p, ok := w.s.World.Province(province)
	switch {
	case !ok || p.Owner != nation:
		return orders.Lost
	case p.Occupier != 0:
		return orders.Taken
	}
	return orders.Working
}

func (w standingWorld) Staff(nation world.NationID, province world.ProvinceID, level economy.Level) economy.Staff {
	return w.s.Economy.Staff(nation, province, level)
}

// Train goes the way of the command TrainWorkers, and then says which of the workers a rule asked for.
func (w standingWorld) Train(
	nation world.NationID, province world.ProvinceID, level economy.Level, more int,
) (kernel.Result, error) {
	artisans, masters := w.Staff(nation, province, economy.Artisans), w.Staff(nation, province, economy.Masters)
	to := &artisans
	if level == economy.Masters {
		to = &masters
	}
	to.Waiting += more
	to.Ruled += more
	if more <= 0 || to.Waiting > economy.MaxTraining {
		return kernel.NotAble, nil
	}
	p, _ := w.s.World.Province(province)
	command := trainWorkers{p.Key, uint16(artisans.Waiting), uint16(masters.Waiting)} //nolint:gosec // At most MaxTraining.
	if !command.owns(w.s, nation) {
		return kernel.InvalidTarget, nil
	}
	result, err := command.apply(w.s, w.tick, nil, nation)
	if err == nil && result == kernel.Accepted {
		w.s.Economy.Bind(province, artisans.Ruled, masters.Ruled)
	}
	return result, err
}

type setReserve struct {
	asset  economy.Asset
	amount kernel.Quantity
}

func decodeSetReserve(m *pb.SetReserve) (order, error) {
	amount := kernel.Quantity(m.GetAmount())
	if amount < 0 || amount > orders.MaxReserve {
		return nil, errTooMany
	}
	switch good := m.GetGood(); {
	case good == "":
		return setReserve{economy.Money, amount}, nil
	case strings.HasPrefix(good, "$"): // Money has no name in the protocol.
		return nil, errMissing
	default:
		return setReserve{economy.Asset(good), amount}, nil
	}
}

// owns is true for every good, because all goods are public.
func (setReserve) owns(*State, world.NationID) bool { return true }

func (o setReserve) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	result := s.Standing.SetReserve(nation, o.asset, o.amount)
	if result == kernel.Accepted {
		s.Economy.Reconsider() // What the training of a rule waits for may have changed.
	}
	return result, nil
}

type putRule struct {
	number   uint32
	on       bool
	province string
	level    economy.Level
	count    uint16
}

func decodePutRule(m *pb.PutRule) (order, error) {
	o := putRule{number: m.GetRule(), on: m.GetOn()}
	train := m.GetTrainWorkers()
	if train == nil {
		return nil, errNoKind
	}
	switch train.GetLevel() {
	case pb.WorkerLevel_WORKER_LEVEL_ARTISAN:
		o.level = economy.Artisans
	case pb.WorkerLevel_WORKER_LEVEL_MASTER:
		o.level = economy.Masters
	default:
		return nil, errMissing
	}
	if train.GetProvince() == "" || train.GetCount() == 0 {
		return nil, errMissing
	}
	if train.GetCount() > economy.MaxTraining {
		return nil, errTooMany
	}
	o.province, o.count = train.GetProvince(), uint16(train.GetCount()) //nolint:gosec // See above.
	return o, nil
}

// rule returns the rule that the command names, and whether there is such a province.
func (o putRule) rule(s *State) (orders.Rule, bool) {
	for p := range s.World.Provinces() {
		if p.Key == o.province {
			return &orders.TrainWorkers{Province: p.ID, Level: o.level, Count: o.count}, true
		}
	}
	return nil, false
}

// owns lets a rule be put again as it is, for a province that is lost too, so that it can be turned off.
func (o putRule) owns(s *State, nation world.NationID) bool {
	rule, ok := o.rule(s)
	if o.number != 0 {
		old, found := s.Standing.Entry(nation, o.number)
		if !found {
			return false
		}
		if ok && orders.Same(old.Rule, rule) {
			return true
		}
	}
	return ok && rule.Allowed(standingWorld{s: s}, nation)
}

func (o putRule) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	rule, _ := o.rule(s)
	return s.Standing.Put(nation, o.number, o.on, rule), nil
}

type moveRule struct{ number, position uint32 }

func decodeMoveRule(m *pb.MoveRule) (order, error) {
	if m.GetRule() == 0 {
		return nil, errMissing
	}
	return moveRule{m.GetRule(), m.GetPosition()}, nil
}

func (o moveRule) owns(s *State, nation world.NationID) bool {
	_, ok := s.Standing.Entry(nation, o.number)
	return ok
}

func (o moveRule) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	return s.Standing.Move(nation, o.number, int(o.position)), nil
}

type removeRule struct{ number uint32 }

func decodeRemoveRule(m *pb.RemoveRule) (order, error) {
	if m.GetRule() == 0 {
		return nil, errMissing
	}
	return removeRule{m.GetRule()}, nil
}

func (o removeRule) owns(s *State, nation world.NationID) bool {
	_, ok := s.Standing.Entry(nation, o.number)
	return ok
}

func (o removeRule) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	return s.Standing.Remove(nation, o.number), nil
}
