package planner

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	// embassyHours is for how long the nation offers embassies and trade agreements. Pacts are for pactHours.
	embassyHours = 168
	// tradesAtLeast is how many trades with a nation there must have been of late for a trade agreement.
	tradesAtLeast = 5
	// lackMinutes is for how long a good must be missing before the nation asks a friend for it, and askedPercent what
	// it offers for it, in percent of its worth. That is a little less than what it is worth to it.
	lackMinutes, askedPercent = 60, 120
	// friendly is the relation from which on the nation asks for goods.
	friendly = 10
	// stalemate is how many minutes a war lasts before the nation proposes peace, unless it is losing.
	stalemate = 3 * 60
	// smallTribute is what the nation offers when it asks for protection, in percent of its taxes.
	smallTribute = 10
)

// withdraw takes back the proposals of the nation that nobody has answered for long. What was set aside for them is
// needed, and there may be something better to propose.
func (t *talks) withdraw() {
	for _, x := range t.view.GetTreaties().GetTreaties() {
		// A proposal stays open for a day.
		if x.GetProposed() && !x.GetSigned() && int64(x.GetLapseTick())-int64(t.view.GetTick()) <= (24*60-afterRefusal)*ticksPerMinute {
			t.say(&pb.Command{Intention: &pb.Command_CloseTreatyProposal{CloseTreatyProposal: &pb.CloseTreatyProposal{
				Nation: x.GetNation(), Number: x.GetNumber(),
			}}})
		}
	}
}

// offer proposes terms to a nation, if that is possible, not too soon, and good for this one.
func (t *talks) offer(p *power, terms ...*pb.TreatyTerm) bool {
	if t.sent >= t.rules.level.Proposals || t.open[p.nation] || t.spoken[p.nation] || t.memory.rests[p.nation] > 0 {
		return false
	}
	d := t.weigh(p, terms)
	if d.impossible || t.surplus(p, d) < 0 ||
		!t.say(&pb.Command{Intention: &pb.Command_ProposeTreaty{ProposeTreaty: &pb.ProposeTreaty{Nation: p.nation, Terms: terms}}}) {
		return false
	}
	t.proposed(p, d)
	return true
}

func embassyTerm() *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Embassy{Embassy: &pb.TreatyEmbassy{Hours: embassyHours}}}
}

func tradeTerm() *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_TradeAgreement{TradeAgreement: &pb.TreatyTradeAgreement{Hours: embassyHours}}}
}

func calmTerm() *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_NonAggressionPact{NonAggressionPact: &pb.TreatyNonAggressionPact{Hours: pactHours}}}
}

func defenceTerm() *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_DefensivePact{DefensivePact: &pb.TreatyDefensivePact{Hours: pactHours}}}
}

func peaceTerm() *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Peace{Peace: &pb.TreatyPeace{}}}
}

// layDown ends the wars with nations that have lost the game, whose garrisons only defend themselves. They accept any
// peace. The nation takes what it occupies first.
func (t *talks) layDown() {
	for _, nation := range t.front.enemies {
		if !fallen(t.view, nation) || t.memory.rests[nation] > 0 || slices.ContainsFunc(t.view.GetOccupations(), func(o *pb.Occupation) bool {
			return o.GetOccupying() && o.GetNation() == nation
		}) {
			continue
		}
		if t.say(&pb.Command{Intention: &pb.Command_ProposeTreaty{ProposeTreaty: &pb.ProposeTreaty{Nation: nation, Terms: []*pb.TreatyTerm{peaceTerm()}}}}) {
			t.memory.rests[nation] = t.minute + sameNation
		}
	}
}

// propose offers treaties, the most urgent first. Of each kind the nearest nation comes first, so that the nation has
// ties to its neighbours before others.
func (t *talks) propose() {
	near := slices.Clone(t.list)
	slices.SortStableFunc(near, func(a, b *power) int { return cmp.Compare(a.apart, b.apart) })
	t.sue(near)
	t.layDown()
	t.seekProtection(near)
	if t.stage == pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT {
		return
	}
	for _, p := range near {
		if t.against(p) { // It needs partners, and so do they.
			t.offer(p, defenceTerm())
		}
	}
	for _, p := range near {
		if far := t.rules.level.Embassies; (int64(p.apart) <= far || far == bots.Everywhere) && !p.embassy {
			t.offer(p, embassyTerm())
		}
	}
	for _, p := range near {
		shared := slices.ContainsFunc(p.wars, func(foe string) bool { return t.by[foe].atWar })
		if shared || p.near() && p.might*2 > t.self.might*3 {
			t.offer(p, defenceTerm())
		}
		if p.near() && p.might*100 >= t.self.might*t.rules.level.PactMight {
			t.offer(p, calmTerm())
		}
	}
	for _, p := range near {
		if p.trades >= tradesAtLeast && !p.trade {
			if p.embassy {
				t.offer(p, tradeTerm())
			} else {
				t.offer(p, embassyTerm(), tradeTerm())
			}
		}
	}
	t.ask()
}

// sue asks for peace where a war is lost, pointless, or one too many. Who loses offers money too, if there is some.
func (t *talks) sue(near []*power) {
	for _, p := range near {
		if !p.atWar {
			continue
		}
		worth := t.peace(p)
		lost, held, balance, _ := t.standing(p)
		losing := lost > held || balance < 0
		if worth <= 0 || !losing && t.reckless() || !losing && len(t.self.wars) < 2 && t.warMinutes(p) < stalemate {
			continue
		}
		if pay := min(worth/2, t.spare()/2) / unit * unit; losing && pay > 0 {
			t.offer(p, peaceTerm(), payment(sender, money, pay, 0))
		} else {
			t.offer(p, peaceTerm())
		}
	}
}

// warMinutes returns how long the war with a nation has lasted.
func (t *talks) warMinutes(p *power) int64 {
	for _, w := range t.view.GetWarfare().GetWars() {
		if a, b := w.GetAggressor(), w.GetDefender(); a == p.nation && b == t.self.nation || a == t.self.nation && b == p.nation {
			return (int64(t.view.GetTick()) - int64(w.GetSinceTick())) / ticksPerMinute
		}
	}
	return 0
}

// seekProtection offers to become a vassal when there is no other way out: of a nation that pays the debt, or of one
// that is stronger than the enemies.
func (t *talks) seekProtection(near []*power) {
	if !t.desperate() {
		return
	}
	terms := []*pb.TreatyTerm{{Term: &pb.TreatyTerm_Vassalage{Vassalage: &pb.TreatyVassalage{Vassal: sender, TributePercent: smallTribute}}}}
	if t.debt > 0 {
		terms = append(terms, payment(pb.TreatySide_TREATY_SIDE_OTHER, money, (t.debt+unit-1)/unit*unit, 0))
	}
	for _, p := range near {
		if !p.atWar && p.relation >= 0 && t.offer(p, terms...) {
			return // One overlord is all that it can have.
		}
	}
}

// ask offers money to a friend for what the nation has lacked for long and could not buy.
func (t *talks) ask() {
	for _, good := range t.rules.goods {
		since, ok := t.memory.lacking[good]
		if !ok || t.minute-since < lackMinutes {
			continue
		}
		price := min(t.price(good), t.rules.worth[good]) * askedPercent / 100
		units := min((t.keeps(good)-t.stock[good])/unit, t.spare()/3/max(price, 1))
		if units*unit < offerAtLeast {
			continue
		}
		friends := slices.DeleteFunc(slices.Clone(t.list), func(p *power) bool { return p.relation < friendly })
		slices.SortStableFunc(friends, func(a, b *power) int { return cmp.Compare(b.relation, a.relation) })
		for _, p := range friends {
			if t.offer(p, payment(pb.TreatySide_TREATY_SIDE_OTHER, good, units*unit, 0), payment(sender, money, units*price, 0)) {
				break
			}
		}
	}
}
