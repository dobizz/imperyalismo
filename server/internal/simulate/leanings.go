package simulate

import (
	"math"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// Leanings says what the leanings of the nations do, in matches with [Options.Leanings]. Each seed is played twice, and each
// nation plays with its leaning in one match and without it in the other, on the same seat among the same nations. So the two
// can be compared nation by nation.
//
// All intervals have a confidence of 95%. They take the seeds as independent, and not the nations of a match, whose places
// depend on each other.
type Leanings struct {
	Seeds int `json:"seeds"`
	// Rate is in how many of the matches the nations with their leaning had the better place on average, in percent, and
	// Winners in how many the best nation had it. A tie is half.
	Rate    Estimate `json:"rate"`
	Winners Estimate `json:"winners"`
	All     Leaning  `json:"all"`
	// ByLeaning has the nations of each leaning, in the order of [content.Leanings], as far as they played.
	ByLeaning []Leaning `json:"by_leaning"`
	// Cells has the scores by leaning and level, first for all leanings, and for each leaning first at all levels. An
	// average over the levels would hide a leaning that helps weak bots and hurts strong ones.
	Cells []Cell `json:"cells"`
	// ByNation has all nations that played.
	ByNation []NationResult `json:"by_nation"`
}

// Leaning compares nations with their leaning to the same ones without.
type Leaning struct {
	Kind string `json:"kind"`
	// Pairs is how often a nation played both ways, and Rate in how many percent of those it had the better place with its
	// leaning. The same place twice is half.
	Pairs int        `json:"pairs"`
	Rate  Estimate   `json:"rate"`
	Place Difference `json:"place"`
	Score Difference `json:"score"`
	// Choices has the measures of [trial.Choices] by name.
	Choices []Choice `json:"choices"`
}

// Cell compares the scores of the nations of a leaning that played at a level.
type Cell struct {
	// Kind is a leaning and Level a level, or each of them "all".
	Kind  string `json:"kind"`
	Level string `json:"level"`
	Pairs int    `json:"pairs"`
	// Without is the average score without the leaning, Change by how much it is higher with it, and Error the standard
	// error of that. Percent is the change in percent of Without.
	Without float64 `json:"without"`
	Change  float64 `json:"change"`
	Error   float64 `json:"error"`
	Percent float64 `json:"percent"`
	// FirstWithout and FirstWith are how often such a nation had the first place.
	FirstWithout int `json:"first_without"`
	FirstWith    int `json:"first_with"`
}

// Estimate is a number with its interval.
type Estimate struct {
	Value float64 `json:"value"`
	Least float64 `json:"least"`
	Most  float64 `json:"most"`
}

// Difference is an average with the leaning and without it, and the first less the second.
type Difference struct {
	With    float64  `json:"with"`
	Without float64  `json:"without"`
	Change  Estimate `json:"change"`
}

// Choice is one measure of what the bots did.
type Choice struct {
	Name string `json:"name"`
	Difference
}

// NationResult is how a nation did in all matches, with its leaning or not.
type NationResult struct {
	Nation  string  `json:"nation"`
	Leaning string  `json:"leaning"`
	Matches int     `json:"matches"`
	Wins    int     `json:"wins"`
	Place   float64 `json:"place"`
	Score   float64 `json:"score"`
}

// measures are the numbers of [trial.Choices].
var measures = []struct {
	name string
	of   func(*trial.Choices) float64
}{
	{"offers", func(c *trial.Choices) float64 { return float64(c.Offers) }},
	{"offered", func(c *trial.Choices) float64 { return c.Offered }},
	{"sales", func(c *trial.Choices) float64 { return float64(c.Sales) }},
	{"proposals", func(c *trial.Choices) float64 { return float64(c.Proposals) }},
	{"treaties", func(c *trial.Choices) float64 { return float64(c.Treaties) }},
	{"pacts", func(c *trial.Choices) float64 { return float64(c.Pacts) }},
	{"payments", func(c *trial.Choices) float64 { return float64(c.Payments) }},
	{"studies", func(c *trial.Choices) float64 { return float64(c.Studies) }},
	{"research", func(c *trial.Choices) float64 { return float64(c.Research) }},
	{"technologies", func(c *trial.Choices) float64 { return float64(c.Technologies) }},
	{"recruits", func(c *trial.Choices) float64 { return float64(c.Recruits) }},
	{"army", func(c *trial.Choices) float64 { return c.Army }},
	{"wars", func(c *trial.Choices) float64 { return float64(c.Wars) }},
	{"provinces", func(c *trial.Choices) float64 { return float64(c.Provinces) }},
}

// outcome is a nation in one match.
type outcome struct {
	rank    trial.Rank
	choices *trial.Choices
}

// pair is a nation in both matches of a seed.
type pair struct{ with, without outcome }

// better is 100 if the first of two places is better, 50 if they are the same, and else 0.
func better(a, b float64) float64 {
	switch {
	case a < b:
		return 100
	case a > b:
		return 0
	}
	return 50
}

// sample collects values by seed.
type sample map[uint64][]float64

func (s sample) add(seed uint64, x float64) { s[seed] = append(s[seed], x) }

// confident is how many standard errors an interval of 95% has on each side.
const confident = 1.96

// mean returns the average of all values, and its interval from how much the seeds differ.
func (s sample) mean() Estimate {
	mean, half := s.spread()
	half *= confident
	return Estimate{round(mean), round(mean - half), round(mean + half)}
}

// spread returns the average of all values, and its standard error from how much the seeds differ. That is 0 for one seed.
func (s sample) spread() (mean, deviation float64) {
	sum, count := 0.0, 0.0
	seeds := make([]uint64, 0, len(s))
	for seed := range s {
		seeds = append(seeds, seed)
	}
	slices.Sort(seeds) // Floats add up to the same only in the same order.
	for _, seed := range seeds {
		for _, x := range s[seed] {
			sum, count = sum+x, count+1
		}
	}
	if count == 0 {
		return 0, 0
	}
	mean = sum / count
	squares := 0.0
	for _, seed := range seeds {
		off := 0.0
		for _, x := range s[seed] {
			off += x - mean
		}
		squares += off * off
	}
	if n := float64(len(seeds)); n > 1 {
		deviation = math.Sqrt(squares*n/(n-1)) / count
	}
	return mean, deviation
}

// CompareLeanings compares the nations with and without their leaning, in the seeds that were played both ways.
func CompareLeanings(set *content.Set, matches []Match) Leanings {
	first := map[uint64]*Match{}
	rate, winners := sample{}, sample{}
	pairs := map[string]map[uint64][]pair{} // By leaning and seed.
	nations := map[string]*NationResult{}
	r := Leanings{ByLeaning: []Leaning{}, Cells: []Cell{}, ByNation: []NationResult{}}
	for i := range matches {
		m := &matches[i]
		if first[m.Seed] == nil {
			first[m.Seed] = m
			continue
		}
		r.Seeds++
		both := [2]map[kernel.Seat]outcome{outcomes(first[m.Seed]), outcomes(m)}
		for at, x := range []*Match{first[m.Seed], m} {
			var with, without []float64
			for _, k := range x.Ranking {
				if slices.Contains(x.Neutral, k.Nation) {
					without = append(without, float64(k.Rank))
				} else {
					with = append(with, float64(k.Rank))
				}
				n := nations[k.Nation]
				if n == nil {
					nation, _ := set.Nations.Get(k.Nation)
					n = &NationResult{Nation: k.Nation, Leaning: nation.Leaning.Kind}
					nations[k.Nation] = n
				}
				n.Matches++
				n.Place += float64(k.Rank)
				n.Score += float64(k.Total)
				if k.Rank == 1 {
					n.Wins++
				}
			}
			rate.add(m.Seed, better(average(with), average(without)))
			winners.add(m.Seed, better(slices.Min(with), slices.Min(without)))
			if at == 0 {
				continue
			}
			for _, s := range m.Seats {
				p := pair{both[1][s.Seat], both[0][s.Seat]}
				if slices.Contains(m.Neutral, s.Nation) {
					p = pair{p.without, p.with}
				}
				kind := nations[s.Nation].Leaning
				if pairs[kind] == nil {
					pairs[kind] = map[uint64][]pair{}
				}
				pairs[kind][m.Seed] = append(pairs[kind][m.Seed], p)
			}
		}
	}
	r.Rate, r.Winners = rate.mean(), winners.mean()
	all := map[uint64][]pair{}
	for _, kind := range content.Leanings {
		if len(pairs[kind]) == 0 {
			continue
		}
		r.ByLeaning = append(r.ByLeaning, compare(kind, pairs[kind]))
		for seed, list := range pairs[kind] {
			all[seed] = append(all[seed], list...)
		}
	}
	r.All = compare("all", all)
	pairs["all"] = all
	r.Cells = cells(pairs)
	for _, key := range Nations(set) {
		if n := nations[key]; n != nil {
			n.Place, n.Score = round(n.Place/float64(n.Matches)), round(n.Score/float64(n.Matches))
			r.ByNation = append(r.ByNation, *n)
		}
	}
	return r
}

// cells returns the cells in which nations played, from the pairs by leaning.
func cells(pairs map[string]map[uint64][]pair) []Cell {
	list := []Cell{}
	for _, kind := range append([]string{"all"}, content.Leanings...) {
		for _, level := range append([]string{"all"}, bots.Levels...) {
			c, without, change := Cell{Kind: kind, Level: level}, sample{}, sample{}
			for seed, of := range pairs[kind] {
				for _, p := range of {
					if level != "all" && p.with.rank.Level != level {
						continue
					}
					c.Pairs++
					without.add(seed, float64(p.without.rank.Total))
					change.add(seed, float64(p.with.rank.Total-p.without.rank.Total))
					if p.without.rank.Rank == 1 {
						c.FirstWithout++
					}
					if p.with.rank.Rank == 1 {
						c.FirstWith++
					}
				}
			}
			if c.Pairs == 0 {
				continue
			}
			base, _ := without.spread()
			mean, deviation := change.spread()
			c.Without, c.Change, c.Error = round(base), round(mean), round(deviation)
			if base > 0 {
				c.Percent = round(100 * mean / base)
			}
			list = append(list, c)
		}
	}
	return list
}

func outcomes(m *Match) map[kernel.Seat]outcome {
	list := map[kernel.Seat]outcome{}
	for _, k := range m.Ranking {
		list[k.Seat] = outcome{k, &m.Seats[k.Seat-1].Choices}
	}
	return list
}

func average(list []float64) float64 {
	sum := 0.0
	for _, x := range list {
		sum += x
	}
	return sum / float64(len(list))
}

func compare(kind string, pairs map[uint64][]pair) Leaning {
	l := Leaning{Kind: kind}
	rate := sample{}
	for seed, list := range pairs {
		l.Pairs += len(list)
		for _, p := range list {
			rate.add(seed, better(float64(p.with.rank.Rank), float64(p.without.rank.Rank)))
		}
	}
	l.Rate = rate.mean()
	l.Place = differ(pairs, func(o outcome) float64 { return float64(o.rank.Rank) })
	l.Score = differ(pairs, func(o outcome) float64 { return float64(o.rank.Total) })
	for _, x := range measures {
		l.Choices = append(l.Choices, Choice{x.name, differ(pairs, func(o outcome) float64 { return x.of(o.choices) })})
	}
	return l
}

func differ(pairs map[uint64][]pair, of func(outcome) float64) Difference {
	with, without, change := sample{}, sample{}, sample{}
	for seed, list := range pairs {
		for _, p := range list {
			with.add(seed, of(p.with))
			without.add(seed, of(p.without))
			change.add(seed, of(p.with)-of(p.without))
		}
	}
	return Difference{with.mean().Value, without.mean().Value, change.mean()}
}
