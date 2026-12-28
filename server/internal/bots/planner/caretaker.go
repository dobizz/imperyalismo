package planner

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// caretakerMandate is what a caretaker may decide. See "The caretaker" in docs/design/gameplay.md.
var caretakerMandate = mandate{keep: true}

// Caretaker starts the brain that looks after the nation of a player who is away. It feeds the people, pays what is due and
// defends the land, and leaves all else as the player has set it up: it does not grow, declares no war and signs nothing that
// costs land or goods. The driver refuses every other command too, so that a mistake here cannot break that promise.
func Caretaker(game bots.Game) bots.Brain {
	p := Neutral(game).(*Planner) //nolint:forcetypeassert,errcheck // It is always one.
	p.mandate = caretakerMandate
	return p
}

// caretakerParts are to a caretaker what parts are to others.
var caretakerParts = []func(*plan){
	(*plan).feed,
	(*plan).freeFarms,
	(*plan).repair,
	(*plan).negotiate,
	(*plan).arm,
	(*plan).administer,
	(*plan).trade,
}

// refuse answers every conference on the nation at once: silence would give away what the enemy occupies. It does so in
// every turn, whatever became of the last answer, and also if the nation has no economy left.
func refuse(view *pb.ViewSnapshot) (commands []*pb.Command) {
	for _, c := range view.GetPeaceTalks().GetConferences() {
		if c.GetNation() == view.GetNation() {
			commands = append(commands, &pb.Command{Intention: &pb.Command_AnswerConference{
				AnswerConference: &pb.AnswerConference{Accept: false, Revision: c.GetRevision()},
			}})
		}
	}
	return commands
}

// keeping reports whether the plan is that of a caretaker.
func (t *plan) keeping() bool { return t.front != nil && t.front.mandate.keep }

// respect holds back what the player told the standing orders to leave in stock. Only what is urgent may touch it.
func (t *plan) respect() {
	t.reserves = map[string]int64{}
	for _, r := range t.view.GetStandingOrders().GetReserves() {
		t.reserves[r.GetGood()] = r.GetAmount()
		t.budget.keep[r.GetGood()] = max(t.budget.keep[r.GetGood()], r.GetAmount())
	}
	t.ruled = map[string]bool{}
	for _, r := range t.view.GetStandingOrders().GetRules() {
		if b := r.GetBuild(); b != nil && r.GetOn() {
			t.ruled[b.GetProvince()] = true
		}
	}
	t.memory.notice(t.view)
}

// notice finds out which offers are not those of the caretaker: all that were there before it, and those of the rules.
func (m *memory) notice(view *pb.ViewSnapshot) {
	first := m.foreign == nil
	if first {
		m.foreign = map[uint64]bool{}
	}
	for _, r := range view.GetStandingOrders().GetRules() {
		if r.GetOffer() != 0 {
			m.foreign[r.GetOffer()] = true
		}
	}
	for _, o := range view.GetMarket().GetOwnOffers() {
		if _, posted := m.posted[o.GetGood()]; first || !posted {
			m.foreign[o.GetId()] = true
		}
	}
}

// freeFarms makes room for food while the nation makes too little: it takes back what waits for goods or money elsewhere, and
// looks for the materials of a farm. What a rule has ordered would only come back.
func (t *plan) freeFarms() {
	if t.foodNow >= t.eaten {
		return
	}
	for _, p := range t.provinces {
		if queue := p.view.GetQueue(); len(queue) > 0 && !t.ruled[p.key] {
			if q := queue[0]; !q.GetPaid() && !t.rules.food[q.GetGood()] && q.GetWait() == pb.WaitReason_WAIT_REASON_RESOURCES {
				t.cancel(p, q)
			}
		}
	}
	t.hurry = true
	s, _ := t.farm(workFarm)
	t.hurry = false
	if s.at == nil {
		return
	}
	for _, c := range s.kind.cost {
		if lack := c.amount - t.stock[c.good]; c.good != money && lack > 0 {
			t.wanted[c.good] = lack
		}
	}
}

const (
	// strainedPercent is the debt, in percent of the credit limit, from which on a caretaker cuts what the player pays for.
	strainedPercent = 50
	// surePercent is how much of what the nation will earn counts for paying back its debt in time.
	surePercent = 80
)

// repair keeps the nation from going bankrupt, at the least cost to what the player has set up: first nothing new is bought
// and no minor nation is paid, then the weakest units go, one a minute, until what is left of the income pays the debt back within a
// day, and an insolvent nation takes back what it has set aside for buildings, units and training.
func (t *plan) repair() {
	finances := t.view.GetEconomy().GetFinances()
	limit := finances.GetCreditLimit()
	insolvent := t.stage == pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT
	// Once it has begun, it goes on until the debt is gone.
	t.memory.repairing = insolvent || t.debt > 0 && (t.memory.repairing || t.debt*100 >= limit*strainedPercent)
	if !t.memory.repairing {
		return
	}
	rules := map[uint64]bool{}
	for _, r := range t.view.GetStandingOrders().GetRules() {
		rules[r.GetOffer()] = true
	}
	for _, o := range t.view.GetMarket().GetOwnOffers() {
		if o.GetSide() == pb.OfferSide_OFFER_SIDE_BUY && !rules[o.GetId()] {
			t.withdraw(o)
		}
	}
	for _, m := range t.view.GetMinorNations() {
		if m.GetSubsidy() > 0 {
			t.order(&pb.Command{Intention: &pb.Command_SubsidizeMinorNation{SubsidizeMinorNation: &pb.SubsidizeMinorNation{Nation: m.GetNation()}}})
		}
	}
	if insolvent {
		t.takeBack()
	}
	hourly, _ := t.commitments()
	net := t.net() - hourly/60
	owed, left := t.debt, int64(24*60)
	if insolvent {
		owed, left = max(1, t.debt-limit), max(0, int64(finances.GetBankruptTick())-int64(t.view.GetTick()))/ticksPerMinute
	} else if t.alert >= war {
		return // The units are needed.
	}
	if net*left*surePercent/100 < owed {
		t.dismiss()
	}
}

// takeBack cancels what an insolvent nation has set goods and money aside for, but for food.
func (t *plan) takeBack() {
	for _, p := range t.provinces {
		for _, q := range p.view.GetQueue() {
			if q.GetPaid() && !t.rules.food[q.GetGood()] {
				t.cancel(p, q)
			}
		}
		for _, r := range p.view.GetRecruitment() {
			t.order(&pb.Command{Intention: &pb.Command_CancelRecruitment{CancelRecruitment: &pb.CancelRecruitment{
				Province: p.key, Recruitment: r.GetId(),
			}}})
		}
		if s := p.view.GetSurvey(); s != nil && !s.GetFinished() {
			t.order(&pb.Command{Intention: &pb.Command_CancelProspecting{CancelProspecting: &pb.CancelProspecting{Province: p.key}}})
		}
		if p.view.GetArtisanTraining() != nil || p.view.GetMasterTraining() != nil {
			t.order(&pb.Command{Intention: &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{Province: p.key}}})
		}
	}
}

// dismiss sends the weakest unit home, or a ship if there is no other.
func (t *plan) dismiss() {
	units := t.front.troops
	if len(units) == 0 {
		units = t.front.ships
	}
	t.disband(units)
}

// reconcile is all the diplomacy of a caretaker: peace where that costs nothing, and pacts of non-aggression that others
// offer. All else waits for the player.
func (t *talks) reconcile() {
	for _, x := range t.view.GetTreaties().GetTreaties() {
		p, key := t.by[x.GetNation()], treatyKey(x.GetNation(), x.GetNumber())
		if x.GetSigned() || x.GetProposed() || p == nil || !harmless(x) || t.leaves(x, p) || !t.ready(key, shortThought) || t.spoken[p.nation] {
			continue
		}
		var terms []*pb.TreatyTerm
		for _, c := range x.GetClauses() {
			terms = append(terms, c.GetTerm())
		}
		d := t.weigh(p, terms)
		if !d.impossible && t.surplus(p, d) >= 0 && t.mayReconcile(p) && t.memory.allows("sign "+key, t.minute) {
			t.sign(p, x, d)
		}
	}
	clear(t.open) // What others have proposed and it does not sign stands in nobody's way.
	for _, x := range t.view.GetTreaties().GetTreaties() {
		p := t.by[x.GetNation()]
		signs := p != nil && harmless(x) && !t.leaves(x, p) && t.memory.allows("sign "+treatyKey(x.GetNation(), x.GetNumber()), t.minute)
		if !x.GetSigned() && (x.GetProposed() || signs) {
			t.open[x.GetNation()] = true
		}
	}
	for _, p := range t.list {
		if p.atWar && t.mayReconcile(p) && t.peace(p) > 0 {
			t.offer(p, peaceTerm())
		}
	}
}

// mayReconcile reports whether peace gives nothing away that the player has conquered. Each side leaves what it occupies.
func (t *talks) mayReconcile(p *power) bool {
	lost, held, _, _ := t.standing(p)
	return held <= lost
}

// harmless reports whether a proposal asks nothing of the nation but to keep the peace.
func harmless(x *pb.Treaty) bool {
	return !slices.ContainsFunc(x.GetClauses(), func(c *pb.TreatyClause) bool {
		term := c.GetTerm()
		gift := term.GetPayment() != nil && term.GetPayment().GetPayer() == pb.TreatySide_TREATY_SIDE_OTHER
		return term.GetPeace() == nil && term.GetNonAggressionPact() == nil && !gift
	})
}

// leaves reports whether the player told the standing orders to leave a proposal alone.
func (t *talks) leaves(x *pb.Treaty, p *power) bool {
	for _, r := range t.view.GetStandingOrders().GetRules() {
		rule := r.GetAnswerProposals()
		if rule == nil || !r.GetOn() || rule.GetNation() != "" && rule.GetNation() != x.GetNation() || rule.GetAnswer() == pb.RuleAnswer_RULE_ANSWER_ACCEPT {
			continue
		}
		about := len(rule.GetTerms()) == 0 || slices.ContainsFunc(x.GetClauses(), func(c *pb.TreatyClause) bool {
			term := c.GetTerm()
			return term.GetPeace() != nil && slices.Contains(rule.GetTerms(), pb.TreatyTermKind_TREATY_TERM_KIND_PEACE) ||
				term.GetNonAggressionPact() != nil && slices.Contains(rule.GetTerms(), pb.TreatyTermKind_TREATY_TERM_KIND_NON_AGGRESSION_PACT)
		})
		if about && p.relation <= int64(rule.GetRelation()) {
			return true
		}
	}
	return false
}

// hold gives the units of the nation only the orders that keep its land: they defend it, win back its own towns, and leave
// where they would starve or be caught. Whoever is on a march that the player ordered goes on with it.
func (f *front) hold() {
	percent := int64(0)
	for _, r := range f.view.GetStandingOrders().GetRules() {
		if r.GetOn() {
			percent = max(percent, int64(r.GetFallBack().GetStrengthPercent()))
		}
	}
	whole := map[uint64]*pb.Unit{}
	for _, u := range f.view.GetUnits() {
		whole[u.GetId()] = u
	}
	for _, t := range slices.Concat(f.troops, f.ships) {
		u := whole[t.id]
		// It would only fall back again.
		t.fit = t.fit && int64(u.GetStrength())*100 > int64(u.GetFullStrength())*percent
		if last := f.memory.sent[t.id]; t.order == pb.OrderKind_ORDER_KIND_MOVE && last.to.distance(t.goal) > 1 {
			t.busy = true
		}
	}
	if len(f.enemies) > 0 {
		f.defend()
		f.attack()
	}
	f.goHome()
	f.sail()
}

// stranded reports whether a unit has to leave where it is, also without an order of the player.
func (f *front) stranded(t *troop) bool {
	return t.short || slices.ContainsFunc(f.towns, func(x *town) bool { return x.lost && x.at.distance(t.at) <= atTown })
}

// stopFoodSales takes back the food that the nation offers while its people starve. A rule would only offer it again.
func (t *plan) stopFoodSales(starving bool) {
	if !starving {
		return
	}
	for _, o := range t.view.GetMarket().GetOwnOffers() {
		if o.GetSide() == pb.OfferSide_OFFER_SIDE_SELL && t.rules.food[o.GetGood()] && t.memory.foreign[o.GetId()] && !t.traded(o.GetGood()) {
			t.withdraw(o)
		}
	}
}

// mayTrade reports whether a caretaker posts an offer for a good: to buy what is missing, or to sell while it has to save. It
// leaves goods to the rules that trade them, unless the people starve.
func (t *plan) mayTrade(good string, starving bool) bool {
	switch {
	case starving && t.rules.food[good]:
		return t.wanted[good] > 0
	case t.traded(good):
		return false
	}
	return t.wanted[good] > 0 || t.frozen
}

// traded reports whether a rule of the player buys or sells a good.
func (t *plan) traded(good string) bool {
	return slices.ContainsFunc(t.view.GetStandingOrders().GetRules(), func(r *pb.StandingRule) bool {
		return r.GetOn() && (r.GetBuy() != nil && r.GetBuy().GetGood() == good || r.GetSell() != nil && r.GetSell().GetGood() == good)
	})
}
