package planner

import (
	"cmp"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	// threatTicks is how soon an enemy must be able to be at a town to count as a threat to it.
	threatTicks = 15 * ticksPerMinute
	// closeTicks is how soon it must be able to be at a town to count for that one beside a nearer one.
	closeTicks = 5 * ticksPerMinute
	// A town gathers defenders until the odds of the enemy are down to safeOdds. If they stay above holdOdds with all
	// who can come, nobody else comes, and above leaveOdds those who are there leave too. That is not the same number,
	// so that nobody goes back and forth.
	safeOdds, holdOdds, leaveOdds = 67, 100, 130
	// lastStand is up to which odds the garrison of a fort or the capital stays: as long as it does, the siege goes slowly
	// or stands still, which wins hours.
	lastStand = 160
	// atTown is how far from a town units still count as there, in hexes.
	atTown = 2
	// alarmTicks is for how long the defenders of a town stay when nobody threatens it any more.
	alarmTicks = 5 * ticksPerMinute
)

// threat is who may come to a town of the nation.
type threat struct {
	town *town
	foes force
	// eta is when the first of them can be there, and left how long the town holds out, both in ticks.
	eta, left int64
}

// threats returns the towns that enemies can reach soon, the most urgent first. Each enemy counts for the town that
// it can be at first and for those that it can be at nearly as soon, so one army does not frighten the whole country.
func (f *front) threats() []*threat {
	var list []*threat
	of := map[*town]*threat{}
	add := func(t *town) *threat {
		if of[t] == nil {
			of[t] = &threat{town: t, eta: threatTicks, left: f.rules.siegeTown}
			list = append(list, of[t])
		}
		return of[t]
	}
	for _, s := range f.view.GetSieges() {
		for _, t := range f.towns {
			if t.province != s.GetProvince() || t.holder != f.nation {
				continue
			}
			x := add(t)
			x.eta, x.left = 0, min(x.left, int64(s.GetNeeded())-int64(s.GetProgress()))
			if len(f.foes.near(t.at, atTown)) == 0 && s.GetPace() > 0 { // Somebody is there whom nobody sees.
				x.foes = append(x.foes, f.guess(t.at, 2)...)
			}
		}
	}
	for _, foe := range f.foes {
		var first *town
		var beside []*town
		soonest := int64(threatTicks) + 1
		for _, t := range f.towns {
			if t.holder != f.nation || foe.at.distance(t.at)*100 > farthest {
				continue
			}
			cost, ok := f.ways(t)[foe.at]
			if ok && foe.travel(cost) <= closeTicks {
				beside = append(beside, t)
			}
			if ok && foe.travel(cost) < soonest {
				first, soonest = t, foe.travel(cost)
			}
		}
		if first != nil && !slices.Contains(beside, first) {
			beside = append(beside, first)
		}
		for _, t := range beside {
			x := add(t)
			x.foes, x.eta = append(x.foes, foe), min(x.eta, foe.travel(f.ways(t)[foe.at]))
		}
	}
	slices.SortStableFunc(list, func(a, b *threat) int {
		return cmp.Or(cmp.Compare(a.eta, b.eta), cmp.Compare(a.left, b.left), cmp.Compare(a.town.at, b.town.at))
	})
	return list
}

// guess returns some units that nobody has seen.
func (f *front) guess(at place, units int) force {
	list := make(force, units)
	for i := range list {
		list[i] = &troop{at: at, kind: f.rules.guess, power: f.rules.guess.strength}
	}
	return list
}

// ground returns what helps those who hold a town in a fight.
func (f *front) ground(t *town) ground {
	g := ground{cover: 100}
	if cover := f.rules.cover[f.memory.atlas.at(t.at)]; cover > 0 {
		g.cover = cover
	}
	if t.fort {
		g.extra = f.rules.fort
	}
	return g
}

// defend gathers units at the towns in danger, or takes them out of one that cannot be held.
func (f *front) defend() {
	threats := f.threats()
	f.pressed = len(threats) > 0
	var met force // The enemies for whom there are defenders already.
	for _, x := range threats {
		seen := len(x.foes)
		x.foes = slices.DeleteFunc(x.foes, func(foe *troop) bool { return slices.Contains(met, foe) })
		if len(x.foes) == 0 && seen > 0 {
			continue
		}
		if f.gather(x) {
			met = append(met, x.foes...)
			f.memory.alarm[x.town.province] = f.tick
		}
	}
	for _, t := range f.towns { // The enemy may only be out of sight.
		if at, ok := f.memory.alarm[t.province]; ok && !t.lost && f.tick-at < alarmTicks {
			f.troops.free().near(t.at, atTown).take()
		}
	}
}

// gather decides about one town, and reports whether it is defended.
func (f *front) gather(x *threat) bool {
	t, way, g := x.town, f.ways(x.town), f.ground(x.town)
	free := f.troops.free()
	present := free.near(t.at, atTown)
	picked := slices.Clone(present)
	odds := f.rules.odds(x.foes, picked, g)
	for _, u := range free.nearest(way) {
		if odds <= safeOdds {
			break
		}
		if !u.fit || slices.Contains(picked, u) || u.travel(way[u.at]) > x.left {
			continue
		}
		picked = append(picked, u)
		odds = f.rules.odds(x.foes, picked, g)
	}
	at, before := f.memory.alarm[t.province]
	before = before && f.tick-at < alarmTicks
	if odds > holdOdds && (!before || odds > leaveOdds) {
		alone := f.rules.odds(x.foes, present, g)
		if (t.fort || t.capital) && alone <= lastStand && len(present) > 0 {
			present.take()
			return true
		}
		if f.elsewhere(t) {
			t.lost = true
		} else {
			present.take() // There is nowhere to go.
		}
		return false
	}
	picked.take()
	near := x.foes.near(t.at, atTown+1)
	if len(near) == 0 {
		f.send(picked, t.at, true)
		return true
	}
	// Those who are in a strong place wait there for the others. The rest go back to meet them.
	stay := (t.fort || t.capital) && f.rules.odds(x.foes, present, g) <= lastStand
	f.assemble(picked, t, x.foes, near.closest(t.at), stay, func(ready force) bool {
		return f.rules.odds(x.foes, ready, g) <= safeOdds
	})
	return true
}

// closest returns where the unit is that is nearest to a place. There must be one.
func (list force) closest(p place) place {
	return slices.MinFunc(list, func(a, b *troop) int {
		return cmp.Or(cmp.Compare(a.at.distance(p), b.at.distance(p)), cmp.Compare(a.at, b.at))
	}).at
}

// elsewhere reports whether there is another refuge that can be reached from a town.
func (f *front) elsewhere(t *town) bool {
	return slices.ContainsFunc(f.towns, func(x *town) bool {
		if x == t || !x.refuge || x.lost || x.at.distance(t.at)*100 > farthest {
			return false
		}
		_, ok := f.ways(x)[t.at]
		return ok
	})
}

// assemble brings units to a town with enemies. They meet at the nearest refuge first, and go on to the goal together
// once enough of them are ready, so that they do not arrive one after another. If stay is set, those who are at the
// town do not leave it.
func (f *front) assemble(units force, t *town, foes force, goal place, stay bool, enough func(ready force) bool) {
	stage := f.stage(t, foes)
	if stage == nil {
		f.send(units, goal, true)
		return
	}
	way := f.ways(t)
	var ready, there force
	for _, u := range units {
		present := u.at.distance(t.at) <= atTown
		going := u.order == pb.OrderKind_ORDER_KIND_ATTACK_MOVE && u.goal.distance(t.at) <= atTown
		if present {
			there = append(there, u)
		}
		if present || going || u.at.distance(stage.at) <= atTown || way[u.at] < way[stage.at] {
			ready = append(ready, u)
		}
	}
	if enough(ready) || len(ready) == len(units) {
		f.send(ready, goal, true)
	} else {
		ready = nil
	}
	f.send(slices.DeleteFunc(slices.Clone(units), func(u *troop) bool {
		return slices.Contains(ready, u) || stay && slices.Contains(there, u)
	}), stage.at, false)
}

// stage returns the refuge that is nearest to a town and has no enemy next to it, or nil.
func (f *front) stage(t *town, foes force) (best *town) {
	way := f.ways(t)
	for _, x := range f.towns {
		cost, ok := way[x.at]
		if ok && x != t && x.refuge && !x.lost && (best == nil || cost < way[best.at]) && len(foes.near(x.at, 1)) == 0 {
			best = x
		}
	}
	return best
}
