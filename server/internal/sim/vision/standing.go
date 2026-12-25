package vision

import (
	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Standing says what the standing orders of each nation are.
type Standing interface {
	Reserves(nation world.NationID) []economy.Amount
	Rules(nation world.NationID) []orders.Entry
	// Revision changes whenever a reserve, a rule or its outcome does.
	Revision() uint64
}

// updateStanding looks at the standing orders again if anything about them has changed.
func (v *Vision) updateStanding() {
	if v.books.Standing != nil && v.books.Standing.Revision() != v.standingRevision {
		v.readStanding()
	}
}

// readStanding makes this part of every view, once for all connections of a nation. What did not change stays
// the same message. A nation gets only its own, and nothing says that others have any.
func (v *Vision) readStanding() {
	if v.books.Standing == nil {
		return
	}
	v.standingRevision = v.books.Standing.Revision()
	for id, s := range v.nations {
		if s != nil && !s.minor {
			now := v.viewStanding(world.NationID(id)) //nolint:gosec // An index.
			if s.standing == nil || !proto.Equal(s.standing, now) {
				s.standing = now
			}
		}
	}
}

// viewStanding is an allow-list too.
//
//nolint:gosec // Ticks have 32 bits for 27 years.
func (v *Vision) viewStanding(nation world.NationID) *pb.StandingOrders {
	sent := &pb.StandingOrders{Reserves: viewAmounts(v.books.Standing.Reserves(nation))}
	for _, e := range v.books.Standing.Rules(nation) {
		rule := &pb.StandingRule{
			Rule: e.Number, On: e.On,
			Outcome:   pb.RuleOutcome(e.Outcome), // The numbers are the same.
			SinceTick: uint32(e.Since),
		}
		if e.Offer != 0 {
			rule.Offer = v.issuer.id(nation, e.Offer|offerBit) // As in viewMarket.
		}
		switch r := e.Rule.(type) {
		case *orders.TrainWorkers:
			p, _ := v.world.Province(r.Province)
			rule.Kind = &pb.StandingRule_TrainWorkers{TrainWorkers: &pb.TrainWorkersRule{
				Province: p.Key, Level: pb.WorkerLevel(r.Level), Count: uint32(r.Count), // Also the same.
			}}
		case *orders.Trade:
			terms := &pb.TradeRule{Good: string(r.Good), Quantity: int64(r.Quantity), Price: r.Price, Stock: int64(r.Stock)}
			rule.Kind = &pb.StandingRule_Sell{Sell: terms}
			if r.Buy {
				rule.Kind = &pb.StandingRule_Buy{Buy: terms}
			}
		case *orders.Build:
			p, _ := v.world.Province(r.Province)
			build := &pb.BuildRule{Province: p.Key}
			for _, s := range r.Used() {
				build.Steps = append(build.Steps, &pb.BuildStep{Building: s.Building, Good: string(s.Good), Count: uint32(s.Count)})
			}
			rule.Kind = &pb.StandingRule_Build{Build: build}
		case *orders.Recruit:
			recruit := &pb.RecruitRule{Place: &pb.RecruitRule_Borders{Borders: true}, Unit: r.Unit, Count: uint32(r.Count)}
			if p, ok := v.world.Province(r.Province); ok {
				recruit.Place = &pb.RecruitRule_Province{Province: p.Key}
			}
			rule.Kind = &pb.StandingRule_Recruit{Recruit: recruit}
		case *orders.Stance:
			rule.Kind = &pb.StandingRule_Stance{Stance: &pb.StanceRule{Scope: v.viewScope(r.Scope), Stance: pb.Stance(r.Stance)}}
		case *orders.FallBack:
			rule.Kind = &pb.StandingRule_FallBack{FallBack: &pb.FallBackRule{
				Scope: v.viewScope(r.Scope), StrengthPercent: uint32(r.Percent),
			}}
		case *orders.AnswerProposals:
			from, _ := v.world.Nation(r.From)
			answers := &pb.AnswerProposalsRule{
				Nation: from.Key, Answer: pb.RuleAnswer(r.Reply), Relation: int32(r.Relation), // The numbers are the same.
			}
			for kind := range r.Terms.All() {
				answers.Terms = append(answers.Terms, pb.TreatyTermKind(kind))
			}
			rule.Kind = &pb.StandingRule_AnswerProposals{AnswerProposals: answers}
		case *orders.AnswerCalls:
			from, _ := v.world.Nation(r.From)
			rule.Kind = &pb.StandingRule_AnswerCalls{AnswerCalls: &pb.AnswerCallsRule{
				Nation: from.Key, Answer: pb.RuleAnswer(r.Reply), Relation: int32(r.Relation), Attacked: r.Attacked,
			}}
		}
		sent.Rules = append(sent.Rules, rule)
	}
	return sent
}

func (v *Vision) viewScope(s orders.Scope) *pb.UnitScope {
	if p, ok := v.world.Province(s.Province); ok {
		return &pb.UnitScope{Units: &pb.UnitScope_Province{Province: p.Key}}
	}
	return &pb.UnitScope{Units: &pb.UnitScope_Branch{Branch: pb.UnitBranch(s.Branch)}} // The numbers are the same.
}

// standingDelta returns the standing orders that replace those of a view, or nil if they are the same.
func standingDelta(before, now *pb.StandingOrders) *pb.StandingOrders {
	if before == now {
		return nil
	}
	return now
}
