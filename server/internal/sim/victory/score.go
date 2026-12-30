package victory

import (
	"cmp"
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file turns what the nations have into scores. The rules are in the Score section of docs/design/gameplay.md.

// MostPoints is the highest score of a category.
const MostPoints = 1000

// Measures is what a nation is scored by. Each number is only ever compared with the same one of other nations, so each
// can have a unit of its own. A number below 0 counts as 0.
type Measures struct {
	Nation world.NationID
	// Start is how many provinces the nation had in 1500. What grows with the land of a nation is compared for each of them, so
	// that a nation is scored by what became of it and not by how large it was.
	Start int64

	// NetWorth and Income are in thousandths of a ducat, the income per hour.
	NetWorth, Income int64
	// FoodSecurity is how long the food lasts, and LuxurySupply how much there is of the luxuries that the people want.
	FoodSecurity, LuxurySupply int64

	// Reputation also decides between equal scores.
	Reputation int64
	// Treaties is the size of the partners, Vassals counts vassals, annexations and minor
	// nations that joined, and Congress won resolutions.
	Treaties, Vassals, Congress int64

	// Strength is that of all units, War the points of all wars, and Borders the provinces that are defended there.
	Strength, War, Borders int64
}

// Score is how a nation does in each category, from 0 to [MostPoints].
type Score struct {
	Nation                       world.NationID
	Economy, Diplomacy, Military int64
	// Reputation is that of the nation, which decides between equal scores.
	Reputation int64
}

// Total is the sum of the categories.
func (s Score) Total() int64 { return s.Economy + s.Diplomacy + s.Military }

// compare puts the better score first: the higher total, then the higher lowest category, then the higher reputation,
// and then the nation that comes first in the match.
func (s Score) compare(t Score) int {
	return cmp.Or(
		cmp.Compare(t.Total(), s.Total()),
		cmp.Compare(min(t.Economy, t.Diplomacy, t.Military), min(s.Economy, s.Diplomacy, s.Military)),
		cmp.Compare(t.Reputation, s.Reputation), cmp.Compare(s.Nation, t.Nation),
	)
}

// weight is how much a measure counts in its category, in percent.
type weight struct {
	measure func(*Measures) int64
	percent int64
	// sized is set for what grows with the land. It is compared for each province of the start.
	sized bool
	// full is the least that earns all points, or 0 if the largest value of any nation always does.
	full int64
}

// value returns what a nation has of the measure, or nil for nothing.
func (w *weight) value(m *Measures) *big.Rat {
	x := w.measure(m)
	switch {
	case x <= 0:
		return nil
	case w.sized:
		return big.NewRat(x, max(1, m.Start))
	}
	return new(big.Rat).SetInt64(x)
}

// Rules is what the content says about scores. It never changes.
type Rules struct {
	economy, diplomacy, military []weight
	// limits are the points from which each band but the lowest begins.
	limits [bandCount - 1]int64
	delay  kernel.Tick
	season kernel.Tick
	supply int64 // Hours.
}

// ErrBalance reports balance numbers of scores that are missing or make no sense.
var ErrBalance = errors.New("invalid score balance")

// NewRules reads the rules from the balance numbers of the content.
func NewRules(set *content.Set) (*Rules, error) {
	var problems []error
	number := func(key string, least, most int64) int64 {
		p, ok := set.Balance.Get(key)
		if !ok || p.Value < least || p.Value > most {
			problems = append(problems, fmt.Errorf("%w: %s must be from %d to %d", ErrBalance, key, least, most))
		}
		return p.Value
	}
	category := func(name string, weights ...weight) []weight {
		var sum int64
		for _, w := range weights {
			sum += w.percent
		}
		if sum != 100 {
			problems = append(problems, fmt.Errorf("%w: the weights of score_%s add up to %d, want 100", ErrBalance, name, sum))
		}
		return weights
	}
	percent := func(key string) int64 { return number("score_"+key, 0, 100) }
	sized := func(measure func(*Measures) int64, percent int64) weight {
		return weight{measure: measure, percent: percent, sized: true}
	}
	const (
		mostHours = 1000
		mostWar   = 10_000
	)
	r := &Rules{
		economy: category(
			"economy",
			sized(func(m *Measures) int64 { return m.NetWorth }, percent("economy_net_worth")),
			sized(func(m *Measures) int64 { return m.Income }, percent("economy_income")),
			weight{measure: func(m *Measures) int64 { return m.FoodSecurity }, percent: percent("economy_food_security")},
			weight{measure: func(m *Measures) int64 { return m.LuxurySupply }, percent: percent("economy_luxury_supply")},
		),
		diplomacy: category(
			"diplomacy",
			weight{measure: func(m *Measures) int64 { return m.Reputation }, percent: percent("diplomacy_reputation")},
			weight{measure: func(m *Measures) int64 { return m.Treaties }, percent: percent("diplomacy_treaties")},
			weight{measure: func(m *Measures) int64 { return m.Vassals }, percent: percent("diplomacy_vassals")},
			weight{measure: func(m *Measures) int64 { return m.Congress }, percent: percent("diplomacy_congress")},
		),
		military: category(
			"military",
			sized(func(m *Measures) int64 { return m.Strength }, percent("military_strength")),
			weight{measure: func(m *Measures) int64 { return m.War }, percent: percent("military_war"), full: number("score_military_war_full", 1, mostWar)},
			sized(func(m *Measures) int64 { return m.Borders }, percent("military_borders")),
		),
		delay:  kernel.Tick(number("score_delay_hours", 1, mostHours)) * hour,
		season: kernel.Tick(number("score_season_days", 1, 365)) * Day,
		supply: number("score_supply_hours", 1, mostHours),
	}
	if r.delay >= r.season { // Then two seasons would wait at once, and the board has no room for that.
		problems = append(problems, fmt.Errorf("%w: score_season_days must be longer than score_delay_hours", ErrBalance))
	}
	last := int64(0)
	for i, name := range []string{"weak", "average", "strong", "leading"} {
		r.limits[i] = number("score_band_"+name, last+1, MostPoints)
		last = r.limits[i]
	}
	if err := errors.Join(problems...); err != nil {
		return nil, err
	}
	return r, nil
}

// SupplyHours is how long stocks of food and luxuries last that count in full.
func (r *Rules) SupplyHours() int64 { return r.supply }

// Score compares nations with each other and returns their scores, the best first. The order of the list does not matter.
// Leave out who is not in the game any more: it would still be the leader that others are measured by.
func (r *Rules) Score(nations []Measures) []Score {
	economy, diplomacy, military := points(r.economy, nations), points(r.diplomacy, nations), points(r.military, nations)
	scores := make([]Score, 0, len(nations))
	for i, m := range nations {
		scores = append(scores, Score{m.Nation, economy[i], diplomacy[i], military[i], m.Reputation})
	}
	slices.SortFunc(scores, Score.compare)
	return scores
}

// points returns the points of each nation in a category. For each measure a nation gets the share that it has of the
// largest value of any, or of what all points take if that is more, and nothing if nobody has more than 0. The sum of these
// fractions is exact and is rounded down only once, so the numbers can be as large as they like and the leader in everything
// has all points.
func points(weights []weight, nations []Measures) []int64 {
	sums := make([]*big.Rat, len(nations))
	for i := range sums {
		sums[i] = new(big.Rat)
	}
	for _, w := range weights {
		values := make([]*big.Rat, len(nations))
		most := new(big.Rat).SetInt64(w.full)
		for i := range nations {
			if values[i] = w.value(&nations[i]); values[i] != nil && values[i].Cmp(most) > 0 {
				most = values[i]
			}
		}
		for i, value := range values {
			if value != nil {
				share := new(big.Rat).Quo(value, most)
				sums[i].Add(sums[i], share.Mul(share, big.NewRat(w.percent*MostPoints, 100)))
			}
		}
	}
	list := make([]int64, 0, len(nations))
	for _, sum := range sums {
		list = append(list, new(big.Int).Quo(sum.Num(), sum.Denom()).Int64())
	}
	return list
}
