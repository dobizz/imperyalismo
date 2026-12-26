package driver

import (
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// dueAt returns the ticks at which a seat decides, looking at every step-th tick.
func dueAt(t *testing.T, level string, seat kernel.Seat, from, to, step kernel.Tick) []kernel.Tick {
	t.Helper()
	set, err := loadContent()
	if err != nil {
		t.Fatal(err)
	}
	turns, err := NewTurns(set, level, seat)
	if err != nil {
		t.Fatal(err)
	}
	var due []kernel.Tick
	for tick := from; tick <= to; tick += step {
		if turns.Due(tick) {
			due = append(due, tick)
		}
	}
	return due
}

func TestTurns(t *testing.T) {
	for name, tt := range map[string]struct {
		level          string
		seat           kernel.Seat
		from, to, step kernel.Tick
		want           []kernel.Tick
	}{
		"insane":               {"insane", 1, 0, 16, 1, []kernel.Tick{5, 10, 15}},
		"insane, seat 3":       {"insane", 3, 0, 16, 1, []kernel.Tick{2, 7, 12}},
		"insane, seat 6":       {"insane", 6, 0, 11, 1, []kernel.Tick{5, 10}},
		"hard":                 {"hard", 2, 0, 60, 1, []kernel.Tick{1, 26, 51}},
		"medium":               {"medium", 9, 0, 260, 1, []kernel.Tick{50, 150, 250}},
		"easy":                 {"easy", 16, 0, 900, 1, []kernel.Tick{281, 581, 881}},
		"unknown is medium":    {"", 1, 0, 250, 1, []kernel.Tick{100, 200}},
		"recovered match":      {"medium", 1, 1234, 1400, 1, []kernel.Tick{1300, 1400}},
		"ticks caught up":      {"insane", 1, 0, 21, 3, []kernel.Tick{6, 12, 15, 21}},
		"first look on a turn": {"insane", 1, 5, 11, 1, []kernel.Tick{10}},
	} {
		if got := dueAt(t, tt.level, tt.seat, tt.from, tt.to, tt.step); !slices.Equal(got, tt.want) {
			t.Errorf("%s: decides at %v, want %v", name, got, tt.want)
		}
	}
}

func TestTheSeatsOfAMatchAreSpreadOverTheInterval(t *testing.T) {
	set, err := loadContent()
	if err != nil {
		t.Fatal(err)
	}
	for _, level := range bots.Levels {
		how, err := bots.LevelOf(set, level)
		if err != nil {
			t.Fatal(err)
		}
		interval := kernel.Tick(how.Interval)
		most := map[kernel.Tick]int{}
		for seat := kernel.Seat(1); seat <= kernel.MaxSeats; seat++ {
			most[dueAt(t, level, seat, 0, interval, 1)[0]]++
		}
		for tick, n := range most {
			if allowed := (kernel.MaxSeats + int(interval) - 1) / int(interval); n > allowed {
				t.Errorf("%s: %d bots decide at tick %d, want at most %d", level, n, tick, allowed)
			}
		}
	}
}

func TestNoTurnsWithoutTheNumbers(t *testing.T) {
	if _, err := NewTurns(&content.Set{}, "easy", 1); !errors.Is(err, bots.ErrLevels) {
		t.Errorf("error %v", err)
	}
}
