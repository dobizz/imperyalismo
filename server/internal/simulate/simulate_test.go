package simulate_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/bots/driver"
	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/simulate"
)

func load(t *testing.T) *content.Set {
	t.Helper()
	set, err := content.Load(os.DirFS("../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func encode(t *testing.T, matches []simulate.Match) string {
	t.Helper()
	text, err := json.Marshal(matches)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestResultsDependOnlyOnTheOptions(t *testing.T) {
	t.Parallel()
	watched := 0
	o := simulate.Options{
		Content: load(t), Seed: 7, Matches: 3, Days: 7, EndTick: 3 * kernel.Tick(kernel.Economy), Parallel: 1,
		Seats: []simulate.Seat{{Nation: "japan", Level: "insane"}, {Level: "hard"}, {Level: "hard"}, {Level: "medium"}},
		Watch: func(simulate.Match) { watched++ },
	}
	first, err := simulate.Run(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	if watched != 3 || len(first) != 3 {
		t.Fatalf("%d matches, watched %d", len(first), watched)
	}
	hashes, drawn := map[string]bool{}, map[string]bool{}
	for i, m := range first {
		hashes[m.Hash] = true
		if m.Seed != uint64(7+i) || m.Days != 7 || m.EndTick != o.EndTick || m.Tick != o.EndTick || m.EndedBy != "time" || //nolint:gosec // Small.
			m.Took <= 0 || len(m.Ranking) != 4 || m.Winner != m.Ranking[0].Nation {
			t.Errorf("match %d: %+v", i, m)
		}
		nations := map[string]bool{}
		for at, s := range m.Seats {
			nations[s.Nation] = true
			if s.Level != o.Seats[at].Level {
				t.Errorf("seat %d has level %s", s.Seat, s.Level)
			}
			if at > 0 {
				drawn[s.Nation] = true
			}
		}
		if len(nations) != 4 || m.Seats[0].Nation != "japan" {
			t.Errorf("seats %+v", m.Seats)
		}
	}
	if len(hashes) != 3 || len(drawn) < 4 {
		t.Errorf("three seeds gave %d matches with the nations %v", len(hashes), drawn)
	}

	o.Parallel, o.Watch = 3, nil
	again, err := simulate.Run(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	if encode(t, again) != encode(t, first) {
		t.Error("side by side the matches went on differently")
	}
	o.Seed, o.Matches = 8, 1
	if one, err := simulate.Run(t.Context(), o); err != nil || encode(t, one) != encode(t, first[1:2]) {
		t.Errorf("a match alone differs from the same one in a row, %v", err)
	}
}

type think func(context.Context, bots.Turn) []*pb.Command

func (f think) Decide(ctx context.Context, turn bots.Turn) []*pb.Command { return f(ctx, turn) }

func TestAStopKeepsWhatIsOver(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	list, err := simulate.Run(ctx, simulate.Options{
		Content: load(t), Seed: 1, Matches: 50, Days: 7, EndTick: 10, Parallel: 1,
		Seats: []simulate.Seat{{Nation: "kongo", Level: "easy", Brain: bots.Idle}},
		Watch: func(m simulate.Match) {
			if m.Seed == 2 {
				stop()
			}
		},
	})
	if !errors.Is(err, context.Canceled) || len(list) != 2 || list[1].Seed != 2 {
		t.Errorf("%d matches, %v", len(list), err)
	}
}

func TestAFailureNamesTheSeed(t *testing.T) {
	t.Parallel()
	list, err := simulate.Run(t.Context(), simulate.Options{
		Content: load(t), Seed: 41, Matches: 3, Days: 7, EndTick: 100, Parallel: 2,
		Seats: []simulate.Seat{{Nation: "kongo", Level: "insane", Brain: func(bots.Game) bots.Brain {
			return think(func(context.Context, bots.Turn) []*pb.Command { panic("lost") })
		}}},
	})
	if !errors.Is(err, driver.ErrPanic) || !strings.Contains(err.Error(), "the match with seed 4") || len(list) != 0 {
		t.Errorf("%d matches, %v", len(list), err)
	}
}

func TestOptionsThatAreRefused(t *testing.T) {
	t.Parallel()
	set := load(t)
	for want, change := range map[string]func(*simulate.Options){
		"0 matches":             func(o *simulate.Options) { o.Matches = 0 },
		"the seeds from":        func(o *simulate.Options) { o.Seed, o.Matches = 1<<64-1, 2 },
		"1 mirrored matches":    func(o *simulate.Options) { o.Mirrored = true },
		"with 1 seats":          func(o *simulate.Options) { o.Mirrored, o.Matches = true, 2 },
		"0 matches at a time":   func(o *simulate.Options) { o.Parallel = 0 },
		"a length of 8 days":    func(o *simulate.Options) { o.Days = 8 },
		"an end at tick -1":     func(o *simulate.Options) { o.EndTick = -1 },
		"an end at tick 302400": func(o *simulate.Options) { o.EndTick = 7*simulate.TicksPerDay + 1 },
		"0 seats":               func(o *simulate.Options) { o.Seats = nil },
		"17 seats":              func(o *simulate.Options) { o.Seats = make([]simulate.Seat, 17) },
		`no level "divine"`:     func(o *simulate.Options) { o.Seats[0].Level = "divine" },
		`no nation "atlantis"`:  func(o *simulate.Options) { o.Seats[0].Nation = "atlantis" },
		"has two seats": func(o *simulate.Options) {
			o.Seats = []simulate.Seat{{Nation: "kongo", Level: "easy"}, {Nation: "kongo", Level: "hard"}}
		},
	} {
		o := simulate.Options{Content: set, Seed: 1, Matches: 1, Days: 7, Parallel: 1, Seats: []simulate.Seat{{Level: "easy"}}}
		change(&o)
		if list, err := simulate.Run(t.Context(), o); !errors.Is(err, simulate.ErrOptions) || !strings.Contains(err.Error(), want) || list != nil {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestNations(t *testing.T) {
	t.Parallel()
	set := load(t)
	list := simulate.Nations(set)
	if len(list) < kernel.MaxSeats || !slices.IsSorted(list) {
		t.Errorf("nations %v", list)
	}
	for _, key := range list {
		if n, ok := set.Nations.Get(key); !ok || n.Minor {
			t.Errorf("nobody can play %s", key)
		}
	}
}
