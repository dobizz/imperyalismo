package state

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The bands of the scores are public on purpose, and follow from hidden armies and treasuries. The pairs of matches in
// noninterference_test.go end before any are shown. These tests go on for longer, without the ticks between the hours.

// twins returns two matches that are the same so far.
func twins(t *testing.T, seed uint64) *pair {
	t.Helper()
	p := newPair(t, eventContent(t, "embargo", withMinors), seed)
	p.placeOther()
	p.uniteOther()
	return p
}

// atHour takes the sample of an hour and brings what the player sees up to date.
func atHour(t *testing.T, s *side, n kernel.Tick) {
	t.Helper()
	if err := runScores(s.State(), n*hour, nil); err != nil {
		t.Fatal(err)
	}
	s.vision.Vision().Update(n * hour)
}

// enriches gives a rival money and units in the second match, where the player cannot see it.
func (p *pair) enriches(rival world.NationID, ducats int64, units int) {
	p.t.Helper()
	give(p.t, p.other.Match, rival, economy.Money, kernel.Quantity(ducats)*kernel.One)
	addUnits(p.t, p.other.Match, rival, "pikemen", p.far[0], units)
}

func (p *pair) viewsNow() (plain, other *pb.ViewSnapshot) {
	p.t.Helper()
	var ok [2]bool
	plain, ok[0] = p.plain.View(p.seat)
	other, ok[1] = p.other.View(p.seat)
	if ok != [2]bool{true, true} {
		p.t.Fatal("the player sees nothing")
	}
	return plain, other
}

// A hidden army or treasury shows nowhere for six hours. After that it shows in the bands of that time and nowhere else.
func TestScoresShowOnlyOldBands(t *testing.T) {
	t.Parallel()
	const change, delay = 3, 6
	for seed := range uint64(4) {
		p := twins(t, seed)
		for n := kernel.Tick(1); n <= change+delay+1; n++ {
			if n == change {
				p.enriches(p.rivals[0], 1_000_000, 200) // Now it leads, so the bands of all others fall.
			}
			atHour(t, p.plain, n)
			atHour(t, p.other, n)
			plain, other := p.viewsNow()
			if shown := plain.GetScoreboard(); (shown != nil) != (n > delay) || shown != nil && shown.GetTick() != uint32((n-delay)*hour) { //nolint:gosec // Few hours.
				t.Fatalf("hour %d shows %v", n, shown)
			}
			if n < change+delay {
				if !proto.Equal(plain, other) {
					t.Fatalf("seed %d: the views differ in hour %d", seed, n)
				}
				continue
			}
			if proto.Equal(plain.GetScoreboard(), other.GetScoreboard()) {
				t.Errorf("seed %d: nothing shows in hour %d, so this proves nothing", seed, n)
			}
			plain.Scoreboard, other.Scoreboard = nil, nil // What is public.
			if !proto.Equal(plain, other) {
				t.Errorf("seed %d: more than the bands differs in hour %d", seed, n)
			}
		}
	}
}

// joins lets a minor nation that the player does not know join a rival in the second match. It reports whether there is
// one.
func (p *pair) joins(tick kernel.Tick, rival world.NationID) bool {
	p.t.Helper()
	s := p.other.State()
	for n := range s.World.Minors() {
		if s.Courts.Met(p.player, n.ID) || p.plain.State().Courts.Met(p.player, n.ID) {
			continue
		}
		if err := s.join(tick, n.ID, rival); err != nil {
			p.t.Fatal(err)
		}
		return true
	}
	return false
}

// That a minor nation joined a rival counts for the score of the rival at once, but shows only in the bands and six hours
// later. The player gets no name and no number.
func TestJoinedMinorNationShowsOnlyInOldBands(t *testing.T) {
	t.Parallel()
	const change, delay = 3, 6
	compared := 0
	for seed := range uint64(6) {
		p := twins(t, seed)
		for n := kernel.Tick(1); n <= change+delay; n++ {
			if n == change && !p.joins(n*hour, p.rivals[0]) {
				break // The player knows them all.
			}
			atHour(t, p.plain, n)
			atHour(t, p.other, n)
			plain, other := p.viewsNow()
			if n < change+delay {
				if !proto.Equal(plain, other) {
					t.Fatalf("seed %d: the views differ in hour %d", seed, n)
				}
				continue
			}
			if !proto.Equal(plain.GetScoreboard(), other.GetScoreboard()) {
				compared++
			}
			plain.Scoreboard, other.Scoreboard = nil, nil // What is public.
			if !proto.Equal(plain, other) {
				t.Errorf("seed %d: more than the bands differs in hour %d", seed, n)
			}
		}
	}
	if compared == 0 {
		t.Error("the bands never differ, so this proves nothing")
	}
}

// The same for all the hidden changes of the other tests, which are there from the start.
func TestScoresShowNothingElseThatIsHidden(t *testing.T) {
	t.Parallel()
	set := eventContent(t, "embargo", quickMarches, quickSurveys, quickSpies, quickFleets, withMinors)
	differed := 0
	for seed := range uint64(12) {
		p := newPair(t, set, seed)
		p.change()
		for n := kernel.Tick(1); n <= 8; n++ {
			atHour(t, p.plain, n)
			atHour(t, p.other, n)
			plain, other := p.viewsNow()
			if n > 6 {
				if !proto.Equal(plain.GetScoreboard(), other.GetScoreboard()) {
					differed++
				}
				plain.Scoreboard, other.Scoreboard = nil, nil // What is public.
			}
			if !proto.Equal(plain, other) {
				t.Fatalf("seed %d: the views differ in hour %d", seed, n)
			}
		}
	}
	if differed == 0 {
		t.Error("the bands never differ, so this proves nothing")
	}
}

// A change that moves no nation to another band never shows, not even to the nation that it is about.
func TestScoresHideWhatStaysInABand(t *testing.T) {
	t.Parallel()
	compared := 0
	for seed := range uint64(6) {
		p := twins(t, seed)
		for _, s := range []*side{p.plain, p.other} {
			addUnits(t, s.Match, p.rivals[0], "pikemen", p.far[0], 20)
			addUnits(t, s.Match, p.player, "pikemen", townOf(t, s.Match, p.player), 9)
		}
		p.enriches(p.rivals[0], 3, 1)
		if slices.Equal(scoresOf(t, p.plain.Match), scoresOf(t, p.other.Match)) {
			t.Fatal("the scores are the same, so this proves nothing")
		}
		for n := kernel.Tick(1); n <= 8; n++ {
			atHour(t, p.plain, n)
			atHour(t, p.other, n)
		}
		a, _ := p.plain.State().Board.Shown(8 * hour)
		b, _ := p.other.State().Board.Shown(8 * hour)
		if !slices.Equal(a.Nations, b.Nations) {
			continue // Some nation was just at a limit.
		}
		compared++
		if plain, other := p.viewsNow(); !proto.Equal(plain, other) {
			t.Errorf("seed %d: the views differ", seed)
		}
	}
	if compared < 3 {
		t.Errorf("only %d pairs stayed in their bands", compared)
	}
}

// Everybody gets the same, so nobody learns more of its own score than a rival does.
func TestScoresAreTheSameForAll(t *testing.T) {
	t.Parallel()
	p := twins(t, 1)
	p.enriches(p.rivals[0], 1000, 5)
	for n := kernel.Tick(1); n <= 7; n++ {
		atHour(t, p.other, n)
	}
	want := scoreboardOf(t, p.other.Match, p.seat)
	if len(want.GetNations()) != len(p.keys) {
		t.Fatalf("%d of %d nations", len(want.GetNations()), len(p.keys))
	}
	names := slices.Sorted(maps.Values(p.keys))
	for i, b := range want.GetNations() { // The order says nothing of who is better within a band.
		if b.GetNation() != names[i] {
			t.Errorf("%s in place %d", b.GetNation(), i)
		}
	}
	for nation, seat := range p.seats {
		if got := scoreboardOf(t, p.other.Match, seat); !proto.Equal(got, want) {
			t.Errorf("%s sees %v", p.keys[nation], got)
		}
	}
}

// The exact totals of the days are for the time after the match. While it runs, no view and no journal has them, not even
// long after the day.
func TestDailyTotalsStaySecret(t *testing.T) {
	t.Parallel()
	const day = victory.Day / hour
	p := twins(t, 3)
	for n := kernel.Tick(1); n <= day+8; n++ {
		if n == day {
			p.enriches(p.rivals[0], 1_000_000, 200)
		}
		atHour(t, p.plain, n)
		atHour(t, p.other, n)
		plain, other := p.viewsNow()
		if n < day+6 && !proto.Equal(plain, other) {
			t.Fatalf("the views differ in hour %d", n)
		}
		plain.Scoreboard, other.Scoreboard = nil, nil // It has words only.
		if !proto.Equal(plain, other) {
			t.Errorf("more than the words differs in hour %d", n)
		}
		a, _ := p.plain.Journal(p.seat)
		b, _ := p.other.Journal(p.seat)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("the journals differ in hour %d", n)
		}
	}
	a, b := p.plain.State().Archive.Days(), p.other.State().Archive.Days()
	if len(a) != 1 || len(b) != 1 || slices.Equal(a[0].Nations, b[0].Nations) {
		t.Errorf("the totals are %+v and %+v, so this proves nothing", a, b)
	}
}
