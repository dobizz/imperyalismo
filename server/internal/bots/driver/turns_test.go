package driver

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// dueAt returns the ticks at which a seat decides, looking at every step-th tick.
func dueAt(level string, seat kernel.Seat, from, to, step kernel.Tick) []kernel.Tick {
	turns := NewTurns(level, seat)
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
		if got := dueAt(tt.level, tt.seat, tt.from, tt.to, tt.step); !slices.Equal(got, tt.want) {
			t.Errorf("%s: decides at %v, want %v", name, got, tt.want)
		}
	}
}

func TestTheSeatsOfAMatchAreSpreadOverTheInterval(t *testing.T) {
	for level, interval := range intervals {
		most := map[kernel.Tick]int{}
		for seat := kernel.Seat(1); seat <= kernel.MaxSeats; seat++ {
			most[dueAt(level, seat, 0, interval, 1)[0]]++
		}
		for tick, n := range most {
			if allowed := (kernel.MaxSeats + int(interval) - 1) / int(interval); n > allowed {
				t.Errorf("%s: %d bots decide at tick %d, want at most %d", level, n, tick, allowed)
			}
		}
	}
}

func TestLevelsAreTheOnesWithAnInterval(t *testing.T) {
	last := kernel.Tick(1 << 30)
	for _, level := range Levels {
		if intervals[level] == 0 || intervals[level] >= last {
			t.Errorf("%s decides every %d ticks, the level before it every %d", level, intervals[level], last)
		}
		last = intervals[level]
	}
	if len(Levels) != len(intervals) {
		t.Errorf("%d levels and %d intervals", len(Levels), len(intervals))
	}
}
