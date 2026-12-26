package state

import (
	"reflect"
	"regexp"
	"slices"
	"testing"
	"testing/fstest"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// These tests have seasons of a day, and leave out the ticks between the hours.

const hoursOfDay = victory.Day / hour

// quickSeasons makes a season last a day.
func quickSeasons(files fstest.MapFS) {
	file := files["balance/score.yaml"]
	file.Data = regexp.MustCompile(`(key: score_season_days .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}1"))
}

// seasonMatch returns a match of four nations with quick seasons.
func seasonMatch(t *testing.T) (*Match, Config) {
	t.Helper()
	config := fullMatch()
	config.Content = eventContent(t, "war_declared", quickSeasons)
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france", 3: "venice", 4: "denmark"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	return m, config
}

func scoreHours(t *testing.T, m *Match, from, to kernel.Tick) {
	t.Helper()
	for n := from; n <= to; n++ {
		if err := runScores(m.State(), n*hour, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// The places are those of the scores in the last tick of the season, whatever comes after it, also if a server stops while
// they wait. A nation that loses meanwhile is left out.
func TestSeasonOfAMatch(t *testing.T) {
	t.Parallel()
	m, config := seasonMatch(t)
	addUnits(t, m, nationAt(t, m, 3), "pikemen", townOf(t, m, nationAt(t, m, 3)), 3)
	scoreHours(t, m, 1, hoursOfDay)
	var want []*pb.SeasonPlace
	for i, x := range scoresOf(t, m) {
		if x.Nation != nationAt(t, m, 4) {
			nation, _ := m.State().World.Nation(x.Nation)
			want = append(want, &pb.SeasonPlace{Place: uint32(i + 1), Nation: nation.Key}) //nolint:gosec // At most 4.
		}
	}
	m = mustRestoreWith(t, m, config)
	addUnits(t, m, nationAt(t, m, 1), "pikemen", townOf(t, m, nationAt(t, m, 1)), 50)
	must(t, m, 4, resignCommand())
	scoreHours(t, m, hoursOfDay+1, hoursOfDay+6)
	m.vision.Vision().Update((hoursOfDay+6)*hour - 1)
	if got := scoreboardOf(t, m, 1).GetSeasons(); len(got) != 0 {
		t.Fatalf("too early: %v", got)
	}
	m.vision.Vision().Update((hoursOfDay + 6) * hour)
	for seat := kernel.Seat(1); seat <= 3; seat++ {
		got := scoreboardOf(t, m, seat).GetSeasons()
		if len(got) != 1 || !proto.Equal(got[0], &pb.Season{Number: 1, Tick: uint32(victory.Day), Places: want}) { //nolint:gosec // A day.
			t.Errorf("seat %d sees %v, want %v", seat, got, want)
		}
	}
}

func TestTimedMatchHasNoSeasons(t *testing.T) {
	t.Parallel()
	m, _ := seasonMatch(t)
	m = until(t, m, 7*victory.Day)
	scoreHours(t, m, 1, hoursOfDay+6)
	if got := m.State().Board.Seasons((hoursOfDay + 6) * hour); len(got) != 0 {
		t.Errorf("seasons %+v", got)
	}
}

// What was hidden when a season ended shows nowhere for six hours, not even that there is a ranking. Then it shows in the
// places and the bands, and nowhere else.
func TestSeasonsShowNothingEarly(t *testing.T) {
	t.Parallel()
	const last = hoursOfDay + 6
	differed := 0
	for seed := range uint64(4) {
		p := newPair(t, eventContent(t, "embargo", withMinors, quickSeasons), seed)
		p.placeOther()
		p.uniteOther()
		for n := kernel.Tick(1); n <= last+1; n++ {
			if n == hoursOfDay {
				p.enriches(p.rivals[0], 1_000_000, 200)
			}
			atHour(t, p.plain, n)
			atHour(t, p.other, n)
			plain, other := p.viewsNow()
			if n < last {
				if !proto.Equal(plain, other) || len(plain.GetScoreboard().GetSeasons()) != 0 {
					t.Fatalf("seed %d: the views differ or have a season in hour %d", seed, n)
				}
				continue
			}
			a, b := plain.GetScoreboard().GetSeasons(), other.GetScoreboard().GetSeasons()
			if len(a) != 1 || len(b) != 1 {
				t.Fatalf("hour %d shows the seasons %v and %v", n, a, b)
			}
			if !proto.Equal(a[0], b[0]) {
				differed++
			}
			for _, season := range []*pb.Season{a[0], b[0]} { // Places say the order and no more.
				for i, x := range season.GetPlaces() {
					if x.GetPlace() != uint32(i+1) { //nolint:gosec // At most 16.
						t.Errorf("place %d in the row %d", x.GetPlace(), i+1)
					}
				}
			}
			plain.Scoreboard, other.Scoreboard = nil, nil // What is public.
			if !proto.Equal(plain, other) {
				t.Errorf("seed %d: more than the scoreboard differs in hour %d", seed, n)
			}
			x, _ := p.plain.Journal(p.seat)
			y, _ := p.other.Journal(p.seat)
			if !reflect.DeepEqual(x, y) {
				t.Errorf("seed %d: the journals differ in hour %d", seed, n)
			}
		}
	}
	if differed == 0 {
		t.Error("the places never differ, so this proves nothing")
	}
}

// A change that leaves the order and the bands as they are never shows.
func TestSeasonsHideTheDistance(t *testing.T) {
	t.Parallel()
	board := func(points int64) *victory.Board {
		m, _ := seasonMatch(t)
		b := victory.NewBoard(m.State().Board.Rules())
		b.EndSeason(victory.Day, []victory.Score{{Nation: 1, Economy: points}, {Nation: 2, Economy: 100}})
		return b
	}
	if a, b := board(101), board(1000); !reflect.DeepEqual(encoded(t, seasonsOf{a}), encoded(t, seasonsOf{b})) {
		t.Error("the state of a season tells how far apart the nations are")
	}
}

// seasonsOf codes the seasons of a board.
type seasonsOf struct{ board *victory.Board }

func (x seasonsOf) State(c *kernel.Coder) { x.board.StateSeasons(c) }

// A match of version 18 had no seasons. It ranks the nations when the next one ends.
func TestReadsVersion18(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	steps(t, m, 300)
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn19(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(18, old, s); err != nil {
		t.Fatal(err)
	}
	const season = 30 * victory.Day
	if string(encoded(t, s)) != string(data) || len(s.Board.Seasons(100*season)) != 0 {
		t.Error("the state differs")
	}
	if _, err := kernel.DecodeState(old, blank(playersOnly())); err == nil {
		t.Error("read as the newest version")
	}
	s.Board.EndSeason(season, scoresOf(t, m))
	again := blank(playersOnly())
	if _, err := kernel.DecodeState(encoded(t, s), again); err != nil || len(again.Board.Seasons(season+6*hour)) != 1 {
		t.Errorf("a season is lost: %v", err)
	}
	s.Board.EndSeason(2*season, []victory.Score{{Nation: world.NationID(60)}})
	if _, err := kernel.DecodeState(encoded(t, s), blank(playersOnly())); err == nil {
		t.Error("read a place of a nation that is not there")
	}
}
