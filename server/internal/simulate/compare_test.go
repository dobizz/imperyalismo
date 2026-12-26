package simulate_test

import (
	"fmt"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/simulate"
)

// ranked is a match whose nations are ranked in the order of these levels, with 100 points less from place to place.
func ranked(levels ...string) simulate.Match {
	m := simulate.Match{Report: trial.Report{Winner: "1"}}
	for i, level := range levels {
		seat, nation := kernel.Seat(i+1), string(rune('1'+i)) //nolint:gosec // Few.
		m.Seats = append(m.Seats, trial.SeatReport{Seat: seat, Nation: nation, Level: level, Orders: trial.Orders{Given: 10 * (i + 1), Refused: i}})
		points := int64(1000 - 100*i)
		m.Ranking = append(m.Ranking, trial.Rank{
			Rank: i + 1, Seat: seat, Nation: nation, Level: level, Economy: points, Diplomacy: 10, Military: 5, Total: points + 15,
		})
	}
	return m
}

func TestCompare(t *testing.T) {
	t.Parallel()
	last := ranked("hard", "easy", "easy", "hard") // Both have place 2.5 on average.
	last.Losses = []trial.Loss{{Seat: 4, Nation: "4"}}
	c := simulate.Compare([]simulate.Match{
		ranked("hard", "hard", "easy", "easy"),
		ranked("easy", "hard", "hard", "easy", "hard", "easy"), // 3.33 against 3.67.
		ranked("easy", "hard"),
	}, "easy", "hard")
	if c.Matches != 3 || c.High.Wins != 2 || c.Low.Wins != 1 || c.High.Winners != 1 || c.Low.Winners != 2 || c.Rate != 66.67 {
		t.Errorf("three matches: %+v", c)
	}
	c = simulate.Compare([]simulate.Match{ranked("hard", "hard", "easy", "easy"), last}, "easy", "hard")
	want := "hard wins 1.5 winners 2 place 2 score 900 10 5 915 lost 1 orders 40 2"
	h := c.High
	if got := fmt.Sprint(h.Level, " wins ", h.Wins, " winners ", h.Winners, " place ", h.Place, " score ", h.Economy, h.Diplomacy, h.Military, h.Total,
		" lost ", h.Lost, " orders ", h.Orders, h.Refused); got != want {
		t.Errorf("%s, want %s", got, want)
	}
	if c.Low.Wins != 0.5 || c.Rate != 75 {
		t.Errorf("a tie: %+v", c)
	}
}

func TestCompareLeavesOutMatchesWithoutOneOfTheLevels(t *testing.T) {
	t.Parallel()
	c := simulate.Compare([]simulate.Match{ranked("easy", "medium"), ranked("medium", "easy")}, "easy", "hard")
	if c.Matches != 0 || c.Low.Place != 0 || c.Low.Orders != 0 || c.Low.Winners != 0 || c.Rate != 0 || c.Least != 0 || c.Most != 100 {
		t.Errorf("%+v", c)
	}
}

func TestTheIntervalOfTheRate(t *testing.T) {
	t.Parallel()
	list := make([]simulate.Match, 100)
	for i := range list {
		if list[i] = ranked("hard", "easy"); i >= 65 {
			list[i] = ranked("easy", "hard")
		}
	}
	if c := simulate.Compare(list, "easy", "hard"); c.Rate != 65 || c.Least != 55.25 || c.Most != 73.64 {
		t.Errorf("65 of 100: %v, from %v to %v", c.Rate, c.Least, c.Most)
	}
}

func TestMirroredMatches(t *testing.T) {
	t.Parallel()
	list, err := simulate.Run(t.Context(), simulate.Options{
		Content: load(t), Seed: 5, Matches: 4, Days: 7, EndTick: 10, Parallel: 2, Mirrored: true,
		Seats: []simulate.Seat{{Level: "easy"}, {Level: "hard"}, {Nation: "japan", Level: "easy"}, {Level: "insane"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range list {
		if m.Seed != uint64(5+i/2) || m.Mirrored != (i%2 == 1) { //nolint:gosec // Small.
			t.Errorf("match %d has the seed %d, mirrored %v", i, m.Seed, m.Mirrored)
		}
		levels := ""
		for at, s := range m.Seats {
			levels += s.Level + " "
			if s.Nation != list[i/2*2].Seats[at].Nation {
				t.Errorf("match %d: seat %d has another nation than in its pair", i, at+1)
			}
		}
		if want := []string{"easy hard easy insane ", "hard easy insane easy "}[i%2]; levels != want {
			t.Errorf("match %d has the levels %s, want %s", i, levels, want)
		}
	}
	if list[0].Seats[0].Nation == list[2].Seats[0].Nation && list[0].Seats[1].Nation == list[2].Seats[1].Nation {
		t.Error("two seeds drew the same nations")
	}
}
