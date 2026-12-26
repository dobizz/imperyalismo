package diplomacy

import (
	"bytes"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// provincesOf returns the provinces of a nation, the capital first.
func provincesOf(w *world.World, nation world.NationID) []world.ProvinceID {
	n, _ := w.Nation(nation)
	list := []world.ProvinceID{n.Capital}
	for p := range w.Provinces() {
		if p.Owner == nation && p.ID != n.Capital {
			list = append(list, p.ID)
		}
	}
	return list
}

func startWar(t *testing.T, x *Wars, a, b world.NationID) {
	t.Helper()
	if err := x.Declare(0, a, b, true); err != nil {
		t.Fatal(err)
	}
}

func occupy(t *testing.T, w *world.World, id world.ProvinceID, by world.NationID, tick kernel.Tick) {
	t.Helper()
	if err := w.Occupy(id, by, tick); err != nil {
		t.Fatal(err)
	}
}

func wantPoints(t *testing.T, x *Wars, what string, nation, enemy world.NationID, own, other int64) {
	t.Helper()
	if a, b := x.Points(nation, enemy), x.Points(enemy, nation); a != own || b != other || x.Balance(nation, enemy) != own-other {
		t.Errorf("%s: %d to %d, want %d to %d", what, a, b, own, other)
	}
}

// A unit gives a point for each 100 ducats of its price or part of them, from 1 to 5, and only in a war.
func TestPointsForUnits(t *testing.T) {
	x := newWars(t)
	x.Felled(1, 2, 100_000)
	wantPoints(t, x, "in peace", 1, 2, 0, 0)
	startWar(t, x, 1, 2)
	for _, tt := range []struct{ price, want int64 }{
		{0, 1}, {50_000, 1}, {100_000, 1}, {100_001, 2}, {250_000, 3}, {500_000, 5}, {1_000_000, 5},
	} {
		before, revision := x.Points(2, 1), x.Revision()
		x.Felled(2, 1, kernel.Quantity(tt.price))
		if got := x.Points(2, 1) - before; got != tt.want || x.Revision() == revision {
			t.Errorf("a unit for %d gives %d, want %d", tt.price, got, tt.want)
		}
	}
	for range 30 {
		x.Felled(1, 2, 1_000_000)
	}
	wantPoints(t, x, "at the maximum", 1, 2, 100, 18)
	if got := x.Scores(1); len(got) != 1 || got[0] != (Score{2, 100, 18}) {
		t.Errorf("scores = %v", got)
	}
	if len(x.Scores(3)) != 0 {
		t.Error("a nation at peace has a score")
	}
	if err := x.End(5, 1, 2); err != nil {
		t.Fatal(err)
	}
	wantPoints(t, x, "after the war", 1, 2, 0, 0)
}

// The points for a town last as long as the nation holds it. Once the province is its own, the enemy is not told what
// becomes of it, so they stay unless the enemy takes it back itself.
func TestPointsForTowns(t *testing.T) {
	w := warWorld(t)
	x, err := NewWars(w)
	if err != nil {
		t.Fatal(err)
	}
	startWar(t, x, 1, 2)
	startWar(t, x, 3, 2)
	french := provincesOf(w, 2)
	capital, town, second := french[0], french[1], french[2]

	occupy(t, w, capital, 1, 10)
	occupy(t, w, town, 1, 10)
	x.CountTowns(w, 10)
	wantPoints(t, x, "two towns", 1, 2, 40, 0)
	x.CountTowns(w, 11)
	wantPoints(t, x, "a tick later", 1, 2, 40, 0)
	occupy(t, w, capital, 0, 0)
	occupy(t, w, town, 3, 12)
	x.CountTowns(w, 12)
	wantPoints(t, x, "one freed and one taken by a third", 1, 2, 0, 0)
	wantPoints(t, x, "the third", 3, 2, 10, 0)

	// The province goes to its occupier, and then to somebody else.
	if err := w.Occupy(town, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := w.SetOwner(town, 3); err != nil {
		t.Fatal(err)
	}
	x.CountTowns(w, 13)
	wantPoints(t, x, "after the transfer", 3, 2, 10, 0)
	if err := w.SetOwner(town, 0); err != nil {
		t.Fatal(err)
	}
	x.CountTowns(w, 14)
	wantPoints(t, x, "after a rebellion that the enemy cannot know of", 3, 2, 10, 0)

	// The enemy takes back what the nation has won, which counts for it too.
	occupy(t, w, second, 3, 15)
	x.CountTowns(w, 15)
	if err := w.Occupy(second, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := w.SetOwner(second, 3); err != nil {
		t.Fatal(err)
	}
	x.CountTowns(w, 16)
	wantPoints(t, x, "two won", 3, 2, 20, 0)
	occupy(t, w, second, 2, 17)
	x.CountTowns(w, 17)
	wantPoints(t, x, "one taken back", 3, 2, 10, 10)

	// Somebody who is not at war with the owner gets nothing.
	occupy(t, w, provincesOf(w, 1)[1], 3, 18)
	x.CountTowns(w, 18)
	wantPoints(t, x, "without a war", 3, 1, 0, 0)
}

func TestPointsForTownsStopAtTheMaximum(t *testing.T) {
	w := warWorld(t)
	x, err := NewWars(w)
	if err != nil {
		t.Fatal(err)
	}
	startWar(t, x, 1, 2)
	for range 19 {
		x.Felled(1, 2, 1_000_000)
	}
	french := provincesOf(w, 2)
	occupy(t, w, french[0], 1, 1)
	x.CountTowns(w, 1)
	occupy(t, w, french[1], 1, 2)
	x.CountTowns(w, 2)
	wantPoints(t, x, "full", 1, 2, 100, 0)
	occupy(t, w, french[0], 0, 0)
	x.CountTowns(w, 3)
	wantPoints(t, x, "what counted goes back", 1, 2, 95, 0)
}

// What a nation earned in its wars stays when they end, in whichever way, and adds up.
func TestEarnedPoints(t *testing.T) {
	w := warWorld(t)
	x, err := NewWars(w)
	if err != nil {
		t.Fatal(err)
	}
	want := func(what string, points ...int64) {
		t.Helper()
		for i, n := range points {
			if got := x.Earned(world.NationID(i + 1)); got != n { //nolint:gosec // Few.
				t.Errorf("%s: nation %d has %d, want %d", what, i+1, got, n)
			}
		}
	}
	want("in peace", 0, 0, 0)
	startWar(t, x, 1, 2)
	startWar(t, x, 3, 1)
	x.Felled(1, 2, 300_000)
	x.Felled(1, 3, 100_000)
	x.Felled(2, 1, 200_000)
	occupy(t, w, provincesOf(w, 2)[1], 1, 5)
	x.CountTowns(w, 5)
	want("in two wars", 3+1+10, 2, 0)
	if err := x.End(6, 1, 2); err != nil {
		t.Fatal(err)
	}
	want("after a peace", 14, 2, 0)
	occupy(t, w, provincesOf(w, 2)[1], 0, 0)
	x.CountTowns(w, 7)
	want("after the town is given back in the peace", 14, 2, 0)
	x.Finish(3)
	want("after the end of an enemy", 14, 2, 0)
	if x.Earned(0) != 0 || x.Earned(60) != 0 {
		t.Error("nations that do not exist have points")
	}
	if err := x.Declare(1_000_000_000, 2, 1, true); err != nil {
		t.Fatal(err)
	}
	x.Felled(1, 2, 500_000)
	want("in a second war", 19, 2, 0)
}

type savedPoints struct{ *Wars }

func (s savedPoints) State(c *kernel.Coder) { s.Wars.State(c); s.StatePoints(c); s.StateEarned(c) }

func encodePoints(t *testing.T, x *Wars) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), savedPoints{x})
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPointsAreSaved(t *testing.T) {
	full := func() *Wars {
		x := newWars(t)
		startWar(t, x, 1, 2)
		x.scores = []score{{1, 2, 7}, {2, 1, 3}}
		x.prizes = []prize{{1, 2, 4, 10, false}, {1, 2, 5, 30, true}}
		x.earned[0] = 20
		return x
	}
	x := full()
	data := encodePoints(t, x)
	y := newWars(t)
	if _, err := kernel.DecodeState(data, savedPoints{y}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, encodePoints(t, y)) || y.Points(1, 2) != 47 || y.Points(2, 1) != 3 || y.Earned(1) != 67 {
		t.Error("the points differ")
	}
	for name, damage := range map[string]func(*Wars){
		"without a war":     func(x *Wars) { x.scores[0].enemy = 3 },
		"no points":         func(x *Wars) { x.scores[0].points = 0 },
		"units twice":       func(x *Wars) { x.scores[1] = x.scores[0] },
		"too many together": func(x *Wars) { x.scores[0].points = 61 },
		"a town in peace":   func(x *Wars) { x.prizes[0].nation = 3 },
		"a past debt":       func(x *Wars) { x.earned[1] = -1 },
		"too much history":  func(x *Wars) { x.earned[1] = mostEarned + 1 },
		"no town":           func(x *Wars) { x.prizes[0].province = 0 },
		"towns out of order": func(x *Wars) {
			x.prizes[0], x.prizes[1] = x.prizes[1], x.prizes[0]
		},
	} {
		x := full()
		damage(x)
		if _, err := kernel.DecodeState(encodePoints(t, x), savedPoints{newWars(t)}); err == nil {
			t.Errorf("%s: read", name)
		}
	}
}
