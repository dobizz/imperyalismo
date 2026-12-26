package vision

import (
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// fakeScoreboard shows each sample from its own tick on.
type fakeScoreboard struct {
	samples []victory.Sample
	seasons []victory.Season
}

func (f fakeScoreboard) Seasons(tick kernel.Tick) (shown []victory.Season) {
	for _, s := range f.seasons {
		if s.Tick <= tick {
			shown = append(shown, s)
		}
	}
	return shown
}

func (f fakeScoreboard) Shown(tick kernel.Tick) (shown victory.Sample, ok bool) {
	for _, s := range f.samples {
		if s.Tick <= tick {
			shown, ok = s, true
		}
	}
	return shown, ok
}

// fakeFalls are the nations that have lost.
type fakeFalls struct{ list []victory.Fall }

func (f *fakeFalls) Falls() []victory.Fall { return f.list }
func (f *fakeFalls) Len() int              { return len(f.list) }

// Everybody sees the same bands, by nation, in snapshots and in deltas, and nothing of a nation that has lost.
func TestScoreboardInViews(t *testing.T) {
	t.Parallel()
	v := start(worldtest.New(), ranges(1))
	falls := &fakeFalls{}
	v.books.Eliminations = falls
	v.books.Scoreboard = fakeScoreboard{samples: []victory.Sample{
		{Tick: 3, Nations: []victory.Bands{
			{Nation: 1, Economy: victory.Trailing, Diplomacy: victory.Weak, Military: victory.Average},
			{Nation: 2, Economy: victory.Strong, Diplomacy: victory.Leading, Military: victory.Leading},
			{Nation: 3, Economy: victory.Weak, Diplomacy: victory.Weak, Military: victory.Weak},
		}},
		{Tick: 5, Nations: []victory.Bands{
			{Nation: 1, Economy: victory.Weak, Diplomacy: victory.Weak, Military: victory.Average},
			{Nation: 2, Economy: victory.Strong, Diplomacy: victory.Leading, Military: victory.Leading},
		}},
	}}
	clients := map[world.NationID]*connection{1: connect(t, v, 1), 2: connect(t, v, 2), 3: connect(t, v, 3)}
	const (
		trailing = pb.ScoreBand_SCORE_BAND_TRAILING
		weak     = pb.ScoreBand_SCORE_BAND_WEAK
		average  = pb.ScoreBand_SCORE_BAND_AVERAGE
		strong   = pb.ScoreBand_SCORE_BAND_STRONG
		leading  = pb.ScoreBand_SCORE_BAND_LEADING
	)
	b := &pb.NationBands{Nation: "nation_b", Economy: strong, Diplomacy: leading, Military: leading}
	first := &pb.Scoreboard{Tick: 3, Nations: []*pb.NationBands{
		{Nation: "nation_a", Economy: trailing, Diplomacy: weak, Military: average},
		b,
		{Nation: "nation_c", Economy: weak, Diplomacy: weak, Military: weak},
	}}
	without := &pb.Scoreboard{Tick: 3, Nations: first.GetNations()[:2]}
	second := &pb.Scoreboard{Tick: 5, Nations: []*pb.NationBands{
		{Nation: "nation_a", Economy: weak, Diplomacy: weak, Military: average}, b,
	}}
	for i, want := range []*pb.Scoreboard{nil, nil, first, without, second, second} {
		tick := kernel.Tick(i + 1)
		if tick == 4 {
			falls.list = append(falls.list, victory.Fall{Nation: 3, Tick: tick})
		}
		v.Update(tick)
		for n, c := range clients {
			c.receive(t) // It refuses a delta that says what the client knows.
			if now := snapshot(t, v, n).GetScoreboard(); !proto.Equal(now, want) || !proto.Equal(c.scoreboard, want) {
				t.Errorf("tick %d: nation %d has %v and in a snapshot %v, want %v", tick, n, c.scoreboard, now, want)
			}
		}
	}
}

// Everybody sees the places of the seasons. A nation that has lost leaves its place empty, and the others keep theirs.
func TestSeasonsInViews(t *testing.T) {
	t.Parallel()
	v := start(worldtest.New(), ranges(1))
	falls := &fakeFalls{}
	v.books.Eliminations = falls
	v.books.Scoreboard = fakeScoreboard{
		samples: []victory.Sample{{Tick: 2}, {Tick: 3}, {Tick: 5}},
		seasons: []victory.Season{
			{Tick: 3, Number: 1, Order: []world.NationID{2, 3, 1}}, {Tick: 5, Number: 2, Order: []world.NationID{1, 2}},
		},
	}
	clients := map[world.NationID]*connection{1: connect(t, v, 1), 2: connect(t, v, 2)}
	place := func(n uint32, nation string) *pb.SeasonPlace { return &pb.SeasonPlace{Place: n, Nation: nation} }
	first := &pb.Season{Number: 1, Tick: 3, Places: []*pb.SeasonPlace{place(1, "nation_b"), place(2, "nation_c"), place(3, "nation_a")}}
	without := &pb.Season{Number: 1, Tick: 3, Places: []*pb.SeasonPlace{place(1, "nation_b"), place(3, "nation_a")}}
	second := &pb.Season{Number: 2, Tick: 5, Places: []*pb.SeasonPlace{place(1, "nation_a"), place(2, "nation_b")}}
	for i, want := range []*pb.Scoreboard{
		nil,
		{Tick: 2},
		{Tick: 3, Seasons: []*pb.Season{first}},
		{Tick: 3, Seasons: []*pb.Season{without}},
		{Tick: 5, Seasons: []*pb.Season{without, second}},
	} {
		tick := kernel.Tick(i + 1)
		if tick == 4 {
			falls.list = append(falls.list, victory.Fall{Nation: 3, Tick: tick})
		}
		v.Update(tick)
		for n, c := range clients {
			c.receive(t)
			if now := snapshot(t, v, n).GetScoreboard(); !proto.Equal(now, want) || !proto.Equal(c.scoreboard, want) {
				t.Errorf("tick %d: nation %d has %v and in a snapshot %v, want %v", tick, n, c.scoreboard, now, want)
			}
		}
	}
}
