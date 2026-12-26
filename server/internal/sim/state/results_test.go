package state

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// until makes a match end at a tick.
func until(t *testing.T, m *Match, end kernel.Tick) *Match {
	t.Helper()
	if err := m.EndAt(end); err != nil {
		t.Fatal(err)
	}
	return m
}

func resultsOf(t *testing.T, m *Match) victory.Results {
	t.Helper()
	r, err := m.Results()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// wantEnd checks the end of a match, and that it and the results stay the same after a restart and whatever comes later.
func wantEnd(t *testing.T, m *Match, want victory.End, ranks ...int) {
	t.Helper()
	end, over := m.Over()
	if !over || end != want {
		t.Fatalf("end %+v, %t, want %+v", end, over, want)
	}
	r := resultsOf(t, m)
	var got []int
	for _, x := range r.Ranking {
		got = append(got, int(x.Seat), x.Rank)
	}
	if !slices.Equal(got, ranks) {
		t.Errorf("seats and ranks %v, want %v", got, ranks)
	}
	again := until(t, reload(t, m), 1)
	if !reflect.DeepEqual(resultsOf(t, again), r) {
		t.Error("the results differ after a restart")
	}
	refused(t, again, end.Winner+1, recruitSpyCommand(), kernel.InvalidTarget) // This also runs some ticks.
	if later, _ := again.Over(); later != want {
		t.Errorf("end %+v some ticks later", later)
	}
}

// A timed match ends with its last tick and not one before, and commands of that tick still count.
func TestMatchEndsAtItsLastTick(t *testing.T) {
	t.Parallel()
	m := until(t, newDuel(t), 50)
	give(t, m, nationAt(t, m, 3), economy.Money, 50_000_000)
	steps(t, m, 48)
	submit(t, m, 1, recruitSpyCommand()) // In tick 50.
	steps(t, m, 49)
	if end, over := m.Over(); over {
		t.Fatalf("over a tick too early: %+v", end)
	}
	if _, ok := m.View(1); !ok {
		t.Error("no view in the tick before the last")
	}
	submit(t, m, 2, recruitSpyCommand()) // Would run in tick 51.
	steps(t, m, 50)
	if o := m.Outcomes(); len(o) != 1 || o[0].Result != kernel.Accepted {
		t.Errorf("the command of the last tick gave %+v", o)
	}
	scores := scoresOf(t, m)
	if scores[0].Nation != nationAt(t, m, 3) || scores[0].Total() <= scores[1].Total() {
		t.Fatalf("scores %+v", scores)
	}
	second, third := m.State().seatOf(scores[1].Nation), m.State().seatOf(scores[2].Nation)
	wantEnd(t, m, victory.End{Tick: 50, Winner: 3, Nation: "venice", TimeUp: true}, 3, 1, int(second), 2, int(third), 3)
	if r := resultsOf(t, m).Ranking[0]; r.Economy != scores[0].Economy || r.Diplomacy != scores[0].Diplomacy || r.Military != scores[0].Military {
		t.Errorf("the winner has %+v, want %+v", r, scores[0])
	}
	steps(t, m, 51)
	if o := m.Outcomes(); len(o) != 1 || o[0].Result != kernel.InvalidTarget {
		t.Errorf("the command after the last tick gave %+v", o)
	}
}

func TestEndAndEliminationsTogether(t *testing.T) {
	t.Parallel()
	const end = 40
	for name, x := range map[string]struct {
		before func(*testing.T, *Match) // At the start.
		last   func(*testing.T, *Match) // Before the last tick, for which commands are on their way.
		want   victory.End
		ranks  []int
	}{
		"one loses in the last tick": {
			nil, func(t *testing.T, m *Match) { t.Helper(); lose(t, m, 3, 0) },
			victory.End{Tick: end, Winner: 1, Nation: "england", TimeUp: true},
			[]int{1, 1, 2, 2, 3, 3},
		},
		"one is left in the last tick": { // It wins as the last one, whatever its score.
			nil, func(t *testing.T, m *Match) { t.Helper(); lose(t, m, 3, 0); lose(t, m, 1, 0) },
			victory.End{Tick: end, Winner: 2, Nation: "france"},
			[]int{2, 1, 1, 2, 3, 2},
		},
		"all lose in the last tick": {
			nil, func(t *testing.T, m *Match) { t.Helper(); lose(t, m, 3, 0); lose(t, m, 1, 0); lose(t, m, 2, 0) },
			victory.End{Tick: end, Winner: 1, Nation: "england"},
			[]int{1, 1, 2, 2, 3, 2},
		},
		"one lost long ago": {
			func(t *testing.T, m *Match) { t.Helper(); must(t, m, 2, resignCommand()) },
			func(*testing.T, *Match) {},
			victory.End{Tick: end, Winner: 1, Nation: "england", TimeUp: true},
			[]int{1, 1, 3, 2, 2, 3},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := until(t, newDuel(t), end)
			for seat, ducats := range map[kernel.Seat]kernel.Quantity{1: 900_000_000, 2: 400_000_000} {
				give(t, m, nationAt(t, m, seat), economy.Money, ducats)
			}
			if x.before != nil {
				x.before(t, m)
			}
			steps(t, m, end-1)
			if _, over := m.Over(); over {
				t.Fatal("over too early")
			}
			x.last(t, m)
			steps(t, m, end)
			wantEnd(t, m, x.want, x.ranks...)
			for _, r := range resultsOf(t, m).Ranking {
				if _, lost := m.Fall(r.Seat); lost && r.Economy+r.Diplomacy+r.Military != 0 {
					t.Errorf("a loser has points: %+v", r)
				}
			}
		})
	}
}

// A nation that was alone from the start is not a winner, but its match is over at its time all the same.
func TestSingleNationRunsOutOfTime(t *testing.T) {
	t.Parallel()
	config := fullMatch()
	config.Content, config.Seats, config.EndTick = playersOnly(), map[kernel.Seat]string{4: "england"}, 9
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	steps(t, m, 9)
	wantEnd(t, m, victory.End{Tick: 9, TimeUp: true}, 4, 1)
}

func TestInfiniteMatchHasNoLastTick(t *testing.T) {
	t.Parallel()
	m := duel(t)
	steps(t, m, 700)
	if _, over := m.Over(); over {
		t.Error("over")
	}
	config := fullMatch()
	config.EndTick = -1
	if _, err := New(config); !errors.Is(err, ErrEndTick) {
		t.Errorf("New() = %v", err)
	}
	if err := m.EndAt(-1); !errors.Is(err, ErrEndTick) {
		t.Errorf("EndAt() = %v", err)
	}
}

// A match that a server let run past its last tick, before matches ended, is over with the next one.
func TestMatchPastItsEnd(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	steps(t, m, 60)
	m = until(t, reload(t, m), 50)
	if _, over := m.Over(); over {
		t.Fatal("over before the next tick")
	}
	steps(t, m, 61)
	if end, over := m.Over(); !over || end.Tick != 61 || !end.TimeUp || end.Winner == 0 {
		t.Errorf("end %+v, %t", end, over)
	}
}

// Going on from an old snapshot leads to the same end and results as playing straight through.
func TestReplayAcrossTheEnd(t *testing.T) {
	t.Parallel()
	const end = 330
	m := until(t, newDuel(t), end)
	steps(t, m, 295)
	submit(t, m, 1, recruitSpyCommand())
	steps(t, m, end-2)
	submit(t, m, 2, resignCommand())
	old := until(t, reload(t, m), end)
	for _, x := range []*Match{m, old} {
		steps(t, x, end)
	}
	if hash(t, m) != hash(t, old) || !reflect.DeepEqual(resultsOf(t, m), resultsOf(t, old)) {
		t.Error("the replay ended differently")
	}
	if lostBy(m, 2) != victory.Resigned {
		t.Error("the resignation of the last tick does not count")
	}
}

// A match of version 17 had no archive. It keeps one from then on.
func TestReadsVersion17(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	steps(t, m, 300)
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn18(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(17, old, s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) || len(s.Archive.Days())+len(s.Archive.Adopted()) != 0 {
		t.Error("the state differs")
	}
	if _, err := kernel.DecodeState(old, blank(playersOnly())); err == nil {
		t.Error("read as the newest version")
	}
	m.State().Archive.Note(1, scoresOf(t, m)) // Not the end of a day.
	if _, err := kernel.DecodeState(encoded(t, m.State()), blank(playersOnly())); err == nil {
		t.Error("read totals from within a day")
	}
}

// The timeline has the totals of each day, and what everybody knew at once.
func TestTimeline(t *testing.T) {
	t.Parallel()
	m := convention(t)
	adopt(t, m, resolutionOn(condemns, "france", ""))
	if err := m.State().Annals.Record(diplomacy.Annexed{Nation: nationAt(t, m, austrian), By: nationAt(t, m, english), Tick: 5}); err != nil {
		t.Fatal(err)
	}
	for tick := hour; tick <= 2*victory.Day; tick += hour {
		if err := runScores(m.State(), tick, nil); err != nil {
			t.Fatal(err)
		}
	}
	m.State().Archive.Adopt(decideTick+1, diplomacy.Resolution{
		Kind: diplomacy.ClaimResolution, Proposer: nationAt(t, m, danish), Target: nationAt(t, m, french), Province: 1,
	})
	province, _ := m.State().World.Province(world.ProvinceID(1))
	r := resultsOf(t, m)
	if want := []victory.Event{
		{Tick: 5, Kind: victory.Annexation, Seat: austrian, Other: english},
		{Tick: decideTick, Kind: victory.Condemnation, Seat: english, Other: french},
		{Tick: decideTick + 1, Kind: victory.Claim, Seat: danish, Other: french, Province: province.Key},
	}; !slices.Equal(r.Events, want) {
		t.Errorf("events %+v, want %+v", r.Events, want)
	}
	if len(r.Days) != 12 || r.Days[0].Tick != victory.Day || r.Days[6].Tick != 2*victory.Day {
		t.Fatalf("days %+v", r.Days)
	}
	for _, x := range scoresOf(t, m) {
		if want := (victory.DayTotal{Tick: victory.Day, Seat: m.State().seatOf(x.Nation), Total: x.Total()}); !slices.Contains(r.Days, want) {
			t.Errorf("no %+v among %+v", want, r.Days)
		}
	}
}

// If the last tick is the end of a day, that day is in the timeline too.
func TestLastDayIsNoted(t *testing.T) {
	t.Parallel()
	m := until(t, newDuel(t), victory.Day)
	if err := runEnd(m.State(), victory.Day, nil); err != nil {
		t.Fatal(err)
	}
	if err := runScores(m.State(), victory.Day, nil); err != nil {
		t.Fatal(err)
	}
	if end, over := m.Over(); !over || end.Tick != victory.Day || len(m.State().Archive.Days()) != 1 {
		t.Errorf("end %+v, %t with %d days", end, over, len(m.State().Archive.Days()))
	}
}
