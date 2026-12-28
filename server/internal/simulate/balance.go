package simulate

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
)

// The limits of the balance, from docs/design/world-and-history.md and task P8-08. They are what the game promises, so they do
// not follow the measurements.
const (
	// nationMargin is by how many percentage points the win rate of a nation may differ from an even one.
	nationMargin = 3
	// mostPath is the highest part of the victories, in percent, that one path may have.
	mostPath = 45
	// enoughMatches is from how many matches on the rate of a path decides by itself. With fewer, the whole interval must be
	// beyond the limit, because one of three paths has more than 45% of a few matches mostly by chance.
	enoughMatches = 100
)

// Paths are the ways to win, which are the categories of the score.
var Paths = []string{"economy", "diplomacy", "military"}

// Balance is how often each nation and each path wins. See tests/balance/README.md for the definitions.
type Balance struct {
	All BalanceGroup `json:"all"`
	// ByLevel has the matches in which all nations had the same level, if there are several.
	ByLevel []BalanceGroup `json:"by_level"`
	// Broken says which limits all matches together do not keep.
	Broken []string `json:"broken"`
}

// BalanceGroup is the balance in some of the matches.
type BalanceGroup struct {
	// Level is "all" for all matches.
	Level   string       `json:"level"`
	Matches int          `json:"matches"`
	Nations []NationRate `json:"nations"`
	Paths   []PathRate   `json:"paths"`
}

// NationRate is how a nation did in the matches in which it played. Place and scores are averages.
type NationRate struct {
	Nation  string `json:"nation"`
	Matches int    `json:"matches"`
	Wins    int    `json:"wins"`
	// Rate is in how many percent of its matches it won, and Even the same for a nation as good as all others.
	Rate      Estimate `json:"rate"`
	Even      float64  `json:"even"`
	Place     float64  `json:"place"`
	Economy   float64  `json:"economy"`
	Diplomacy float64  `json:"diplomacy"`
	Military  float64  `json:"military"`
	Total     float64  `json:"total"`
	// Limit is "kept", "broken" if the whole interval is more than 3 points away from Even, and "open" if only the rate is.
	Limit string `json:"limit"`
}

// PathRate is how often winners took a path.
type PathRate struct {
	Path string `json:"path"`
	// Wins counts the winners for whom this is the category in which they were furthest ahead of the average nation of their
	// match. Two such categories count half each. Rate is the same in percent.
	Wins float64  `json:"wins"`
	Rate Estimate `json:"rate"`
	// Largest is the same by another definition, for comparison: the category in which the winner had most points.
	Largest Estimate `json:"largest"`
	// Winner and Average are the average points of the winners and of all nations in the category.
	Winner  float64 `json:"winner"`
	Average float64 `json:"average"`
}

// MeasureBalance counts the victories by nation and by path. Matches that nobody won are left out.
func MeasureBalance(matches []Match) Balance {
	b := Balance{All: group("all", matches), ByLevel: []BalanceGroup{}, Broken: []string{}}
	byLevel := map[string][]Match{}
	var levels []string
	for _, m := range matches {
		level := m.Seats[0].Level
		if slices.ContainsFunc(m.Seats, func(s trial.SeatReport) bool { return s.Level != level }) {
			continue
		}
		if byLevel[level] == nil {
			levels = append(levels, level)
		}
		byLevel[level] = append(byLevel[level], m)
	}
	if len(levels) > 1 {
		for _, level := range levels {
			b.ByLevel = append(b.ByLevel, group(level, byLevel[level]))
		}
	}
	for _, n := range b.All.Nations {
		if n.Limit == "broken" {
			b.Broken = append(b.Broken, fmt.Sprintf("%s wins %v%% of its matches (%v to %v), %v ± %d is allowed",
				n.Nation, n.Rate.Value, n.Rate.Least, n.Rate.Most, n.Even, nationMargin))
		}
	}
	for _, p := range b.All.Paths {
		if p.Rate.Value > mostPath && (b.All.Matches >= enoughMatches || p.Rate.Least > mostPath) {
			b.Broken = append(b.Broken, fmt.Sprintf("the path %s has %v%% of the victories (%v to %v), at most %d is allowed",
				p.Path, p.Rate.Value, p.Rate.Least, p.Rate.Most, mostPath))
		}
	}
	return b
}

func points(r trial.Rank) [3]float64 {
	return [3]float64{float64(r.Economy), float64(r.Diplomacy), float64(r.Military)}
}

func group(level string, matches []Match) BalanceGroup {
	g := BalanceGroup{Level: level, Nations: []NationRate{}}
	nations := map[string]*NationRate{}
	var ahead, largest [3]float64
	g.Paths = make([]PathRate, len(Paths))
	for i := range matches {
		m := &matches[i]
		won := slices.IndexFunc(m.Ranking, func(r trial.Rank) bool { return r.Nation == m.Winner })
		if won < 0 {
			continue
		}
		g.Matches++
		count := float64(len(m.Ranking))
		var average [3]float64
		for _, r := range m.Ranking {
			n := nations[r.Nation]
			if n == nil {
				n = &NationRate{Nation: r.Nation}
				nations[r.Nation] = n
			}
			n.Matches++
			if r.Nation == m.Winner {
				n.Wins++
			}
			n.Even += 100 / count
			n.Place += float64(r.Rank)
			n.Economy, n.Diplomacy, n.Military = n.Economy+float64(r.Economy), n.Diplomacy+float64(r.Diplomacy), n.Military+float64(r.Military)
			n.Total += float64(r.Total)
			for at, x := range points(r) {
				average[at] += x / count
			}
		}
		winner := points(m.Ranking[won])
		var lead [3]float64
		for at := range lead {
			lead[at] = winner[at] - average[at]
			g.Paths[at].Winner += winner[at]
			g.Paths[at].Average += average[at]
		}
		share(&ahead, lead)
		share(&largest, winner)
	}
	all := float64(g.Matches)
	for at, path := range Paths {
		p := &g.Paths[at]
		p.Path, p.Wins = path, round(ahead[at])
		p.Rate, p.Largest = rateOf(ahead[at], all), rateOf(largest[at], all)
		if g.Matches > 0 {
			p.Winner, p.Average = round(p.Winner/all), round(p.Average/all)
		}
	}
	for _, n := range nations {
		played := float64(n.Matches)
		for _, x := range []*float64{&n.Even, &n.Place, &n.Economy, &n.Diplomacy, &n.Military, &n.Total} {
			*x = round(*x / played)
		}
		n.Rate = rateOf(float64(n.Wins), played)
		switch {
		case n.Rate.Least > n.Even+nationMargin || n.Rate.Most < n.Even-nationMargin:
			n.Limit = "broken"
		case n.Rate.Value > n.Even+nationMargin || n.Rate.Value < n.Even-nationMargin:
			n.Limit = "open"
		default:
			n.Limit = "kept"
		}
		g.Nations = append(g.Nations, *n)
	}
	slices.SortFunc(g.Nations, func(a, b NationRate) int {
		return cmp.Or(cmp.Compare(b.Rate.Value, a.Rate.Value), cmp.Compare(a.Place, b.Place), cmp.Compare(a.Nation, b.Nation))
	})
	return g
}

// share gives a victory to the category with the most points, or in equal parts to several.
func share(wins *[3]float64, points [3]float64) {
	most, ties := slices.Max(points[:]), 0.0
	for _, x := range points {
		if x == most {
			ties++
		}
	}
	for i, x := range points {
		if x == most {
			wins[i] += 1 / ties
		}
	}
}

func rateOf(wins, n float64) Estimate {
	rate, least, most := wilson(wins, n)
	return Estimate{rate, least, most}
}
