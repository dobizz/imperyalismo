package vision

import (
	"cmp"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Relations says how the nations stand.
type Relations interface {
	// Standings returns the reputation of every nation, and only the relations that the given one has itself.
	Standings(nation world.NationID) []diplomacy.Standing
	// Revision changes whenever one of these does.
	Revision() uint64
}

// Treaties says which treaties and proposals each nation has a part in.
type Treaties interface {
	Papers(nation world.NationID) []diplomacy.Paper
	// PaperRevision changes whenever one of these does.
	PaperRevision() uint64
}

// The names of the causes are those of the balance numbers, so each has its place in the view here.
var viewCauses = map[diplomacy.Cause]pb.DiplomaticCause{ // For lookup only.
	diplomacy.TradeAgreement:    pb.DiplomaticCause_DIPLOMATIC_CAUSE_TRADE_AGREEMENT,
	diplomacy.TradeCompleted:    pb.DiplomaticCause_DIPLOMATIC_CAUSE_TRADE_COMPLETED,
	diplomacy.EmbassyOpened:     pb.DiplomaticCause_DIPLOMATIC_CAUSE_EMBASSY_OPENED,
	diplomacy.NonAggressionPact: pb.DiplomaticCause_DIPLOMATIC_CAUSE_NON_AGGRESSION_PACT,
	diplomacy.DefensivePact:     pb.DiplomaticCause_DIPLOMATIC_CAUSE_DEFENSIVE_PACT,
	diplomacy.Alliance:          pb.DiplomaticCause_DIPLOMATIC_CAUSE_ALLIANCE,
	diplomacy.RoyalMarriage:     pb.DiplomaticCause_DIPLOMATIC_CAUSE_ROYAL_MARRIAGE,
	diplomacy.Gift:              pb.DiplomaticCause_DIPLOMATIC_CAUSE_GIFT,
	diplomacy.TreatyKept:        pb.DiplomaticCause_DIPLOMATIC_CAUSE_TREATY_KEPT,
	diplomacy.CallHonoured:      pb.DiplomaticCause_DIPLOMATIC_CAUSE_CALL_HONOURED,
	diplomacy.PeaceSigned:       pb.DiplomaticCause_DIPLOMATIC_CAUSE_PEACE_SIGNED,
	diplomacy.CauseEmbargo:      pb.DiplomaticCause_DIPLOMATIC_CAUSE_EMBARGO,
	diplomacy.LoanDefault:       pb.DiplomaticCause_DIPLOMATIC_CAUSE_LOAN_DEFAULT,
	diplomacy.SpyCaught:         pb.DiplomaticCause_DIPLOMATIC_CAUSE_SPY_CAUGHT,
	diplomacy.CallRefused:       pb.DiplomaticCause_DIPLOMATIC_CAUSE_CALL_REFUSED,
	diplomacy.TreatyBroken:      pb.DiplomaticCause_DIPLOMATIC_CAUSE_TREATY_BROKEN,
	diplomacy.WarDeclared:       pb.DiplomaticCause_DIPLOMATIC_CAUSE_WAR_DECLARED,
	diplomacy.WarWithoutCause:   pb.DiplomaticCause_DIPLOMATIC_CAUSE_WAR_WITHOUT_CAUSE,
	diplomacy.MinorConquered:    pb.DiplomaticCause_DIPLOMATIC_CAUSE_MINOR_CONQUERED,
	diplomacy.Condemned:         pb.DiplomaticCause_DIPLOMATIC_CAUSE_CONDEMNED,
}

// readRelations makes the part about relations and reputations of every view, if one of them has changed.
func (v *Vision) readRelations() {
	if v.books.Relations == nil || v.relationRevision == v.books.Relations.Revision()+1 {
		return
	}
	v.relationRevision = v.books.Relations.Revision() + 1
	for id, s := range v.nations {
		if s == nil || s.minor {
			continue
		}
		now := v.viewRelations(world.NationID(id), v.books.Relations.Standings(world.NationID(id))) //nolint:gosec // An index.
		if relationsDelta(s.relations, now) != nil {
			s.relations = now
		}
	}
}

//nolint:gosec // Relations and reputations are at most a few hundred points.
func (v *Vision) viewRelations(viewer world.NationID, standings []diplomacy.Standing) []*pb.Relation {
	list := make([]*pb.Relation, 0, len(standings))
	for _, s := range standings {
		if v.hides(viewer, s.Nation) {
			continue
		}
		list = append(list, &pb.Relation{
			Nation: v.nationKey(s.Nation), Relation: int32(s.Relation), Causes: viewPoints(s.Causes),
			Reputation: uint32(s.Reputation), ReputationCauses: viewPoints(s.ReputationCauses),
		})
	}
	slices.SortFunc(list, compareRelations)
	return list
}

func viewPoints(list []diplomacy.Points) []*pb.CausePoints {
	var points []*pb.CausePoints
	for _, p := range list {
		points = append(points, &pb.CausePoints{Cause: viewCauses[p.Cause], Points: int32(p.Points)}) //nolint:gosec // Few.
	}
	return points
}

func compareRelations(a, b *pb.Relation) int { return cmp.Compare(a.GetNation(), b.GetNation()) }

func equalRelations(a, b *pb.Relation) bool { return proto.Equal(a, b) } // At most one for each nation.

// relationsDelta returns the entries that changed, or nil. No entry ever goes.
func relationsDelta(before, now []*pb.Relation) []*pb.Relation {
	if len(before) > 0 && len(now) > 0 && &before[0] == &now[0] { // The same list, as in most ticks.
		return nil
	}
	changed, _ := changes(before, now, compareRelations, equalRelations)
	return changed
}

// readTreaties makes the part about treaties and proposals of every view, if one of them has changed.
func (v *Vision) readTreaties() {
	if v.books.Treaties == nil || v.treatyRevision == v.books.Treaties.PaperRevision()+1 {
		return
	}
	v.treatyRevision = v.books.Treaties.PaperRevision() + 1
	for id, s := range v.nations {
		if s == nil || s.minor {
			continue
		}
		now := v.viewTreaties(v.books.Treaties.Papers(world.NationID(id))) //nolint:gosec // An index.
		if !proto.Equal(s.treaties, now) {
			s.treaties = now
		}
	}
}

// viewTreaties returns what a nation may know, or nil if there is nothing.
//
//nolint:gosec // Ticks have 32 bits for 27 years.
func (v *Vision) viewTreaties(papers []diplomacy.Paper) *pb.Treaties {
	if len(papers) == 0 {
		return nil
	}
	list := &pb.Treaties{}
	for _, p := range papers {
		treaty := &pb.Treaty{
			Nation: v.nationKey(p.Other), Number: p.Number, Proposed: p.Own == diplomacy.Proposer, Signed: p.Signed,
			LapseTick: uint32(p.Lapse), Breakable: p.Breakable,
		}
		for _, c := range p.Clauses {
			treaty.Clauses = append(treaty.Clauses, &pb.TreatyClause{
				Term: v.viewTerm(c.Term, p.Own), Done: c.Done, DueTick: uint32(c.Due),
			})
		}
		list.Treaties = append(list.Treaties, treaty)
	}
	slices.SortFunc(list.Treaties, func(a, b *pb.Treaty) int {
		return cmp.Or(cmp.Compare(a.GetNation(), b.GetNation()), cmp.Compare(a.GetNumber(), b.GetNumber()))
	})
	return list
}

// viewTerm says a term as the nation on a side would send it in a command.
//
//nolint:gosec // The hours and times of a term are small, see the limits of package diplomacy.
func (v *Vision) viewTerm(term diplomacy.Term, own diplomacy.Side) *pb.TreatyTerm {
	side := func(s diplomacy.Side) pb.TreatySide {
		if s == own {
			return pb.TreatySide_TREATY_SIDE_SENDER
		}
		return pb.TreatySide_TREATY_SIDE_OTHER
	}
	good := func(asset economy.Asset, amount kernel.Quantity) *pb.GoodAmount {
		return &pb.GoodAmount{Good: string(asset), Amount: int64(amount)}
	}
	sent := &pb.TreatyTerm{}
	switch t := term.(type) {
	case *diplomacy.Payment:
		p := &pb.TreatyPayment{Payer: side(t.Payer), AfterHours: uint32(t.Hours)}
		if t.Asset == economy.Money {
			p.Asset = &pb.TreatyPayment_Money{Money: int64(t.Amount)}
		} else {
			p.Asset = &pb.TreatyPayment_Good{Good: good(t.Asset, t.Amount)}
		}
		sent.Term = &pb.TreatyTerm_Payment{Payment: p}
	case *diplomacy.Technology:
		sent.Term = &pb.TreatyTerm_Technology{Technology: &pb.TreatyTechnology{Giver: side(t.Giver), Technology: string(t.Tech)}}
	case *diplomacy.Embassy:
		sent.Term = &pb.TreatyTerm_Embassy{Embassy: &pb.TreatyEmbassy{Hours: uint32(t.Hours)}}
	case *diplomacy.Trade:
		sent.Term = &pb.TreatyTerm_TradeAgreement{TradeAgreement: &pb.TreatyTradeAgreement{Hours: uint32(t.Hours)}}
	case *diplomacy.Embargo:
		e := &pb.TreatyEmbargo{Sender: t.ByProposer, Other: t.ByRecipient, Nation: v.nationKey(t.Target), Hours: uint32(t.Hours)}
		if own == diplomacy.Recipient {
			e.Sender, e.Other = e.Other, e.Sender
		}
		sent.Term = &pb.TreatyTerm_Embargo{Embargo: e}
	case *diplomacy.Subsidy:
		s := &pb.TreatySubsidy{Payer: side(t.Payer), EveryHours: uint32(t.Every), Times: uint32(t.Times)}
		if t.Asset == economy.Money {
			s.Asset = &pb.TreatySubsidy_Money{Money: int64(t.Amount)}
		} else {
			s.Asset = &pb.TreatySubsidy_Good{Good: good(t.Asset, t.Amount)}
		}
		sent.Term = &pb.TreatyTerm_Subsidy{Subsidy: s}
	case *diplomacy.Loan:
		sent.Term = &pb.TreatyTerm_Loan{Loan: &pb.TreatyLoan{
			Lender: side(t.Lender), Amount: int64(t.Amount), Repayment: int64(t.Repayment),
			EveryHours: uint32(t.Every), Instalments: uint32(t.Times),
		}}
	case *diplomacy.Peace:
		sent.Term = &pb.TreatyTerm_Peace{Peace: &pb.TreatyPeace{}}
	case *diplomacy.Pact:
		hours := uint32(t.Hours)
		switch t.Level {
		case diplomacy.PactNonAggression:
			sent.Term = &pb.TreatyTerm_NonAggressionPact{NonAggressionPact: &pb.TreatyNonAggressionPact{Hours: hours}}
		case diplomacy.PactDefensive:
			sent.Term = &pb.TreatyTerm_DefensivePact{DefensivePact: &pb.TreatyDefensivePact{Hours: hours}}
		case diplomacy.PactAlliance:
			sent.Term = &pb.TreatyTerm_Alliance{Alliance: &pb.TreatyAlliance{Hours: hours}}
		}
	case *diplomacy.Vassalage:
		sent.Term = &pb.TreatyTerm_Vassalage{Vassalage: &pb.TreatyVassalage{
			Vassal: side(t.Vassal), TributePercent: uint32(t.Tribute),
		}}
	case *diplomacy.Annexation:
		sent.Term = &pb.TreatyTerm_Annexation{Annexation: &pb.TreatyAnnexation{Vassal: side(t.Vassal)}}
	}
	return sent
}

// treatiesDelta returns what a delta says: nothing if it is the same, and otherwise all of it.
func treatiesDelta(before, now *pb.Treaties) *pb.Treaties {
	switch {
	case before == now:
		return nil
	case now == nil:
		return &pb.Treaties{}
	}
	return now
}
