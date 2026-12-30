package simulate_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/simulate"
)

// result is a nation with the points of its categories. The first one has won.
type result struct {
	nation                       string
	economy, diplomacy, military int64
}

func matchOf(seed uint64, level string, results ...result) simulate.Match {
	m := simulate.Match{Seed: seed}
	m.Winner = results[0].nation
	for i, r := range results {
		seat := kernel.Seat(i + 1) //nolint:gosec // Few.
		m.Ranking = append(m.Ranking, trial.Rank{
			Rank: i + 1, Seat: seat, Nation: r.nation, Level: level,
			Economy: r.economy, Diplomacy: r.diplomacy, Military: r.military, Total: r.economy + r.diplomacy + r.military,
		})
		m.Seats = append(m.Seats, trial.SeatReport{Seat: seat, Nation: r.nation, Level: level})
	}
	return m
}

func repeat(n int, m simulate.Match) []simulate.Match { return slices.Repeat([]simulate.Match{m}, n) }

// The path of a winner is where it is furthest ahead of the average nation, and not where it has most points.
func TestThePathOfAWinner(t *testing.T) {
	t.Parallel()
	b := simulate.MeasureBalance([]simulate.Match{
		matchOf(1, "hard", result{"japan", 700, 600, 500}, result{"france", 600, 600, 0}),
		matchOf(2, "hard", result{"france", 500, 100, 300}, result{"japan", 300, 100, 100}), // Economy and military are equal.
		{Report: trial.Report{Seats: []trial.SeatReport{{Level: "hard"}}}},                  // Nobody won.
	})
	if b.All.Matches != 2 || len(b.ByLevel) != 0 {
		t.Fatalf("balance %+v", b)
	}
	for i, want := range []simulate.PathRate{
		{Path: "economy", Wins: 0.5, Winner: 600, Average: 525},
		{Path: "diplomacy", Winner: 350, Average: 350},
		{Path: "military", Wins: 1.5, Winner: 400, Average: 225},
	} {
		got := b.All.Paths[i]
		largest := []float64{100, 0, 0}[i]
		if got.Rate.Value != want.Wins*50 || got.Largest.Value != largest {
			t.Errorf("%s: rate %+v, largest %+v", want.Path, got.Rate, got.Largest)
		}
		got.Rate, got.Largest, got.Limit = want.Rate, want.Largest, ""
		if got != want {
			t.Errorf("path %+v, want %+v", got, want)
		}
	}
}

func TestTheRatesOfNations(t *testing.T) {
	t.Parallel()
	japan, france, venice, kongo := result{"japan", 9, 9, 9}, result{"france", 5, 6, 7}, result{"venice", 3, 3, 3}, result{"kongo", 1, 1, 1}
	matches := slices.Concat(
		repeat(60, matchOf(1, "hard", japan, france, venice, kongo)),
		repeat(20, matchOf(2, "insane", france, venice, japan, kongo)),
		repeat(20, matchOf(3, "insane", venice, france)),
	)
	b := simulate.MeasureBalance(matches)
	if len(b.ByLevel) != 2 || b.ByLevel[0].Level != "hard" || b.ByLevel[0].Matches != 60 || b.ByLevel[1].Matches != 40 {
		t.Errorf("levels %+v", b.ByLevel)
	}
	var list []string
	for _, n := range b.All.Nations {
		list = append(list, n.Nation+" "+n.Limit)
	}
	if want := []string{"japan broken", "france open", "venice open", "kongo broken"}; !slices.Equal(list, want) {
		t.Errorf("nations %v, want %v", list, want)
	}
	// Only the matches in which it played count.
	if n := b.All.Nations[0]; n.Matches != 80 || n.Wins != 60 || n.Rate.Value != 75 || n.Even != 25 || n.Place != 1.5 || n.Economy != 9 || n.Total != 27 {
		t.Errorf("japan %+v", n)
	}
	if n := b.All.Nations[1]; n.Even != 30 || n.Rate.Value != 20 {
		t.Errorf("france %+v", n)
	}
	broken := strings.Join(b.Broken, "\n")
	if open := strings.Join(b.Open, "\n"); len(b.Open) != 2 || !strings.Contains(open, "france wins 20%") || !strings.Contains(open, "venice wins 20%") {
		t.Errorf("open: %s", open)
	}
	if len(b.Broken) != 3 || !strings.Contains(broken, "japan wins 75%") || !strings.Contains(broken, "kongo wins 0%") || !strings.Contains(broken, "the path ") {
		t.Errorf("broken: %s", broken)
	}
}

// One path of three has more than 45% of a few matches by chance.
func TestFewMatchesBreakNoLimitOfAPath(t *testing.T) {
	t.Parallel()
	economy := matchOf(1, "hard", result{"japan", 9, 0, 0}, result{"france", 0, 0, 0})
	military := matchOf(2, "hard", result{"france", 0, 0, 9}, result{"japan", 0, 0, 0})
	for _, c := range []struct {
		economy, military int
		broken            bool
	}{{3, 3, false}, {10, 0, true}, {44, 46, false}, {55, 45, true}} {
		b := simulate.MeasureBalance(append(repeat(c.economy, economy), repeat(c.military, military)...))
		if got := slices.ContainsFunc(b.Broken, func(s string) bool { return strings.HasPrefix(s, "the path") }); got != c.broken {
			t.Errorf("%d and %d victories: %v", c.economy, c.military, b.Broken)
		}
	}
}

// A rate within the limit proves nothing as long as its interval goes beyond it.
func TestALimitOfAPathIsKeptOnlyIfItIsProven(t *testing.T) {
	t.Parallel()
	economy := matchOf(1, "hard", result{"japan", 9, 0, 0}, result{"france", 0, 0, 0})
	diplomacy := matchOf(2, "hard", result{"france", 0, 9, 0}, result{"japan", 0, 0, 0})
	military := matchOf(3, "hard", result{"france", 0, 0, 9}, result{"japan", 0, 0, 0})
	for _, c := range []struct {
		each [3]int
		want string
	}{{[3]int{4, 4, 4}, "open open open"}, {[3]int{50, 50, 50}, "kept kept kept"}, {[3]int{42, 40, 18}, "open open kept"}, {[3]int{0, 20, 0}, "kept broken kept"}} {
		b := simulate.MeasureBalance(slices.Concat(repeat(c.each[0], economy), repeat(c.each[1], diplomacy), repeat(c.each[2], military)))
		if got := b.All.Paths[0].Limit + " " + b.All.Paths[1].Limit + " " + b.All.Paths[2].Limit; got != c.want {
			t.Errorf("%v victories: %s, want %s", c.each, got, c.want)
		}
	}
}

// The spread is what is left of all distances from even, beside what as many matches give by chance.
func TestTheSpreadOfTheNations(t *testing.T) {
	t.Parallel()
	japan := matchOf(1, "hard", result{"japan", 9, 0, 0}, result{"france", 0, 0, 0})
	france := matchOf(2, "hard", result{"france", 9, 0, 0}, result{"japan", 0, 0, 0})
	for _, c := range []struct {
		japan, france int
		spread        float64
	}{{50, 50, 0}, {80, 20, 30}, {100, 0, 50}} {
		if g := simulate.MeasureBalance(append(repeat(c.japan, japan), repeat(c.france, france)...)).All; g.Spread != c.spread || g.Chance != 5 {
			t.Errorf("%d and %d victories: spread %v, by chance %v", c.japan, c.france, g.Spread, g.Chance)
		}
	}
	if g := simulate.MeasureBalance(nil).All; g.Spread != 0 || g.Chance != 0 {
		t.Errorf("without matches: %+v", g)
	}
}

func TestExpansionIsCompared(t *testing.T) {
	t.Parallel()
	play := func(total int64, gained int, uncontrolled string) simulate.Match {
		m := matchOf(1, "hard", result{"japan", 500, 0, 0}, result{"france", 400, 0, 0})
		m.Uncontrolled = []string{uncontrolled}
		at := slices.IndexFunc(m.Ranking, func(r trial.Rank) bool { return r.Nation == uncontrolled })
		m.Ranking[at].Total += total
		m.Seats[at].Growth = trial.Growth{Gained: gained, Dropped: 1, Days: []trial.Day{{Provinces: 4, Overextension: 50, Unrest: 10}, {Provinces: 6}}}
		m.Seats[1-at].Growth = trial.Growth{Gained: 1, Days: []trial.Day{{Provinces: 3}}}
		return m
	}
	e := simulate.CompareExpansion([]simulate.Match{play(-60, 3, "japan"), play(-20, 5, "france")})
	if e.Seeds != 1 || e.Score.Value != -40 || e.Rate.Value != 50 || len(e.Broken) != 0 {
		t.Errorf("expansion %+v", e)
	}
	u, m := e.Uncontrolled, e.Measured
	if u.Nations != 2 || u.Winners != 1 || u.Total != 410 || u.Gained != 4 || u.Dropped != 1 || len(u.Days) != 2 ||
		u.Days[0].Provinces != 4 || u.Days[0].Overextension != 50 || u.Days[0].Unrest != 10 ||
		m.Total != 450 || m.Gained != 1 || len(m.Days) != 1 {
		t.Errorf("sides %+v\n%+v", u, m)
	}
	if e := simulate.CompareExpansion([]simulate.Match{play(20, 1, "japan"), play(20, 1, "france")}); len(e.Broken) != 2 {
		t.Errorf("broken: %v", e.Broken)
	}
	reckless := []simulate.Match{play(-60, 3, "japan"), play(-20, 5, "france")}
	for i := range reckless {
		for j := range reckless[i].Seats {
			reckless[i].Seats[j].Growth.Days = []trial.Day{{Provinces: 4, Overextension: 25}}
		}
	}
	if e := simulate.CompareExpansion(reckless); len(e.Broken) != 1 || !strings.Contains(e.Broken[0], "below 25%") {
		t.Errorf("growth that is not measured: %v", e.Broken)
	}
	if e := simulate.CompareExpansion(nil); e.Seeds != 0 || len(e.Broken) != 2 {
		t.Errorf("without matches: %+v", e)
	}
}

func TestLevelsInTurn(t *testing.T) {
	t.Parallel()
	o := simulate.Options{
		Content: load(t), Seed: 7, Matches: 4, Days: 7, EndTick: 600, Parallel: 2, Mirrored: true, InTurn: []string{"easy", "hard"},
		Seats: []simulate.Seat{{Level: "medium"}, {Level: "medium", Uncontrolled: true}},
	}
	matches, err := simulate.Run(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	for i, level := range []string{"easy", "easy", "hard", "hard"} {
		m := matches[i]
		if m.Seats[0].Level != level || m.Seats[1].Level != level || len(m.Uncontrolled) != 1 || m.Uncontrolled[0] != m.Seats[1-i%2].Nation {
			t.Errorf("match %d: %v, seats %+v", i, m.Uncontrolled, m.Seats)
		}
		if g := m.Seats[0].Growth; len(g.Days) != 1 || g.Days[0].Provinces == 0 || g.Gained != 0 {
			t.Errorf("growth %+v", g)
		}
	}
	o.InTurn = []string{"divine"}
	if _, err := simulate.Run(t.Context(), o); err == nil {
		t.Error("it played an unknown level")
	}
}
