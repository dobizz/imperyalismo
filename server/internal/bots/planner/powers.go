package planner

import (
	"cmp"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// mandate is what a brain may decide for its nation. A caretaker, which only looks after the nation of somebody else,
// gets less: this is the only place that says so.
type mandate struct {
	// war allows it to start one, also by joining that of a partner.
	war bool
	// cede allows it to give up land or independence with a signature.
	cede bool
	// overreach makes it take land as fast as it can, from minor nations too and in two wars at a time, and never think of
	// what it can govern. No level plays like that, see [Uncontrolled].
	overreach bool
	// keep makes it change nothing but what the nation needs to live, as a caretaker, see [Caretaker].
	keep bool
}

// wars is in how many wars it may be after it has declared one.
func (m mandate) wars() int {
	if m.overreach {
		return 2
	}
	return 1
}

var fullMandate = mandate{war: true, cede: true}

const (
	// neighbourHexes is how far apart the nearest towns of two neighbours are at most, in hexes. A unit marches that
	// far in less than half an hour.
	neighbourHexes = 15
	nowhere        = 1 << 30 // Farther than anything.
	// What makes the might of a nation: provinces count more, because soldiers can be recruited there.
	mightProvince, mightSoldier = 10, 5
	// leaderPercent is the might of the leader in percent of that of the second. Below that it is only the first of
	// several, and the estimates are not better than that.
	leaderPercent = 150
	// wellKnown is the reputation with which every nation starts.
	wellKnown = 70
)

// power is what the nation knows of another one that has a seat, or guesses. It says nothing of who plays it.
type power struct {
	nation               string
	relation, reputation int64
	// provinces and might are estimates, made in the same way for all, the own nation included.
	provinces, might int64
	apart            int // Hexes between the nearest towns that the two hold, as far as they are known.
	wars             []string
	atWar            bool
	noticed          bool // One of the two has given the other notice of a war.
	pact             pb.PactKind
	embassy, trade   bool
	overlord         string
	vassals          []string
	figures          *pb.Embassy     // Is nil without any.
	embargoes        map[string]bool // On whom it is bound to this nation to have one.
	faithless        bool            // It has broken a treaty or not paid a loan, and that is not forgotten yet.
	trades           int64           // Points for trades that the two completed a short while ago.
	signed           int             // Treaties in force between the two.
	// owes is what it has still to pay this nation.
	owes int64
}

// powers is the summary for diplomacy: all nations that still play, by nation.
type powers struct {
	list []*power // Without the own nation.
	by   map[string]*power
	self *power
	// leader is the one that is far ahead of all others, or nil. The own nation is never its own leader.
	leader *power
	// partners counts the nations that this one has to help when they are attacked.
	partners int64
	held     map[string][]*town // The known towns, by holder. For lookup only.
	// owners is who has each province, as far as is known or likely.
	owners map[string]string
}

func newPowers(t *plan) *powers {
	w := &powers{by: map[string]*power{}, held: map[string][]*town{}}
	view := t.view
	gone := map[string]string{} // The heir of each annexed nation.
	for _, a := range view.GetVassalages().GetAnnexed() {
		gone[a.GetNation()] = a.GetBy()
	}
	for _, r := range view.GetRelations() {
		if t.rules.minor(view, r.GetNation()) || gone[r.GetNation()] != "" {
			continue
		}
		p := &power{nation: r.GetNation(), relation: int64(r.GetRelation()), reputation: int64(r.GetReputation()), apart: nowhere, embargoes: map[string]bool{}}
		for _, c := range r.GetReputationCauses() {
			p.faithless = p.faithless || c.GetCause() == pb.DiplomaticCause_DIPLOMATIC_CAUSE_LOAN_DEFAULT ||
				c.GetCause() == pb.DiplomaticCause_DIPLOMATIC_CAUSE_TREATY_BROKEN
		}
		for _, c := range r.GetCauses() {
			if c.GetCause() == pb.DiplomaticCause_DIPLOMATIC_CAUSE_TRADE_COMPLETED {
				p.trades = int64(c.GetPoints())
			}
		}
		w.by[p.nation] = p
		if p.nation == view.GetNation() {
			w.self = p
		} else {
			w.list = append(w.list, p)
		}
	}
	if w.self == nil {
		return nil
	}
	for _, x := range t.front.towns {
		w.held[x.holder] = append(w.held[x.holder], x)
	}
	w.addTies(view)
	w.addTreaties(t)
	w.weighAll(t, gone)
	return w
}

// addTies fills in the wars, pacts, vassals and embassies.
func (w *powers) addTies(view *pb.ViewSnapshot) {
	for _, x := range view.GetWarfare().GetWars() {
		a, b := w.by[x.GetAggressor()], w.by[x.GetDefender()]
		if a == nil || b == nil {
			continue
		}
		a.wars, b.wars = append(a.wars, b.nation), append(b.wars, a.nation)
		a.atWar, b.atWar = a.atWar || b == w.self, b.atWar || a == w.self
	}
	for _, x := range view.GetVassalages().GetVassals() {
		if a, b := w.by[x.GetNation()], w.by[x.GetOverlord()]; a != nil && b != nil {
			a.overlord, b.vassals = b.nation, append(b.vassals, a.nation)
		}
	}
	for _, x := range view.GetObligations().GetPacts() {
		if p := w.by[x.GetNation()]; p != nil {
			p.pact = x.GetKind()
			if p.pact >= pb.PactKind_PACT_KIND_DEFENSIVE {
				w.partners++
			}
		}
	}
	for _, x := range view.GetObligations().GetNotices() {
		if p := w.by[x.GetNation()]; p != nil {
			p.noticed = true
		}
	}
	for _, x := range view.GetEmbassies() {
		if p := w.by[x.GetNation()]; p != nil {
			p.figures = x
		}
	}
}

func (w *powers) addTreaties(t *plan) {
	view := t.view
	for _, x := range view.GetTreaties().GetTreaties() {
		p := w.by[x.GetNation()]
		if p == nil || !x.GetSigned() {
			continue
		}
		p.signed++
		for _, c := range x.GetClauses() {
			p.embassy = p.embassy || c.GetTerm().GetEmbassy() != nil && !c.GetDone()
			p.trade = p.trade || c.GetTerm().GetTradeAgreement() != nil && !c.GetDone()
			if e := c.GetTerm().GetEmbargo(); e.GetOther() && !c.GetDone() {
				p.embargoes[e.GetNation()] = true
			}
		}
	}
	for _, x := range view.GetContracts() {
		if p := w.by[x.GetNation()]; p != nil && !x.GetPays() {
			if x.GetGood() == money {
				p.owes += x.GetLeft()
			} else {
				p.owes += min(x.GetLeft(), mostAmount) * t.rules.worth[x.GetGood()] / unit
			}
		}
	}
}

// weighAll estimates how strong everybody is, and finds the leader. What nobody has seen is taken to be as at the start
// of the match, except that an heir has the land of a nation that it annexed.
func (w *powers) weighAll(t *plan, gone map[string]string) {
	w.owners = map[string]string{}
	for key, n := range t.rules.set.Nations.All() {
		for gone[key] != "" {
			key = gone[key]
		}
		for _, p := range n.Provinces {
			w.owners[string(p)] = key
		}
	}
	for _, r := range t.view.GetHexes() {
		if r.GetProvince() != "" {
			w.owners[r.GetProvince()] = r.GetOwner()
		}
	}
	for _, owner := range w.owners { // Only a sum, so the order does not matter.
		if p := w.by[owner]; p != nil {
			p.provinces++
		}
	}
	w.self.provinces = int64(len(t.view.GetEconomy().GetProvinces()))
	seen := map[string]int64{}
	for _, u := range t.view.GetUnits() {
		if kind := t.rules.kinds[u.GetType()]; kind != nil && !kind.naval {
			seen[u.GetOwner()]++
		}
	}
	for _, p := range w.by {
		soldiers := max(seen[p.nation], p.provinces/2) // About what a nation at peace has.
		switch {
		case p == w.self:
			soldiers = seen[p.nation]
		case p.figures != nil:
			p.provinces, soldiers = int64(p.figures.GetProvinces()), max(seen[p.nation], int64(p.figures.GetSoldiers()))
		}
		p.might = max(1, p.provinces*mightProvince+soldiers*mightSoldier)
		p.apart = w.between(p.nation, w.self.nation)
	}
	own := map[string]int64{}
	for key, p := range w.by {
		own[key] = p.might
	}
	for _, p := range w.by {
		for _, v := range p.vassals {
			p.might += own[v] / 2
		}
	}
	order := append(slices.Clone(w.list), w.self)
	slices.SortStableFunc(order, func(a, b *power) int { return cmp.Compare(b.might, a.might) })
	if len(order) > 1 && order[0] != w.self && order[0].might*100 >= order[1].might*leaderPercent {
		w.leader = order[0]
	}
}

// between returns how many hexes are between the nearest known towns of two nations.
func (w *powers) between(a, b string) int {
	least := nowhere
	for _, x := range w.held[a] {
		for _, y := range w.held[b] {
			least = min(least, x.at.distance(y.at))
		}
	}
	return least
}

// toLand returns how many hexes are between the nearest town of the nation and the nearest known land of another. It is for
// one whose towns nobody has seen: a view shows the land near the border, and the town behind it only to who goes there.
func (w *powers) toLand(view *pb.ViewSnapshot, nation string) int {
	least := nowhere
	for _, r := range view.GetHexes() {
		if r.GetOwner() != nation {
			continue
		}
		start := placeAt(r.GetColumn(), r.GetRow())
		for i := range r.GetTerrain() {
			for _, x := range w.held[w.self.nation] {
				least = min(least, x.at.distance(start+place(i))) //nolint:gosec // On the map.
			}
		}
	}
	return least
}

func (p *power) near() bool { return p.apart <= neighbourHexes }

// fights reports whether a nation is at war with another.
func (p *power) fights(nation string) bool { return slices.Contains(p.wars, nation) }

// friend reports whether the nation has reason not to act against another: a pact or a vassalage.
func (w *powers) friend(p *power) bool {
	return p.pact > pb.PactKind_PACT_KIND_UNSPECIFIED || p.overlord == w.self.nation || w.self.overlord == p.nation
}

// against reports whether a nation is a natural partner against the leader: it lives near it or fights it.
func (w *powers) against(p *power) bool {
	return w.leader != nil && p != w.leader && p.overlord != w.leader.nation &&
		(p.fights(w.leader.nation) || w.between(p.nation, w.leader.nation) <= neighbourHexes)
}

// trust is how much of a promise of a nation counts, in percent. Those who are known to have broken one get none.
func (p *power) trust() int64 {
	switch {
	case p.faithless:
		return 0
	case p.reputation >= wellKnown:
		return min(100, 90+(p.reputation-wellKnown)/3)
	}
	return max(0, 90-2*(wellKnown-p.reputation))
}
