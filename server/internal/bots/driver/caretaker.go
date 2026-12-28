package driver

import (
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// caretakerMay reports whether a caretaker may give a command, by what its player last saw. Everything that is not listed
// here is refused, also each kind of command that is added to the game later, until somebody decides otherwise. So the promise
// that it never declares war or cedes land does not depend on the brain.
func caretakerMay(view *pb.ViewSnapshot, command *pb.Command) bool {
	switch o := command.GetIntention().(type) {
	case *pb.Command_QueueBuilding, *pb.Command_MoveConstruction, *pb.Command_CancelConstruction, *pb.Command_CancelProspecting,
		*pb.Command_RecruitUnit, *pb.Command_CancelRecruitment, *pb.Command_CancelOffer:
		return true
	case *pb.Command_MoveUnits: // Without a war nobody can attack.
		return true
	case *pb.Command_TrainWorkers: // It may only take back what waits.
		return o.TrainWorkers.GetArtisans() == 0 && o.TrainWorkers.GetMasters() == 0
	case *pb.Command_DisbandUnit: // Only to pay the debts.
		return view.GetEconomy().GetFinances().GetDebt() > 0
	case *pb.Command_PostOffer: // To all, so that it is no gift to anybody.
		return o.PostOffer.GetPrice() > 0 && len(o.PostOffer.GetPartners()) == 0
	case *pb.Command_SubsidizeMinorNation: // It may only end a subsidy.
		return o.SubsidizeMinorNation.GetDucats() == 0
	case *pb.Command_AnswerConference: // To accept would cede land.
		return !o.AnswerConference.GetAccept()
	case *pb.Command_ProposeTreaty:
		terms := o.ProposeTreaty.GetTerms()
		return len(terms) == 1 && terms[0].GetPeace() != nil
	case *pb.Command_AcceptTreaty:
		return slices.ContainsFunc(view.GetTreaties().GetTreaties(), func(x *pb.Treaty) bool {
			return x.GetNation() == o.AcceptTreaty.GetNation() && x.GetNumber() == o.AcceptTreaty.GetNumber() && harmless(x)
		})
	}
	return false
}

// harmless reports whether an open proposal of another nation asks only for peace.
func harmless(x *pb.Treaty) bool {
	if x.GetProposed() || x.GetSigned() || len(x.GetClauses()) == 0 {
		return false
	}
	for _, c := range x.GetClauses() {
		switch term := c.GetTerm().GetTerm().(type) {
		case *pb.TreatyTerm_Peace, *pb.TreatyTerm_NonAggressionPact:
		case *pb.TreatyTerm_Payment:
			if term.Payment.GetPayer() != pb.TreatySide_TREATY_SIDE_OTHER {
				return false
			}
		default:
			return false
		}
	}
	return true
}
