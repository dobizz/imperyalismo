package simulate

import (
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
)

// mostMeasured is the overextension, in percent, below which growth is measured, from the balance check in
// docs/design/gameplay.md.
const mostMeasured = 25

// Expansion compares nations that expand without control to the same ones with measured growth, in mirrored matches where every
// other seat has [Seat.Uncontrolled]. See tests/balance/README.md.
type Expansion struct {
	Seeds        int           `json:"seeds"`
	Measured     ExpansionSide `json:"measured"`
	Uncontrolled ExpansionSide `json:"uncontrolled"`
	// Rate is in how many percent of the matches the measured nations had the better average place, and Score how many points
	// more a nation has if it expands without control, on average.
	Rate  Estimate `json:"rate"`
	Score Estimate `json:"score"`
	// Broken says which limits the matches do not keep.
	Broken []string `json:"broken"`
}

// ExpansionSide has averages for a nation. One that lost has no points and no land.
type ExpansionSide struct {
	Nations   int     `json:"nations"`
	Winners   int     `json:"winners"`
	Lost      int     `json:"lost"`
	Place     float64 `json:"place"`
	Economy   float64 `json:"economy"`
	Diplomacy float64 `json:"diplomacy"`
	Military  float64 `json:"military"`
	Total     float64 `json:"total"`
	Gained    float64 `json:"gained"`
	Dropped   float64 `json:"dropped"`
	Most      float64 `json:"most"`
	Days      []Land  `json:"days"`
}

// Land is the state of an average nation at the end of a day.
type Land struct {
	Provinces     float64 `json:"provinces"`
	Overextension float64 `json:"overextension"`
	Unrest        float64 `json:"unrest"`
	// playing counts the nations that had not lost.
	playing float64
}

// CompareExpansion compares both ways to grow, in the seeds that were played twice.
func CompareExpansion(matches []Match) Expansion {
	e := Expansion{Broken: []string{}}
	first := map[uint64]*Match{}
	rate, score := sample{}, sample{}
	for i := range matches {
		m := &matches[i]
		if first[m.Seed] == nil {
			first[m.Seed] = m
			continue
		}
		e.Seeds++
		both := [2]map[string]trial.Rank{}
		for at, x := range []*Match{first[m.Seed], m} {
			both[at] = map[string]trial.Rank{}
			var measured, uncontrolled []float64
			for _, r := range x.Ranking {
				both[at][r.Nation] = r
				if slices.Contains(x.Uncontrolled, r.Nation) {
					uncontrolled = append(uncontrolled, float64(r.Rank))
					e.Uncontrolled.add(x, r)
				} else {
					measured = append(measured, float64(r.Rank))
					e.Measured.add(x, r)
				}
			}
			rate.add(m.Seed, better(average(measured), average(uncontrolled)))
		}
		for _, r := range m.Ranking {
			change := float64(r.Total - both[0][r.Nation].Total)
			if !slices.Contains(m.Uncontrolled, r.Nation) {
				change = -change
			}
			score.add(m.Seed, change)
		}
	}
	e.Rate, e.Score = rate.mean(), score.mean()
	e.Rate.Least, e.Rate.Most = max(0, e.Rate.Least), min(100, e.Rate.Most) // The formula does not know that it is a part.
	e.Measured.average()
	e.Uncontrolled.average()
	if e.Score.Value >= 0 {
		e.Broken = append(e.Broken, "uncontrolled expansion does not score below measured growth")
	}
	if e.Uncontrolled.Gained <= e.Measured.Gained {
		e.Broken = append(e.Broken, "the nations without control did not get more land, so the matches say nothing about it")
	}
	if slices.ContainsFunc(e.Measured.Days, func(d Land) bool { return d.Overextension >= mostMeasured }) {
		e.Broken = append(e.Broken, fmt.Sprintf("measured growth did not keep its overextension below %d%%, so it was not measured", mostMeasured))
	}
	return e
}

func (s *ExpansionSide) add(m *Match, r trial.Rank) {
	s.Nations++
	if r.Nation == m.Winner {
		s.Winners++
	}
	if slices.ContainsFunc(m.Losses, func(l trial.Loss) bool { return l.Seat == r.Seat }) {
		s.Lost++
	}
	s.Place += float64(r.Rank)
	s.Economy, s.Diplomacy, s.Military = s.Economy+float64(r.Economy), s.Diplomacy+float64(r.Diplomacy), s.Military+float64(r.Military)
	s.Total += float64(r.Total)
	growth := &m.Seats[r.Seat-1].Growth
	s.Gained += float64(growth.Gained)
	s.Dropped += float64(growth.Dropped)
	s.Most += float64(growth.Most)
	for i, day := range growth.Days {
		if i == len(s.Days) {
			s.Days = append(s.Days, Land{})
		}
		d := &s.Days[i]
		d.playing++
		d.Provinces += float64(day.Provinces)
		d.Overextension += float64(day.Overextension)
		d.Unrest += day.Unrest
	}
}

func (s *ExpansionSide) average() {
	if s.Nations == 0 {
		return
	}
	n := float64(s.Nations)
	for _, x := range []*float64{&s.Place, &s.Economy, &s.Diplomacy, &s.Military, &s.Total, &s.Gained, &s.Dropped, &s.Most} {
		*x = round(*x / n)
	}
	for i := range s.Days {
		d := &s.Days[i]
		d.Provinces = round(d.Provinces / n)
		d.Overextension, d.Unrest = round(d.Overextension/d.playing), round(d.Unrest/d.playing)
	}
}
