package planner

import pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"

// mustSave reports whether the nation has no money for anything but food.
func (t *plan) mustSave() bool {
	return t.stage == pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT || t.debt > 0 || t.net() < 0 && t.money < t.budget.keep[money]
}

// staySolvent stops all spending while the nation is in debt, or loses money and has no more than its reserve.
// An insolvent nation takes back what it has set aside too.
func (t *plan) staySolvent() {
	insolvent := t.stage == pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT
	if !t.frozen {
		return
	}
	for _, p := range t.provinces {
		for _, q := range p.view.GetQueue() {
			if !t.rules.food[q.GetGood()] && (insolvent || !q.GetPaid()) {
				t.cancel(p, q)
			}
		}
		if s := p.view.GetSurvey(); s != nil && !s.GetFinished() && (insolvent || s.GetDone() == 0) {
			t.order(&pb.Command{Intention: &pb.Command_CancelProspecting{CancelProspecting: &pb.CancelProspecting{Province: p.key}}})
		}
		if p.view.GetArtisanTraining() != nil || p.view.GetMasterTraining() != nil {
			t.order(&pb.Command{Intention: &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{Province: p.key}}})
		}
	}
	for _, r := range t.view.GetTechnology().GetQueue() {
		t.cancelResearch(r.GetTechnology())
	}
	for _, o := range t.view.GetMarket().GetOwnOffers() {
		if o.GetSide() == pb.OfferSide_OFFER_SIDE_BUY && (t.debt > 0 || !t.rules.food[o.GetGood()]) {
			t.withdraw(o)
		}
	}
}
