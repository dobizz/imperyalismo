package world_test

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// walking and sailing are made-up costs. Neither can enter unknown terrain.
var (
	walking = world.Costs{
		world.Plains: 2, world.Farmland: 2, world.Forest: 4, world.Jungle: 6, world.Hills: 4,
		world.Mountains: 9, world.Desert: 4, world.Tundra: 4, world.Swamp: 6,
	}
	sailing = world.Costs{world.Coast: 3, world.Ocean: 2}
)

// drawn returns knowledge of a small map whose first letter is at a hex. Odd rows lie half a hex
// further east. Everything around it is impassable.
//
//	p plains  m mountains  o ocean  ? unknown terrain  # plains that the nation believes is blocked
func drawn(corner world.Hex, rows ...string) world.Knowledge {
	letters := map[byte]world.Terrain{
		'p': world.Plains, '#': world.Plains, 'm': world.Mountains, 'o': world.Ocean, '?': world.UnknownTerrain,
	}
	hexes := map[world.Hex]byte{}
	for r, row := range rows {
		for c := range len(row) {
			hexes[at(corner.Col()+c, corner.Row()+r)] = row[c]
		}
	}
	return func(h world.Hex) (world.Terrain, bool) {
		letter, ok := hexes[h]
		return letters[letter], ok && letter != '#'
	}
}

// omniscient knows the terrain of the whole world. Only a test may do this.
func omniscient(w *world.World) world.Knowledge {
	return func(h world.Hex) (world.Terrain, bool) { return w.Tile(h).Terrain, true }
}

func openPlains(world.Hex) (world.Terrain, bool) { return world.Plains, true }

func TestFindOnKnownMaps(t *testing.T) {
	guessing := walking
	guessing[world.UnknownTerrain] = 3
	tests := []struct {
		name     string
		known    world.Knowledge
		costs    world.Costs
		from, to world.Hex
		want     []world.Hex // Nil if there is no path.
		cost     int64
	}{
		{
			name:  "straight",
			known: drawn(at(10, 10), "pppp"), costs: walking, from: at(10, 10), to: at(13, 10),
			want: []world.Hex{at(10, 10), at(11, 10), at(12, 10), at(13, 10)}, cost: 6,
		},
		{
			name:  "to itself, though blocked",
			known: drawn(at(10, 10), "#"), costs: walking, from: at(10, 10), to: at(10, 10),
			want: []world.Hex{at(10, 10)},
		},
		{
			name:  "out of a blocked hex",
			known: drawn(at(10, 10), "#p"), costs: walking, from: at(10, 10), to: at(11, 10),
			want: []world.Hex{at(10, 10), at(11, 10)}, cost: 2,
		},
		{
			name:  "around a mountain",
			known: drawn(at(10, 10), "pmp", "pp#"), costs: walking, from: at(10, 10), to: at(12, 10),
			want: []world.Hex{at(10, 10), at(10, 11), at(11, 11), at(12, 10)}, cost: 6,
		},
		{
			name:  "over a mountain when the way round costs more",
			known: drawn(at(10, 10), "pmp", "p#p", "p#p", "ppp"), costs: walking, from: at(10, 10), to: at(12, 10),
			want: []world.Hex{at(10, 10), at(11, 10), at(12, 10)}, cost: 11,
		},
		{
			name:  "blocked",
			known: drawn(at(10, 10), "p#p"), costs: walking, from: at(10, 10), to: at(12, 10),
		},
		{
			name:  "goal is blocked",
			known: drawn(at(10, 10), "pp#"), costs: walking, from: at(10, 10), to: at(12, 10),
		},
		{
			name:  "land unit and sea",
			known: drawn(at(10, 10), "pop"), costs: walking, from: at(10, 10), to: at(12, 10),
		},
		{
			name:  "ship leaves port but not over land",
			known: drawn(at(10, 10), "ppo", "ooo"), costs: sailing, from: at(10, 10), to: at(12, 10),
			want: []world.Hex{at(10, 10), at(10, 11), at(11, 11), at(12, 10)}, cost: 6,
		},
		{
			name:  "unknown terrain refused",
			known: drawn(at(10, 10), "p?p"), costs: walking, from: at(10, 10), to: at(12, 10),
		},
		{
			name:  "unknown terrain guessed",
			known: drawn(at(10, 10), "p?p"), costs: guessing, from: at(10, 10), to: at(12, 10),
			want: []world.Hex{at(10, 10), at(11, 10), at(12, 10)}, cost: 5,
		},
		{
			name:  "east across the seam",
			known: openPlains, costs: walking, from: at(358, 7), to: at(1, 7),
			want: []world.Hex{at(358, 7), at(359, 7), at(0, 7), at(1, 7)}, cost: 6,
		},
		{
			name:  "west across the seam",
			known: openPlains, costs: walking, from: at(1, 7), to: at(358, 7),
			want: []world.Hex{at(1, 7), at(0, 7), at(359, 7), at(358, 7)}, cost: 6,
		},
		{
			name:  "along the northern edge",
			known: drawn(at(10, 0), "p#p", "pp"), costs: walking, from: at(10, 0), to: at(12, 0),
			want: []world.Hex{at(10, 0), at(10, 1), at(11, 1), at(12, 0)}, cost: 6,
		},
		{
			// Three paths cost the same. Fixed tie-breaking always picks this one.
			name:  "tie",
			known: openPlains, costs: walking, from: at(10, 10), to: at(11, 12),
			want: []world.Hex{at(10, 10), at(10, 11), at(11, 12)}, cost: 4,
		},
		{name: "nothing can be entered", known: openPlains, from: at(1, 1), to: at(2, 1)},
	}
	finder := &world.Pathfinder{}
	for _, tt := range tests {
		got, err := finder.Find(tt.from, tt.to, tt.known, &tt.costs)
		if tt.want == nil {
			if !errors.Is(err, world.ErrNoPath) || err.Error() != "no path" || got.Hexes != nil {
				t.Errorf("%s: got %v, %v; want only ErrNoPath", tt.name, got, err)
			}
			continue
		}
		if err != nil || !slices.Equal(got.Hexes, tt.want) || got.Cost != tt.cost {
			t.Errorf("%s: got %v, %v; want %v for %d", tt.name, got, err, tt.want, tt.cost)
		}
	}
}

// Units of nation G live on both sides of the seam, and the first province lies across it.
func TestFindInTheWorld(t *testing.T) {
	w := worldtest.New()
	tests := []struct {
		name     string
		from, to world.Hex
		costs    *world.Costs
		found    bool
	}{
		{"walk to a province across the seam", at(335, 52), at(10, 52), &walking, true},
		{"walk between continents", at(0, 52), at(120, 52), &walking, false},
		{"sail between oceans across the seam", at(300, 7), at(40, 80), &sailing, true},
		{"sail onto land", at(300, 7), at(0, 52), &sailing, false},
	}
	finder := &world.Pathfinder{}
	for _, tt := range tests {
		path, err := finder.Find(tt.from, tt.to, omniscient(w), tt.costs)
		if !tt.found {
			if !errors.Is(err, world.ErrNoPath) {
				t.Errorf("%s: %v, want ErrNoPath", tt.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		checkPath(t, path, tt.from, tt.to, omniscient(w), tt.costs)
		crossed := false
		for i := 1; i < len(path.Hexes); i++ {
			crossed = crossed || path.Hexes[i-1].Col() == 359 && path.Hexes[i].Col() == 0
		}
		if !crossed {
			t.Errorf("%s: the path does not go from column 359 to column 0", tt.name)
		}
	}
}

// checkPath checks that a path is connected, allowed and adds up.
func checkPath(t *testing.T, path world.Path, from, to world.Hex, known world.Knowledge, costs *world.Costs) {
	t.Helper()
	if len(path.Hexes) == 0 || path.Hexes[0] != from || path.Hexes[len(path.Hexes)-1] != to {
		t.Fatalf("path %v to %v has the wrong ends", from, to)
	}
	var sum int64
	for i, h := range path.Hexes[1:] {
		terrain, passable := known(h)
		if !passable || costs[terrain] == 0 || path.Hexes[i].Distance(h) != 1 {
			t.Fatalf("path %v to %v: bad step from %v to %v", from, to, path.Hexes[i], h)
		}
		sum += int64(costs[terrain])
	}
	if sum != path.Cost {
		t.Fatalf("path %v to %v costs %d, but says %d", from, to, sum, path.Cost)
	}
}

// cheapest returns the cost of reaching every reachable hex. It is a plain relaxation that repeats
// until nothing improves, so it shares no idea with A*: no estimate, no heap and no fixed order.
func cheapest(from world.Hex, known world.Knowledge, costs *world.Costs) map[world.Hex]int64 {
	best := map[world.Hex]int64{from: 0}
	waiting := map[world.Hex]bool{from: true}
	for queue := []world.Hex{from}; len(queue) > 0; queue = queue[1:] {
		here := queue[0]
		waiting[here] = false
		for _, n := range here.Neighbours() {
			terrain, passable := known(n)
			if !passable || costs[terrain] == 0 {
				continue
			}
			cost := best[here] + int64(costs[terrain])
			if old, seen := best[n]; seen && old <= cost {
				continue
			}
			best[n] = cost
			if !waiting[n] {
				waiting[n] = true
				queue = append(queue, n)
			}
		}
	}
	return best
}

func newRandom(seed, stream uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, stream)) //nolint:gosec // Test data must be repeatable, not secret.
}

// allTerrain holds every kind of terrain, starting with unknown and then the nine kinds of land.
var allTerrain = func() (all []world.Terrain) {
	for terrain := world.UnknownTerrain; terrain < world.TerrainCount; terrain++ {
		all = append(all, terrain)
	}
	return all
}()

func randomLand(random *rand.Rand) world.Terrain { return allTerrain[1+random.IntN(9)] }

// randomKnowledge returns a map with random terrain, some of it unknown and some of it blocked. Only
// hexes within radius of the centre can be entered.
func randomKnowledge(random *rand.Rand, centre world.Hex, radius int) world.Knowledge {
	type hex struct {
		terrain  world.Terrain
		passable bool
	}
	blocked := random.IntN(40)
	hexes := map[world.Hex]hex{}
	for _, h := range centre.Range(radius) {
		hexes[h] = hex{allTerrain[random.IntN(len(allTerrain))], random.IntN(100) >= blocked}
	}
	return func(h world.Hex) (world.Terrain, bool) { return hexes[h].terrain, hexes[h].passable }
}

func randomCosts(random *rand.Rand) *world.Costs {
	costs := &world.Costs{}
	limit := []int{2, 10, math.MaxUint16}[random.IntN(3)]
	for i := range costs {
		if random.IntN(8) > 0 { // Otherwise it cannot be entered.
			costs[i] = uint16(1 + random.IntN(limit)) //nolint:gosec // The limit fits.
		}
	}
	return costs
}

func TestFindIsOptimal(t *testing.T) {
	t.Parallel()
	const radius = 12
	finder := &world.Pathfinder{} // Shared, so this also checks that searches do not affect each other.
	found, none := 0, 0
	for seed := range uint64(100) {
		random := newRandom(seed, 0)
		// Starts are near the seam and both edges more often than chance would have it.
		from := at(random.IntN(30)-15, []int{0, 3, 70, 71, 146, 149}[random.IntN(6)])
		known, costs := randomKnowledge(random, from, radius), randomCosts(random)
		want := cheapest(from, known, costs)
		area := from.Range(radius + 1)
		for range 25 {
			to := area[random.IntN(len(area))]
			path, err := finder.Find(from, to, known, costs)
			cost, reachable := want[to]
			if !reachable {
				none++
				if !errors.Is(err, world.ErrNoPath) {
					t.Fatalf("seed %d: %v to %v: %v, %v; want ErrNoPath", seed, from, to, path, err)
				}
				continue
			}
			found++
			if err != nil || path.Cost != cost {
				t.Fatalf("seed %d: %v to %v costs %d, %v; want %d", seed, from, to, path.Cost, err, cost)
			}
			checkPath(t, path, from, to, known, costs)
			if again, err := new(world.Pathfinder).Find(from, to, known, costs); seed%10 == 0 &&
				(err != nil || !slices.Equal(again.Hexes, path.Hexes)) {
				t.Fatalf("seed %d: %v to %v depends on earlier searches", seed, from, to)
			}
		}
	}
	if found < 500 || none < 500 {
		t.Errorf("%d paths and %d without one: the maps are too one-sided", found, none)
	}
}

func TestFindIsOptimalOnTheWholeMap(t *testing.T) {
	for seed := range uint64(3) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			random := newRandom(seed, 1)
			from := at(random.IntN(world.Width), random.IntN(world.Height))
			var tiles [world.Height][world.Width]world.Terrain
			for h := range hexes() {
				tiles[h.Row()][h.Col()] = randomLand(random)
			}
			known := func(h world.Hex) (world.Terrain, bool) { return tiles[h.Row()][h.Col()], true }
			want := cheapest(from, known, &walking)
			finder := &world.Pathfinder{}
			for range 6 {
				to := at(random.IntN(world.Width), random.IntN(world.Height))
				path, err := finder.Find(from, to, known, &walking)
				if err != nil || path.Cost != want[to] {
					t.Fatalf("%v to %v costs %d, %v; want %d", from, to, path.Cost, err, want[to])
				}
				checkPath(t, path, from, to, known, &walking)
			}
		})
	}
}

// Two worlds look the same to nation 1 and differ where it cannot see: an army blocks the straight
// way. The path must not bend around it. Once the army is seen, it must.
func TestPathDoesNotRevealHiddenUnits(t *testing.T) {
	from, to := at(5, 140), at(15, 140)
	hidden := at(10, 140)
	quiet, ambush := worldtest.New(), worldtest.New()
	for _, h := range hidden.Range(2) {
		addUnit(t, ambush, 2, h)
	}
	// This stands in for sim/vision: terrain is explored, and foreign units show only near the unit.
	view := func(w *world.World, sight int) world.Knowledge {
		seen := map[world.Hex]bool{}
		for u := range w.Units() {
			if u.Owner != 1 && u.Hex.Distance(from) <= sight {
				seen[u.Hex] = true
			}
		}
		return func(h world.Hex) (world.Terrain, bool) { return w.Tile(h).Terrain, !seen[h] }
	}
	find := func(w *world.World, sight int) world.Path {
		path, err := new(world.Pathfinder).Find(from, to, view(w, sight), &walking)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	if a, b := find(quiet, 2), find(ambush, 2); !slices.Equal(a.Hexes, b.Hexes) || a.Cost != b.Cost {
		t.Errorf("a hidden army changes the path from %v to %v", a, b)
	}
	for _, h := range find(ambush, 20).Hexes {
		if h.Distance(hidden) <= 2 {
			t.Errorf("the path enters %v, which is known to be blocked", h)
		}
	}
}

// tileMap is knowledge backed by an array, as cheap as a real view should be.
type tileMap [world.Height][world.Width]world.Terrain

func (m *tileMap) known(h world.Hex) (world.Terrain, bool) {
	t := m[h.Row()][h.Col()]
	return t, t != world.UnknownTerrain
}

func fill(terrain func(h world.Hex) world.Terrain) *tileMap {
	m := &tileMap{}
	for h := range hexes() {
		m[h.Row()][h.Col()] = terrain(h)
	}
	return m
}

// maze is one corridor that runs east and west on every second row, so its path is about as long as
// any can be. Column 359 is a wall that stops it from taking the short way round.
func maze() *tileMap {
	return fill(func(h world.Hex) world.Terrain {
		gap := 0
		if h.Row()%4 == 1 {
			gap = world.Width - 2
		}
		if h.Col() == world.Width-1 || h.Row()%2 == 1 && h.Col() != gap {
			return world.UnknownTerrain
		}
		return world.Plains
	})
}

func TestLongestPath(t *testing.T) {
	m := maze()
	from, to := at(0, 0), at(0, 148)
	path, err := new(world.Pathfinder).Find(from, to, m.known, &walking)
	if err != nil {
		t.Fatal(err)
	}
	checkPath(t, path, from, to, m.known, &walking)
	if len(path.Hexes) < world.Width*world.Height/2-500 {
		t.Errorf("the path has only %d hexes", len(path.Hexes))
	}
}

func BenchmarkFind(b *testing.B) {
	random := newRandom(1, 1)
	mixed := fill(func(world.Hex) world.Terrain { return randomLand(random) })
	// One hex of cheap road on the far side makes every estimate much too low, so nothing is skipped.
	road := *mixed
	road[0][180] = world.Coast
	roadCosts := walking
	for i := range roadCosts {
		roadCosts[i] *= 100
	}
	roadCosts[world.Coast] = 1
	island := *mixed
	for _, h := range at(180, 149).Neighbours() {
		island[h.Row()][h.Col()] = world.UnknownTerrain
	}
	plains := fill(func(world.Hex) world.Terrain { return world.Plains })
	corner, opposite := at(0, 0), at(180, 149) // 254 steps: no two hexes are further apart.

	for _, bm := range []struct {
		name  string
		tiles *tileMap
		costs *world.Costs
		to    world.Hex
	}{
		{"near", mixed, &walking, at(10, 5)},
		{"farthest/plains", plains, &walking, opposite},
		{"farthest/mixed", mixed, &walking, opposite},
		{"farthest/weak estimate", &road, &roadCosts, opposite},
		{"longest/maze", maze(), &walking, at(0, 148)},
		{"unreachable", &island, &walking, opposite},
	} {
		b.Run(bm.name, func(b *testing.B) {
			finder := &world.Pathfinder{}
			b.ReportAllocs()
			for b.Loop() {
				_, _ = finder.Find(corner, bm.to, bm.tiles.known, bm.costs)
			}
		})
	}
}

func TestExpanded(t *testing.T) {
	t.Parallel()
	var f world.Pathfinder
	for _, tt := range []struct {
		to   world.Hex
		want int
	}{{at(13, 10), 3}, {at(10, 10), 0}, {at(12, 10), 2}} {
		if _, err := f.Find(at(10, 10), tt.to, openPlains, &walking); err != nil {
			t.Fatal(err)
		}
		if got := f.Expanded(); got != tt.want {
			t.Errorf("to %v: Expanded() = %d, want %d", tt.to, got, tt.want)
		}
	}
}
