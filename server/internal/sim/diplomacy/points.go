package diplomacy

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is about war points: what each side of a war has achieved against the other. They count only what both sides
// can know anyway, and end with the war. Only their sum is kept, for the score. See "Peace conferences" in docs/design/gameplay.md.

// pointRules are the balance numbers of war points.
type pointRules struct {
	most, unitDucats, unitMost, town, capital int64
}

// ducat is one ducat in thousandths.
const ducat = 1000

// within reads a number that must be from 1 to highest.
func (r *reader) within(key string, highest int64) int64 {
	known := len(r.problems)
	n := r.number(key)
	if len(r.problems) == known && (n < 1 || n > highest) {
		r.problems = append(r.problems, fmt.Errorf("%w: %s must be from 1 to %d", ErrBalance, key, highest))
	}
	return n
}

func newPointRules(r *reader) pointRules {
	const most = 10_000
	return pointRules{
		most: r.within("war_points_maximum", most), unitDucats: r.within("war_points_unit_ducats", 1_000_000),
		unitMost: r.within("war_points_unit_maximum", most), town: r.within("war_points_town", most),
		capital: r.within("war_points_capital", most),
	}
}

// score is what a nation has from the units of an enemy that it destroyed in their war.
type score struct {
	nation, enemy world.NationID
	points        int64
}

func compareScores(a, b score) int {
	return cmp.Or(cmp.Compare(a.nation, b.nation), cmp.Compare(a.enemy, b.enemy))
}

// prize is a town that a nation took from an enemy in their war, with its points.
type prize struct {
	nation, enemy world.NationID
	province      world.ProvinceID
	points        int64
	// won says that the province went to the nation. From then on the enemy is not told who holds it, so the points stay
	// whatever happens there, except that the enemy takes the town back itself.
	won bool
}

func comparePrizes(a, b prize) int {
	return cmp.Or(
		cmp.Compare(a.nation, b.nation), cmp.Compare(a.enemy, b.enemy), cmp.Compare(a.province, b.province),
	)
}

// Points returns what a nation has achieved against another in their war, from 0 to the maximum.
func (x *Wars) Points(nation, enemy world.NationID) int64 {
	var sum int64
	if i, ok := slices.BinarySearchFunc(x.scores, score{nation: nation, enemy: enemy}, compareScores); ok {
		sum = x.scores[i].points
	}
	for _, p := range x.prizes {
		if p.nation == nation && p.enemy == enemy {
			sum += p.points
		}
	}
	return sum
}

// Balance returns the points of a nation in its war with another, less those of the other.
func (x *Wars) Balance(nation, enemy world.NationID) int64 {
	return x.Points(nation, enemy) - x.Points(enemy, nation)
}

// Score is how a nation stands in one of its wars.
type Score struct {
	Enemy world.NationID
	// Own and Other are the points of the two sides.
	Own, Other int64
}

// Scores returns how a nation stands in each of its wars, by the ID of the enemy.
func (x *Wars) Scores(nation world.NationID) []Score {
	var list []Score
	for enemy := range world.NationID(len(x.foes) + 1) { //nolint:gosec // At most 63.
		if x.AtWar(nation, enemy) {
			list = append(list, Score{enemy, x.Points(nation, enemy), x.Points(enemy, nation)})
		}
	}
	return list
}

// room returns how many of some points a nation can still get. The rest is lost.
func (x *Wars) room(nation, enemy world.NationID, points int64) int64 {
	return min(points, x.points.most-x.Points(nation, enemy))
}

// Felled counts a unit of an enemy that a nation destroyed, by its public price in money. Without a war between the two
// it does nothing.
func (x *Wars) Felled(nation, enemy world.NationID, price kernel.Quantity) {
	per := x.points.unitDucats * ducat
	points := x.room(nation, enemy, min(max(1, (int64(price)+per-1)/per), x.points.unitMost))
	if points <= 0 || !x.AtWar(nation, enemy) {
		return
	}
	s := score{nation: nation, enemy: enemy}
	i, ok := slices.BinarySearchFunc(x.scores, s, compareScores)
	if !ok {
		x.scores = slices.Insert(x.scores, i, s)
	}
	x.scores[i].points += points
	x.revision++
}

// CountTowns gives points for the towns that fell in this tick, and takes back those for towns that are lost. Call it
// in every tick after the sieges. Occupations are known to both sides, and nothing else counts here.
func (x *Wars) CountTowns(w *world.World, tick kernel.Tick) {
	n := len(x.prizes)
	x.prizes = slices.DeleteFunc(x.prizes, func(p prize) bool {
		at, _ := w.Province(p.province)
		if at.Owner == p.nation {
			return at.Occupier == p.enemy
		}
		return !p.won && at.Occupier != p.nation
	})
	if len(x.prizes) != n {
		x.revision++
	}
	for i := range x.prizes {
		at, _ := w.Province(x.prizes[i].province)
		x.prizes[i].won = x.prizes[i].won || at.Owner == x.prizes[i].nation
	}
	for _, id := range w.Occupied() {
		at, _ := w.Province(id)
		if at.Since != tick || !x.AtWar(at.Occupier, at.Owner) {
			continue
		}
		points := x.points.town
		if owner, _ := w.Nation(at.Owner); owner.Capital == id {
			points = x.points.capital
		}
		p := prize{nation: at.Occupier, enemy: at.Owner, province: id}
		i, ok := slices.BinarySearchFunc(x.prizes, p, comparePrizes)
		if p.points = x.room(p.nation, p.enemy, points); ok || p.points <= 0 {
			continue
		}
		x.prizes = slices.Insert(x.prizes, i, p)
		x.revision++
	}
}

// Earned returns the points of a nation in all its wars, those that are over and those that go on. The points for a town
// that it lost again before the end of a war are not among them. What it did in several wars with one enemy adds up.
func (x *Wars) Earned(nation world.NationID) int64 {
	if !x.has(nation) {
		return 0
	}
	sum := x.earned[nation-1]
	for _, s := range x.scores {
		if s.nation == nation {
			sum += s.points
		}
	}
	for _, p := range x.prizes {
		if p.nation == nation {
			sum += p.points
		}
	}
	return sum
}

// forgetPoints ends the points of a war. Both sides keep theirs for the score.
func (x *Wars) forgetPoints(a, b world.NationID) {
	x.earned[a-1] += x.Points(a, b)
	x.earned[b-1] += x.Points(b, a)
	between := func(m, n world.NationID) bool { return m == a && n == b || m == b && n == a }
	x.scores = slices.DeleteFunc(x.scores, func(s score) bool { return between(s.nation, s.enemy) })
	x.prizes = slices.DeleteFunc(x.prizes, func(p prize) bool { return between(p.nation, p.enemy) })
}

// StatePoints codes the points, which version 12 of snapshots added. It is apart from [Wars.State], so that the parts
// before it keep their places. Read the wars first.
func (x *Wars) StatePoints(c *kernel.Coder) {
	kernel.CodeList(c, &x.scores, func(c *kernel.Coder, s *score) {
		kernel.CodeInt(c, &s.nation)
		kernel.CodeInt(c, &s.enemy)
		kernel.CodeInt(c, &s.points)
	})
	kernel.CodeList(c, &x.prizes, func(c *kernel.Coder, p *prize) {
		kernel.CodeInt(c, &p.nation)
		kernel.CodeInt(c, &p.enemy)
		kernel.CodeInt(c, &p.province)
		kernel.CodeInt(c, &p.points)
		c.Bool(&p.won)
	})
	if !c.Reading() || c.Err() != nil {
		return
	}
	fits := func(nation, enemy world.NationID, points int64) bool {
		return x.AtWar(nation, enemy) && points > 0 && points <= x.points.most && x.Points(nation, enemy) <= x.points.most
	}
	for i, s := range x.scores {
		if !fits(s.nation, s.enemy, s.points) || i > 0 && compareScores(x.scores[i-1], s) >= 0 {
			c.Fail("the points for units are not valid")
			return
		}
	}
	for i, p := range x.prizes {
		if !fits(p.nation, p.enemy, p.points) || p.province == 0 || i > 0 && comparePrizes(x.prizes[i-1], p) >= 0 {
			c.Fail("the points for towns are not valid")
			return
		}
	}
}

// mostEarned is far more than a nation can get in a match, and leaves room for what it gets after one is read.
const mostEarned = 1 << 40

// StateEarned codes the points of the wars that are over, which version 17 of snapshots added.
func (x *Wars) StateEarned(c *kernel.Coder) {
	for i := range x.earned {
		kernel.CodeInt(c, &x.earned[i])
		if c.Reading() && c.Err() == nil && (x.earned[i] < 0 || x.earned[i] > mostEarned) {
			c.Fail("the points of past wars are not valid")
		}
	}
}
