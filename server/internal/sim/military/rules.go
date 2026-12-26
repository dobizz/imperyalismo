package military

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/effects"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrBalance reports balance numbers that are missing or make no sense.
var ErrBalance = errors.New("invalid military balance")

// rules is what the content and the map say, in the form that the systems need. It never changes. A nation
// with technologies has a copy of its own, see [rules.with].
type rules struct {
	units []unitRule // Every military unit in key order, so that a queue can hold its position.
	// queueLimit is the most units that can wait in a province.
	queueLimit int
	// moraleLoss is per economy tick for a nation that is insolvent. moraleHome and moraleAway are what comes back
	// in one for any other, at home and elsewhere.
	moraleLoss, moraleHome, moraleAway kernel.Quantity
	// unrest is how many economy ticks morale does not come back after a unit was hit.
	unrest int64
	// rally is the morale from which a routed unit obeys again, and lookAgain how often it looks for a better way.
	rally     kernel.Quantity
	lookAgain kernel.Tick
	// embark and disembark are how long it takes to board a ship and to land from it.
	embark, disembark kernel.Tick
	// repairRate is the thousandths of its full strength that a ship in port gets back in an economy tick, and
	// repairPrice the percent of its money cost that all of its strength costs.
	repairRate, repairPrice int64
	// harbours holds the hex where the ships of each province appear, by province ID less 1.
	harbours []harbour
	// touching holds the land provinces that touch each land province by land, by province ID less 1 and in ID
	// order.
	touching [][]world.ProvinceID
	// movers says how each type of unit moves. It is for lookup only.
	movers map[string]mover
	// land and sea are what land units and ships pay for each terrain.
	land, sea world.Costs
	// stackLand and stackSea are how many land units and ships of one nation may stand on a hex.
	stackLand, stackSea int
	// engageDistance, leashDistance and guardDistance are in hexes.
	engageDistance, leashDistance, guardDistance int
	combat                                       combatRules
	supply                                       supplyRules
	siege                                        siegeRules
	// blockade is how long a fleet must have command of the water before the harbour is closed.
	blockade kernel.Tick
	// fort holds the matchup of a fort with each type of unit, by its position in units, in percent.
	fort []int64
	// towns holds the towns on and next to each hex. It is for lookup only.
	towns map[world.Hex][]world.ProvinceID
}

type unitRule struct {
	key      string
	class    string
	cost     []amount // As in the content.
	price    int64    // What the nation pays of it, in percent.
	people   kernel.Quantity
	time     int64 // Economy ticks.
	naval    bool
	strength int64 // Of a new unit.
	// against holds the matchup with each type of unit, by its position in rules.units, in percent. It is 0 if
	// this one cannot harm it.
	against  []int64
	requires []content.TechRef
	locked   bool // The nation lacks one of them.
}

// priced returns a percentage of the cost, without what that leaves nothing of.
func (u *unitRule) priced(percent int64) []amount {
	cost := make([]amount, 0, len(u.cost))
	for _, c := range u.cost {
		if q := kernel.Quantity(effects.Percent(int64(c.amount), percent)); q > 0 {
			cost = append(cost, amount{c.asset, q})
		}
	}
	return cost
}

// with returns the rules for a nation with technologies. Whatever they cannot change is shared.
func (r *rules) with(fx *effects.Effects, set *content.Set) *rules {
	own := *r
	own.units = slices.Clone(r.units)
	for i := range own.units {
		u := &own.units[i]
		u.locked = !fx.Allows(u.requires)
		u.price = fx.Unit(u.class, content.StatCost, u.price)
		u.time = max(1, fx.Unit(u.class, content.StatRecruitTime, u.time))
		u.strength = max(1, fx.Unit(u.class, content.StatStrength, u.strength))
	}
	own.movers = map[string]mover{}
	for key, u := range set.Units.All() {
		moves := r.movers[key]
		moves.speed = fx.Unit(u.Class, content.StatSpeed, u.Speed)
		own.movers[key] = moves
	}
	return &own
}

type amount struct {
	asset  economy.Asset
	amount kernel.Quantity
}

type harbour struct {
	hex    world.Hex
	exists bool
}

func newRules(w *world.World) (*rules, error) {
	set := w.Content()
	r := &rules{}
	var problems []error
	number := func(key string, least, most int64) int64 {
		p, ok := set.Balance.Get(key)
		if !ok || p.Value < least || p.Value > most {
			problems = append(problems, fmt.Errorf("%w: %s must be from %d to %d", ErrBalance, key, least, most))
		}
		return p.Value
	}
	r.queueLimit = int(number("recruitment_queue_limit", 1, 1000))
	r.moraleLoss = kernel.Quantity(number("morale_loss_unpaid", 1, int64(world.FullMorale)))
	r.moraleHome = kernel.Quantity(number("morale_recovery_home", 1, int64(world.FullMorale)))
	r.moraleAway = kernel.Quantity(number("morale_recovery_away", 1, int64(r.moraleHome)))
	r.unrest = number("morale_rest", 1, 1000) // At 0, no army would count as attacked, see fallback.go.
	r.rally = kernel.Quantity(number("morale_rally", 1, int64(world.FullMorale)))
	r.lookAgain = kernel.Tick(number("rout_look_ticks", lookEvery, int64(kernel.Governance)))
	r.stackLand = int(number("stack_limit_land", 1, 1000))
	r.stackSea = int(number("stack_limit_sea", 1, 1000))
	r.engageDistance = int(number("engage_distance", 1, 20))
	r.leashDistance = int(number("leash_distance", int64(r.engageDistance), 20))
	r.guardDistance = int(number("guard_distance", 1, 20))
	r.embark = kernel.Tick(number("embark_ticks", 1, int64(kernel.Governance)))
	r.disembark = kernel.Tick(number("disembark_ticks", 1, int64(kernel.Governance)))
	r.repairRate = number("repair_rate", 0, 1000)
	r.repairPrice = number("repair_price", 0, 1000)
	r.combat = newCombatRules(number)
	r.supply = newSupplyRules(number)
	r.siege = newSiegeRules(number)
	r.blockade = kernel.Tick(number("blockade_ticks", RoundTicks, int64(kernel.Governance)))
	var err error
	if r.land, r.sea, err = TerrainCosts(set); err != nil {
		problems = append(problems, err)
	}
	if len(problems) > 0 {
		return nil, errors.Join(problems...)
	}
	r.movers = map[string]mover{}
	for key, u := range set.Units.All() {
		r.movers[key] = mover{
			speed: u.Speed, naval: u.Naval(), fights: u.Class != "" && u.Class != content.ClassTransport, rank: rankOf(u.Class),
			carries: int(u.Carries),
		}
	}
	for key, u := range set.Units.All() {
		if u.Class != "" {
			r.units = append(r.units, newUnitRule(key, u))
		}
	}
	r.match(set)
	r.supply.ration(set)
	r.harbours = findHarbours(w)
	r.touching = findTouching(w)
	r.supply.shores = findShores(w)
	r.towns = townsAt(w)
	return r, nil
}

// rankOf returns the place of a class in a formation. Ships and civilians come after the armies, but never
// share a hex with them.
func rankOf(class string) int {
	ranks := []string{"infantry", "cavalry", "ranged", "artillery"}
	if i := slices.Index(ranks, class); i >= 0 {
		return i
	}
	return len(ranks)
}

func newUnitRule(key string, u content.Unit) unitRule {
	rule := unitRule{
		key: key, people: kernel.Quantity(u.Population), time: u.RecruitTime, naval: u.Naval(),
		class: u.Class, strength: u.Strength, price: 100, requires: u.Requires, locked: len(u.Requires) > 0,
		cost: []amount{{economy.Money, kernel.Quantity(u.Cost.Money)}},
	}
	for _, g := range u.Cost.Goods {
		rule.cost = append(rule.cost, amount{economy.Asset(g.Good), kernel.Quantity(g.Amount)})
	}
	return rule
}

// find returns the position of a military unit, and whether there is one with the key.
func (r *rules) find(key string) (int, bool) {
	return slices.BinarySearchFunc(r.units, key, func(u unitRule, key string) int { return cmp.Compare(u.key, key) })
}

// military reports whether the content gives a type of unit a class. Others are civilians.
func (r *rules) military(key string) bool {
	_, ok := r.find(key)
	return ok
}

// findTouching returns for each land province those next to it on land. This is geography too.
func findTouching(w *world.World) [][]world.ProvinceID {
	var touching [][]world.ProvinceID
	for range w.Provinces() {
		touching = append(touching, nil)
	}
	for row := range world.Height {
		for col := range world.Width {
			here, _ := world.HexAt(col, row) // Always on the map.
			a := w.Tile(here)
			if a.Terrain.IsSea() || a.Province == 0 {
				continue
			}
			for _, next := range here.Neighbours() {
				b := w.Tile(next)
				if b.Terrain.IsSea() || b.Province == 0 || b.Province == a.Province {
					continue
				}
				list := &touching[a.Province-1]
				if at, ok := slices.BinarySearch(*list, b.Province); !ok {
					*list = slices.Insert(*list, at, b.Province)
				}
			}
		}
	}
	return touching
}

// findHarbours returns for each land province the sea hex next to its land that is nearest to its town. Of
// several, it is the one furthest north, and then the one with the lowest column. Geography never
// changes, so this is done once.
func findHarbours(w *world.World) []harbour {
	towns := []*world.Town{}
	for p := range w.Provinces() {
		if town, ok := w.Town(p.Town); ok {
			towns = append(towns, &town)
		} else {
			towns = append(towns, nil)
		}
	}
	harbours := make([]harbour, len(towns))
	for row := range world.Height {
		for col := range world.Width {
			sea, _ := world.HexAt(col, row) // Always on the map.
			if !w.Tile(sea).Terrain.IsSea() {
				continue
			}
			for _, land := range sea.Neighbours() {
				at := w.Tile(land).Province - 1
				if w.Tile(land).Terrain.IsSea() || towns[at] == nil {
					continue
				}
				best := &harbours[at]
				if !best.exists || towns[at].Hex.Distance(sea) < towns[at].Hex.Distance(best.hex) {
					*best = harbour{sea, true}
				}
			}
		}
	}
	return harbours
}

// CheapestInfantry returns the type of the infantry that costs the least money of all that need no technology, or
// nothing if there is none.
func (m *Military) CheapestInfantry() string {
	best := unitRule{}
	for _, u := range m.rules.units { // By key.
		if u.class == content.ClassInfantry && !u.locked && (best.key == "" || u.cost[0].amount < best.cost[0].amount) {
			best = u
		}
	}
	return best.key
}
