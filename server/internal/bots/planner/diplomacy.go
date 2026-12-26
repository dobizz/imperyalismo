package planner

import (
	"cmp"
	"maps"
	"slices"
	"strconv"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	// mostTalks is the most commands of diplomacy in one decision, and mostProposals the most open proposals of the
	// nation. So nobody is flooded, and a person has time to read.
	mostTalks, mostProposals = 3, 2
	// sameNation is how many minutes lie between two proposals to a nation, and afterRefusal how many after one that
	// was declined, or to which nobody answered in that time. Then it is withdrawn.
	sameNation, afterRefusal = 30, 6 * 60
	// shortThought and thoughtSpread are how many minutes the nation takes for an answer: from 1 to 3.
	shortThought, thoughtSpread = 1, 3
	// rememberMinutes is for how long it remembers what it has heard. No proposal stays open for longer than a day.
	rememberMinutes = 26 * 60
	// lateMinutes is how late a subsidy must be for the nation to remember it for good. After a day the treaty is broken
	// and the subsidy is gone from the view.
	lateMinutes = 12 * 60
)

// dealings is what the planner remembers of its diplomacy. If it is lost, it waits once more before it answers, may
// repeat a proposal, and trusts again who has cheated it, as far as the reputation does not tell.
type dealings struct {
	talked int64 // The minute of the last round, in the time of this nation.
	seed   int64
	heard  map[string]int64 // When something that needs an answer was first seen.
	rests  map[string]int64 // Until when nothing is proposed to a nation.
	// proposals holds the number of the open proposal to a nation, as the view had it last.
	proposals map[string]uint32
	favours   map[string]int64 // When the nation last paid another one for agreements that cost that one nothing.
	cheated   map[string]bool  // Who did not pay back a loan, or did not keep up a subsidy.
	lacking   map[string]int64 // The minute since which a good was missing.
	behind    map[string]int64 // The minute since which a rival has more favour with a minor nation.
}

func newDealings(seed uint64) dealings {
	return dealings{
		talked: -1, seed: int64(seed % ticksPerMinute), //nolint:gosec // Below 300.
		heard: map[string]int64{}, rests: map[string]int64{}, proposals: map[string]uint32{}, favours: map[string]int64{},
		cheated: map[string]bool{}, lacking: map[string]int64{}, behind: map[string]int64{},
	}
}

// due reports whether it is time for a round. It is once a minute, at a moment that differs between the bots, as far as
// they decide more often than that.
func (d *dealings) due(tick int64) bool {
	now := (tick + d.seed) / ticksPerMinute
	due := now != d.talked
	d.talked = now
	return due
}

// lack notes which goods were missing at the end of a plan.
func (d *dealings) lack(wanted map[string]int64, minute int64) {
	maps.DeleteFunc(d.lacking, func(good string, _ int64) bool { return wanted[good] <= 0 })
	for good, amount := range wanted {
		if _, ok := d.lacking[good]; !ok && amount > 0 {
			d.lacking[good] = minute
		}
	}
}

// ready reports whether the nation has thought long enough about something.
func (t *talks) ready(what string, minutes int64) bool {
	since, ok := t.memory.heard[what]
	if !ok {
		t.memory.heard[what] = t.minute
		return false
	}
	return t.minute-since >= minutes
}

// negotiate is the part of the plan that deals with other nations. What binds the nation comes first.
func (t *plan) negotiate() {
	if !t.talk || t.front == nil {
		return
	}
	w := newPowers(t) // An annexed nation has none.
	if w == nil || len(t.view.GetEconomy().GetProvinces()) == 0 {
		return
	}
	x := &talks{plan: t, powers: w, left: mostTalks, open: map[string]bool{}, spoken: map[string]bool{}}
	x.remember()
	x.answerCalls()
	x.confer()
	x.attend()
	x.answer()
	x.withdraw()
	x.propose()
	x.court()
}

// say gives a command of diplomacy, as far as there is room for one. All of them come through here.
func (t *talks) say(c *pb.Command) bool {
	if t.left == 0 || !t.order(c) {
		return false
	}
	t.left--
	return true
}

func treatyKey(nation string, number uint32) string {
	return "treaty " + nation + " " + strconv.FormatUint(uint64(number), 10)
}

// remember brings the memory up to date with the treaties and debts of the view.
func (t *talks) remember() {
	m := t.memory
	maps.DeleteFunc(m.heard, func(_ string, at int64) bool { return t.minute-at > rememberMinutes })
	maps.DeleteFunc(m.rests, func(_ string, until int64) bool { return t.minute >= until })
	maps.DeleteFunc(m.favours, func(_ string, at int64) bool { return t.minute-at >= favourPause })
	open, signed := map[string]uint32{}, map[string]bool{}
	for _, x := range t.view.GetTreaties().GetTreaties() {
		if x.GetSigned() {
			signed[treatyKey(x.GetNation(), x.GetNumber())] = true
			continue
		}
		t.open[x.GetNation()] = true
		if x.GetProposed() {
			t.sent++
			open[x.GetNation()] = x.GetNumber()
		}
	}
	for nation, number := range m.proposals {
		if open[nation] != number && !signed[treatyKey(nation, number)] { // It was declined, or answered with other terms.
			m.rests[nation] = max(m.rests[nation], t.minute+afterRefusal)
		}
	}
	m.proposals = open
	for _, c := range t.view.GetContracts() {
		late := c.GetLateSinceTick() > 0 && int64(t.view.GetTick())-int64(c.GetLateSinceTick()) >= lateMinutes*ticksPerMinute
		if !c.GetPays() && (c.GetDefaulted() || !c.GetLoan() && late) {
			m.cheated[c.GetNation()] = true
		}
	}
}

// answer decides about the proposals of others, those that lapse first before others.
func (t *talks) answer() {
	list := slices.DeleteFunc(slices.Clone(t.view.GetTreaties().GetTreaties()), func(x *pb.Treaty) bool {
		return x.GetSigned() || x.GetProposed() || t.by[x.GetNation()] == nil
	})
	slices.SortStableFunc(list, func(a, b *pb.Treaty) int { return cmp.Compare(a.GetLapseTick(), b.GetLapseTick()) })
	for _, x := range list {
		p, key := t.by[x.GetNation()], treatyKey(x.GetNation(), x.GetNumber())
		wait := shortThought + (t.memory.seed+int64(x.GetNumber()))%thoughtSpread
		if !t.ready(key, wait) || t.spoken[p.nation] {
			continue
		}
		var terms []*pb.TreatyTerm
		for _, c := range x.GetClauses() {
			terms = append(terms, c.GetTerm())
		}
		d := t.weigh(p, terms)
		surplus := t.surplus(p, d)
		// If the server did not let the nation sign, for a reason that it did not think of, it declines.
		able := !d.impossible && t.memory.allows("sign "+key, t.minute)
		switch {
		case able && surplus >= 0:
			t.sign(p, x, d)
		case able && t.counter(p, x, terms, d, -surplus):
		default:
			t.say(&pb.Command{Intention: &pb.Command_CloseTreatyProposal{CloseTreatyProposal: &pb.CloseTreatyProposal{
				Nation: p.nation, Number: x.GetNumber(),
			}}})
		}
	}
}

func (t *talks) sign(p *power, x *pb.Treaty, d *deal) {
	if !t.say(&pb.Command{Intention: &pb.Command_AcceptTreaty{AcceptTreaty: &pb.AcceptTreaty{Nation: p.nation, Number: x.GetNumber()}}}) {
		return
	}
	t.spoken[p.nation] = true
	t.setAside(p, d)
}

// setAside takes what a deal costs at once out of the budget and the stock, for all that is decided after it.
// If the nation pays for an agreement that costs the other side nothing, it does so only once in a while.
func (t *talks) setAside(p *power, d *deal) {
	if d.hard < 0 && !d.vital {
		t.memory.favours[p.nation] = t.minute
	}
	for good, amount := range d.pays {
		t.budget.have[good] -= amount
		if good == money {
			t.money -= amount
		} else {
			t.stock[good] -= amount
		}
	}
}

const (
	// smallChange is how much may be missing for an answer with other terms, in percent of what changes hands, and
	// smallSum how much if nothing does.
	smallChange, smallSum = 25, 20 * unit
	mostTerms             = 8
)

// counter answers a proposal with terms that are fair, if it lacks only a little: the nation pays less, or asks for the
// rest in money. It does so once, not to a known cheat, not for an agreement that it does not want at all, and not if
// the proposal is itself an answer to one of its own.
func (t *talks) counter(p *power, x *pb.Treaty, terms []*pb.TreatyTerm, d *deal, missing int64) bool {
	if missing > max(smallSum, d.moved*smallChange/100) || t.sent >= mostProposals || t.memory.rests[p.nation] > 0 ||
		p.trust() == 0 || d.soft < 0 && !d.vital {
		return false
	}
	missing = (missing*103/100 + 2*unit) / unit * unit // The margin grows with it.
	list, done := make([]*pb.TreatyTerm, 0, len(terms)+1), false
	for _, term := range terms {
		pay := term.GetPayment()
		if done || pay == nil || pay.GetGood() != nil || pay.GetPayer() == sender && pay.GetMoney() <= missing {
			list = append(list, term)
			continue
		}
		amount := pay.GetMoney() + missing
		if pay.GetPayer() == sender {
			amount = pay.GetMoney() - missing
		}
		list, done = append(list, payment(pay.GetPayer(), money, amount, pay.GetAfterHours())), true
	}
	if !done {
		list = append(list, payment(pb.TreatySide_TREATY_SIDE_OTHER, money, missing, 0))
	}
	better := t.weigh(p, list)
	if len(list) > mostTerms || better.impossible || t.surplus(p, better) < 0 ||
		!t.say(&pb.Command{Intention: &pb.Command_CounterTreaty{CounterTreaty: &pb.CounterTreaty{Nation: p.nation, Number: x.GetNumber(), Terms: list}}}) {
		return false
	}
	t.proposed(p, better)
	return true
}

// proposed notes a proposal of the nation.
func (t *talks) proposed(p *power, d *deal) {
	t.sent++
	t.open[p.nation], t.spoken[p.nation] = true, true
	t.memory.rests[p.nation] = t.minute + sameNation
	t.setAside(p, d)
}

func payment(payer pb.TreatySide, good string, amount int64, hours uint32) *pb.TreatyTerm {
	p := &pb.TreatyPayment{Payer: payer, AfterHours: hours}
	if good == money {
		p.Asset = &pb.TreatyPayment_Money{Money: amount}
	} else {
		p.Asset = &pb.TreatyPayment_Good{Good: &pb.GoodAmount{Good: good, Amount: amount}}
	}
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Payment{Payment: p}}
}
