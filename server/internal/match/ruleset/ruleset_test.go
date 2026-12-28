package ruleset

import (
	"errors"
	"os"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
)

func TestMatchLengthSetsThePace(t *testing.T) {
	t.Parallel()
	set, err := content.Load(os.DirFS("../../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	for days, want := range map[int64]kernel.Tick{7: 10_080, 14: 20_160, 30: 43_200, 0: 43_200} {
		game, err := New(set).New(match.Setup{
			Seed: []byte("sixteen byte seed"), Seats: map[kernel.Seat]string{1: "venice"}, Days: days,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := game.(*state.Match).State().Calendar.YearLength(); got != want {
			t.Errorf("a year of a %d-day match lasts %d ticks, want %d", days, got, want)
		}
	}
}

// The end of a match is not in its snapshot, so it must reach the game whichever way it starts.
func TestMatchKnowsItsEnd(t *testing.T) {
	t.Parallel()
	set, err := content.Load(os.DirFS("../../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	rules := New(set)
	game, err := rules.New(match.Setup{
		Seed: []byte("sixteen byte seed"), Seats: map[kernel.Seat]string{1: "venice", 2: "japan"}, Days: 7, EndTick: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	run := func(what string, game match.Game) {
		t.Helper()
		for range 3 {
			if end, over := game.Over(); over {
				t.Fatalf("%s: over at tick %d: %+v", what, game.Tick(), end)
			}
			if err := game.Step(); err != nil {
				t.Fatal(err)
			}
		}
		if end, over := game.Over(); !over || !end.TimeUp || end.Winner == 0 {
			t.Errorf("%s: at its last tick: %+v, %t", what, end, over)
		}
	}
	pack, err := game.Capture()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := pack()
	if err != nil {
		t.Fatal(err)
	}
	run("new", game)
	restored, err := rules.Restore(snapshot, 3)
	if err != nil {
		t.Fatal(err)
	}
	run("restored", restored)
	if _, err := rules.Restore(snapshot, -1); !errors.Is(err, state.ErrEndTick) {
		t.Errorf("an impossible end: %v", err)
	}
	if _, err := rules.Restore(nil, 3); err == nil {
		t.Error("restored nothing")
	}
}
