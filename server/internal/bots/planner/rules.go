package planner

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	unit = 1000 // Amounts are in thousandths.

	money  = "" // The good that stands for money, as in the protocol.
	timber = "timber"
	lumber = "lumber"
	paper  = "paper"

	// slotWorth is what a building slot is worth a minute, in thousandths of a ducat. It is about the taxes of
	// the people whom one farm feeds.
	slotWorth = 1000
)

// amount is some of a good, or of money.
type amount struct {
	good   string
	amount int64
}

// work is what a building can do in a minute, one at a time if it has several.
type work struct {
	inputs, outputs []amount
	labour          int64
}

// building is a kind of building. One that extracts goods has a work for each of them, and the other works
// are recipes.
type building struct {
	key      string
	cost     []amount
	role     string
	extracts bool
	works    []work
}

// does returns the work of a building that extracts a good, or its first recipe.
func (b *building) does(good string) (work, bool) {
	for _, w := range b.works {
		if good == "" || w.outputs[0].good == good {
			return w, true
		}
	}
	return work{}, false
}

// rules is what the planner needs of the game data, in lists whose order never changes.
type rules struct {
	warRules
	level     bots.Level // How well the nation plays.
	set       *content.Set
	buildings []*building
	byKey     map[string]*building
	goods     []string
	food      map[string]bool
	luxury    map[string]bool
	material  map[string]bool  // What buildings cost.
	coin      map[string]int64 // Income from one unit.
	// worth is an estimate of the price of a unit, from the slots and inputs that it takes to make it.
	worth map[string]int64

	eats         int64 // Food for a unit of people in a minute.
	tax          int64 // What such a unit pays at most.
	seatCapacity int64
	survey       int64
	artisan      []amount
	artisanWants int64 // Luxuries in a minute.
	techYears    int64
	mostOffers   int
}

func newRules(set *content.Set, level string) *rules {
	number := func(key string) int64 {
		n, _ := set.Balance.Get(key) // No match starts without them.
		return n.Value
	}
	how, _ := bots.LevelOf(set, level) // Whoever starts a match has looked at the error.
	r := &rules{
		level: how, set: set, byKey: map[string]*building{}, food: map[string]bool{}, luxury: map[string]bool{},
		material: map[string]bool{},
		coin:     map[string]int64{}, worth: map[string]int64{},
		eats: number("food_per_population"), tax: number("tax_per_population"),
		seatCapacity: number("capacity_per_governor_seat"), survey: number("survey_money"),
		artisan:      []amount{{money, number("training_artisan_money")}, {paper, number("training_artisan_paper")}},
		artisanWants: number("luxuries_per_artisan"), techYears: number("research_years"),
		mostOffers: int(number("market_offers_maximum")),
	}
	for key, g := range set.Goods.All() {
		r.goods = append(r.goods, key)
		r.food[key] = g.Tier == content.TierFood
		r.luxury[key] = g.Luxury
		r.coin[key] = g.CoinValue
	}
	for key, b := range set.Buildings.All() {
		kind := &building{key: key, role: b.Role, extracts: len(b.Extracts) > 0, cost: []amount{{money, b.Cost.Money}}}
		kind.cost = append(kind.cost, amounts(b.Cost.Goods)...)
		for _, c := range b.Cost.Goods {
			r.material[string(c.Good)] = true
		}
		for _, e := range b.Extracts {
			kind.works = append(kind.works, work{outputs: []amount{{string(e.Good), e.Amount}}, labour: e.Labour})
		}
		for _, recipe := range b.Recipes {
			kind.works = append(kind.works, work{amounts(recipe.Inputs), amounts(recipe.Outputs), recipe.Labour})
		}
		r.buildings = append(r.buildings, kind)
		r.byKey[key] = kind
	}
	r.warRules = newWarRules(set, number)
	r.estimate()
	return r
}

func amounts(list []content.Ingredient) []amount {
	out := make([]amount, 0, len(list))
	for _, i := range list {
		out = append(out, amount{string(i.Good), i.Amount})
	}
	return out
}

// estimate works out what goods are worth, the cheapest way of making them. A good may need several others
// first, so it goes over the buildings until nothing changes.
func (r *rules) estimate() {
	for changed := true; changed; {
		changed = false
		for _, b := range r.buildings {
			for _, w := range b.works {
				cost, known := int64(slotWorth), true
				for _, in := range w.inputs {
					cost += r.worth[in.good] * in.amount / unit
					known = known && r.worth[in.good] > 0
				}
				for _, out := range w.outputs {
					worth := max(1, cost*unit/out.amount)
					if old := r.worth[out.good]; known && (old == 0 || worth < old) {
						r.worth[out.good], changed = worth, true
					}
				}
			}
		}
	}
	for _, good := range r.goods {
		r.worth[good] = max(r.worth[good], r.coin[good])
	}
}

// makers returns the buildings that extract or make a good.
func (r *rules) makers(good string) []*building {
	var list []*building
	for _, b := range r.buildings {
		if slices.ContainsFunc(b.works, func(w work) bool {
			return slices.ContainsFunc(w.outputs, func(o amount) bool { return o.good == good })
		}) {
			list = append(list, b)
		}
	}
	return list
}

// withRole returns the building with a role.
func (r *rules) withRole(role string) *building {
	for _, b := range r.buildings {
		if b.role == role {
			return b
		}
	}
	return nil
}

// minor reports whether a nation is a minor one, which starts no war, or is out of the game, which makes it one if it
// still has land.
func (r *rules) minor(view *pb.ViewSnapshot, nation string) bool {
	n, _ := r.set.Nations.Get(nation)
	return n.Minor || fallen(view, nation)
}

// fallen reports whether a nation has lost the game.
func fallen(view *pb.ViewSnapshot, nation string) bool {
	return slices.ContainsFunc(view.GetEliminated(), func(x *pb.EliminatedNation) bool { return x.GetNation() == nation })
}
