package planner

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// spyPurse is how many times the price of a spy or a mission there must be beyond the reserve. Espionage is for nations
// that have nothing better to do with their money.
const spyPurse = 10

// spy recruits spies and lets them steal technologies, which goes on beside the research. Who has nothing to steal that is
// worth its price watches the spies of others at home, until the army needs somebody to scout.
func (t *plan) spy() {
	view := t.view.GetEspionage()
	if t.frozen || t.hungry || t.rules.level.Spies == 0 {
		return
	}
	spies := int64(len(view.GetSpies()))
	if spies < min(t.rules.level.Spies, int64(view.GetMostSpies())) && t.purse(view.GetRecruitPrice()) {
		t.order(&pb.Command{Intention: &pb.Command_RecruitSpy{RecruitSpy: &pb.RecruitSpy{}}})
	}
	price := int64(0)
	for _, m := range view.GetMissions() {
		if m.GetMission() == pb.SpyMission_SPY_MISSION_STEAL_TECHNOLOGY {
			price = m.GetPrice()
		}
	}
	taken := map[string]bool{}
	for _, s := range view.GetSpies() {
		taken[s.GetTechnology()] = true
	}
	for _, s := range view.GetSpies() {
		if s.GetMission() != pb.SpyMission_SPY_MISSION_UNSPECIFIED && s.GetMission() != pb.SpyMission_SPY_MISSION_COUNTER_SPY {
			continue
		}
		mission := &pb.SendSpy{Spy: s.GetId(), Mission: pb.SpyMission_SPY_MISSION_STEAL_TECHNOLOGY}
		if mission.Nation, mission.Technology = t.secret(s, price, taken); mission.Nation == "" || !t.purse(price) {
			if s.GetMission() == pb.SpyMission_SPY_MISSION_COUNTER_SPY {
				continue
			}
			mission = &pb.SendSpy{Spy: s.GetId(), Mission: pb.SpyMission_SPY_MISSION_COUNTER_SPY}
		}
		if t.order(&pb.Command{Intention: &pb.Command_SendSpy{SendSpy: mission}}) {
			taken[mission.GetTechnology()], t.front.spied = true, true
		}
	}
}

// purse takes a price out of the budget if there is far more than that.
func (t *plan) purse(price int64) bool {
	return t.budget.covers([]amount{{money, spyPurse * price}}, false) && t.budget.spend([]amount{{money, price}}, false)
}

// secret returns the technology that is most worth stealing for a spy, and from whom, if any is worth the price: a theft
// saves a part of the money and of the time that research takes, if it succeeds. The discount on it tells how many of the
// neighbours and partners know it, but not who, so the nation tries those that history gives it first, and does not ask
// twice where there was nothing. It leaves its friends alone.
func (t *plan) secret(s *pb.Spy, price int64, taken map[string]bool) (nation, technology string) {
	view := t.view.GetTechnology()
	unknown := map[string]*pb.UnknownTechnology{}
	for _, u := range view.GetUnknown() {
		unknown[u.GetTechnology()] = u
	}
	for _, q := range view.GetQueue() {
		taken[q.GetTechnology()] = true
	}
	number := func(key string) int64 { n, _ := t.rules.set.Balance.Get(key); return n.Value }
	year := content.StartYear + t.minute*t.rules.techYears/max(1, int64(view.GetNeeded()))
	minutes := int64(view.GetNeeded()) // The work on any technology.
	part, most := number("spy_steal_progress_percent")*success(s, pb.SpyMission_SPY_MISSION_STEAL_TECHNOLOGY), price
	for key, tech := range t.rules.set.Techs.All() {
		u := unknown[key]
		if u == nil || u.GetDiscountPercent() == 0 || taken[key] || tech.AvailableFrom > year ||
			slices.ContainsFunc(tech.Prerequisites, func(p content.TechRef) bool { return unknown[string(p)] != nil }) {
			continue
		}
		if worth := (u.GetMoney() + t.gain(tech)*minutes) * part / 10000; worth > most {
			if from := t.knower(key); from != "" {
				nation, technology, most = from, key, worth
			}
		}
	}
	return nation, technology
}

func success(s *pb.Spy, mission pb.SpyMission) int64 {
	for _, c := range s.GetChances() {
		if c.GetMission() == mission {
			return int64(c.GetSuccessPercent())
		}
	}
	return 0
}

// scouting is for how many minutes a nation trusts what a spy has seen in a province, or takes a failure for an answer.
const scouting = 120

// spyOut sends a spy into the province of a town that the army is about to attack and that is out of sight. It returns true
// while the attack should wait for that.
func (f *front) spyOut(x *town) bool {
	const scout = pb.SpyMission_SPY_MISSION_SCOUT
	if f.rules.level.Spies == 0 || x.visible {
		return false
	}
	minute := f.tick / ticksPerMinute
	var idle *pb.Spy
	for _, s := range f.view.GetEspionage().GetSpies() {
		switch s.GetMission() {
		case scout:
			if s.GetProvince() == x.province {
				return true
			}
		case pb.SpyMission_SPY_MISSION_UNSPECIFIED, pb.SpyMission_SPY_MISSION_COUNTER_SPY:
			if idle == nil || s.GetSkill() > idle.GetSkill() {
				idle = s
			}
		}
	}
	if last, ok := f.memory.scouted[x.province]; idle == nil || f.spied || ok && minute-last < scouting {
		return false
	}
	f.memory.scouted[x.province] = minute
	f.give(&pb.Command{Intention: &pb.Command_SendSpy{SendSpy: &pb.SendSpy{Spy: idle.GetId(), Mission: scout, Province: x.province}}})
	return true
}

// knower returns the nation that is most likely to know a technology, and of equal ones the one that this nation likes
// least.
func (t *plan) knower(technology string) string {
	list := slices.DeleteFunc(slices.Clone(t.view.GetRelations()), func(r *pb.Relation) bool {
		return r.GetNation() == t.view.GetNation() || t.rules.minor(t.view, r.GetNation()) || slices.Contains(t.front.pacts, r.GetNation()) ||
			slices.ContainsFunc(t.view.GetEspionage().GetReports(), func(x *pb.SpyReport) bool {
				return x.GetOutcome() == pb.SpyOutcome_SPY_OUTCOME_FOUND_NOTHING && x.GetNation() == r.GetNation() && x.GetTechnology() == technology
			})
	})
	if len(list) == 0 {
		return ""
	}
	knows := func(nation string) int {
		n, _ := t.rules.set.Nations.Get(nation)
		if string(n.HeadStart) == technology || slices.Contains(n.Regional, content.TechRef(technology)) {
			return 0
		}
		return 1
	}
	return slices.MinFunc(list, func(a, b *pb.Relation) int {
		return cmp.Or(cmp.Compare(knows(a.GetNation()), knows(b.GetNation())), cmp.Compare(a.GetRelation(), b.GetRelation()),
			cmp.Compare(a.GetNation(), b.GetNation()))
	}).GetNation()
}
