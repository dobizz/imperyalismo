package world_test

import (
	"errors"
	"fmt"
	"iter"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

func at(col, row int) world.Hex {
	h, err := world.HexAt(col, row)
	if err != nil {
		panic(err)
	}
	return h
}

func build(t *testing.T, nations ...string) *world.World {
	t.Helper()
	w, err := world.New(worldtest.Content(), nations)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// dump lists everything in the world in iteration order.
func dump(w *world.World) string {
	var b strings.Builder
	for h := range hexes() {
		tile := w.Tile(h)
		b.WriteString(strconv.Itoa(int(tile.Province)<<8|int(tile.Terrain)) + " ")
	}
	for n := range w.Nations() {
		fmt.Fprintf(&b, "%+v\n", n)
	}
	for p := range w.Provinces() {
		fmt.Fprintf(&b, "%+v\n", p)
	}
	for t := range w.Towns() {
		fmt.Fprintf(&b, "%+v\n", t)
	}
	for u := range w.Units() {
		fmt.Fprintf(&b, "%+v\n", u)
	}
	return b.String()
}

func hexes() iter.Seq[world.Hex] {
	return func(yield func(world.Hex) bool) {
		for row := range world.Height {
			for col := range world.Width {
				if !yield(at(col, row)) {
					return
				}
			}
		}
	}
}

func addUnit(t *testing.T, w *world.World, owner world.NationID, hex world.Hex) world.UnitID {
	t.Helper()
	id, err := w.AddUnit(owner, worldtest.UnitType, hex)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestNewWorld(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	if w.Content() != worldtest.Content() {
		t.Error("the world does not refer to its content")
	}

	var nations []string
	for n := range w.Nations() {
		nations = append(nations, n.Key)
		if int(n.ID) != len(nations) {
			t.Errorf("nation %s has ID %d, want %d", n.Key, n.ID, len(nations))
		}
		if got, ok := w.Nation(n.ID); !ok || got != n {
			t.Errorf("Nation(%d) = %v, %v; want %v", n.ID, got, ok, n)
		}
		if capital, ok := w.Province(n.Capital); !ok || capital.Owner != n.ID {
			t.Errorf("the capital of %s is %+v, which it does not own", n.Key, capital)
		}
	}
	if !slices.Equal(nations, worldtest.Nations()) {
		t.Errorf("nations = %v", nations)
	}

	var last string
	var provinces, towns int
	owned := map[world.NationID][]string{}
	for p := range w.Provinces() {
		provinces++
		if p.Key <= last {
			t.Errorf("province %s comes after %s", p.Key, last)
		}
		last = p.Key
		if got, ok := w.Province(p.ID); !ok || got != p {
			t.Errorf("Province(%d) = %v, %v; want %v", p.ID, got, ok, p)
		}
		if p.Owner != 0 {
			owned[p.Owner] = append(owned[p.Owner], p.Key)
		}
		town, ok := w.Town(p.Town)
		if ok == p.Sea {
			t.Errorf("%+v: found a town: %v", p, ok)
		}
		if ok && (town.Province != p.ID || w.Tile(town.Hex).Province != p.ID) {
			t.Errorf("%+v has the town %+v", p, town)
		}
	}
	if provinces != 180 {
		t.Errorf("%d provinces, want 180", provinces)
	}
	for range w.Towns() {
		towns++
	}
	if towns == 0 || towns >= provinces {
		t.Errorf("%d towns in %d provinces", towns, provinces)
	}
	for id, key := range worldtest.Nations() {
		n, _ := w.Content().Nations.Get(key)
		got := owned[world.NationID(id+1)]
		if len(got) != len(n.Provinces) {
			t.Errorf("%s owns %v, want %v", key, got, n.Provinces)
		}
	}

	seen := map[world.Terrain]bool{}
	for h := range hexes() {
		tile := w.Tile(h)
		seen[tile.Terrain] = true
		p, ok := w.Province(tile.Province)
		if !ok || p.Key != worldtest.ProvinceKey(h) || p.Sea != tile.Terrain.IsSea() {
			t.Fatalf("%v is %v in %+v", h, tile.Terrain, p)
		}
	}
	if len(seen) != world.TerrainCount-1 || seen[world.UnknownTerrain] {
		t.Errorf("terrain on the map = %v, want every kind but unknown", seen)
	}
}

// The land in the last row reaches across the seam, and so does its first province.
func TestTilesAcrossTheSeam(t *testing.T) {
	w := worldtest.New()
	if a, b := w.Tile(at(359, 140)), w.Tile(at(0, 140)); a.Province != b.Province || a.Terrain.IsSea() {
		t.Errorf("both sides of the seam: %v and %v, want land in one province", a, b)
	}
}

func TestWorldIsReproducible(t *testing.T) {
	t.Parallel()
	keys := worldtest.Nations()
	backwards := slices.Clone(keys)
	slices.Reverse(backwards)

	var dumps []string
	for _, w := range []*world.World{build(t, keys...), build(t, backwards...)} {
		var ids []world.UnitID
		for i := range 50 {
			ids = append(ids, addUnit(t, w, world.NationID(i%16+1), at(i*7, i)))
		}
		for i := 0; i < len(ids); i += 3 {
			if err := w.RemoveUnit(ids[i]); err != nil {
				t.Fatal(err)
			}
		}
		addUnit(t, w, 1, at(1, 1))
		dumps = append(dumps, dump(w), dump(w))
	}
	for i, d := range dumps {
		if d != dumps[0] {
			t.Errorf("listing %d differs from the first", i)
		}
	}
}

func TestSomeNationsTakePart(t *testing.T) {
	w := build(t, "nation_c", "nation_b")
	want := []world.Nation{{ID: 1, Key: "nation_b"}, {ID: 2, Key: "nation_c"}}
	i := 0
	for n := range w.Nations() {
		if n.ID != want[i].ID || n.Key != want[i].Key {
			t.Errorf("nation %d = %+v, want %+v", i, n, want[i])
		}
		i++
	}
	for h, want := range map[world.Hex]world.NationID{
		at(20, 22): 1, at(80, 22): 2, at(320, 22): 0, at(40, 40): 0, at(0, 0): 0,
	} {
		p, _ := w.Province(w.Tile(h).Province)
		if p.Owner != want {
			t.Errorf("%s has owner %d, want %d", p.Key, p.Owner, want)
		}
	}
	if len(slices.Collect(build(t).Nations())) != 0 {
		t.Error("a world without nations has nations")
	}
}

func TestUnits(t *testing.T) {
	w := worldtest.New()
	a, b := addUnit(t, w, 1, at(5, 5)), addUnit(t, w, 2, at(5, 5))
	if err := w.MoveUnit(b, at(-1, 6)); err != nil {
		t.Fatal(err)
	}
	want := world.Unit{ID: b, Owner: 2, Type: worldtest.UnitType, Hex: at(359, 6), Morale: world.FullMorale}
	if got, ok := w.Unit(b); !ok || got != want {
		t.Errorf("unit = %+v, %v; want %+v", got, ok, want)
	}
	for set, morale := range map[kernel.Quantity]kernel.Quantity{-1: 0, 0: 0, 1: 1, 1000: 1000, 1001: 1000} {
		if err := w.SetMorale(b, set); err != nil {
			t.Fatal(err)
		}
		if got, _ := w.Unit(b); got.Morale != morale {
			t.Errorf("morale set to %d is %d, want %d", set, got.Morale, morale)
		}
	}
	if err := w.SetMorale(b, world.FullMorale); err != nil {
		t.Fatal(err)
	}
	// Strength stays within what the unit had when it was new.
	if want.Quarters() != 0 {
		t.Error("a civilian has some strength")
	}
	if err := w.SetFullStrength(a, 1000); err != nil {
		t.Fatal(err)
	}
	for set, want := range map[kernel.Quantity][2]kernel.Quantity{
		-1: {0, 0}, 1: {1, 1}, 250: {250, 1}, 251: {251, 2}, 750: {750, 3}, 751: {751, 4}, 1000: {1000, 4}, 1001: {1000, 4},
	} {
		if err := w.SetStrength(a, set); err != nil {
			t.Fatal(err)
		}
		if got, _ := w.Unit(a); got.Strength != want[0] || got.Quarters() != uint32(want[1]) || got.FullStrength != 1000 { //nolint:gosec // At most 4.
			t.Errorf("strength set to %d is %d of %d in quarters %d, want %v", set, got.Strength, got.FullStrength, got.Quarters(), want)
		}
	}
	for set, want := range map[kernel.Quantity]kernel.Quantity{-1: 0, 5: 5, world.MaxStrength + 1: world.MaxStrength} {
		if err := w.SetFullStrength(a, set); err != nil {
			t.Fatal(err)
		}
		if got, _ := w.Unit(a); got.FullStrength != want || got.Strength != want {
			t.Errorf("full strength set to %d: %+v", set, got)
		}
	}
	if err := w.RemoveUnit(a); err != nil {
		t.Fatal(err)
	}
	if err := w.SetStrength(a, 1); !errors.Is(err, world.ErrNoUnit) {
		t.Errorf("strength of a removed unit: %v", err)
	}
	if err := w.SetFullStrength(a, 1); !errors.Is(err, world.ErrNoUnit) {
		t.Errorf("full strength of a removed unit: %v", err)
	}
	if got := slices.Collect(w.Units()); !slices.Equal(got, []world.Unit{want}) {
		t.Errorf("units = %+v, want only %+v", got, want)
	}

	if err := w.RemoveUnit(a); !errors.Is(err, world.ErrNoUnit) {
		t.Errorf("removing a unit twice: %v", err)
	}
	if err := w.MoveUnit(a, at(0, 0)); !errors.Is(err, world.ErrNoUnit) {
		t.Errorf("moving a removed unit: %v", err)
	}
	if err := w.SetMorale(a, 1); !errors.Is(err, world.ErrNoUnit) {
		t.Errorf("morale of a removed unit: %v", err)
	}
	for _, owner := range []world.NationID{0, 17} {
		if _, err := w.AddUnit(owner, worldtest.UnitType, at(0, 0)); !errors.Is(err, world.ErrNoNation) {
			t.Errorf("unit of nation %d: %v", owner, err)
		}
	}
	if _, err := w.AddUnit(1, "dragon", at(0, 0)); !errors.Is(err, world.ErrNoUnitType) {
		t.Errorf("unit of an unknown type: %v", err)
	}
	if id := addUnit(t, w, 1, at(0, 0)); id != b+1 {
		t.Errorf("failed calls used up IDs: got %d, want %d", id, b+1)
	}
}

// smallMap is one sea zone around the land provinces west and east, which is quick to load.
func smallMap() string {
	const head = "\n  sources: [\"Test fixture, not a real source\"]\n"
	var b strings.Builder
	b.WriteString("- key: sea\n  name: Sea" + head + "  type: sea\n  tiles:\n")
	for row := range world.Height {
		if row == 10 {
			fmt.Fprintf(&b, "    - {row: 10, col: 0, terrain: %s}\n", strings.Repeat("o", 10))
			fmt.Fprintf(&b, "    - {row: 10, col: 14, terrain: %s}\n", strings.Repeat("o", world.Width-14))
			continue
		}
		fmt.Fprintf(&b, "    - {row: %d, col: 0, terrain: %s}\n", row, strings.Repeat("o", world.Width))
	}
	for i, key := range []string{"west", "east"} {
		fmt.Fprintf(&b, "- key: %s\n  name: Land%s  type: land\n  culture: test\n", key, head)
		fmt.Fprintf(&b, "  town: {name: Town, row: 10, col: %d}\n  tiles: [{row: 10, col: %d, terrain: pp}]\n", 10+2*i, 10+2*i)
	}
	return b.String()
}

func nation(key, land string) string {
	return "- key: " + key + "\n  name: Nation\n  culture: test\n  sources: [\"Test fixture, not a real source\"]\n" +
		"  leaning: {kind: trade, reason: Test fixture, sources: [\"Test fixture, not a real source\"]}\n" + land
}

func TestNewChecksContent(t *testing.T) {
	t.Parallel()
	const (
		west    = "  capital: west\n  provinces: [west]\n"
		westRun = "{row: 10, col: 10, terrain: pp}"
	)
	tests := []struct {
		name    string
		tiles   string // Replaces the tiles of west.
		nations string
		taking  []string
		want    []string
	}{
		{name: "valid", tiles: westRun, nations: nation("a", west), taking: []string{"a"}},
		{
			name: "hexes in no province", tiles: "{row: 10, col: 10, terrain: p}", nations: nation("a", west),
			want: []string{"row 10, columns 11 to 11: in no province"},
		},
		{
			name: "hexes in two provinces", tiles: "{row: 10, col: 8, terrain: pppppp}", nations: nation("a", west),
			want: []string{
				`row 10, columns 8 to 9: in province "sea" and again in "west"`,
				`row 10, columns 12 to 13: in province "east" and again in "west"`,
			},
		},
		{
			name: "hexes twice in one province", tiles: westRun + ", " + westRun, nations: nation("a", west),
			want: []string{`row 10, columns 10 to 11: in province "west" and again in "west"`},
		},
		{
			name: "two owners that do not take part", tiles: westRun, nations: nation("a", west) + nation("b", west),
			want: []string{`province "west" belongs to nation "a" and again to "b"`},
		},
		{
			name: "sea owned", tiles: westRun, nations: nation("a", "  capital: west\n  provinces: [west, sea]\n"),
			want: []string{`nation "a" owns "sea", which is a sea zone`},
		},
		{
			name: "bad nations", tiles: westRun, nations: nation("a", west) + nation("landless", ""),
			taking: []string{"a", "atlantis", "landless", "a"},
			want: []string{
				`nation "atlantis" is not in the content`,
				`nation "a" takes part more than once`,
				`nation "landless" takes part but has no capital`,
			},
		},
		{
			name: "several kinds", tiles: "{row: 10, col: 10, terrain: ppp}", nations: nation("a", west),
			taking: []string{"atlantis"},
			want: []string{
				`row 10, columns 12 to 12: in province "east" and again in "west"`,
				`nation "atlantis" is not in the content`,
			},
		},
	}
	provinces := smallMap()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			set, err := content.Load(fstest.MapFS{
				"map/small.yaml":     {Data: []byte(strings.Replace(provinces, westRun, tt.tiles, 1))},
				"nations/small.yaml": {Data: []byte(tt.nations)},
			})
			if err != nil {
				t.Fatal(err)
			}
			w, err := world.New(set, tt.taking)
			if tt.want == nil {
				if err != nil || w == nil {
					t.Fatalf("New = %v, %v; want a world", w, err)
				}
				return
			}
			problems, ok := errors.AsType[*world.Error](err)
			if !ok || w != nil {
				t.Fatalf("New returned the error %v; want only an *Error", err)
			}
			if !slices.Equal(problems.Problems, tt.want) || problems.Total != len(tt.want) {
				t.Errorf("%d problems:\n%s\nwant:\n%s", problems.Total,
					strings.Join(problems.Problems, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestErrorIsBounded(t *testing.T) {
	_, err := world.New(&content.Set{}, nil) // Every one of the 150 rows is empty.
	problems, ok := errors.AsType[*world.Error](err)
	if !ok || problems.Total != world.Height || len(problems.Problems) != 100 {
		t.Fatalf("got %v", err)
	}
	text := err.Error()
	if !strings.HasPrefix(text, "invalid world, problems found: 150\nrow 0, columns 0 to 359: in no province\n") ||
		!strings.HasSuffix(text, "\nand 50 more") {
		t.Errorf("error text is %q", text)
	}
	if short := (&world.Error{Problems: []string{"a"}, Total: 1}).Error(); short != "invalid world, problems found: 1\na" {
		t.Errorf("error text is %q", short)
	}
}

func TestTerrain(t *testing.T) {
	for terrain, want := range map[world.Terrain]string{
		world.UnknownTerrain: "unknown", world.Plains: "plains", world.Swamp: "swamp", world.Coast: "coast",
		world.Ocean: "ocean", world.TerrainCount: "Terrain(12)",
	} {
		if got := terrain.String(); got != want {
			t.Errorf("name of terrain %d = %q, want %q", uint8(terrain), got, want)
		}
		if got := terrain.IsSea(); got != (want == "coast" || want == "ocean") {
			t.Errorf("%s is sea: %v", want, got)
		}
	}
	w := worldtest.New()
	// The letters pafjhmdts start at column 0 of row 135, three columns each.
	for i, want := range []world.Terrain{
		world.Plains, world.Farmland, world.Forest, world.Jungle, world.Hills, world.Mountains, world.Desert,
		world.Tundra, world.Swamp,
	} {
		if got := w.Tile(at(3*((i-67*4%9+9)%9), 135)).Terrain; got != want {
			t.Errorf("letter %d gives %v, want %v", i, got, want)
		}
	}
}
