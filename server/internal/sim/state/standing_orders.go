package state

import (
	"strings"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// standingWorld is what the standing orders see of a match and do in it. It knows nothing of who is connected.
type standingWorld struct {
	s    *State
	tick kernel.Tick
	// deposits holds those of each province once a rule asks, for lookup only.
	deposits map[world.ProvinceID][]world.Deposit
	// The rest is what standing_military.go keeps, once a rule asks.
	garrisons      map[military.Post]int // For lookup only.
	troops, struck [][]military.Troop    // By nation ID less 1. struck is nil also if nobody was hit.
	looked         bool                  // struck is known.
	planner        *military.Planner
}

// runStanding comes directly after the commands.
func runStanding(s *State, tick kernel.Tick, _ *kernel.Stream) error {
	return s.Standing.Run(&standingWorld{s: s, tick: tick}, tick)
}

func (w *standingWorld) Held(nation world.NationID, asset economy.Asset) kernel.Quantity {
	return w.s.Ledger.Balance(economy.NationAccount(nation), asset)
}

func (w *standingWorld) Committed(nation world.NationID) []economy.Amount {
	return w.s.Military.Commit(w.s.World, nation, w.s.Economy.Committed(w.s.World, nation))
}

func (w *standingWorld) Tenure(nation world.NationID, province world.ProvinceID) orders.Tenure {
	p, ok := w.s.World.Province(province)
	switch {
	case !ok || p.Owner != nation:
		return orders.Lost
	case p.Occupier != 0:
		return orders.Taken
	}
	return orders.Working
}

func (w *standingWorld) Staff(nation world.NationID, province world.ProvinceID, level economy.Level) economy.Staff {
	return w.s.Economy.Staff(nation, province, level)
}

// Train goes the way of the command TrainWorkers, and then says which of the workers a rule asked for.
func (w *standingWorld) Train(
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
	province string // Empty for a rule that is about none.
	nation   string // The same.
	make     ruleMaker
}

// named is what a command names by key, each 0 if it names none.
type named struct {
	province world.ProvinceID
	nation   world.NationID
}

// ruleMaker returns the rule of a command for what the command names.
type ruleMaker func(named) orders.Rule

func decodePutRule(m *pb.PutRule) (order, error) {
	o := putRule{number: m.GetRule(), on: m.GetOn()}
	var err error
	switch kind := m.GetKind().(type) {
	case *pb.PutRule_TrainWorkers:
		o.province = kind.TrainWorkers.GetProvince()
		o.make, err = trainRuleOf(kind.TrainWorkers)
	case *pb.PutRule_Buy:
		o.make, err = tradeRule(kind.Buy, true)
	case *pb.PutRule_Sell:
		o.make, err = tradeRule(kind.Sell, false)
	case *pb.PutRule_Build:
		o.province = kind.Build.GetProvince()
		o.make, err = buildRule(kind.Build)
	case *pb.PutRule_Recruit:
		o.province = kind.Recruit.GetProvince()
		o.make, err = recruitRule(kind.Recruit)
	case *pb.PutRule_Stance:
		o.province = kind.Stance.GetScope().GetProvince()
		o.make, err = stanceRule(kind.Stance)
	case *pb.PutRule_FallBack:
		o.province = kind.FallBack.GetScope().GetProvince()
		o.make, err = fallBackRule(kind.FallBack)
	case *pb.PutRule_AnswerProposals:
		o.nation = kind.AnswerProposals.GetNation()
		o.make, err = answerProposalsRule(kind.AnswerProposals)
	case *pb.PutRule_AnswerCalls:
		o.nation = kind.AnswerCalls.GetNation()
		o.make, err = answerCallsRule(kind.AnswerCalls)
	default:
		err = errNoKind
	}
	return o, err
}

func trainRuleOf(m *pb.TrainWorkersRule) (ruleMaker, error) {
	rule := orders.TrainWorkers{}
	switch m.GetLevel() {
	case pb.WorkerLevel_WORKER_LEVEL_ARTISAN:
		rule.Level = economy.Artisans
	case pb.WorkerLevel_WORKER_LEVEL_MASTER:
		rule.Level = economy.Masters
	default:
		return nil, errMissing
	}
	if m.GetProvince() == "" || m.GetCount() == 0 {
		return nil, errMissing
	}
	if m.GetCount() > economy.MaxTraining {
		return nil, errTooMany
	}
	rule.Count = uint16(m.GetCount()) //nolint:gosec // See above.
	return func(at named) orders.Rule {
		placed := rule
		placed.Province = at.province
		return &placed
	}, nil
}

// rule returns the rule that the command names, and whether there is such a province and nation.
func (o putRule) rule(s *State) (orders.Rule, bool) {
	var at named
	if o.nation != "" {
		id, ok := s.nationByKey(o.nation)
		if !ok {
			return nil, false
		}
		at.nation = id
	}
	if o.province == "" {
		return o.make(at), true
	}
	for p := range s.World.Provinces() {
		if p.Key == o.province {
			at.province = p.ID
			return o.make(at), true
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
	return ok && rule.Allowed(&standingWorld{s: s}, nation)
}

func (o putRule) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	rule, _ := o.rule(s)
	if !orders.Fits(rule, s.World) {
		return kernel.Malformed, nil
	}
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

// apply also takes back the offer of the rule, because no later run would.
func (o removeRule) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	if e, _ := s.Standing.Entry(nation, o.number); e.Offer != 0 {
		if err := (&standingWorld{s: s, tick: tick}).Withdraw(nation, e.Offer); err != nil {
			return 0, err
		}
	}
	return s.Standing.Remove(nation, o.number), nil
}
