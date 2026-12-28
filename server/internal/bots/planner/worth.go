package planner

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// These numbers are what the planner takes agreements to be worth, in thousandths of a ducat. They are its own
// judgement and no rule of the game. A province earns about 40 ducats an hour, and the subsidy that wins a minor nation
// costs 5,000 in all.
const (
	// courtesy is what an embassy or a trade agreement is worth: it costs nothing and helps a little.
	courtesy = 10 * unit
	// embargoCost is what is lost with the trade of a nation, and embargoHelp what it is worth that another gives it
	// up with an enemy or the leader.
	embargoCost, embargoHelp = 40 * unit, 20 * unit
	// safety is what a pact with a neighbour as strong as the nation itself is worth, and duty what it costs to have
	// to help. feud is the loss for each reason not to be drawn into the wars of a partner.
	safety, duty, feud = 40 * unit, 20 * unit, 200 * unit
	// sharedFoe is what it is worth to have a partner against an enemy, or against the leader.
	sharedFoe = 60 * unit
	// pactHours is for how long a pact must last to be worth all that.
	pactHours = 72
	// provinceWorth is what a province is worth that is won or lost in a war: some hours of its income, because it has
	// to be governed too.
	provinceWorth = 300 * unit
	// weariness is what it is worth to end any war, and again for each further one.
	weariness, furtherWar = 50 * unit, 100 * unit
	// warPoint is what a point of the balance of a war is worth: a province costs 20 of them.
	warPoint = 5 * unit
	// upperHand is what a clear superiority or inferiority in a war is worth.
	upperHand = 200 * unit
	// rescue is what protection is worth to a nation that is lost without it.
	rescue = 500 * unit
	// provinceIncome is what a province is taken to earn in an hour, if no embassy says it.
	provinceIncome = 40 * unit
	// tributeHours is for how long a tribute counts. A vassal can break away.
	tributeHours = 24
	// provinceLoad is the administrative load that a province brings while it is new.
	provinceLoad = 35
	// badlyOver is the load in percent of the capacity above which the nation takes no more land by its own will. Unrest
	// stays small below that.
	badlyOver = 125
)

const (
	// What goods are worth to the nation, in percent of what the trade part takes them to be worth. What it gives always
	// counts for more than what it gets in the same situation. So nobody gains by passing goods back and forth.
	lackingPercent, usefulPercent, plentyPercent = 130, 100, 50
	surplusPercent, neededPercent                = 90, 150
	// favourMost is the most that agreements which cost the other side nothing can make the nation pay, and only once in
	// favourPause minutes for each nation. Otherwise others could sell it an embassy a day.
	favourMost  = 25 * unit
	favourPause = 24 * 60
	// mostAmount keeps the products of what others write into a proposal small.
	mostAmount = 1_000_000_000 * unit
	// mostLoans is how many loans the nation owes at most.
	mostLoans = 2
)

// deal is what a bundle of terms means for the nation.
type deal struct {
	// impossible is set if it cannot or must not be signed, whatever else is in it.
	impossible bool
	// hard is what is paid and given, and soft what the agreements are worth. Both are what the nation gets less what
	// it gives, in thousandths of a ducat.
	hard, soft int64
	// moved is the worth of all that changes hands.
	moved int64
	// vital is set if the soft part is worth paying for without a limit: the end of a war, or a rescue.
	vital bool
	// pays holds what the nation has to have at once, by good.
	pays map[string]int64
	// lent and credit are what the other side still has to pay after the nation has given its part: the loans that it
	// gets, and the subsidies that it promises. Nothing is set aside for either.
	lent, credit int64
}

// talks is one round of diplomacy: the plan of the nation, with what it knows of the others.
type talks struct {
	*plan
	*powers
	left   int             // Commands that may still be given.
	sent   int64           // Open proposals of the nation.
	open   map[string]bool // Nations with an open proposal, in either direction.
	spoken map[string]bool // Nations with which something was agreed or proposed in this round.
}

// spare returns the money that the nation can give away.
func (t *plan) spare() int64 {
	if t.frozen {
		return 0
	}
	return max(0, t.budget.have[money]-t.budget.keep[money])
}

// gets returns what an amount of a good is worth to the nation if it is given to it. Beyond three times of what the
// nation keeps, more of it is worth nothing. The market cannot drive this above the cost of making the good.
func (t *plan) gets(good string, amount int64) int64 {
	if good == money {
		if t.debt > 0 { // The debt is paid first, which saves the interest and may save the nation.
			urgent := min(amount, t.debt)
			return amount + urgent*30/100
		}
		return amount
	}
	price, keeps, have := min(t.price(good), t.rules.worth[good]), max(t.keeps(good), unit), t.stock[good]
	percent := int64(usefulPercent)
	if t.memory.lacking[good] > 0 || t.wanted[good] > 0 {
		percent = lackingPercent
	}
	useful := min(amount, max(0, keeps-have))
	more := min(amount-useful, max(0, 3*keeps-max(have, keeps)))
	return (useful*percent + more*plentyPercent) / 100 * price / unit
}

// loses returns what an amount of a good is worth to the nation if it gives it away.
func (t *plan) loses(good string, amount int64) int64 {
	if good == money {
		return amount
	}
	price := max(t.price(good), t.rules.worth[good])
	surplus := min(amount, max(0, t.stock[good]-t.keeps(good)))
	return ((surplus*surplusPercent+(amount-surplus)*neededPercent)/100*price + unit - 1) / unit
}

// later takes off what a payment loses by its delay: a quarter of a percent an hour, down to a fifth.
func later(worth, hours int64) int64 { return worth * max(20, 100-hours/4) / 100 }

// asset returns what a payment or an instalment consists of.
func asset(m interface {
	GetMoney() int64
	GetGood() *pb.GoodAmount
},
) (string, int64) {
	if g := m.GetGood(); g != nil {
		return g.GetGood(), min(g.GetAmount(), mostAmount)
	}
	return money, min(m.GetMoney(), mostAmount)
}

const sender = pb.TreatySide_TREATY_SIDE_SENDER

// weigh says what terms with another nation are worth. The sender in them is the nation itself.
func (t *talks) weigh(p *power, terms []*pb.TreatyTerm) *deal {
	d := &deal{pays: map[string]int64{}}
	if !t.possible(p, terms) {
		d.impossible = true
		return d
	}
	in, out, promised := map[string]int64{}, map[string]int64{}, map[string]int64{}
	give := func(good string, now, promised int64) {
		d.pays[good] += now
		out[good] += now + promised
	}
	var hourly int64 // Money that the nation would have to pay in each hour.
	for _, term := range terms {
		switch x := term.GetTerm().(type) {
		case *pb.TreatyTerm_Payment:
			good, amount := asset(x.Payment)
			if x.Payment.GetPayer() == sender {
				give(good, amount, 0) // It is set aside at once, also if it is due later.
			} else if hours := int64(x.Payment.GetAfterHours()); hours > 0 {
				d.promise(later(t.gets(good, amount), hours) * p.trust() / 100)
			} else {
				in[good] += amount
			}
		case *pb.TreatyTerm_Subsidy:
			good, amount := asset(x.Subsidy)
			every, times := int64(x.Subsidy.GetEveryHours()), int64(x.Subsidy.GetTimes())
			total := min(amount, mostAmount/max(times, 1)) * times
			if x.Subsidy.GetPayer() == sender {
				give(good, 0, total)
				if good == money {
					hourly += amount / max(every, 1)
				} else {
					promised[good] += total
				}
			} else {
				worth := t.gets(good, total)
				d.credit += worth
				d.promise(later(worth, every*(times+1)/2) * p.trust() / 100)
			}
		case *pb.TreatyTerm_Loan:
			t.weighLoan(d, p, x.Loan, in, give, &hourly)
		case *pb.TreatyTerm_Technology:
			t.weighTechnology(d, p, x.Technology)
		case *pb.TreatyTerm_Embassy, *pb.TreatyTerm_TradeAgreement:
			d.soft += courtesy
		case *pb.TreatyTerm_Embargo:
			d.soft += t.embargo(p, x.Embargo)
		case *pb.TreatyTerm_NonAggressionPact:
			d.soft += t.pact(p, pb.PactKind_PACT_KIND_NON_AGGRESSION, x.NonAggressionPact.GetHours())
		case *pb.TreatyTerm_DefensivePact:
			d.soft += t.pact(p, pb.PactKind_PACT_KIND_DEFENSIVE, x.DefensivePact.GetHours())
		case *pb.TreatyTerm_Alliance:
			d.soft += t.pact(p, pb.PactKind_PACT_KIND_ALLIANCE, x.Alliance.GetHours())
		case *pb.TreatyTerm_Peace:
			d.soft, d.vital = d.soft+t.peace(p), true
		case *pb.TreatyTerm_Vassalage:
			t.weighVassalage(d, p, x.Vassalage, terms)
		case *pb.TreatyTerm_Annexation:
			t.weighAnnexation(d, p, x.Annexation)
		}
	}
	var given int64 // The worth of all that the nation gives.
	// All of a good counts together, so it does not matter into how many terms it is split.
	for _, good := range append([]string{money}, t.rules.goods...) {
		if in[good] > 0 {
			d.promise(t.gets(good, in[good]))
		}
		if out[good] > 0 {
			cost := t.loses(good, out[good])
			d.hard, d.moved = d.hard-cost, max(d.moved, cost)
			given += cost
		}
		// It does not promise goods that it does not have, or that it has promised already.
		if promised[good] > 0 && out[good]+t.owedOf(good) > t.stock[good]-t.keeps(good) {
			d.impossible = true
		}
	}
	// Nobody can owe the nation more than it earns in an hour, and who has not paid once gets no credit any more. A
	// promise for which the nation gives nothing is a gift and no credit.
	if owes := max(d.lent, min(d.lent+d.credit, given)); owes > 0 {
		d.impossible = d.impossible || t.memory.cheated[p.nation] || p.owes+owes > t.view.GetEconomy().GetFinances().GetIncome()
	}
	d.impossible = d.impossible || !t.affords(d.pays, hourly, out[money])
	return d
}

func (d *deal) promise(worth int64) { d.hard, d.moved = d.hard+worth, max(d.moved, worth) }

// affords reports whether the nation can pay what is due at once, and beside that what it promises to pay later: from
// half of what it earns, or half of what it has left.
func (t *talks) affords(pays map[string]int64, hourly, total int64) bool {
	for _, good := range t.rules.goods {
		if amount := pays[good]; amount > 0 && amount > t.budget.have[good]-t.keeps(good)/2 {
			return false
		}
	}
	if pays[money] > t.spare() {
		return false
	}
	if hourly == 0 && total <= pays[money] {
		return true
	}
	owed, all := t.commitments()
	return hourly+owed <= t.net()*30 || total+all <= (t.spare()-pays[money])/2
}

// owedOf returns how much of a good the nation still has to deliver for its subsidies.
func (n *nation) owedOf(good string) (owed int64) {
	for _, c := range n.view.GetContracts() {
		if c.GetPays() && c.GetGood() == good {
			owed += c.GetLeft()
		}
	}
	return owed
}

// commitments returns what the nation has to pay in money for its subsidies and loans: in an hour, and in all.
func (n *nation) commitments() (hourly, all int64) {
	for _, c := range n.view.GetContracts() {
		if !c.GetPays() || c.GetGood() != money {
			continue
		}
		every := int64(1)
		for _, x := range n.view.GetTreaties().GetTreaties() {
			if x.GetNation() == c.GetNation() && x.GetNumber() == c.GetNumber() && int(c.GetTerm()) < len(x.GetClauses()) {
				term := x.GetClauses()[c.GetTerm()].GetTerm()
				every = max(1, int64(term.GetSubsidy().GetEveryHours()), int64(term.GetLoan().GetEveryHours()))
			}
		}
		hourly += c.GetLeft() / max(1, int64(c.GetInstalments())) / every
		all += c.GetLeft()
	}
	for _, m := range n.view.GetMinorNations() {
		hourly += int64(m.GetSubsidy()) * unit
	}
	return hourly, all
}

// weighLoan judges a loan by its interest and by whether it will be paid back.
func (t *talks) weighLoan(d *deal, p *power, x *pb.TreatyLoan, in map[string]int64, give func(string, int64, int64), hourly *int64) {
	amount, back := min(x.GetAmount(), mostAmount), min(x.GetRepayment(), mostAmount)
	every, times := int64(x.GetEveryHours()), max(1, int64(x.GetInstalments()))
	delay := every * (times + 1) / 2
	if x.GetLender() != sender {
		in[money] += amount
		give(money, 0, back)
		*hourly += back / times / max(every, 1)
		// It can work with the money until then, which earns a little.
		d.hard += amount * min(delay, pactHours) / 1000
		loans := 0
		for _, c := range t.view.GetContracts() {
			if c.GetLoan() && c.GetPays() {
				loans++
			}
		}
		d.impossible = d.impossible || loans >= mostLoans
		return
	}
	give(money, amount, 0)
	d.promise(later(back, delay) * p.trust() / 100)
	d.lent += amount
}

// weighTechnology judges a technology by what it would cost to find it out.
func (t *talks) weighTechnology(d *deal, p *power, x *pb.TreatyTechnology) {
	if x.GetGiver() != sender {
		for _, u := range t.view.GetTechnology().GetUnknown() {
			if u.GetTechnology() != x.GetTechnology() {
				continue
			}
			tech, _ := t.rules.set.Techs.Get(u.GetTechnology())
			worth := u.GetMoney() + u.GetPaper()*t.rules.worth[paper]/unit
			if t.gain(tech)*t.rules.payback() < worth {
				worth /= 4 // It would not look for it, but it may be of use one day.
			}
			d.promise(worth)
		}
		return
	}
	// It keeps the technology, so what it loses is the lead: half of the price, all of it with a neighbour that has no
	// pact, and twice with the leader.
	cost := t.rules.techPrice(x.GetTechnology(), int64(t.view.GetTechnology().GetNeeded())) / 2
	if p.near() && !t.friend(p) {
		cost *= 2
	}
	if p == t.leader {
		cost *= 2
	}
	d.hard, d.moved = d.hard-cost, max(d.moved, cost)
}

// techPrice returns what the research of a technology costs without any discount.
func (r *rules) techPrice(key string, minutes int64) int64 {
	value, _ := r.set.Balance.Get("tech_value_" + key)
	money, _ := r.set.Balance.Get("research_money_per_value")
	sheets, _ := r.set.Balance.Get("research_paper_per_value")
	return value.Value * (money.Value + sheets.Value*r.worth[paper]/unit) * minutes / (60 * max(r.techYears, 1))
}

// embargo judges an embargo on a third nation. What the other side is bound to already is worth nothing.
func (t *talks) embargo(p *power, x *pb.TreatyEmbargo) (worth int64) {
	third := t.by[x.GetNation()]
	if x.GetOther() && (third.atWar || third == t.leader) && !p.embargoes[third.nation] {
		worth += embargoHelp
	}
	if x.GetSender() && !third.atWar { // Nations at war do not trade anyway.
		cost := embargoCost + third.trades*courtesy/5
		if t.friend(third) || third.trade {
			cost += feud
		} else if third == t.leader {
			cost /= 2
		}
		worth -= cost
	}
	return worth
}

// pact judges a pact by the danger that the other nation is, by the help that it would be, and by the wars into which
// it would lead.
func (t *talks) pact(p *power, kind pb.PactKind, hours uint32) int64 {
	ratio := min(p.might*100/t.self.might, 300)
	var good, bad int64
	if p.pact < pb.PactKind_PACT_KIND_NON_AGGRESSION {
		good = 2 * unit
		if p.near() {
			good += safety * ratio / 100
		}
		if slices.Contains(t.front.causes(), p.nation) && ratio < 50 {
			bad += safety // It would rather settle the matter.
		}
	}
	if kind >= pb.PactKind_PACT_KIND_DEFENSIVE {
		bad += duty * (1 + t.partners) // Each partner more is another way into a war.
		if p.near() {
			good += safety * min(ratio, 150) / 100
		}
		if t.against(p) {
			good += sharedFoe
		}
		for _, key := range p.wars {
			foe := t.by[key]
			switch {
			case foe.atWar:
				good += sharedFoe
			case t.friend(foe), foe.might > t.self.might+p.might:
				bad += feud
			default:
				bad += duty
			}
		}
		if p == t.leader {
			bad += 2 * sharedFoe // To help it is worse than to be left alone by it.
		}
	}
	if kind == pb.PactKind_PACT_KIND_ALLIANCE {
		if bad += duty; p.relation >= 50 { // It calls to every war, also to those that it starts.
			good += safety
		}
	}
	if p == t.leader {
		good /= 2
	}
	return good*p.trust()/100*min(int64(hours), pactHours)/pactHours - bad
}

// standing returns how a war with a nation goes: how many provinces of the one the other occupies, the balance of the
// points, and the odds of the own army against that of the other.
func (t *talks) standing(p *power) (lost, held, balance, odds int64) {
	for _, o := range t.view.GetOccupations() {
		switch {
		case o.GetNation() != p.nation:
		case o.GetOccupying():
			held++
		default:
			lost++
		}
	}
	for _, x := range t.view.GetPeaceTalks().GetPoints() {
		if x.GetNation() == p.nation {
			balance = int64(x.GetOwn()) - int64(x.GetOther())
		}
	}
	return lost, held, balance, t.rules.odds(t.front.troops, t.front.host(p.nation), ground{cover: 100})
}

// peace judges the end of a war. It is worth much to who loses, and less than nothing to who is about to win.
func (t *talks) peace(p *power) int64 {
	lost, held, balance, odds := t.standing(p)
	worth := weariness + (lost-held)*provinceWorth - balance*warPoint
	worth += furtherWar * int64(len(t.self.wars)-1)
	if t.debt > 0 {
		worth += upperHand
	}
	if p.near() {
		if odds >= attackOdds {
			worth -= upperHand
		} else if odds < safeOdds {
			worth += upperHand
		}
	}
	return worth
}

// desperate reports whether the nation is lost without help: it cannot pay, or is about to lose its last towns.
func (t *talks) desperate() bool {
	return t.stage == pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT || t.beaten()
}

// beaten reports whether half of the land is lost, and the army is too weak to win it back.
func (t *talks) beaten() bool {
	lost := 0
	for _, o := range t.view.GetOccupations() {
		if !o.GetOccupying() {
			lost++
		}
	}
	if lost == 0 || 2*lost < len(t.view.GetEconomy().GetProvinces()) {
		return false
	}
	for _, key := range t.self.wars {
		if _, _, _, odds := t.standing(t.by[key]); odds < safeOdds {
			return true
		}
	}
	return false
}

// weighVassalage judges one side putting itself under the other.
func (t *talks) weighVassalage(d *deal, p *power, x *pb.TreatyVassalage, terms []*pb.TreatyTerm) {
	tribute := int64(x.GetTributePercent())
	d.vital = d.vital || x.GetVassal() == sender
	if x.GetVassal() == sender {
		var paid int64
		for _, term := range terms {
			if pay := term.GetPayment(); pay != nil && pay.GetPayer() != sender && pay.GetAfterHours() == 0 {
				paid += pay.GetMoney()
			}
			if loan := term.GetLoan(); loan != nil && loan.GetLender() != sender {
				paid += loan.GetAmount()
			}
		}
		protects := t.beaten()
		for _, key := range t.self.wars {
			protects = protects && (key == p.nation || p.might > t.by[key].might)
		}
		limit := t.view.GetEconomy().GetFinances().GetCreditLimit()
		saves := t.stage == pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT && paid > max(0, t.debt-limit)
		if !t.desperate() || !protects && !saves || !t.front.mandate.cede {
			d.impossible = true
			return
		}
		// Without help it would lose all of its income, so even the highest tribute is little.
		d.soft += rescue + t.view.GetEconomy().GetFinances().GetIncome()*(100-tribute)/100*tributeHours
		return
	}
	income := p.provinces * provinceIncome
	if p.figures != nil {
		income = p.figures.GetIncome()
	}
	d.soft += safety + income*tribute/100*tributeHours*p.trust()/100
	if len(t.self.wars) > 0 && !p.atWar || t.debt > 0 {
		d.soft -= feud // It has no soldiers to spare.
	}
	for _, key := range p.wars { // They may strike again.
		if foe := t.by[key]; foe != t.self && foe.might > t.self.might || t.friend(foe) {
			d.impossible = true
		}
	}
}

// weighAnnexation never agrees to the end of the nation itself, and takes another over if it can govern that.
func (t *talks) weighAnnexation(d *deal, p *power, x *pb.TreatyAnnexation) {
	if x.GetVassal() == sender || !t.governs(p.provinces, badlyOver) {
		d.impossible = true
		return
	}
	d.soft += p.provinces * provinceWorth
	if p.figures.GetMoney() == 0 {
		d.soft -= provinceWorth // It may have debts that nobody sees.
	}
}

// governs reports whether the load stays below a percentage of the capacity with some more provinces.
func (t *plan) governs(provinces, percent int64) bool {
	return t.reckless() || (t.load+provinces*provinceLoad)*100 <= t.capacity*percent
}

// reckless reports whether the nation never thinks of what it can govern.
func (t *plan) reckless() bool { return t.front != nil && t.front.mandate.overreach }

// possible reports whether the server would let the nation sign the terms, as far as the nation can know. Terms of a
// kind that it does not know are never signed.
func (t *talks) possible(p *power, terms []*pb.TreatyTerm) bool {
	if len(terms) == 0 || p.signed >= mostTreaties {
		return false
	}
	embassy, peace := p.embassy, false
	for _, term := range terms {
		embassy = embassy || term.GetEmbassy() != nil
		peace = peace || term.GetPeace() != nil
	}
	if peace != p.atWar {
		return false
	}
	subject := t.self.overlord != "" || p.overlord != ""
	year := content.StartYear + t.minute*t.rules.techYears/max(1, int64(t.view.GetTechnology().GetNeeded()))
	for _, term := range terms {
		ok := true
		switch x := term.GetTerm().(type) {
		case *pb.TreatyTerm_Payment:
			ok = t.exists(asset(x.Payment)) && (!t.discredited() || x.Payment.GetPayer() != sender || x.Payment.GetGood() != nil)
		case *pb.TreatyTerm_Subsidy:
			ok = t.exists(asset(x.Subsidy)) && (!t.discredited() || x.Subsidy.GetPayer() != sender || x.Subsidy.GetGood() != nil)
		case *pb.TreatyTerm_Loan:
			ok = !t.discredited()
		case *pb.TreatyTerm_Technology:
			ok = t.teachable(x.Technology.GetTechnology(), x.Technology.GetGiver() == sender, year)
		case *pb.TreatyTerm_Embassy:
			ok = !p.embassy
		case *pb.TreatyTerm_TradeAgreement:
			ok = embassy && !p.trade
		case *pb.TreatyTerm_Embargo:
			third := t.by[x.Embargo.GetNation()]
			ok = embassy && third != nil && third != p && third != t.self
		case *pb.TreatyTerm_NonAggressionPact:
			ok = p.pact < pb.PactKind_PACT_KIND_NON_AGGRESSION
		case *pb.TreatyTerm_DefensivePact:
			ok = p.pact < pb.PactKind_PACT_KIND_DEFENSIVE && !subject
		case *pb.TreatyTerm_Alliance:
			ok = p.pact < pb.PactKind_PACT_KIND_ALLIANCE && !subject
		case *pb.TreatyTerm_Peace:
		case *pb.TreatyTerm_Vassalage:
			vassal := p
			if x.Vassalage.GetVassal() == sender {
				vassal = t.self
			}
			ok = !subject && len(vassal.vassals) == 0
		case *pb.TreatyTerm_Annexation:
			ok = len(terms) == 1 && len(p.wars) == 0 && t.annexable(p)
		default:
			ok = false
		}
		if !ok {
			return false
		}
	}
	return true
}

// mostTreaties is the most treaties that two nations can have in force.
const mostTreaties = 10

func (t *talks) exists(good string, amount int64) bool {
	return amount > 0 && (good == money || slices.Contains(t.rules.goods, good))
}

// discredited reports whether the nation is in default on a loan, and so may not promise money.
func (t *talks) discredited() bool {
	return slices.ContainsFunc(t.view.GetContracts(), func(c *pb.Contract) bool { return c.GetPays() && c.GetLoan() && c.GetDefaulted() })
}

// teachable reports whether the nation can give a technology, or learn it.
func (t *talks) teachable(key string, gives bool, year int64) bool {
	view := t.view.GetTechnology()
	tech, ok := t.rules.set.Techs.Get(key)
	if !ok || tech.AvailableFrom > year {
		return false
	}
	if gives {
		return slices.Contains(view.GetKnown(), key)
	}
	unknown := func(key string) bool {
		return slices.ContainsFunc(view.GetUnknown(), func(u *pb.UnknownTechnology) bool { return u.GetTechnology() == key })
	}
	for _, needed := range tech.Prerequisites {
		if unknown(string(needed)) {
			return false
		}
	}
	return unknown(key)
}

// annexable reports whether a nation is a vassal of this one, or the other way round, for long enough.
func (t *talks) annexable(p *power) bool {
	return slices.ContainsFunc(t.view.GetVassalages().GetVassals(), func(v *pb.Vassal) bool {
		return int64(v.GetAnnexableTick()) <= int64(t.view.GetTick()) &&
			(v.GetNation() == p.nation && v.GetOverlord() == t.self.nation || v.GetNation() == t.self.nation && v.GetOverlord() == p.nation)
	})
}

// margin is how much better than even a deal must be for the nation to sign it. It grows with what changes hands, and
// much with a bad reputation or relation.
func (t *talks) margin(p *power, d *deal) int64 {
	percent := 2 + max(0, wellKnown-p.reputation) + max(0, -p.relation)/4
	if p.relation >= 50 {
		percent /= 2
	}
	if p == t.leader {
		percent += 10 // Every favour makes it stronger.
	}
	return unit + d.moved*percent/100
}

// surplus is what a deal is worth beyond the margin. The nation signs what is not below 0.
func (t *talks) surplus(p *power, d *deal) int64 {
	soft := d.soft
	if d.hard < 0 && !d.vital {
		most := int64(favourMost)
		if last, ok := t.memory.favours[p.nation]; ok && t.minute-last < favourPause {
			most = 0
		}
		soft = min(soft, most)
	}
	return d.hard + soft - t.margin(p, d)
}
