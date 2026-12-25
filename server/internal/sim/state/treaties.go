package state

import (
	"errors"
	"slices"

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
	// thirds are the keys of the other nations that the terms name.
	thirds []string
	run    func(s *State, tick kernel.Tick, nation, other world.NationID, number uint32) error
}

// owns gives the same answer for a nation that is not in the match, for a treaty that does not exist, and
// for one that is no business of the nation.
func (o treatyOrder) owns(s *State, nation world.NationID) bool {
	other, ok := s.nationByKey(nation, o.other)
	if !ok || other == nation {
		return false
	}
	if slices.ContainsFunc(o.thirds, func(key string) bool { _, ok := s.playerByKey(key); return !ok }) {
		return false
	}
	_, exists := s.Treaties.Get(nation, other, o.number)
	return exists || o.number == 0
}

func (o treatyOrder) apply(
	s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID,
) (kernel.Result, error) {
	other, _ := s.nationByKey(nation, o.other)
	err := o.run(s, tick, nation, other, o.number)
	switch {
	case err == nil:
		return kernel.Accepted, nil
	case errors.Is(err, diplomacy.ErrTerms):
		return kernel.Malformed, nil
	case errors.Is(err, diplomacy.ErrNoTreaty):
		return kernel.InvalidTarget, nil
	case errors.Is(err, diplomacy.ErrLimit), errors.Is(err, diplomacy.ErrCannotPay), errors.Is(err, diplomacy.ErrCredit),
		errors.Is(err, diplomacy.ErrKnowledge), errors.Is(err, diplomacy.ErrEmbassy),
		errors.Is(err, diplomacy.ErrDuplicate), errors.Is(err, diplomacy.ErrAtWar), errors.Is(err, diplomacy.ErrAtPeace),
		errors.Is(err, diplomacy.ErrVassal), errors.Is(err, diplomacy.ErrAnnexation):
		return kernel.NotAble, nil
	}
	return 0, err
}

// nationByKey returns the nation that a nation means by a key. A minor nation that it does not know is not there.
func (s *State) nationByKey(nation world.NationID, key string) (world.NationID, bool) {
	for n := range s.World.Nations() {
		if n.Key == key && (!n.Minor || s.Courts.Met(nation, n.ID)) {
			return n.ID, true
		}
	}
	return 0, false
}

// playerByKey returns a nation that has a seat, for what cannot be about a minor one.
func (s *State) playerByKey(key string) (world.NationID, bool) {
	for n := range s.World.Players() {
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
	return treatyOrder{m.GetNation(), 0, terms.thirds, func(
		s *State, tick kernel.Tick, nation, other world.NationID, _ uint32,
	) error {
		if s.World.IsMinor(other) && s.Courts.Fate(other) != diplomacy.Free {
			return diplomacy.ErrNoTreaty
		}
		number, err := s.Treaties.Propose(tick, s.Ledger, nation, other, terms.in(s))
		if err != nil || !s.World.IsMinor(other) {
			return err
		}
		return s.replyOf(tick, other, nation, number, terms.list)
	}}, nil
}

func decodeCounter(m *pb.CounterTreaty) (order, error) {
	terms, err := decodeTerms(m.GetTerms())
	if err != nil {
		return nil, err
	}
	o, err := existingTreaty(m, func(s *State, tick kernel.Tick, nation, other world.NationID, number uint32) error {
		_, err := s.Treaties.Counter(tick, s.Ledger, nation, other, number, terms.in(s))
		return err
	})
	if err != nil {
		return nil, err
	}
	o.thirds = terms.thirds
	return o, nil
}

func decodeAccept(m *pb.AcceptTreaty) (order, error) {
	return orderOf(existingTreaty(m, (*State).accept))
}

func decodeClose(m *pb.CloseTreatyProposal) (order, error) {
	return orderOf(existingTreaty(m, (*State).closeProposal))
}

func (s *State) closeProposal(tick kernel.Tick, nation, other world.NationID, number uint32) error {
	return s.Treaties.Close(tick, s.Ledger, nation, other, number)
}

func decodeBreak(m *pb.BreakTreaty) (order, error) {
	return orderOf(existingTreaty(m, func(s *State, tick kernel.Tick, nation, other world.NationID, number uint32) error {
		if err := s.Treaties.Break(tick, s.Ledger, s.Relations, nation, other, number); err != nil {
			return err
		}
		s.settleDuties(tick)
		return nil
	}))
}

// orderOf keeps a failure from being an order that is not nil.
func orderOf(o treatyOrder, err error) (order, error) {
	if err != nil {
		return nil, err
	}
	return o, nil
}

func existingTreaty(
	m interface {
		GetNation() string
		GetNumber() uint32
	},
	run func(*State, kernel.Tick, world.NationID, world.NationID, uint32) error,
) (treatyOrder, error) {
	if m.GetNumber() == 0 {
		return treatyOrder{}, errors.New("the command names no treaty")
	}
	return treatyOrder{other: m.GetNation(), number: m.GetNumber(), run: run}, nil
}

// sentTerms are the terms of a proposal as far as they can be read without a match.
type sentTerms struct {
	list []diplomacy.Term
	// thirds are the keys of the nations that the embargoes in the list are on, in their order.
	thirds []string
}

// in returns the terms for the treaty engine, with the IDs of the third nations. All keys must be of the match.
func (t sentTerms) in(s *State) []diplomacy.Term {
	list := slices.Clone(t.list)
	next := 0
	for i, term := range list {
		if embargo, ok := term.(*diplomacy.Embargo); ok {
			resolved := *embargo
			resolved.Target, _ = s.playerByKey(t.thirds[next])
			list[i] = &resolved
			next++
		}
	}
	return list
}

// decodeTerms reads the terms of a proposal, whose sender is the proposer. The treaty engine checks them
// against the content.
func decodeTerms(list []*pb.TreatyTerm) (sentTerms, error) {
	var terms sentTerms
	for _, m := range list {
		var term diplomacy.Term
		var err error
		switch kind := m.GetTerm().(type) {
		case *pb.TreatyTerm_Payment:
			term, err = decodePayment(kind.Payment)
		case *pb.TreatyTerm_Technology:
			term, err = decodeTechnology(kind.Technology)
		case *pb.TreatyTerm_Embassy:
			term = diplomacy.NewEmbassy(int64(kind.Embassy.GetHours()))
		case *pb.TreatyTerm_TradeAgreement:
			term = diplomacy.NewTrade(int64(kind.TradeAgreement.GetHours()))
		case *pb.TreatyTerm_Embargo:
			e := kind.Embargo
			term = diplomacy.NewEmbargo(e.GetSender(), e.GetOther(), 0, int64(e.GetHours()))
			if e.GetNation() == "" {
				err = errTerm
			}
			terms.thirds = append(terms.thirds, e.GetNation())
		case *pb.TreatyTerm_Subsidy:
			term, err = decodeSubsidy(kind.Subsidy)
		case *pb.TreatyTerm_Loan:
			term, err = decodeLoan(kind.Loan)
		case *pb.TreatyTerm_Peace:
			term = diplomacy.NewPeace()
		case *pb.TreatyTerm_NonAggressionPact:
			term = diplomacy.NewPact(diplomacy.PactNonAggression, int64(kind.NonAggressionPact.GetHours()))
		case *pb.TreatyTerm_DefensivePact:
			term = diplomacy.NewPact(diplomacy.PactDefensive, int64(kind.DefensivePact.GetHours()))
		case *pb.TreatyTerm_Alliance:
			term = diplomacy.NewPact(diplomacy.PactAlliance, int64(kind.Alliance.GetHours()))
		case *pb.TreatyTerm_Vassalage:
			var vassal diplomacy.Side
			vassal, err = decodeSide(kind.Vassalage.GetVassal())
			term = &diplomacy.Vassalage{Vassal: vassal, Tribute: int64(kind.Vassalage.GetTributePercent())}
		case *pb.TreatyTerm_Annexation:
			var vassal diplomacy.Side
			vassal, err = decodeSide(kind.Annexation.GetVassal())
			term = &diplomacy.Annexation{Vassal: vassal}
		default:
			err = errTerm
		}
		if err != nil {
			return sentTerms{}, err
		}
		terms.list = append(terms.list, term)
	}
	if len(terms.list) == 0 {
		return sentTerms{}, errTerm
	}
	if len(terms.thirds) > kernel.MaxSeats { // A treaty names each third nation once.
		return sentTerms{}, errTooMany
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

func decodeSubsidy(m *pb.TreatySubsidy) (diplomacy.Term, error) {
	payer, err := decodeSide(m.GetPayer())
	if err != nil {
		return nil, err
	}
	var asset economy.Asset
	var amount kernel.Quantity
	switch a := m.GetAsset().(type) {
	case *pb.TreatySubsidy_Money:
		asset, amount = economy.Money, kernel.Quantity(a.Money)
	case *pb.TreatySubsidy_Good:
		asset, amount = economy.Asset(a.Good.GetGood()), kernel.Quantity(a.Good.GetAmount())
		if asset == economy.Money { // Money has one spelling.
			return nil, errTerm
		}
	default:
		return nil, errTerm
	}
	return diplomacy.NewSubsidy(payer, asset, amount, int64(m.GetEveryHours()), int64(m.GetTimes())), nil
}

func decodeLoan(m *pb.TreatyLoan) (diplomacy.Term, error) {
	lender, err := decodeSide(m.GetLender())
	if err != nil {
		return nil, err
	}
	return diplomacy.NewLoan(
		lender, kernel.Quantity(m.GetAmount()), kernel.Quantity(m.GetRepayment()),
		int64(m.GetEveryHours()), int64(m.GetInstalments()),
	), nil
}
