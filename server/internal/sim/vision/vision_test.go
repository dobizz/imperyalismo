package vision

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// far is a hex in the polar land that nobody owns, out of sight of every nation.
var far = at(100, 142)

func at(col, row int) world.Hex {
	h, err := world.HexAt(col, row)
	if err != nil {
		panic(err)
	}
	return h
}

// ranges returns made-up ranges, with one range for all units.
func ranges(unit int) Params {
	return Params{Unit: func(world.Unit) int { return unit }, Town: 4, Province: 1}
}

// start returns the vision of a new match with a fixed secret.
func start(w *world.World, params Params) *Vision { return New(w, params, Secret{1, 2, 3}) }

func addUnit(t testing.TB, w *world.World, owner world.NationID, h world.Hex) world.UnitID {
	t.Helper()
	id, err := w.AddUnit(owner, worldtest.UnitType, h)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func moveUnit(t testing.TB, w *world.World, id world.UnitID, h world.Hex) {
	t.Helper()
	if err := w.MoveUnit(id, h); err != nil {
		t.Fatal(err)
	}
}

func removeUnit(t testing.TB, w *world.World, id world.UnitID) {
	t.Helper()
	if err := w.RemoveUnit(id); err != nil {
		t.Fatal(err)
	}
}

func TestDiscIsRange(t *testing.T) {
	for _, centre := range []world.Hex{
		at(0, 0), at(359, 0), at(0, 1), at(359, 149), at(180, 75), at(1, 74), at(358, 73),
	} {
		for _, radius := range []int{0, 1, 2, 3, 7, 80, 179, 180, 181, 500, 1 << 40} {
			var want []int32
			for _, h := range centre.Range(radius) {
				want = append(want, indexOf(h))
			}
			got := appendDisc(nil, disc{centre, radius}, nil)
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("%v, radius %d: %d hexes, want %d", centre, radius, len(got), len(want))
			}
		}
	}
	if got := appendDisc(nil, disc{at(5, 5), -3}, nil); !slices.Equal(got, []int32{indexOf(at(5, 5))}) {
		t.Errorf("a negative radius gives %v, want the hex itself", got)
	}
}

func TestDiscWithoutAnother(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 6)) //nolint:gosec // Any numbers will do.
	radii := []int{-1, 0, 1, 2, 3, 6, 100, 170, 180, 400}
	for range 1000 {
		a := disc{at(random.IntN(world.Width), random.IntN(world.Height)), radii[random.IntN(len(radii))]}
		near := at(a.centre.Col()+random.IntN(9)-4, min(max(a.centre.Row()+random.IntN(9)-4, 0), world.Height-1))
		b := disc{near, radii[random.IntN(len(radii))]}
		other := appendDisc(nil, b, nil)
		slices.Sort(other)
		want := slices.DeleteFunc(appendDisc(nil, a, nil), func(i int32) bool {
			_, both := slices.BinarySearch(other, i)
			return both
		})
		if got := appendDisc(nil, a, &b); !slices.Equal(got, want) {
			t.Fatalf("%v without %v has %d hexes, want %d", a, b, len(got), len(want))
		}
	}
}

func TestIndexes(t *testing.T) {
	for i := range int32(hexCount) {
		if got := indexOf(hexAt(i)); got != i {
			t.Fatalf("index %d becomes %d", i, got)
		}
	}
}

func TestLevelsFollowAUnit(t *testing.T) {
	w := worldtest.New()
	id := addUnit(t, w, 1, far)
	v := start(w, ranges(2))
	check := func(when string, nation world.NationID, h world.Hex, want Level) {
		t.Helper()
		if got := v.Level(nation, h); got != want {
			t.Errorf("%s: nation %d has level %d of %v, want %d", when, nation, got, h, want)
		}
	}
	edge, outside := at(102, 142), at(103, 142)
	check("at the start", 1, edge, Visible)
	check("at the start", 1, outside, Unexplored)
	check("at the start", 2, far, Unexplored)

	moveUnit(t, w, id, at(103, 142))
	v.Update(1)
	check("after a move", 1, far, Explored)
	check("after a move", 1, edge, Visible)
	check("after a move", 1, at(105, 142), Visible)
	check("after a move", 2, far, Unexplored)

	moveUnit(t, w, id, far)
	v.Update(2)
	check("back again", 1, far, Visible)
	check("back again", 1, at(105, 142), Explored)

	removeUnit(t, w, id)
	v.Update(3)
	check("after its loss", 1, far, Explored)

	check("no nation", 0, far, Unexplored)
	check("an unknown nation", 17, far, Unexplored)
	check("an unknown nation", 1<<32-1, far, Unexplored)
}

func TestHexSeenTwiceStaysVisible(t *testing.T) {
	w := worldtest.New()
	first, second := addUnit(t, w, 1, far), addUnit(t, w, 1, far)
	v := start(w, ranges(2))
	removeUnit(t, w, first)
	v.Update(1)
	if got := v.Level(1, far); got != Visible {
		t.Errorf("level %d with one unit left, want visible", got)
	}
	removeUnit(t, w, second)
	v.Update(2)
	if got := v.Level(1, far); got != Explored {
		t.Errorf("level %d with no unit left, want explored", got)
	}
}

func TestNationsSeeAllTheyOwn(t *testing.T) {
	w := worldtest.New()
	addUnit(t, w, 1, far)
	v := start(w, Params{Unit: func(world.Unit) int { return -1 }, Town: -1, Province: -1})
	for i := range int32(hexCount) {
		h := hexAt(i)
		p, _ := w.Province(w.Tile(h).Province)
		for n := range w.Nations() {
			want := Unexplored
			if p.Owner == n.ID || n.ID == 1 && h == far {
				want = Visible
			}
			if got := v.Level(n.ID, h); got != want {
				t.Fatalf("nation %d has level %d of %v, want %d", n.ID, got, h, want)
			}
		}
	}
}

func TestTownAndProvinceRanges(t *testing.T) {
	w := worldtest.New()
	v := start(w, Params{Town: 12, Province: 2}) // Without units, Unit is not called.
	// The first province of nation 2 covers columns 350 to 9 and rows 15 to 29, with a town at (0, 22).
	for _, tt := range []struct {
		h    world.Hex
		want Level
	}{
		{at(0, 13), Visible},
		{at(5, 10), Visible}, // Only the town sees this far.
		{at(5, 9), Unexplored},
		{at(348, 16), Visible}, // Only the edge does.
		{at(347, 16), Unexplored},
	} {
		if got := v.Level(2, tt.h); got != tt.want {
			t.Errorf("level %d of %v, want %d", got, tt.h, tt.want)
		}
	}
}

func TestRangeOfAUnitCanChange(t *testing.T) {
	w := worldtest.New()
	addUnit(t, w, 1, far)
	radius := 1
	v := start(w, Params{Unit: func(world.Unit) int { return radius }})
	h := at(103, 142)
	for tick, tt := range []struct {
		radius int
		want   Level
	}{{3, Visible}, {1, Explored}} {
		radius = tt.radius
		v.Update(kernel.Tick(tick + 1))
		if got := v.Level(1, h); got != tt.want {
			t.Errorf("level %d with range %d, want %d", got, radius, tt.want)
		}
	}
}

func TestProvinceChangesHands(t *testing.T) {
	w := worldtest.New()
	params := ranges(2)
	v := start(w, params)
	town := at(0, 22)
	province := w.Tile(town).Province

	// The world has no way yet to give a province to another nation, so the observation is changed.
	next := observe(w, params, state{})
	next.owners[province] = 1
	v.advance(1, next)
	if a, b := v.Level(1, town), v.Level(2, town); a != Visible || b != Explored {
		t.Errorf("levels %d for the new owner and %d for the old", a, b)
	}
	next = observe(w, params, state{})
	next.owners[province] = 0
	v.advance(2, next)
	if a, b := v.Level(1, town), v.Level(2, town); a != Explored || b != Explored {
		t.Errorf("levels %d and %d in a province that nobody owns", a, b)
	}
}

// watched is a second, slow implementation of vision that starts over every time. It returns what a
// nation sees from its provinces and towns.
func watched(w *world.World, s state, params Params, nation world.NationID) []bool {
	seen := make([]bool, hexCount)
	for i := range int32(hexCount) {
		if h := hexAt(i); s.owners[w.Tile(h).Province] == nation {
			look(seen, h, params.Province)
		}
	}
	for town := range w.Towns() {
		if s.owners[town.Province] == nation {
			look(seen, town.Hex, params.Town)
		}
	}
	return seen
}

// recomputed adds what the nation sees from its units.
func recomputed(land []bool, s state, params Params, nation world.NationID) []bool {
	seen := slices.Clone(land)
	for _, u := range s.units {
		if u.Owner == nation {
			look(seen, u.Hex, params.Unit(u.Unit))
		}
	}
	return seen
}

func look(seen []bool, from world.Hex, radius int) {
	for _, h := range from.Range(radius) {
		seen[indexOf(h)] = true
	}
}

// This is the check that task P3-01 asks for.
func TestIncrementalEqualsRecomputed(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(3, 1)) //nolint:gosec // Any numbers will do.
	w := worldtest.New()
	params := Params{
		Unit: func(u world.Unit) int { return int(u.ID % 5) }, Town: 4, Province: 1,
	}
	// Few nations and a small area, so that units often overlap.
	const nations = 3
	somewhere := func() world.Hex { return at(random.IntN(40)-20, 110+random.IntN(40)) }
	var ids []world.UnitID
	for range 30 {
		ids = append(ids, addUnit(t, w, 1+world.NationID(random.Uint32N(nations)), somewhere()))
	}
	var land []world.ProvinceID
	for p := range w.Provinces() {
		if !p.Sea {
			land = append(land, p.ID)
		}
	}
	owners := observe(w, params, state{}).owners
	v := start(w, params)
	explored := make([][]bool, nations+1)
	for n := range explored {
		explored[n] = make([]bool, hexCount)
	}

	fromLand := make([][]bool, nations+1) // Kept until a province changes hands, to save time.
	check := func(move int, s state, nation world.NationID) {
		if fromLand[nation] == nil {
			fromLand[nation] = watched(w, s, params, nation)
		}
		visible := recomputed(fromLand[nation], s, params, nation)
		for i := range int32(hexCount) {
			want := Unexplored
			if visible[i] {
				want = Visible
				explored[nation][i] = true
			} else if explored[nation][i] {
				want = Explored
			}
			if got := v.nations[nation].level(i); got != want {
				t.Fatalf("move %d: nation %d has level %d of %v, want %d", move, nation, got, hexAt(i), want)
			}
		}
	}
	start := observe(w, params, state{})
	for n := range world.NationID(nations) {
		check(0, start, n+1)
	}
	for move := 1; move <= 1000; move++ {
		// Each move changes what one nation sees, except that a province has two owners.
		i := random.IntN(len(ids))
		u, _ := w.Unit(ids[i])
		affected := []world.NationID{u.Owner}
		switch kind := random.IntN(20); {
		case kind < 14:
			next := u.Hex.Neighbours()
			moveUnit(t, w, u.ID, next[random.IntN(len(next))])
		case kind < 17:
			moveUnit(t, w, u.ID, somewhere())
		case kind < 19:
			removeUnit(t, w, u.ID)
			ids[i] = addUnit(t, w, u.Owner, somewhere())
		default:
			p := land[random.IntN(len(land))]
			affected = nil
			for _, n := range []world.NationID{owners[p], u.Owner} {
				if n != 0 && n <= nations && !slices.Contains(affected, n) {
					affected = append(affected, n)
				}
			}
			owners[p] = u.Owner
			clear(fromLand)
		}
		next := observe(w, params, state{})
		copy(next.owners, owners)
		v.advance(kernel.Tick(move), next)
		for _, n := range affected {
			check(move, next, n)
		}
	}
}

func TestUpdateIsASystem(t *testing.T) {
	w := worldtest.New()
	id := addUnit(t, w, 1, far)
	v := start(w, ranges(2))
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), w, kernel.System[*world.World]{
		Slot: kernel.SlotVision, Cadence: kernel.Base,
		Run: func(_ *world.World, tick kernel.Tick, _ *kernel.Stream) error { v.Update(tick); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	moveUnit(t, w, id, at(120, 142))
	if err := loop.Step(); err != nil {
		t.Fatal(err)
	}
	if v.Level(1, at(120, 142)) != Visible || v.Level(1, far) != Explored {
		t.Error("the loop did not update vision")
	}
}
