package military

import (
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrBalance reports balance numbers that are missing or make no sense.
var ErrBalance = errors.New("invalid military balance")

// rules is what the content and the map say, in the form that the systems need. It never changes.
type rules struct {
	units []unitRule // Every military unit in key order, so that a queue can hold its position.
	// queueLimit is the most units that can wait in a province.
	queueLimit int
	// moraleLoss and moraleGain are per economy tick, for a nation that is insolvent and for any other.
	moraleLoss, moraleGain kernel.Quantity
	// harbours holds the hex where the ships of each province appear, by province ID less 1.
	harbours []harbour
	// movers says how each type of unit moves. It is for lookup only.
	movers map[string]mover
	// land and sea are what land units and ships pay for each terrain.
	land, sea world.Costs
}

type unitRule struct {
	key    string
	cost   []amount
	people kernel.Quantity
	time   int64 // Economy ticks.
	naval  bool
	locked bool // It needs a technology.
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
	r.moraleGain = kernel.Quantity(number("morale_recovery", 1, int64(world.FullMorale)))
	var err error
	if r.land, r.sea, err = TerrainCosts(set); err != nil {
		problems = append(problems, err)
	}
	if len(problems) > 0 {
		return nil, errors.Join(problems...)
	}
	r.movers = map[string]mover{}
	for key, u := range set.Units.All() {
		r.movers[key] = mover{speed: u.Speed, naval: u.Naval()}
	}
	for key, u := range set.Units.All() {
		if u.Class != "" {
			r.units = append(r.units, newUnitRule(key, u))
		}
	}
	r.harbours = findHarbours(w)
	return r, nil
}

func newUnitRule(key string, u content.Unit) unitRule {
	rule := unitRule{
		key: key, people: kernel.Quantity(u.Population), time: u.RecruitTime, naval: u.Naval(), locked: len(u.Requires) > 0,
		cost: []amount{{economy.Money, kernel.Quantity(u.Cost.Money)}},
	}
	for _, g := range u.Cost.Goods {
		rule.cost = append(rule.cost, amount{economy.Asset(g.Good), kernel.Quantity(g.Amount)})
	}
	return rule
}

// find returns the position of a military unit, and whether there is one with the key.
func (r *rules) find(key string) (int, bool) {
	i := slices.IndexFunc(r.units, func(u unitRule) bool { return u.key == key })
	return i, i >= 0
}

// military reports whether the content gives a type of unit a class. Others are civilians.
func (r *rules) military(key string) bool {
	_, ok := r.find(key)
	return ok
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
