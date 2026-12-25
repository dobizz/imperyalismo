package vision

import (
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// rulebook is a Standing in which the test says what there is.
type rulebook struct {
	reserves map[world.NationID][]economy.Amount
	rules    map[world.NationID][]orders.Entry
	revision uint64
}

func (b *rulebook) Reserves(n world.NationID) []economy.Amount { return b.reserves[n] }
func (b *rulebook) Rules(n world.NationID) []orders.Entry      { return b.rules[n] }
func (b *rulebook) Revision() uint64                           { return b.revision }

// The numbers of outcomes and levels are those of the protocol.
func TestStandingNumbersMatchTheProtocol(t *testing.T) {
	t.Parallel()
	for outcome, sent := range map[orders.Outcome]pb.RuleOutcome{
		orders.NotRun:       pb.RuleOutcome_RULE_OUTCOME_UNSPECIFIED,
		orders.Done:         pb.RuleOutcome_RULE_OUTCOME_DONE,
		orders.NothingToDo:  pb.RuleOutcome_RULE_OUTCOME_NOTHING_TO_DO,
		orders.Reserved:     pb.RuleOutcome_RULE_OUTCOME_RESERVE,
		orders.NoStock:      pb.RuleOutcome_RULE_OUTCOME_NO_STOCK,
		orders.ProvinceLost: pb.RuleOutcome_RULE_OUTCOME_PROVINCE_LOST,
		orders.Occupied:     pb.RuleOutcome_RULE_OUTCOME_OCCUPIED,
		orders.NotPossible:  pb.RuleOutcome_RULE_OUTCOME_NOT_POSSIBLE,
		orders.Hungry:       pb.RuleOutcome_RULE_OUTCOME_HUNGER,
		orders.Insolvent:    pb.RuleOutcome_RULE_OUTCOME_INSOLVENT,
		orders.NoWorkers:    pb.RuleOutcome_RULE_OUTCOME_NO_WORKERS,
		orders.OfferOpen:    pb.RuleOutcome_RULE_OUTCOME_OFFER_OPEN,
		orders.Withdrawn:    pb.RuleOutcome_RULE_OUTCOME_OFFER_WITHDRAWN,
		orders.OfferLimit:   pb.RuleOutcome_RULE_OUTCOME_OFFER_LIMIT,
		orders.InDebt:       pb.RuleOutcome_RULE_OUTCOME_IN_DEBT,
		orders.NoSite:       pb.RuleOutcome_RULE_OUTCOME_NO_SITE,
		orders.NoUnit:       pb.RuleOutcome_RULE_OUTCOME_NO_UNIT,
		orders.NoRefuge:     pb.RuleOutcome_RULE_OUTCOME_NO_REFUGE,
	} {
		if pb.RuleOutcome(outcome) != sent {
			t.Errorf("outcome %d is %v", outcome, sent)
		}
	}
	if pb.WorkerLevel(economy.Artisans) != pb.WorkerLevel_WORKER_LEVEL_ARTISAN ||
		pb.WorkerLevel(economy.Masters) != pb.WorkerLevel_WORKER_LEVEL_MASTER {
		t.Error("the levels differ")
	}
	if pb.UnitBranch(orders.Land) != pb.UnitBranch_UNIT_BRANCH_LAND || pb.UnitBranch(orders.Navy) != pb.UnitBranch_UNIT_BRANCH_SEA {
		t.Error("the branches differ")
	}
	for reply, sent := range map[orders.Reply]pb.RuleAnswer{
		orders.Agree: pb.RuleAnswer_RULE_ANSWER_ACCEPT, orders.Refuse: pb.RuleAnswer_RULE_ANSWER_REFUSE, orders.Leave: pb.RuleAnswer_RULE_ANSWER_LEAVE,
	} {
		if pb.RuleAnswer(reply) != sent {
			t.Errorf("reply %d is %v", reply, sent)
		}
	}
	for term, sent := range map[orders.Terms]pb.TreatyTermKind{
		orders.Embassy:        pb.TreatyTermKind_TREATY_TERM_KIND_EMBASSY,
		orders.TradeAgreement: pb.TreatyTermKind_TREATY_TERM_KIND_TRADE_AGREEMENT,
		orders.NonAggression:  pb.TreatyTermKind_TREATY_TERM_KIND_NON_AGGRESSION_PACT,
		orders.Defensive:      pb.TreatyTermKind_TREATY_TERM_KIND_DEFENSIVE_PACT,
		orders.Alliance:       pb.TreatyTermKind_TREATY_TERM_KIND_ALLIANCE,
		orders.Peace:          pb.TreatyTermKind_TREATY_TERM_KIND_PEACE,
	} {
		if orders.TermOf(int(sent)) != term {
			t.Errorf("term %d is %v", term, sent)
		}
	}
}

// Each nation gets its own reserves and rules, and they change only when the book says so.
func TestStandingInViews(t *testing.T) {
	t.Parallel()
	m := newMarket(t)
	var ids []world.NationID
	for n := range m.w.Nations() {
		ids = append(ids, n.ID)
	}
	a, b := ids[0], ids[1]
	n, _ := m.w.Nation(a)
	capital, _ := m.w.Province(n.Capital)
	books := &rulebook{
		reserves: map[world.NationID][]economy.Amount{a: {{Asset: economy.Money, Amount: 3}}},
		rules: map[world.NationID][]orders.Entry{a: {{
			Number: 4, On: true, Outcome: orders.Done, Since: 300,
			Rule: &orders.TrainWorkers{Province: n.Capital, Level: economy.Masters, Count: 2},
		}, {
			Number: 5, Offer: 7, Rule: &orders.Trade{Buy: true, Good: "wool", Quantity: 1000, Price: 2, Stock: 3},
		}, {
			Number: 6, Rule: &orders.Trade{Good: "iron", Quantity: 2000, Price: 3, Stock: 4},
		}, {
			Number: 7, Rule: &orders.Build{Province: n.Capital, Steps: [orders.MaxSteps]orders.Step{
				{Building: "road", Count: 2}, {Building: "mine", Good: "gold", Count: 1},
			}},
		}, {
			Number: 8, Rule: &orders.Recruit{Province: n.Capital, Unit: "pikemen", Count: 3},
		}, {
			Number: 9, Rule: &orders.Recruit{Unit: "archers", Count: 4},
		}, {
			Number: 10, Rule: &orders.Stance{Scope: orders.Scope{Branch: orders.Navy}, Stance: world.HoldStance},
		}, {
			Number: 11, Outcome: orders.NoRefuge, Rule: &orders.FallBack{Scope: orders.Scope{Province: n.Capital}, Percent: 40},
		}, {
			Number: 12, Rule: &orders.AnswerProposals{
				Attitude: orders.Attitude{Reply: orders.Refuse, From: b, Relation: -20}, Terms: orders.Embassy | orders.Peace,
			},
		}, {
			Number: 13, Rule: &orders.AnswerCalls{Attitude: orders.Attitude{Reply: orders.Agree, Relation: 30}, Attacked: true},
		}}},
	}
	m.books.Standing = books
	m.v.Follow(m.books)
	view, _ := m.v.Snapshot(a)
	proposer, _ := m.w.Nation(b)
	want := &pb.StandingOrders{
		Reserves: []*pb.Stock{{Amount: 3}},
		Rules: []*pb.StandingRule{{
			Rule: 4, On: true, Outcome: pb.RuleOutcome_RULE_OUTCOME_DONE, SinceTick: 300,
			Kind: &pb.StandingRule_TrainWorkers{TrainWorkers: &pb.TrainWorkersRule{
				Province: capital.Key, Level: pb.WorkerLevel_WORKER_LEVEL_MASTER, Count: 2,
			}},
		}, {
			Rule: 5, Offer: m.v.issuer.id(a, 7|offerBit),
			Kind: &pb.StandingRule_Buy{Buy: &pb.TradeRule{Good: "wool", Quantity: 1000, Price: 2, Stock: 3}},
		}, {
			Rule: 6, Kind: &pb.StandingRule_Sell{Sell: &pb.TradeRule{Good: "iron", Quantity: 2000, Price: 3, Stock: 4}},
		}, {
			Rule: 7, Kind: &pb.StandingRule_Build{Build: &pb.BuildRule{Province: capital.Key, Steps: []*pb.BuildStep{
				{Building: "road", Count: 2}, {Building: "mine", Good: "gold", Count: 1},
			}}},
		}, {
			Rule: 8, Kind: &pb.StandingRule_Recruit{Recruit: &pb.RecruitRule{
				Place: &pb.RecruitRule_Province{Province: capital.Key}, Unit: "pikemen", Count: 3,
			}},
		}, {
			Rule: 9, Kind: &pb.StandingRule_Recruit{Recruit: &pb.RecruitRule{
				Place: &pb.RecruitRule_Borders{Borders: true}, Unit: "archers", Count: 4,
			}},
		}, {
			Rule: 10, Kind: &pb.StandingRule_Stance{Stance: &pb.StanceRule{
				Scope:  &pb.UnitScope{Units: &pb.UnitScope_Branch{Branch: pb.UnitBranch_UNIT_BRANCH_SEA}},
				Stance: pb.Stance_STANCE_HOLD,
			}},
		}, {
			Rule: 11, Outcome: pb.RuleOutcome_RULE_OUTCOME_NO_REFUGE, Kind: &pb.StandingRule_FallBack{FallBack: &pb.FallBackRule{
				Scope: &pb.UnitScope{Units: &pb.UnitScope_Province{Province: capital.Key}}, StrengthPercent: 40,
			}},
		}, {
			Rule: 12, Kind: &pb.StandingRule_AnswerProposals{AnswerProposals: &pb.AnswerProposalsRule{
				Nation: proposer.Key, Answer: pb.RuleAnswer_RULE_ANSWER_REFUSE, Relation: -20,
				Terms: []pb.TreatyTermKind{pb.TreatyTermKind_TREATY_TERM_KIND_EMBASSY, pb.TreatyTermKind_TREATY_TERM_KIND_PEACE},
			}},
		}, {
			Rule: 13, Kind: &pb.StandingRule_AnswerCalls{AnswerCalls: &pb.AnswerCallsRule{
				Answer: pb.RuleAnswer_RULE_ANSWER_ACCEPT, Relation: 30, Attacked: true,
			}},
		}},
	}
	if !proto.Equal(view.GetStandingOrders(), want) {
		t.Fatalf("standing orders = %v", view.GetStandingOrders())
	}
	if other, _ := m.v.Snapshot(b); proto.Size(other.GetStandingOrders()) != 0 {
		t.Errorf("another nation has %v", other.GetStandingOrders())
	}
	before := view.GetStandingOrders()
	books.reserves[a] = nil
	m.v.updateStanding()
	if again, _ := m.v.Snapshot(a); again.GetStandingOrders() != before {
		t.Error("they were read again without a change")
	}
	books.revision++
	m.v.updateStanding()
	again, _ := m.v.Snapshot(a)
	if len(again.GetStandingOrders().GetReserves()) != 0 || standingDelta(before, again.GetStandingOrders()) == nil {
		t.Error("the change is not there")
	}
	// What did not change stays the same message.
	books.revision++
	m.v.updateStanding()
	if same, _ := m.v.Snapshot(a); standingDelta(again.GetStandingOrders(), same.GetStandingOrders()) != nil {
		t.Error("nothing changed, and yet there is a delta")
	}
}
