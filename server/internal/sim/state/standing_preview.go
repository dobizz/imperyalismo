package state

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// A preview runs the standing orders of one nation on a private copy of the match and throws the copy away. So it does
// what the next run does, because it is the same code, and nothing of it can reach the match.

var errPreview = errors.New("a draft of reserves or a place that makes no sense")

// draft is what a player wants to try, read as the commands would be.
type draft struct {
	rule     *putRule
	position *uint32
	reserves []order
}

func decodeDraft(m *pb.PreviewOrders) (d draft, err error) {
	if m.GetDraft() != nil {
		o, err := decodePutRule(m.GetDraft())
		if err != nil {
			return draft{}, err
		}
		rule, _ := o.(putRule) // It is nothing else.
		d.rule = &rule
	}
	if d.position = m.Position; d.position != nil && d.rule == nil { //nolint:protogetter // Whether it is there matters.
		return draft{}, errPreview
	}
	goods := map[string]bool{} // For lookup only.
	for _, r := range m.GetReserves() {
		o, err := decodeSetReserve(r)
		if err != nil {
			return draft{}, err
		}
		if goods[r.GetGood()] {
			return draft{}, errPreview
		}
		goods[r.GetGood()] = true
		d.reserves = append(d.reserves, o)
	}
	return d, nil
}

// PreviewOrders finds out what the standing orders of the nation in a seat would do, with a draft of the player on top,
// if all kinds of rules ran in the next tick. It copies what that needs. The slow part is left to run, which may be
// called once, in another goroutine, while the match goes on. ok is false for a seat without a nation.
//
// An error means that the copy did not work. It says nothing about the match, and must not be shown to the player.
func (m *Match) PreviewOrders(
	seat kernel.Seat, request *pb.PreviewOrders,
) (run func() (*pb.OrdersPreview, error), ok bool, err error) {
	t, ok, err := m.trial(seat, request)
	if !ok || err != nil {
		return nil, ok, err
	}
	return func() (*pb.OrdersPreview, error) {
		_, err := t.run()
		return t.answer, err
	}, true, nil
}

// trial is a preview that has all that it needs of the match.
type trial struct {
	draft
	answer       *pb.OrdersPreview
	set          *content.Set
	data, memory []byte
	nation       world.NationID
	tick         kernel.Tick
	atWar        func(nation, other world.NationID) bool
}

func (m *Match) trial(seat kernel.Seat, request *pb.PreviewOrders) (t trial, ok bool, err error) {
	s := m.State()
	nation, ok := s.Nation(seat)
	if !ok {
		return t, false, nil
	}
	t = trial{
		answer: &pb.OrdersPreview{
			Nonce: request.GetNonce(), Tick: uint32(m.Tick()), //nolint:gosec // 32 bits last 27 years.
			Code: pb.PreviewResultCode_PREVIEW_RESULT_CODE_DONE,
		},
		set: s.World.Content(), nation: nation, tick: m.Tick() + 1, atWar: s.atWar,
	}
	if t.draft, err = decodeDraft(request); err != nil { // Then nothing has to be copied.
		t.answer.Code = pb.PreviewResultCode_PREVIEW_RESULT_CODE_MALFORMED
		return t, true, nil
	}
	if t.data, err = kernel.Encode(s); err != nil {
		return t, true, fmt.Errorf("preview: %w", err)
	}
	t.memory = m.vision.Vision().AppendMemoryOf(nil, nation)
	return t, true, nil
}

// run fills in the answer. It returns the copy of the match as the rules left it, which nobody needs but a test.
func (t trial) run() (*State, error) {
	if t.answer.GetCode() != pb.PreviewResultCode_PREVIEW_RESULT_CODE_DONE {
		return nil, nil
	}
	s, err := open(t.set, t.data, t.memory)
	if err != nil {
		return nil, fmt.Errorf("preview: %w", err)
	}
	s.atWar = t.atWar
	result, number, err := t.put(s, t.tick, t.nation)
	if err != nil {
		return nil, fmt.Errorf("preview: %w", err)
	}
	if result != kernel.Accepted {
		t.answer.Code = previewCode(result)
		return s, nil
	}
	w := &recorder{standingWorld: &standingWorld{s: s, tick: t.tick}, costs: map[economy.Asset]kernel.Quantity{}}
	err = s.Standing.RunNow(w, t.nation, t.tick, func(e orders.Entry) {
		p := &pb.RulePreview{Rule: e.Number, Draft: e.Number == number, On: e.On, Effects: w.effects, Costs: w.sum()}
		if p.GetDraft() {
			p.Rule = t.rule.number
		}
		if e.On {
			p.Outcome = pb.RuleOutcome(e.Outcome) // The numbers are the same.
		}
		t.answer.Rules = append(t.answer.Rules, p)
		w.effects = nil
		clear(w.costs)
	})
	if err != nil {
		return nil, fmt.Errorf("preview: %w", err)
	}
	return s, nil
}

// open returns a copy of a match for the rules of one nation. It has no loop and no commands, and no nation gets a view.
func open(set *content.Set, data, memory []byte) (*State, error) {
	params, err := visionParams(set)
	if err != nil {
		return nil, err
	}
	s := blank(set)
	s.vision = vision.NewSystem(params)
	if err := kernel.Decode(data, s); err != nil {
		return nil, err
	}
	s.vision.Load(memory)
	return s, s.vision.Attach(s.World, vision.Books{Espionage: s.Espionage, Armies: armyBook{s}})
}

// put changes the standing orders as the commands of the player would, and returns the number of the rule of the draft,
// or 0 if there is none.
func (d draft) put(s *State, tick kernel.Tick, nation world.NationID) (result kernel.Result, number uint32, err error) {
	for _, o := range d.reserves {
		if result, err := o.apply(s, tick, nil, nation); err != nil || result != kernel.Accepted {
			return result, 0, err
		}
	}
	if d.rule == nil {
		return kernel.Accepted, 0, nil
	}
	if !d.rule.owns(s, nation) {
		return kernel.InvalidTarget, 0, nil
	}
	if result, err := d.rule.apply(s, tick, nil, nation); err != nil || result != kernel.Accepted {
		return result, 0, err
	}
	if number = d.rule.number; number == 0 {
		rules := s.Standing.Rules(nation)
		number = rules[len(rules)-1].Number
	}
	if d.position != nil {
		s.Standing.Move(nation, number, int(*d.position))
	}
	return kernel.Accepted, number, nil
}

func previewCode(r kernel.Result) pb.PreviewResultCode {
	switch r {
	case kernel.InvalidTarget:
		return pb.PreviewResultCode_PREVIEW_RESULT_CODE_INVALID_TARGET
	case kernel.NotAble:
		return pb.PreviewResultCode_PREVIEW_RESULT_CODE_NOT_ABLE
	}
	return pb.PreviewResultCode_PREVIEW_RESULT_CODE_MALFORMED
}

// recorder does what the rules do in a match, and notes what came of it and what it costs.
type recorder struct {
	*standingWorld
	effects []*pb.RuleEffect
	costs   map[economy.Asset]kernel.Quantity // Read only by sum, which sorts.
}

func (r *recorder) pay(cost []economy.Amount) {
	for _, c := range cost {
		r.costs[c.Asset] += c.Amount
	}
}

// sum returns the costs in the order of the assets, of which money has no name.
func (r *recorder) sum() []*pb.Stock {
	var list []*pb.Stock
	for asset, amount := range r.costs {
		if amount == 0 {
			continue
		}
		good := string(asset)
		if asset == economy.Money {
			good = ""
		}
		list = append(list, &pb.Stock{Good: good, Amount: int64(amount)})
	}
	slices.SortFunc(list, func(a, b *pb.Stock) int { return cmp.Compare(a.GetGood(), b.GetGood()) })
	return list
}

func (r *recorder) Train(
	nation world.NationID, province world.ProvinceID, level economy.Level, more int,
) (kernel.Result, error) {
	cost := r.Staff(nation, province, level).Cost
	result, err := r.standingWorld.Train(nation, province, level, more)
	if err == nil && result == kernel.Accepted {
		for range more {
			r.pay(cost)
		}
		r.effects = append(r.effects, &pb.RuleEffect{Effect: &pb.RuleEffect_Workers{Workers: &pb.WorkersOrdered{
			Province: r.place(province), Level: pb.WorkerLevel(level), Count: uint32(more), //nolint:gosec // At most MaxTraining.
		}}})
	}
	return result, err
}

func (r *recorder) Post(
	nation world.NationID, buy bool, good economy.Asset, quantity kernel.Quantity, price int64,
) (uint64, kernel.Result, error) {
	offer, result, err := r.standingWorld.Post(nation, buy, good, quantity, price)
	if err == nil && result == kernel.Accepted {
		cost := economy.Amount{Asset: good, Amount: quantity}
		if buy {
			cost = economy.Amount{Asset: economy.Money, Amount: quantity / kernel.One * kernel.Quantity(price)}
		}
		r.pay([]economy.Amount{cost})
		r.effects = append(r.effects, &pb.RuleEffect{Effect: &pb.RuleEffect_Offer{Offer: &pb.OfferPosted{
			Buy: buy, Good: string(good), Quantity: int64(quantity), Price: price,
		}}})
	}
	return offer, result, err
}

func (r *recorder) Withdraw(nation world.NationID, offer uint64) error {
	r.effects = append(r.effects, &pb.RuleEffect{Effect: &pb.RuleEffect_TakenBack{TakenBack: &pb.OfferTakenBack{}}})
	return r.standingWorld.Withdraw(nation, offer)
}

func (r *recorder) Build(
	nation world.NationID, province world.ProvinceID, building string, good economy.Asset,
) (kernel.Result, error) {
	cost := r.Prospect(nation, province, building, good).Cost
	result, err := r.standingWorld.Build(nation, province, building, good)
	if err == nil && result == kernel.Accepted {
		r.pay(cost)
		r.effects = append(r.effects, &pb.RuleEffect{Effect: &pb.RuleEffect_Building{Building: &pb.BuildingOrdered{
			Province: r.place(province), Building: building, Good: string(good),
		}}})
	}
	return result, err
}

// Recruit is called for each unit, those of a province one after the other.
func (r *recorder) Recruit(nation world.NationID, province world.ProvinceID, unit string) (kernel.Result, error) {
	cost := r.Muster(nation, province, unit).Cost
	result, err := r.standingWorld.Recruit(nation, province, unit)
	if err != nil || result != kernel.Accepted {
		return result, err
	}
	r.pay(cost)
	place := r.place(province)
	if len(r.effects) > 0 {
		if last := r.effects[len(r.effects)-1].GetUnits(); last.GetProvince() == place {
			last.Count++
			return result, nil
		}
	}
	r.effects = append(r.effects, &pb.RuleEffect{Effect: &pb.RuleEffect_Units{Units: &pb.UnitsOrdered{
		Province: place, Unit: unit, Count: 1,
	}}})
	return result, nil
}

func (r *recorder) SetStance(units []military.Troop, stance world.Stance) {
	r.standingWorld.SetStance(units, stance)
	r.effects = append(r.effects, &pb.RuleEffect{Effect: &pb.RuleEffect_Stance{Stance: &pb.StanceGiven{
		Stance: pb.Stance(stance), Units: uint32(len(units)), //nolint:gosec // The numbers are the same.
	}}})
}

// Refuge counts the units that leave once they do.
func (r *recorder) Refuge(nation world.NationID, armies [][]military.Troop) (found bool, leave func()) {
	flight := r.plan().Refuge(nation, armies)
	return flight.Found(), func() {
		if leaving := r.plan().FallBack(flight); leaving > 0 {
			r.effects = append(r.effects, &pb.RuleEffect{Effect: &pb.RuleEffect_FallBack{FallBack: &pb.UnitsFallBack{
				Units: uint32(leaving), //nolint:gosec // Positive.
			}}})
		}
	}
}

func (r *recorder) AnswerProposal(nation world.NationID, p orders.Proposal, accept bool) (kernel.Result, error) {
	result, err := r.standingWorld.AnswerProposal(nation, p, accept)
	if err == nil && result == kernel.Accepted {
		r.effects = append(r.effects, &pb.RuleEffect{Effect: &pb.RuleEffect_Proposal{Proposal: &pb.ProposalAnswered{
			Nation: r.key(p.From), Number: p.Number, Accepted: accept,
		}}})
	}
	return result, err
}

func (r *recorder) AnswerCall(nation world.NationID, c orders.Call, join bool) (kernel.Result, error) {
	result, err := r.standingWorld.AnswerCall(nation, c, join)
	if err == nil && result == kernel.Accepted {
		r.effects = append(r.effects, &pb.RuleEffect{Effect: &pb.RuleEffect_Call{Call: &pb.CallAnswered{
			Caller: r.key(c.Caller), Enemy: r.key(c.Enemy), Joined: join,
		}}})
	}
	return result, err
}

func (r *recorder) place(id world.ProvinceID) string {
	p, _ := r.s.World.Province(id)
	return p.Key
}
