package planner

import (
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	// ruinPercent is the might of an enemy, in percent of that of the nation and its partner together, against which
	// it does not go to war even if a pact binds it. Its word counts, but it cannot be kept by a nation that is gone.
	ruinPercent = 200
	// eagerPercent is the same for a call that does not bind: then the two must be clearly stronger.
	eagerPercent = 67
	// warsAtOnce is how many wars the nation has at most if it can choose.
	warsAtOnce = 1
	// conferMinutes is how long the nation waits before it answers a conference, so that all can make demands.
	conferMinutes = 15
	// enoughBalance is the balance at which the nation settles a war also if it could go on, and longWar the minutes
	// after which it does.
	enoughBalance, longWar = 60, 24 * 60
)

// answerCalls joins the wars of partners, or refuses. Each call gets an answer, because silence is a refusal too.
func (t *talks) answerCalls() {
	for _, c := range t.view.GetObligations().GetCalls() {
		caller, enemy := t.by[c.GetNation()], t.by[c.GetEnemy()]
		if !c.GetReceived() || caller == nil || !t.ready("call "+c.GetNation()+" "+c.GetEnemy(), shortThought) {
			continue
		}
		t.say(&pb.Command{Intention: &pb.Command_AnswerCall{AnswerCall: &pb.AnswerCall{
			Caller: c.GetNation(), Enemy: c.GetEnemy(), Join: enemy != nil && t.joins(caller, enemy, c.GetBinding()),
		}}})
	}
}

// joins reports whether the nation goes to war for another.
func (t *talks) joins(caller, enemy *power, binding bool) bool {
	if !t.front.mandate.war || t.stage != pb.SolvencyStage_SOLVENCY_STAGE_SOLVENT || t.front.capital == nil || t.beaten() {
		return false
	}
	ratio := enemy.might * 100 / (t.self.might + caller.might)
	if binding {
		return ratio < ruinPercent
	}
	gains := enemy == t.leader || enemy.relation < 0 || slices.Contains(t.front.causes(), enemy.nation)
	return gains && !t.friend(enemy) && ratio <= eagerPercent && len(t.self.wars) < warsAtOnce
}

// confer takes part in peace conferences: on the nation itself, and on its enemies.
func (t *talks) confer() {
	view := t.view.GetPeaceTalks()
	on := map[string]*pb.PeaceConference{}
	for _, c := range view.GetConferences() {
		on[c.GetNation()] = c
		if c.GetNation() == t.self.nation {
			t.answerConference(c)
		}
	}
	for _, x := range view.GetPoints() {
		if p := t.by[x.GetNation()]; p != nil {
			t.settle(p, x, on[p.nation])
		}
	}
}

// settle opens a conference on an enemy when the nation has reached what it can, or joins one, and says what it wants.
func (t *talks) settle(p *power, x *pb.WarPoints, c *pb.PeaceConference) {
	balance := int64(x.GetOwn()) - int64(x.GetOther())
	number := func(key string) int64 { n, _ := t.rules.set.Balance.Get(key); return n.Value }
	provinces, ducats := t.demands(p, balance, number)
	done := len(t.front.memory.campaigns) == 0 || balance >= enoughBalance || t.warMinutes(p) >= longWar
	if c == nil {
		if done && len(provinces)+int(ducats) > 0 && balance >= number("conference_balance_minimum") && x.GetOpenTick() <= t.view.GetTick() {
			t.say(&pb.Command{Intention: &pb.Command_OpenConference{OpenConference: &pb.OpenConference{Nation: p.nation}}})
		}
		return
	}
	at := slices.IndexFunc(c.GetParties(), func(y *pb.ConferenceParty) bool { return y.GetNation() == t.self.nation })
	if balance <= 0 || at < 0 && !done {
		return
	}
	// It changes its demands only to ask for more, because each change makes an answer of the other side too late.
	if at >= 0 && (len(provinces) < len(c.GetParties()[at].GetProvinces()) ||
		len(provinces) == len(c.GetParties()[at].GetProvinces()) && ducats <= c.GetParties()[at].GetMoney()) {
		return
	}
	t.say(&pb.Command{Intention: &pb.Command_SetDemands{SetDemands: &pb.SetDemands{Nation: p.nation, Provinces: provinces, Money: ducats}}})
}

// demands returns what the nation wants of a beaten enemy, within its balance and only as much as it can govern: first
// what it occupies, then what is near its own land. For the rest of its balance it wants money, if it knows of any.
func (t *talks) demands(p *power, balance int64, number func(string) int64) (provinces []string, ducats int64) {
	home := map[string]bool{}
	if n, ok := t.rules.set.Nations.Get(t.self.nation); ok {
		for _, key := range n.Provinces {
			home[string(key)] = true
		}
	}
	var held, beside []*town
	for _, x := range t.front.towns {
		switch {
		case x.owner != p.nation:
		case x.holder == t.self.nation:
			held = append(held, x)
		case x.holder == p.nation && slices.ContainsFunc(t.held[t.self.nation], func(y *town) bool { return x.at.distance(y.at) <= neighbourHexes }):
			beside = append(beside, x)
		}
	}
	left := balance
	for _, x := range append(held, beside...) {
		cost := number("conference_cost_province")
		if x.capital {
			cost = number("conference_cost_capital")
		}
		switch {
		case t.recognised(x.province):
			cost = (cost*min(number("congress_claim_percent"), number("conference_cost_held_percent")) + 99) / 100
		case x.holder == t.self.nation || home[x.province]:
			cost = (cost*number("conference_cost_held_percent") + 99) / 100
		}
		if cost > left || int64(len(provinces)) >= number("conference_provinces_maximum") || !t.governs(int64(len(provinces)+1), badlyOver) {
			continue
		}
		left -= cost
		provinces = append(provinces, x.province)
	}
	// If the other side cannot pay, nothing of the settlement happens. So it asks for less than what there seems to be.
	if ducats = min(left*number("conference_money_ducats")*unit, p.figures.GetMoney()/2) / unit * unit; ducats < 100*unit {
		ducats = 0
	}
	return provinces, ducats
}

// answerConference answers the demands of those who are winning against the nation. It accepts what is less than it
// expects to lose anyway, refuses while the war goes well, and otherwise says nothing, which costs only what is
// occupied.
func (t *talks) answerConference(c *pb.PeaceConference) {
	if !t.ready("conference", conferMinutes) {
		return
	}
	var agreed, silent, ducats, lost, held, balance int64
	strong := true
	for _, y := range c.GetParties() {
		for _, x := range y.GetProvinces() {
			if x.GetGranted() {
				agreed++
			}
			if x.GetGrantedBySilence() {
				silent++
			}
		}
		if y.GetMoneyGranted() {
			ducats += y.GetMoney()
		}
		if p := t.by[y.GetNation()]; p != nil {
			theirs, ours, points, odds := t.standing(p)
			lost, held, balance, strong = lost+theirs, held+ours, balance+points, strong && odds >= holdOdds
		}
	}
	answer := func(accept bool) {
		t.say(&pb.Command{Intention: &pb.Command_AnswerConference{AnswerConference: &pb.AnswerConference{Accept: accept, Revision: c.GetRevision()}}})
	}
	if strong && held >= lost && (balance >= 0 || agreed > 0) {
		answer(false)
		return
	}
	expected := silent * provinceWorth // And what the enemy can take until the conference ends.
	for _, x := range t.front.threats() {
		if t.rules.odds(x.foes, t.front.troops, t.front.ground(x.town)) >= holdOdds &&
			!slices.ContainsFunc(t.view.GetOccupations(), func(o *pb.Occupation) bool { return o.GetProvince() == x.town.province }) {
			expected += provinceWorth
		}
	}
	mayCede := t.front.mandate.cede || agreed == 0
	if agreed*provinceWorth+ducats <= expected+weariness && ducats <= t.spare() && (ducats == 0 || !t.discredited()) && mayCede {
		answer(true)
	}
}

const (
	// hopelessMinutes is for how long a rival may have more favour before the nation gives up.
	hopelessMinutes = 8 * 60
	// courtAgain is for how long it leaves that minor nation alone then, and raiseMinutes how long lies between two looks
	// at whether it could pay more.
	courtAgain, raiseMinutes = 24 * 60, 60
	// seatsSoon is the favour from which on the nation prepares to govern the land of a minor nation.
	seatsSoon = 50
)

// court pays subsidies to minor nations near its land, so that they join it. It does so only with money that it has to
// spare for the whole way, and does not attack them.
func (t *talks) court() {
	set := func(nation string, ducats int64) bool {
		return t.say(&pb.Command{Intention: &pb.Command_SubsidizeMinorNation{SubsidizeMinorNation: &pb.SubsidizeMinorNation{
			Nation: nation, Ducats: uint32(ducats), //nolint:gosec // At most a few hundred.
		}}})
	}
	number := func(key string) int64 { n, _ := t.rules.set.Balance.Get(key); return n.Value }
	point, most, full := number("minor_favour_subsidy_ducats"), number("minor_favour_subsidy_maximum"), number("minor_favour_joins")
	courted, spare := int64(0), t.spare()
	// The patience differs between the bots, so of two who block each other one gives up first.
	patience := hopelessMinutes + t.memory.seed
	// affords returns the highest subsidy that the nation can pay for the whole way, half of it from what it will earn.
	// The faster it goes, the less can happen meanwhile.
	affords := func(m *pb.MinorNation) int64 {
		missing := full - int64(m.GetFavour())
		for points := most; points > 0; points /= 2 {
			hours := (missing + points - 1) / points
			if spare+t.net()*60*hours/2 >= missing*point*unit && spare >= points*point*unit {
				return points * point
			}
		}
		return 0
	}
	var choice *pb.MinorNation
	least, provinces := nowhere, int64(0)
	for _, m := range t.view.GetMinorNations() {
		if m.GetFate() != pb.MinorFate_MINOR_FATE_UNSPECIFIED {
			continue
		}
		land := int64(0)
		for _, owner := range t.owners { // Only a sum, so the order does not matter.
			if owner == m.GetNation() {
				land++
			}
		}
		// Two who both have all of the favour block each other for as long as they pay.
		if m.GetRank() != pb.SuitorRank_SUITOR_RANK_BEHIND && (m.GetRank() != pb.SuitorRank_SUITOR_RANK_EQUAL || int64(m.GetFavour()) < full) {
			delete(t.memory.behind, m.GetNation())
		} else if _, ok := t.memory.behind[m.GetNation()]; !ok {
			t.memory.behind[m.GetNation()] = t.minute
		}
		since, behind := t.memory.behind[m.GetNation()]
		if m.GetSubsidy() > 0 {
			provinces += land
			if t.frozen || t.money < int64(m.GetSubsidy())*unit || behind && t.minute-since >= patience {
				if set(m.GetNation(), 0) {
					t.memory.rests[m.GetNation()] = t.minute + courtAgain
				}
				continue
			}
			courted++
			if more := affords(m); more > int64(m.GetSubsidy()) && t.ready("raise "+m.GetNation(), raiseMinutes) && set(m.GetNation(), more) {
				delete(t.memory.heard, "raise "+m.GetNation())
			}
			spare -= (full - int64(m.GetFavour())) * point * unit // What the others will still cost.
			continue
		}
		apart := t.between(m.GetNation(), t.self.nation)
		if apart == nowhere {
			apart = t.toLand(t.view, m.GetNation())
		}
		if apart <= neighbourHexes && apart < least && !behind && t.memory.rests[m.GetNation()] == 0 && t.relationWith(m.GetNation()) >= 0 {
			choice, least = m, apart
		}
	}
	if choice == nil || courted >= t.rules.level.Courts || len(t.self.wars) > 0 || t.self.reputation < number("minor_suitor_reputation") {
		return
	}
	for _, owner := range t.owners {
		if owner == choice.GetNation() {
			provinces++
		}
	}
	room := t.capacity + int64(max(0, t.free-t.seatsHeld()))*t.rules.seatCapacity/2 // Seats can be built until then.
	if !t.reckless() && t.loadSoon()+provinces*provinceLoad > room {
		return
	}
	if ducats := affords(choice); ducats > 0 {
		set(choice.GetNation(), ducats)
	}
}

func (t *talks) relationWith(nation string) int64 {
	for _, r := range t.view.GetRelations() {
		if r.GetNation() == nation {
			return int64(r.GetRelation())
		}
	}
	return 0
}

// joinsSoon returns the load of the minor nations that are about to join the nation, for which it needs seats.
func (n *nation) joinsSoon() (load int64) {
	for _, m := range n.view.GetMinorNations() {
		if m.GetFate() == pb.MinorFate_MINOR_FATE_UNSPECIFIED && m.GetSubsidy() > 0 && m.GetFavour() >= seatsSoon &&
			m.GetRank() != pb.SuitorRank_SUITOR_RANK_BEHIND {
			land, _ := n.rules.set.Nations.Get(m.GetNation())
			load += int64(len(land.Provinces)) * provinceLoad
		}
	}
	return load
}
