package planner

import (
	"cmp"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// alert says how much of the nation may go into its army.
type alert int

const (
	peace  alert = iota // Also in a war with somebody who is far away.
	cause               // There is a neighbour on whom the nation could declare war.
	war                 // An enemy is near.
	danger              // A town of the nation is threatened or lost.
)

// share is the most that the army may take, in percent: of the people, and of the income for its upkeep.
type share struct{ people, income int64 }

// share depends on the level only as long as no enemy is near. A nation whose land is full of buildings cannot grow by
// building any more, so it can have a larger army then.
func (t *plan) share() share {
	level := &t.rules.level
	switch t.alert {
	case danger:
		return share{25, 50}
	case war:
		return share{max(15, level.ArmyFull), 35}
	}
	people := level.ArmyPeace
	if t.alert == cause {
		people = level.ArmyCause
	}
	if t.grown() {
		people = max(people, level.ArmyFull)
	}
	return share{people, max(10, people*5/2)}
}

// What garrisons a level has.
const (
	capitalOnly = iota
	nearOthers  // And the towns that are near the land of others.
	everyTown
)

const (
	// nearLand is how near land of others is to a town, in hexes, that needs a garrison for it. nearEnemy is how near
	// that of an enemy is for the nation to arm.
	nearLand, nearEnemy = 6, 15
	// lumberKept is left for a governor's seat.
	lumberKept = 25 * unit
	// recruitsAtLeast is how many laborers a province must have beside the recruits.
	recruitsAtLeast = 2 * unit
	// suppliesKept is for how many minutes there must be of what a kind of unit uses, such as gunpowder.
	suppliesKept = 240
	// recruitsAtOnce is the most orders for units in a minute.
	recruitsAtOnce = 3
)

// closeness is how near foreign land is to a town of the nation.
type closeness struct {
	town  *town
	hexes int
}

// borders returns the towns of the nation by how near they are to the land of others, the nearest first. Land that
// is further away than hexes counts for none.
func (f *front) borders(hexes int, others func(owner string) bool) []closeness {
	var list []closeness
	for _, t := range f.towns {
		if t.holder != f.nation {
			continue
		}
		least := hexes + 1
		for _, r := range f.view.GetHexes() {
			if owner := r.GetOwner(); owner == "" || owner == f.nation || abs(int(r.GetRow())-t.at.row()) >= least || !others(owner) {
				continue
			}
			start := placeAt(r.GetColumn(), r.GetRow())
			for i, terrain := range r.GetTerrain() {
				if f.rules.enter[terrain] > 0 {
					least = min(least, t.at.distance(start+place(i))) //nolint:gosec // On the map.
				}
			}
		}
		if least <= hexes {
			list = append(list, closeness{t, least})
		}
	}
	slices.SortFunc(list, func(a, b closeness) int {
		return cmp.Or(cmp.Compare(a.hexes, b.hexes), cmp.Compare(a.town.at, b.town.at))
	})
	return list
}

func (f *front) isEnemy(nation string) bool { return slices.Contains(f.enemies, nation) }

// alert returns how much the nation has to fear, or to win.
func (f *front) alert() alert {
	if len(f.enemies) > 0 {
		if len(f.threats()) > 0 || slices.ContainsFunc(f.towns, func(t *town) bool { return t.owner == f.nation && t.holder != f.nation }) {
			return danger
		}
		if len(f.borders(nearEnemy, f.isEnemy)) > 0 {
			return war
		}
		return peace
	}
	if causes := f.causes(); len(causes) > 0 && len(f.borders(nearEnemy, func(n string) bool { return slices.Contains(causes, n) })) > 0 {
		return cause
	}
	return peace
}

// posts returns the towns that should have a garrison, the most important first: the capital and those near the land
// of nations without a pact. Minor nations never attack.
func (f *front) posts() (list []*town) {
	if f.capital != nil {
		list = append(list, f.capital)
	}
	if f.rules.level.Garrisons == capitalOnly {
		return list
	}
	for _, b := range f.borders(nearLand, func(n string) bool { return !f.rules.minor(f.view, n) && !slices.Contains(f.pacts, n) }) {
		if b.town != f.capital {
			list = append(list, b.town)
		}
	}
	if f.rules.level.Garrisons == everyTown {
		for _, x := range f.towns {
			if x.holder == f.nation && !slices.Contains(list, x) {
				list = append(list, x)
			}
		}
	}
	return list
}

// station sends units to towns without a garrison, as long as there is no war near.
func (f *front) station() {
	posts := f.posts()
	idle := f.troops.free()
	var empty []*town
	for _, t := range posts {
		if at := idle.near(t.at, atTown); len(at) > 0 {
			at[:1].take()
			continue
		}
		if !slices.ContainsFunc(idle, func(u *troop) bool {
			if !u.busy && u.order == pb.OrderKind_ORDER_KIND_MOVE && u.goal.distance(t.at) <= atTown {
				u.busy = true
				return true
			}
			return false
		}) {
			empty = append(empty, t)
		}
	}
	for _, t := range empty {
		if spare := f.troops.free().nearest(f.ways(t)); len(spare) > 0 {
			spare[:1].take()
			f.send(spare[:1], t.at, false)
		}
	}
}

// arm recruits while the nation is in danger, before the economy grows, and garrison when there is nothing to fear,
// from what the economy leaves.
func (t *plan) arm() {
	if t.front != nil && t.alert >= war {
		t.recruit()
	}
}

func (t *plan) garrison() {
	if t.front != nil && t.alert < war {
		t.recruit()
	}
}

// recruit orders units as long as the nation can feed and pay them. One that cannot pay takes back what it ordered,
// and an insolvent one that has nothing to fear sends a unit home.
func (t *plan) recruit() {
	soldiers, upkeep := int64(0), int64(0)
	count := func(key string) {
		if kind := t.rules.kinds[key]; kind != nil {
			soldiers, upkeep = soldiers+kind.people, upkeep+kind.upkeep
		}
	}
	for _, u := range t.view.GetUnits() {
		if u.GetOwner() == t.view.GetNation() {
			count(u.GetType())
		}
	}
	for _, p := range t.provinces {
		for _, r := range p.view.GetRecruitment() {
			if t.keeping() {
				count(r.GetUnit()) // The player ordered it, see repair.
				continue
			}
			waits := !r.GetPaid() && (r.GetWait() == pb.WaitReason_WAIT_REASON_RESOURCES || r.GetWait() == pb.WaitReason_WAIT_REASON_WORKERS)
			if waits || t.frozen && !r.GetPaid() || t.stage == pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT {
				t.memory.pause(recruitKey(p.key), t.minute)
				t.order(&pb.Command{Intention: &pb.Command_CancelRecruitment{CancelRecruitment: &pb.CancelRecruitment{
					Province: p.key, Recruitment: r.GetId(),
				}}})
				continue
			}
			count(r.GetUnit())
		}
	}
	if t.frozen {
		if t.stage == pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT && t.alert < war && !t.keeping() {
			t.disband(t.front.troops)
		}
		return
	}
	if t.hungry || t.foodNow < t.eaten && (t.alert < war || t.foodLasts() < foodKept) {
		return
	}
	share := t.share()
	if t.alert < war {
		t.budget.keep[lumber] = lumberKept
	}
	if t.alert == danger { // This is the bad hour that the reserve is for.
		reserve := t.budget.keep[money]
		t.budget.keep[money] = max(reserve/2, t.reserves[money])
		defer func() { t.budget.keep[money] = reserve }()
	}
	for range recruitsAtOnce {
		best := t.bestRecruit()
		if best == nil {
			return
		}
		soldiers, upkeep = soldiers+best.people, upkeep+best.upkeep
		if soldiers*100 > (t.people+soldiers)*share.people || upkeep*100 > t.income*share.income {
			return
		}
		at := t.barracks(best)
		if at == nil || !t.budget.spend(t.terms(best.key), false) {
			return
		}
		if t.order(&pb.Command{Intention: &pb.Command_RecruitUnit{RecruitUnit: &pb.RecruitUnit{Province: at.key, Unit: best.key}}}) {
			at.drafted = true
		}
	}
}

// disband sends the weakest of some units home.
func (t *plan) disband(units force) {
	if len(units) == 0 {
		return
	}
	u := slices.MinFunc(units, func(a, b *troop) int { return cmp.Or(cmp.Compare(a.power, b.power), cmp.Compare(a.id, b.id)) })
	t.order(&pb.Command{Intention: &pb.Command_DisbandUnit{DisbandUnit: &pb.DisbandUnit{Unit: u.id}}})
}

// terms returns what a unit costs now.
func (t *plan) terms(key string) (cost []amount) {
	for _, x := range t.view.GetEconomy().GetUnitTerms() {
		if x.GetUnit() == key {
			for _, c := range x.GetCost() {
				cost = append(cost, amount{c.GetGood(), c.GetAmount()})
			}
		}
	}
	return cost
}

// bestRecruit returns the kind of land unit that is strongest against the enemies that are known, for the people whom
// it takes, of those that the nation can pay for and supply now. It is nil if there is none.
func (t *plan) bestRecruit() (best *soldiery) {
	most := int64(0)
	for _, x := range t.view.GetEconomy().GetUnitTerms() {
		kind := t.rules.kinds[x.GetUnit()]
		if kind == nil || kind.naval || x.GetLocked() || !t.budget.covers(t.terms(kind.key), false) {
			continue
		}
		if slices.ContainsFunc(kind.supplies, func(a amount) bool {
			return t.stock[a.good]+suppliesKept*t.flow[a.good] < suppliesKept*a.amount
		}) {
			continue
		}
		one := &troop{kind: kind, power: int64(x.GetStrength())}
		if score := t.rules.power(force{one}, t.front.foes) * unit / max(x.GetPeople(), 1); score > most {
			best, most = kind, score
		}
	}
	return best
}

// barracks returns the province that recruits next: in danger one near it, else a post without a garrison, and of
// equal ones the one with most people.
func (t *plan) barracks(kind *soldiery) (best *province) {
	urgent := map[string]int{}
	if t.alert >= war {
		for _, x := range t.front.towns { // Units from an island would be of no use.
			if t.front.capital == nil || x == t.front.capital || t.front.ways(t.front.capital)[x.at] > 0 {
				urgent[x.province] = 1
			}
		}
		for _, x := range t.front.threats() {
			urgent[x.town.province] = 2
			if len(x.foes.near(x.town.at, engaged)) > 0 {
				urgent[x.town.province] = 0 // Recruits would come out one by one into the hands of the enemy.
			}
		}
	} else {
		for i, x := range t.front.posts() {
			if len(t.front.troops.near(x.at, atTown)) == 0 {
				urgent[x.province] = len(t.front.towns) - i
			}
		}
	}
	for _, p := range t.provinces {
		if p.drafted || len(p.view.GetRecruitment()) > 0 || p.view.GetLaborers() < kind.people+recruitsAtLeast ||
			!t.memory.allows(recruitKey(p.key), t.minute) || t.alert >= war && urgent[p.key] == 0 {
			continue
		}
		if best == nil || cmp.Or(cmp.Compare(urgent[p.key], urgent[best.key]), cmp.Compare(p.people, best.people)) > 0 {
			best = p
		}
	}
	return best
}
