package simulate

import (
	"math"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
)

// Comparison says how two levels did against each other in the same matches. A level beats the other one in a match if its
// nations have the better place in the ranking on average, and the same average counts as half a win for both. The place is
// what a match is about, it counts all nations and not only the best one, and it does not depend on how large the scores are.
// Playing each seed twice, with [Options.Mirrored], takes out how good the nations and their neighbours are.
type Comparison struct {
	Matches int  `json:"matches"`
	High    Side `json:"high"`
	Low     Side `json:"low"`
	// Rate is the part of the matches that High won, in percent. It lies between Least and Most with a confidence of 95%, by
	// the interval of Wilson for matches that do not depend on each other.
	Rate  float64 `json:"rate"`
	Least float64 `json:"least"`
	Most  float64 `json:"most"`
}

// Side is what became of the nations of one level. The places and scores are averages of a nation.
type Side struct {
	Level string  `json:"level"`
	Wins  float64 `json:"wins"`
	// Winners is in how many matches the best nation had this level.
	Winners   int     `json:"winners"`
	Place     float64 `json:"place"`
	Economy   float64 `json:"economy"`
	Diplomacy float64 `json:"diplomacy"`
	Military  float64 `json:"military"`
	Total     float64 `json:"total"`
	// Lost counts nations, and the orders are those of all nations in a match on average.
	Lost    int     `json:"lost"`
	Orders  float64 `json:"orders"`
	Refused float64 `json:"refused"`

	nations float64
}

// Compare compares two levels in the matches in which both played.
func Compare(matches []Match, low, high string) Comparison {
	c := Comparison{Low: Side{Level: low}, High: Side{Level: high}}
	for i := range matches {
		m := &matches[i]
		if !plays(m, low) || !plays(m, high) {
			continue
		}
		c.Matches++
		switch a, b := c.Low.add(m), c.High.add(m); {
		case a < b:
			c.Low.Wins++
		case a > b:
			c.High.Wins++
		default:
			c.Low.Wins += 0.5
			c.High.Wins += 0.5
		}
	}
	c.Low.average(c.Matches)
	c.High.average(c.Matches)
	c.Rate, c.Least, c.Most = wilson(c.High.Wins, float64(c.Matches))
	return c
}

func plays(m *Match, level string) bool {
	return slices.ContainsFunc(m.Ranking, func(r trial.Rank) bool { return r.Level == level })
}

// add counts the nations of the level in a match and returns their average place.
func (s *Side) add(m *Match) (place float64) {
	nations := 0.0
	for _, r := range m.Ranking {
		if r.Level != s.Level {
			continue
		}
		nations++
		place += float64(r.Rank)
		s.Economy += float64(r.Economy)
		s.Diplomacy += float64(r.Diplomacy)
		s.Military += float64(r.Military)
		s.Total += float64(r.Total)
		if r.Nation == m.Winner {
			s.Winners++
		}
	}
	for _, x := range m.Seats {
		if x.Level != s.Level {
			continue
		}
		s.Orders += float64(x.Orders.Given)
		s.Refused += float64(x.Orders.Refused)
		for _, l := range m.Losses {
			if l.Seat == x.Seat {
				s.Lost++
			}
		}
	}
	s.nations += nations
	s.Place += place
	return place / nations
}

func (s *Side) average(matches int) {
	if matches == 0 {
		return
	}
	for _, x := range []*float64{&s.Place, &s.Economy, &s.Diplomacy, &s.Military, &s.Total} {
		*x = round(*x / s.nations)
	}
	s.Orders, s.Refused = round(s.Orders/float64(matches)), round(s.Refused/float64(matches))
}

func round(x float64) float64 { return math.Round(x*100) / 100 }

// wilson returns a rate in percent and the ends of its interval.
func wilson(wins, n float64) (rate, least, most float64) {
	if n == 0 {
		return 0, 0, 100
	}
	const z = 1.96 // For 95%.
	p := wins / n
	middle := (p + z*z/(2*n)) / (1 + z*z/n)
	half := z / (1 + z*z/n) * math.Sqrt(p*(1-p)/n+z*z/(4*n*n))
	return round(100 * p), max(0, round(100*(middle-half))), min(100, round(100*(middle+half))) // Rounding can miss the ends.
}
