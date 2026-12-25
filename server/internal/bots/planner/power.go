package planner

import (
	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// soldiery is what the planner needs of a kind of military unit.
type soldiery struct {
	key, class string
	naval      bool
	strength   int64
	speed      int64
	upkeep     int64
	people     int64
	supplies   []amount
}

// warRules are the parts of the game data that armies need.
type warRules struct {
	kinds map[string]*soldiery // Without merchant ships and civilians. For lookup only.
	// matchups holds the strength of one class against another, in percent. For lookup only.
	matchups map[[2]string]int64
	enter    map[pb.Terrain]int64 // What a land unit pays to enter a hex, or 0 if it cannot.
	cover    map[pb.Terrain]int64 // The percentage of damage that a unit takes there while it stands.
	// guess is the kind that an unseen garrison is taken for.
	guess                 *soldiery
	siegeTown             int64 // Ticks.
	siegeFort             int64
	wallsTown, wallsFort  int64 // In strength.
	fort                  int64 // The strength that a fort strikes with.
	shortSupply, noSupply int64 // Percent.
}

func newWarRules(set *content.Set, number func(string) int64) warRules {
	w := warRules{
		kinds: map[string]*soldiery{}, matchups: map[[2]string]int64{},
		enter: map[pb.Terrain]int64{}, cover: map[pb.Terrain]int64{},
		siegeTown: number("siege_ticks_town"), siegeFort: number("siege_ticks_fort"), fort: number("fort_strength"),
		shortSupply: number("combat_supply_short"), noSupply: number("combat_supply_starving"),
	}
	for key, u := range set.Units.All() {
		if u.Class == "" || u.Class == content.ClassTransport {
			continue
		}
		s := &soldiery{key, u.Class, u.Naval(), u.Strength, u.Speed, u.Upkeep, u.Population, amounts(u.Supplies)}
		w.kinds[key] = s
		if u.Class == content.ClassInfantry && len(u.Requires) == 0 && (w.guess == nil || s.strength < w.guess.strength) {
			w.guess = s
		}
	}
	for _, a := range w.kinds {
		for _, b := range w.kinds {
			if a.naval != b.naval {
				continue // Land units and ships do not harm each other.
			}
			pair := [2]string{a.class, b.class}
			w.matchups[pair] = 100
			if p, ok := set.Balance.Get(content.MatchupPrefix + a.class + "_" + b.class); ok {
				w.matchups[pair] = p.Value
			}
		}
	}
	for terrain, name := range map[pb.Terrain]string{
		pb.Terrain_TERRAIN_PLAINS: "plains", pb.Terrain_TERRAIN_FARMLAND: "farmland", pb.Terrain_TERRAIN_FOREST: "forest",
		pb.Terrain_TERRAIN_JUNGLE: "jungle", pb.Terrain_TERRAIN_HILLS: "hills", pb.Terrain_TERRAIN_MOUNTAINS: "mountains",
		pb.Terrain_TERRAIN_DESERT: "desert", pb.Terrain_TERRAIN_TUNDRA: "tundra", pb.Terrain_TERRAIN_SWAMP: "swamp",
	} {
		w.enter[terrain], w.cover[terrain] = number("move_cost_"+name), number("combat_cover_"+name)
	}
	quarter := w.guess.strength / 4
	w.wallsTown, w.wallsFort = number("siege_walls_town")*quarter, number("siege_walls_fort")*quarter
	return w
}

// force is some units of one side.
type force []*troop

// power is the strength of a force against another one, with the matchups of each class.
func (r *warRules) power(units, against force) int64 {
	var list []struct {
		class    string
		strength int64
	}
	total := int64(0)
next:
	for _, u := range against {
		total += u.power
		for i := range list {
			if list[i].class == u.kind.class {
				list[i].strength += u.power
				continue next
			}
		}
		list = append(list, struct {
			class    string
			strength int64
		}{u.kind.class, u.power})
	}
	sum := int64(0)
	for _, u := range units {
		if total == 0 {
			sum += u.power
			continue
		}
		for _, x := range list {
			sum += u.power * x.strength / total * r.matchups[[2]string{u.kind.class, x.class}] / 100
		}
	}
	return sum
}

// ground is where a fight takes place, for those who defend it.
type ground struct {
	cover int64 // Percent of the damage that they take.
	extra int64 // The strength that a fort or walls add.
}

// certain is the most that [warRules.odds] returns.
const certain = 1000

// odds compares two forces: the power of the attackers in percent of that of the defenders. Every decision about a
// fight is made with it. It is an estimate from what everybody can look up, not a battle.
func (r *warRules) odds(attackers, defenders force, g ground) int64 {
	a, d := r.power(attackers, defenders)*g.cover/100, r.power(defenders, attackers)+g.extra
	switch {
	case a == 0:
		return 0
	case d == 0:
		return certain
	}
	return min(a*100/d, certain)
}
