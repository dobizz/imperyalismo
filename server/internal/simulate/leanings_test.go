package simulate_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/simulate"
)

var levels = map[string]string{"france": "easy", "muscovy": "insane", "portugal": "easy", "venice": "insane"}

// placed is a match in which these nations have the places in their order. Those that are neutral sold nothing, and the
// others sold 10.
func placed(seed uint64, neutral []string, nations ...string) simulate.Match {
	m := simulate.Match{Seed: seed, Neutral: neutral}
	seats := slices.Sorted(slices.Values(nations))
	for i, n := range seats {
		c := trial.Choices{Sales: 10}
		if slices.Contains(neutral, n) {
			c.Sales = 0
		}
		m.Seats = append(m.Seats, trial.SeatReport{Seat: kernel.Seat(i + 1), Nation: n, Choices: c}) //nolint:gosec // Few.
	}
	for i, n := range nations {
		seat := kernel.Seat(slices.Index(seats, n) + 1) //nolint:gosec // Few.
		m.Ranking = append(m.Ranking, trial.Rank{Rank: i + 1, Seat: seat, Nation: n, Level: levels[n], Total: int64(1000 - 100*i)})
	}
	return m
}

func TestCompareLeanings(t *testing.T) {
	t.Parallel()
	set := load(t)
	// France and Muscovy lean to expansion, Portugal and Venice to trade.
	r := simulate.CompareLeanings(set, []simulate.Match{
		placed(1, []string{"muscovy", "venice"}, "france", "portugal", "muscovy", "venice"),
		placed(1, []string{"france", "portugal"}, "muscovy", "france", "venice", "portugal"),
		placed(2, []string{"muscovy", "venice"}, "muscovy", "france", "portugal", "venice"),
		placed(2, []string{"france", "portugal"}, "muscovy", "france", "portugal", "venice"),
		placed(3, []string{"france", "portugal"}, "muscovy", "france", "portugal", "venice"), // It has no second match.
	})
	if r.Seeds != 2 || r.Rate.Value != 75 || r.Winners.Value != 75 {
		t.Errorf("%d seeds, rate %+v, winners %+v", r.Seeds, r.Rate, r.Winners)
	}
	// The first seed is 25 points above the average with each of its 4 nations, and the second one as much below.
	if a := r.All; a.Pairs != 8 || a.Rate != (simulate.Estimate{Value: 75, Least: 26, Most: 124}) || a.Place.With != 2.13 || a.Place.Without != 2.88 {
		t.Errorf("all: %+v", a)
	}
	text := ""
	for _, l := range r.ByLeaning {
		text += fmt.Sprintf("%s %d pairs %v%% place %v score %v; ", l.Kind, l.Pairs, l.Rate.Value, l.Place.Change.Value, l.Score.Change.Value)
	}
	if want := "expansion 4 pairs 75% place -0.75 score 75; trade 4 pairs 75% place -0.75 score 75; "; text != want {
		t.Errorf("%s\nwant %s", text, want)
	}
	i := slices.IndexFunc(r.All.Choices, func(c simulate.Choice) bool { return c.Name == "sales" })
	if want := (simulate.Difference{With: 10, Without: 0, Change: simulate.Estimate{Value: 10, Least: 10, Most: 10}}); r.All.Choices[i].Difference != want {
		t.Errorf("sales %+v, want %+v", r.All.Choices[i], want)
	}
	text = ""
	for _, c := range r.Cells {
		text += fmt.Sprintf("%s %s %d pairs %+.0f +- %.0f of %.0f, %.1f%%, first %d to %d\n", c.Kind, c.Level, c.Pairs, c.Change, c.Error, c.Without, c.Percent, c.FirstWithout, c.FirstWith)
	}
	// Only the first seed has any change, so the standard error is as large as the average.
	if want := `all all 8 pairs +75 +- 75 of 812, 9.2%, first 1 to 3
all easy 4 pairs +75 +- 75 of 825, 9.1%, first 0 to 1
all insane 4 pairs +75 +- 75 of 800, 9.4%, first 1 to 2
expansion all 4 pairs +75 +- 75 of 900, 8.3%, first 1 to 3
expansion easy 2 pairs +50 +- 50 of 900, 5.6%, first 0 to 1
expansion insane 2 pairs +100 +- 100 of 900, 11.1%, first 1 to 2
trade all 4 pairs +75 +- 75 of 725, 10.3%, first 0 to 0
trade easy 2 pairs +100 +- 100 of 750, 13.3%, first 0 to 0
trade insane 2 pairs +50 +- 50 of 700, 7.1%, first 0 to 0
`; text != want {
		t.Errorf("cells\n%s", text)
	}
	if len(r.ByNation) != 4 || r.ByNation[1] != (simulate.NationResult{Nation: "muscovy", Leaning: "expansion", Matches: 4, Wins: 3, Place: 1.5, Score: 950}) {
		t.Errorf("nations %+v", r.ByNation)
	}
}

func TestCompareLeaningsWithoutAPair(t *testing.T) {
	t.Parallel()
	r := simulate.CompareLeanings(load(t), []simulate.Match{placed(1, []string{"france"}, "france", "venice")})
	if r.Seeds != 0 || r.Rate != (simulate.Estimate{}) || r.All.Pairs != 0 || len(r.ByLeaning)+len(r.Cells)+len(r.ByNation) != 0 {
		t.Errorf("%+v", r)
	}
}

func TestSeatsPlayWithAndWithoutTheirLeaning(t *testing.T) {
	t.Parallel()
	list, err := simulate.Run(t.Context(), simulate.Options{
		Content: load(t), Seed: 5, Matches: 2, Days: 7, EndTick: 2 * kernel.Tick(kernel.Economy), Parallel: 2, Mirrored: true,
		Seats: []simulate.Seat{{Nation: "france", Level: "insane"}, {Nation: "venice", Level: "insane", Neutral: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(list[0].Neutral, []string{"venice"}) || !slices.Equal(list[1].Neutral, []string{"france"}) {
		t.Errorf("neutral %v and %v", list[0].Neutral, list[1].Neutral)
	}
}
