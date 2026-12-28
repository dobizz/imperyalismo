package planner

import (
	"cmp"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	// An army marches on a town only with these odds, on a fort only with the second ones, and gives up below the last.
	attackOdds, fortOdds, giveUpOdds = 150, 200, 90
	// besideTown is how far from a town enemies are counted as its defenders, in hexes.
	besideTown = 4
	// What an unseen garrison is taken for, in units.
	guessTown, guessCapital = 2, 4
	// stalledTicks is how long a siege may stand still before the army gives it up.
	stalledTicks = 15 * ticksPerMinute
	// smallest is the fewest units that go out together.
	smallest = 2
)

// target is a town to take.
type target struct {
	town      *town
	defenders force
	ground    ground
	needed    int64 // The odds with which to begin.
}

// targets returns the towns of some nations that supply reaches, and the own towns that they occupy, the best first:
// near ones, and of those the most valuable.
func (f *front) targets(of []string) []*target {
	supplied := reach(f.view.GetSupplyReach().GetLand())
	type choice struct {
		*target
		score int
	}
	var list []choice
	for _, t := range f.towns {
		if !slices.Contains(of, t.holder) || slices.Contains(f.allies, t.owner) || !f.memory.allows(targetKey(t), f.tick/ticksPerMinute) ||
			!supplied.has(t.at) && !slices.ContainsFunc(t.at.around(), supplied.has) {
			continue
		}
		from := f.stage(t, f.foes)
		if from == nil {
			continue
		}
		worth := 10
		switch {
		case t.owner == f.nation:
			worth = 25
		case t.capital:
			worth = 8 // It is worth much, but holds out for half a day.
		case t.fort:
			worth = 6
		}
		list = append(list, choice{f.aim(t), worth * 1000 / (int(f.ways(t)[from.at])/100 + 5)})
	}
	slices.SortFunc(list, func(a, b choice) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.town.at, b.town.at))
	})
	out := make([]*target, len(list))
	for i, c := range list {
		out[i] = c.target
	}
	return out
}

// aim estimates who defends a town. A garrison that nobody sees is not taken for none.
func (f *front) aim(t *town) *target {
	x := &target{town: t, defenders: f.foes.near(t.at, besideTown), ground: f.ground(t), needed: attackOdds}
	if !t.visible {
		units := guessTown
		if t.capital {
			units = guessCapital
		}
		if guess := f.guess(t.at, units); f.rules.power(guess, nil) > f.rules.power(x.defenders, nil) {
			x.defenders = guess
		}
	}
	x.ground.extra += f.rules.wallsTown
	if t.fort {
		x.ground.extra += f.rules.wallsFort - f.rules.wallsTown
		x.needed = fortOdds
	}
	return x
}

func targetKey(t *town) string { return "target " + t.province }

// field returns the units that may leave the country: those that are free and fit, without a home guard.
func (f *front) field() force {
	army := f.troops.free()
	if f.capital != nil {
		guard := max(1, len(f.troops)/5)
		for _, u := range army.nearest(f.ways(f.capital)) {
			if guard == 0 {
				break
			}
			if guard--; u.at.distance(f.capital.at) <= atTown {
				army = slices.DeleteFunc(army, func(x *troop) bool { return x == u })
			}
		}
	}
	return slices.DeleteFunc(army, func(u *troop) bool { return !u.fit })
}

// campaign is a town that an army goes for, by its province, and the tick at which it last got on with it.
type campaign struct {
	province string
	moved    int64
}

// attack leads armies against as many towns at a time as the level can think of, mostly one. What an earlier campaign has
// taken is not free for a later one.
func (f *front) attack() {
	running := slices.DeleteFunc(f.memory.campaigns, func(c campaign) bool { // It fell, or there is peace.
		i := slices.IndexFunc(f.towns, func(t *town) bool { return t.province == c.province })
		return i < 0 || !f.hostile(f.towns[i])
	})
	f.memory.campaigns = running
	army := f.field()
	if len(army) == 0 {
		return
	}
	targets := f.targets(f.enemies)
	if f.mandate.keep {
		targets = slices.DeleteFunc(targets, func(x *target) bool { return x.town.owner != f.nation })
	}
	if len(running) == 0 { // Without its memory, it goes on with a siege.
		if at := slices.IndexFunc(targets, func(x *target) bool { return f.siege(x.town, f.nation) != nil }); at >= 0 {
			running = []campaign{{targets[at].town.province, f.tick}}
		}
	}
	f.memory.campaigns = nil
	for _, c := range running {
		at := slices.IndexFunc(targets, func(x *target) bool { return x.town.province == c.province })
		if at < 0 {
			continue
		}
		x := targets[at]
		targets = slices.Delete(targets, at, at+1)
		if f.goOn(x, army.free(), &c) {
			f.memory.campaigns = append(f.memory.campaigns, c)
		} else {
			f.memory.pause(targetKey(x.town), f.tick/ticksPerMinute)
		}
	}
	for _, x := range targets {
		if int64(len(f.memory.campaigns)) >= f.rules.level.Fronts {
			return
		}
		picked := f.pick(x, army.free())
		if len(picked) >= smallest && f.rules.odds(picked, x.defenders, x.ground) >= x.needed {
			f.memory.campaigns = append(f.memory.campaigns, campaign{x.town.province, f.tick})
			f.march(x, picked)
		}
	}
	if len(f.memory.campaigns) == 0 && !f.pressed && !f.mandate.keep {
		f.scout(army, f.enemies)
	}
}

// pick returns the units nearest to a target that are more than enough for it.
func (f *front) pick(x *target, army force) force { return f.reinforce(x, nil, army) }

// reinforce adds the units of an army that are nearest to a target until there are more than enough for it.
func (f *front) reinforce(x *target, picked, army force) force {
	picked = slices.Clone(picked)
	for _, u := range army.nearest(f.ways(x.town)) {
		if len(picked) >= smallest && f.rules.odds(picked, x.defenders, x.ground) >= x.needed*4/3 {
			break
		}
		if !slices.Contains(picked, u) {
			picked = append(picked, u)
		}
	}
	return picked
}

// goOn leads an army on to the target of its campaign, and returns false if it must give up.
func (f *front) goOn(x *target, army force, c *campaign) bool {
	if s := f.siege(x.town, f.nation); s == nil || s.GetPace() > 0 {
		c.moved = f.tick
	} else if f.tick-c.moved > stalledTicks {
		return false
	}
	// Whoever is there or on the way stays with the army, also if fewer would do.
	begun := slices.DeleteFunc(slices.Clone(army), func(u *troop) bool {
		return u.at.distance(x.town.at) > besideTown &&
			(u.order != pb.OrderKind_ORDER_KIND_ATTACK_MOVE || u.goal.distance(x.town.at) > atTown)
	})
	picked := f.reinforce(x, begun, army)
	for _, foe := range f.foes { // Who meets the army on its way counts too.
		if !slices.Contains(x.defenders, foe) && foe.at.distance(x.town.at) <= 2*besideTown &&
			slices.ContainsFunc(picked, func(u *troop) bool { return u.at.distance(foe.at) <= engaged }) {
			x.defenders = append(x.defenders, foe)
		}
	}
	picked = f.reinforce(x, begun, army)
	if len(picked) == 0 || f.rules.odds(picked, x.defenders, x.ground) < giveUpOdds {
		return false
	}
	f.march(x, picked)
	return true
}

// engaged is how near enemies are who fight a unit or are about to, in hexes.
const engaged = 3

func (f *front) march(x *target, picked force) {
	picked.take()
	goal := x.town.at
	if near := slices.DeleteFunc(x.defenders.near(goal, atTown), func(d *troop) bool { return d.id == 0 }); len(near) > 0 {
		goal = near.closest(goal) // First those who defend it.
	}
	f.assemble(picked, x.town, f.foes, goal, false, func(ready force) bool {
		return len(ready) >= smallest && f.rules.odds(ready, x.defenders, x.ground) >= x.needed
	})
}

// scout looks for the towns of nations whose land the nation knows only in part. One fast unit goes to the edge of
// what is known, within the reach of supply.
func (f *front) scout(army force, of []string) {
	if len(army) < smallest || len(of) == 0 {
		return
	}
	known := map[string]bool{}
	for _, t := range f.towns {
		known[t.province] = true
	}
	supplied := reach(f.view.GetSupplyReach().GetLand())
	u := slices.MaxFunc(army, func(a, b *troop) int {
		return cmp.Or(cmp.Compare(a.kind.speed, b.kind.speed), cmp.Compare(b.id, a.id))
	})
	if i := slices.IndexFunc(f.troops, func(t *troop) bool { return t.id == f.memory.scout && !t.busy && t.fit }); i >= 0 {
		u = f.troops[i]
	}
	best, least := place(-1), 0
	for _, r := range f.view.GetHexes() {
		if known[r.GetProvince()] || !slices.Contains(of, r.GetOwner()) {
			continue
		}
		start := placeAt(r.GetColumn(), r.GetRow())
		for i := range r.GetTerrain() {
			p := start + place(i) //nolint:gosec // On the map.
			away := p.distance(u.at)
			if best >= 0 && away >= least || f.rules.enter[f.memory.atlas.at(p)] == 0 || !supplied.has(p) || !f.edge(p) ||
				!f.memory.allows("march "+p.key(), f.tick/ticksPerMinute) {
				continue
			}
			if last := f.memory.sent[u.id]; last.to == p && u.order == pb.OrderKind_ORDER_KIND_UNSPECIFIED && f.tick-last.tick > sameAgain {
				continue // It went there and found no way.
			}
			best, least = p, away
		}
	}
	if best < 0 {
		return
	}
	u.busy, f.memory.scout = true, u.id
	if u.order == pb.OrderKind_ORDER_KIND_MOVE && f.edge(u.goal) {
		return // It has still to see where it was going.
	}
	f.send(force{u}, best, false)
}

// edge reports whether the nation does not know all that is around a place.
func (f *front) edge(p place) bool {
	return slices.ContainsFunc(p.around(), func(x place) bool { return f.memory.atlas.at(x) == pb.Terrain_TERRAIN_UNSPECIFIED })
}

// overlord returns the nation that protects another one, or nothing.
func (f *front) overlord(nation string) string {
	for _, v := range f.view.GetVassalages().GetVassals() {
		if v.GetNation() == nation {
			return v.GetOverlord()
		}
	}
	return ""
}

// causes returns the nations against which this one has a cause for war that it can use. A vassal can declare none.
func (f *front) causes() []string {
	if f.overlord(f.nation) != "" {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(f.view.GetWarfare().GetCauses()), func(n string) bool { return !f.mayAttack(n) })
}

// mayAttack reports whether nothing binds the nation to be at peace with another one. Bots leave minor nations alone,
// but for one that overreaches.
func (f *front) mayAttack(n string) bool {
	return (f.mandate.overreach || !f.rules.minor(f.view, n)) && f.overlord(n) != f.nation && !slices.Contains(f.pacts, n) &&
		!slices.ContainsFunc(f.view.GetWarfare().GetTruces(), func(t *pb.Truce) bool {
			return t.GetNation() == n && int64(t.GetUntilTick()) > f.tick
		}) && f.memory.allows("declare "+n, f.tick/ticksPerMinute)
}

// prey returns the nations on which this one might declare war: those that it has a cause against, and at a level that
// needs none all others that no pact, truce or vassalage protects, as long as its reputation is high enough. Each such war costs some of it.
func (f *front) prey() []string {
	list := f.causes()
	if f.rules.level.WarCause > 0 || f.overlord(f.nation) != "" {
		return list
	}
	for _, r := range f.view.GetRelations() {
		if r.GetNation() == f.nation && int64(r.GetReputation()) < f.rules.level.WarName {
			return list
		}
	}
	for _, r := range f.view.GetRelations() {
		if n := r.GetNation(); n != f.nation && !slices.Contains(list, n) && f.mayAttack(n) {
			list = append(list, n)
		}
	}
	return list
}

// declare starts a war that the nation can win: at peace with all others, or in one war if it overreaches, and with money, against a neighbour whose town it
// can take and whose whole army it beats clearly.
func (f *front) declare() {
	if !f.mandate.war || f.rules.level.WarOdds == 0 || len(f.enemies) >= f.mandate.wars() || len(f.view.GetObligations().GetNotices()) > 0 || f.capital == nil {
		return
	}
	money := f.view.GetEconomy().GetFinances()
	if money.GetStage() != pb.SolvencyStage_SOLVENCY_STAGE_SOLVENT || money.GetMoney() < f.rules.level.WarChest*unit {
		return
	}
	prey := slices.DeleteFunc(f.prey(), f.isEnemy)
	if len(prey) == 0 {
		return
	}
	army := f.field()
	for _, x := range f.targets(prey) {
		against := x.town.holder
		if x.town.owner != against {
			continue // Others are fighting for it.
		}
		x.defenders = append(f.strangers(against).near(x.town.at, besideTown), x.defenders...)
		all := f.host(against)
		if friend := f.overlord(against); friend != "" { // It will come. Other pacts are not public.
			all = append(all, f.host(friend)...)
		}
		if f.rules.odds(army.nearest(f.ways(x.town)), all, ground{cover: 100}) < f.rules.level.WarOdds ||
			f.rules.odds(army.nearest(f.ways(x.town)), x.defenders, x.ground) < x.needed {
			continue
		}
		if f.spyOut(x.town) {
			return
		}
		f.give(&pb.Command{Intention: &pb.Command_DeclareWar{DeclareWar: &pb.DeclareWar{Nation: against}}})
		return
	}
	f.scout(army, prey)
}

// strangers returns the land units of a nation at peace that are in sight.
func (f *front) strangers(nation string) (list force) {
	for _, u := range f.view.GetUnits() {
		if kind := f.rules.kinds[u.GetType()]; u.GetOwner() == nation && kind != nil && !kind.naval {
			list = append(list, &troop{at: placeAt(u.GetColumn(), u.GetRow()), kind: kind, power: kind.strength * int64(u.GetStrength()) / 4})
		}
	}
	return list
}

// host returns the army that a nation is taken to have: what is in sight, what an embassy counts, and at least a unit
// in every province that it had at the start and some in its capital.
func (f *front) host(nation string) force {
	list, units := f.strangers(nation), guessCapital
	if n, ok := f.rules.set.Nations.Get(nation); ok {
		units += len(n.Provinces)
	}
	for _, e := range f.view.GetEmbassies() {
		if e.GetNation() == nation {
			units = max(guessTown, int(e.GetSoldiers()))
		}
	}
	if units > len(list) {
		list = append(list, f.guess(0, units-len(list))...)
	}
	return list
}
