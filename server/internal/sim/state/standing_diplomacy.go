package state

import (
	"cmp"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is what the rules that answer other nations do in a match, and how their commands are read.

func (w *standingWorld) Relation(nation, other world.NationID) int64 {
	relation, _ := w.s.Relations.Relation(nation, other)
	return relation
}

func (w *standingWorld) Proposals(nation world.NationID) []orders.Proposal {
	var list []orders.Proposal
	for _, t := range w.s.Treaties.OpenTo(w.tick, nation) {
		p := orders.Proposal{From: t.Proposer, Number: t.Number}
		for _, c := range t.Clauses {
			terms, asks := termsOf(c.Term)
			p.Terms |= terms
			p.Asks = p.Asks || asks
		}
		list = append(list, p)
	}
	return list
}

// termsOf returns the kind of a term, or none for a gift of the proposer. Everything else asks for something, and so
// does a term that is not known here.
func termsOf(term diplomacy.Term) (terms orders.Terms, asks bool) {
	switch t := term.(type) {
	case *diplomacy.Embassy:
		return orders.Embassy, false
	case *diplomacy.Trade:
		return orders.TradeAgreement, false
	case *diplomacy.Peace:
		return orders.Peace, false
	case *diplomacy.Pact:
		switch t.Level {
		case diplomacy.PactNonAggression:
			return orders.NonAggression, false
		case diplomacy.PactDefensive:
			return orders.Defensive, false
		case diplomacy.PactAlliance:
			return orders.Alliance, false
		}
	case *diplomacy.Payment:
		return 0, t.Payer != diplomacy.Proposer
	case *diplomacy.Subsidy:
		return 0, t.Payer != diplomacy.Proposer
	case *diplomacy.Technology:
		return 0, t.Giver != diplomacy.Proposer
	}
	return 0, true
}

// AnswerProposal goes the way of the commands AcceptTreaty and CloseTreatyProposal.
func (w *standingWorld) AnswerProposal(nation world.NationID, p orders.Proposal, accept bool) (kernel.Result, error) {
	command := treatyOrder{other: w.key(p.From), number: p.Number, run: (*State).closeProposal}
	if accept {
		command.run = (*State).accept
	}
	w.planner = nil // Who is hostile or allied may change.
	return command.apply(w.s, w.tick, nil, nation)
}

func (w *standingWorld) Calls(nation world.NationID) []orders.Call {
	calls := slices.DeleteFunc(w.s.Duties.Calls(nation), func(c diplomacy.Call) bool { return c.Called != nation })
	slices.SortFunc(calls, func(a, b diplomacy.Call) int {
		return cmp.Or(cmp.Compare(a.Until, b.Until), cmp.Compare(a.Caller, b.Caller), cmp.Compare(a.Enemy, b.Enemy))
	})
	var list []orders.Call
	for _, c := range calls {
		list = append(list, orders.Call{Caller: c.Caller, Enemy: c.Enemy, Attacked: w.s.Wars.Attacked(c.Caller, c.Enemy)})
	}
	return list
}

// AnswerCall goes the way of the command AnswerCall.
func (w *standingWorld) AnswerCall(nation world.NationID, c orders.Call, join bool) (kernel.Result, error) {
	w.planner = nil // As in AnswerProposal.
	return answerCall{w.key(c.Caller), w.key(c.Enemy), join}.apply(w.s, w.tick, nil, nation)
}

func (w *standingWorld) key(id world.NationID) string {
	n, _ := w.s.World.Nation(id)
	return n.Key
}

// decodeAttitude leaves out the nation, which is not known yet. The numbers of the replies are the same, and
// [orders.Fits] checks the relation.
func decodeAttitude(answer pb.RuleAnswer, relation int32) (orders.Attitude, error) {
	switch answer {
	case pb.RuleAnswer_RULE_ANSWER_ACCEPT, pb.RuleAnswer_RULE_ANSWER_REFUSE, pb.RuleAnswer_RULE_ANSWER_LEAVE:
		return orders.Attitude{Reply: orders.Reply(answer), Relation: int64(relation)}, nil //nolint:gosec // From 1 to 3.
	}
	return orders.Attitude{}, errMissing
}

func answerProposalsRule(m *pb.AnswerProposalsRule) (ruleMaker, error) {
	attitude, err := decodeAttitude(m.GetAnswer(), m.GetRelation())
	if err != nil {
		return nil, err
	}
	rule := orders.AnswerProposals{Attitude: attitude}
	for _, kind := range m.GetTerms() { // The second time of a kind ends the list, however long it is.
		term := orders.TermOf(int(kind))
		if term == 0 || rule.Terms&term != 0 {
			return nil, errTerm
		}
		rule.Terms |= term
	}
	return func(at named) orders.Rule {
		about := rule
		about.From = at.nation
		return &about
	}, nil
}

func answerCallsRule(m *pb.AnswerCallsRule) (ruleMaker, error) {
	attitude, err := decodeAttitude(m.GetAnswer(), m.GetRelation())
	return func(at named) orders.Rule {
		attitude.From = at.nation
		return &orders.AnswerCalls{Attitude: attitude, Attacked: m.GetAttacked()}
	}, err
}
