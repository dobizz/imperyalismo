package victory

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// A season shows only when it is six hours old. Until then the board says the same as if there was none.
func TestSeasonsShowLate(t *testing.T) {
	t.Parallel()
	b := NewBoard(scoreRules(t))
	season := 30 * Day
	first := []Score{{Nation: 3, Economy: 900}, {Nation: 1, Economy: 500}, {Nation: 2, Economy: 100}}
	b.EndSeason(season-hour, first) // Not the end of one.
	b.EndSeason(season, first)
	for _, tick := range []kernel.Tick{0, season, season + 6*hour - 1} {
		if got := b.Seasons(tick); len(got) != 0 {
			t.Errorf("tick %d shows %+v", tick, got)
		}
	}
	want := []Season{{Tick: season, Number: 1, Order: []world.NationID{3, 1, 2}}}
	if got := b.Seasons(season + 6*hour); !reflect.DeepEqual(got, want) {
		t.Errorf("shows %+v, want %+v", got, want)
	}
}

// Twelve seasons are kept. The oldest goes when the new one shows and not when it ends, which would tell that it is there.
func TestOldSeasonsAreForgotten(t *testing.T) {
	t.Parallel()
	b := NewBoard(scoreRules(t))
	season := 30 * Day
	for n := range kernel.Tick(14) {
		b.EndSeason((n+1)*season, []Score{{Nation: 1}, {Nation: 2}})
		for h := range kernel.Tick(7) {
			now := (n+1)*season + h*hour
			b.Record(now, nil)
			newest := int64(n)
			if h == 6 {
				newest++
			}
			got := b.Seasons(now)
			if len(got) != int(min(newest, mostSeasons)) || len(got) > 0 && got[len(got)-1].Number != newest {
				t.Fatalf("hour %d after season %d: %+v", h, n+1, got)
			}
			if len(b.seasons) > mostSeasons+1 {
				t.Fatalf("it keeps %d seasons", len(b.seasons))
			}
		}
	}
	if len(b.seasons) != mostSeasons {
		t.Errorf("it keeps %d seasons in the end", len(b.seasons))
	}
}

func TestValidateSeasons(t *testing.T) {
	t.Parallel()
	season := 30 * Day
	fine := []world.NationID{2, 1}
	long := make([]Season, mostSeasons+2)
	for i := range long {
		long[i] = Season{Tick: kernel.Tick(i+1) * season, Number: int64(i + 1)}
	}
	for name, seasons := range map[string][]Season{
		"before the match":   {{0, 0, nil}},
		"within a season":    {{season + hour, 1, nil}},
		"another number":     {{season, 2, nil}},
		"in the wrong order": {{2 * season, 2, fine}, {season, 1, fine}},
		"an unknown nation":  {{season, 1, []world.NationID{60}}},
		"a nation twice":     {{season, 1, []world.NationID{1, 2, 1}}},
		"too many":           long,
	} {
		b := NewBoard(scoreRules(t))
		b.seasons = seasons
		if err := b.Validate(worldtest.New()); !errors.Is(err, ErrBoard) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b := NewBoard(scoreRules(t))
	b.seasons = slices.Clone(long[:mostSeasons+1])
	b.seasons[0].Order = fine
	if err := b.Validate(worldtest.New()); err != nil {
		t.Error(err)
	}
}
