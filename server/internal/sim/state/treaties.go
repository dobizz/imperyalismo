package state

import (
	"errors"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

var errTerm = errors.New("a term of the treaty is not complete")

// treatyOrder is any command about a treaty with another nation.
type treatyOrder struct {
	other string // The key of the other nation.
	// number is that of an existing treaty, or 0 for a new one.
	number uint32
	run    func(s *State, tick kernel.Tick, nation, other world.NationID, number uint32) error
}

// owns gives the same answer for a nation that is not in the match, for a treaty that does not exist, and
// for one that is no business of the nation.
func (o treatyOrder) owns(s *State, nation world.NationID) bool {
	other, ok := s.nationByKey(o.other)
	if !ok || other == nation {
		return false
	}
	_, exists := s.Treaties.Get(nation, other, o.number)
	return exists || o.number == 0
}

func (o treatyOrder) apply(
	s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID,
) (kernel.Result, error) {
	other, _ := s.nationByKey(o.other)
	err := o.run(s, tick, nation, other, o.number)
	switch {
	case err == nil:
		return kernel.Accepted, nil
	case errors.Is(err, diplomacy.ErrTerms):
		return kernel.Malformed, nil
	case errors.Is(err, diplomacy.ErrNoTreaty):
		return kernel.InvalidTarget, nil
	case errors.Is(err, diplomacy.ErrLimit), errors.Is(err, diplomacy.ErrCannotPay),
		errors.Is(err, diplomacy.ErrKnowledge):
		return kernel.NotAble, nil
	}
	return 0, err
}

func (s *State) nationByKey(key string) (world.NationID, bool) {
	for n := range s.World.Nations() {
		if n.Key == key {
			return n.ID, true
		}
	}
	return 0, false
}

func decodePropose(m *pb.ProposeTreaty) (order, error) {
	terms, err := decodeTerms(m.GetTerms())
	if err != nil {
		return nil, err
	}
	return treatyOrder{m.GetNation(), 0, func(s *State, tick kernel.Tick, nation, other world.NationID, _ uint32) error {
		_, err := s.Treaties.Propose(tick, s.Ledger, nation, other, terms)
		return err
	}}, nil
}

func decodeCounter(m *pb.CounterTreaty) (order, error) {
	terms, err := decodeTerms(m.GetTerms())
	if err != nil {
		return nil, err
	}
	return existingTreaty(m, func(s *State, tick kernel.Tick, nation, other world.NationID, number uint32) error {
		_, err := s.Treaties.Counter(tick, s.Ledger, nation, other, number, terms)
		return err
	})
}

func decodeAccept(m *pb.AcceptTreaty) (order, error) {
	return existingTreaty(m, func(s *State, tick kernel.Tick, nation, other world.NationID, number uint32) error {
		return s.Treaties.Accept(tick, s.Ledger, nation, other, number)
	})
}

func decodeClose(m *pb.CloseTreatyProposal) (order, error) {
	return existingTreaty(m, func(s *State, tick kernel.Tick, nation, other world.NationID, number uint32) error {
		return s.Treaties.Close(tick, s.Ledger, nation, other, number)
	})
}

func decodeBreak(m *pb.BreakTreaty) (order, error) {
	return existingTreaty(m, func(s *State, _ kernel.Tick, nation, other world.NationID, number uint32) error {
		return s.Treaties.Break(s.Ledger, s.Relations, nation, other, number)
	})
}

func existingTreaty(
	m interface {
		GetNation() string
		GetNumber() uint32
	},
	run func(*State, kernel.Tick, world.NationID, world.NationID, uint32) error,
) (order, error) {
	if m.GetNumber() == 0 {
		return nil, errors.New("the command names no treaty")
	}
	return treatyOrder{m.GetNation(), m.GetNumber(), run}, nil
}

// decodeTerms reads the terms of a proposal, whose sender is the proposer. The treaty engine checks them
// against the content.
func decodeTerms(list []*pb.TreatyTerm) ([]diplomacy.Term, error) {
	var terms []diplomacy.Term
	for _, m := range list {
		var term diplomacy.Term
		var err error
		switch kind := m.GetTerm().(type) {
		case *pb.TreatyTerm_Payment:
			term, err = decodePayment(kind.Payment)
		case *pb.TreatyTerm_Technology:
			term, err = decodeTechnology(kind.Technology)
		default:
			err = errTerm
		}
		if err != nil {
			return nil, err
		}
		terms = append(terms, term)
	}
	if len(terms) == 0 {
		return nil, errTerm
	}
	return terms, nil
}

func decodeSide(side pb.TreatySide) (diplomacy.Side, error) {
	switch side {
	case pb.TreatySide_TREATY_SIDE_SENDER:
		return diplomacy.Proposer, nil
	case pb.TreatySide_TREATY_SIDE_OTHER:
		return diplomacy.Recipient, nil
	}
	return 0, errTerm
}

func decodePayment(p *pb.TreatyPayment) (diplomacy.Term, error) {
	payer, err := decodeSide(p.GetPayer())
	if err != nil {
		return nil, err
	}
	term := &diplomacy.Payment{Payer: payer, Hours: int64(p.GetAfterHours())}
	switch asset := p.GetAsset().(type) {
	case *pb.TreatyPayment_Money:
		term.Asset, term.Amount = economy.Money, kernel.Quantity(asset.Money)
	case *pb.TreatyPayment_Good:
		term.Asset, term.Amount = economy.Asset(asset.Good.GetGood()), kernel.Quantity(asset.Good.GetAmount())
		if term.Asset == economy.Money { // Money has one spelling.
			return nil, errTerm
		}
	default:
		return nil, errTerm
	}
	return term, nil
}

func decodeTechnology(m *pb.TreatyTechnology) (diplomacy.Term, error) {
	giver, err := decodeSide(m.GetGiver())
	if err != nil || m.GetTechnology() == "" {
		return nil, errTerm
	}
	return &diplomacy.Technology{Giver: giver, Tech: content.TechRef(m.GetTechnology())}, nil
}
