package world_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

func depositStream(t testing.TB, seed int) *kernel.Stream {
	t.Helper()
	stream, err := kernel.NewStream(fmt.Appendf(nil, "test match seed %08d", seed), world.DepositStream)
	if err != nil {
		t.Fatal(err)
	}
	return stream
}

// withDeposits returns the test world's content with an economy that has two staples and two regional
// goods. Changes replace text in its files.
func withDeposits(t testing.TB, changes ...string) *content.Set {
	t.Helper()
	files := worldtest.Files()
	var regions strings.Builder
	// Every nation has a province in the first region of silk.
	for _, r := range []struct{ key, good, provinces, numbers string }{
		{"silk_home", "silk", strings.Join(capitals(), ", "), "weight: 3, min: 2, max: 30"},
		{"silk_none", "silk", "province_9_0", "weight: 0, min: 0, max: 0"},
		{"ore_north", "ore", "province_1_0, province_1_1", "weight: 1, min: 1, max: 4"},
		{"ore_south", "ore", "province_9_1, province_9_2", "weight: 9, min: 0, max: 9"},
	} {
		fmt.Fprintf(&regions, "- {key: %s, name: Region, sources: [\"Test fixture, not a real source\"], good: %s, provinces: [%s], %s}\n",
			r.key, r.good, r.provinces, r.numbers)
	}
	for name, data := range map[string]string{
		"map/deposits/test.yaml": regions.String(),
		"goods/test.yaml": `- {key: bread, name: G, tier: food, start: staple}
- {key: meat, name: G, tier: food}
- {key: wood, name: G, tier: raw, start: staple}
- {key: silk, name: G, tier: regional, deposit: visible, start: speciality}
- {key: ore, name: G, tier: raw, deposit: hidden}
`,
		"buildings/test.yaml": `- {key: farm, name: B, cost: {money: 1}, build_time: 1, terrain: a, extracts: [{good: bread, amount: 1, labour: 1}]}
- {key: ranch, name: B, cost: {money: 1}, build_time: 1, terrain: d, extracts: [{good: meat, amount: 1, labour: 1}]}
- {key: camp, name: B, cost: {money: 1}, build_time: 1, terrain: f, extracts: [{good: wood, amount: 1, labour: 1}]}
- {key: garden, name: B, cost: {money: 1}, build_time: 1, terrain: pah, extracts: [{good: silk, amount: 1, labour: 1}]}
- {key: mine, name: B, cost: {money: 1}, build_time: 1, coast: true, extracts: [{good: ore, amount: 1, labour: 1}]}
`,
		"balance/test.yaml": "- {key: start_reach_hexes, value: 3}\n- {key: deposits_silk, value: 20}\n- {key: deposits_ore, value: 8}\n",
	} {
		files[name] = &fstest.MapFile{Data: []byte(data)}
	}
	for len(changes) > 0 {
		name, old, replacement := changes[0], changes[1], changes[2]
		changes = changes[3:]
		before := string(files[name].Data)
		after := strings.ReplaceAll(before, old, replacement)
		if after == before {
			t.Fatalf("%s does not contain %q", name, old)
		}
		files[name].Data = []byte(after)
	}
	return loadContent(t, files)
}

func loadContent(t testing.TB, files fs.FS) *content.Set {
	t.Helper()
	set, err := content.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func capitals() []string {
	var keys []string
	for _, n := range worldtest.Content().Nations.All() {
		keys = append(keys, string(n.Capital))
	}
	return keys
}

func newWorld(t testing.TB, set *content.Set, nations []string) *world.World {
	t.Helper()
	w, err := world.New(set, nations)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// checkDeposits checks the deposits against the content, sharing no code with the generator but the
// check of the starts. It returns the number in each region.
func checkDeposits(t testing.TB, w *world.World) map[string]int64 {
	t.Helper()
	set := w.Content()
	type claim struct{ good, province string }
	regions := map[claim]string{}
	for key, r := range set.Deposits.All() {
		for _, p := range r.Provinces {
			regions[claim{string(r.Good), string(p)}] = key
		}
	}
	counts, totals, used := map[string]int64{}, map[string]int64{}, map[world.Hex]bool{}
	last := world.DepositID(0)
	for d := range w.Deposits() {
		good, _ := set.Goods.Get(d.Good)
		province, _ := w.Province(w.Tile(d.Hex).Province)
		if d.ID != last+1 || used[d.Hex] || province.Sea || d.Hidden != (good.Deposit == content.DepositHidden) {
			t.Fatalf("bad deposit %+v in %s", d, province.Key)
		}
		if same, ok := w.Deposit(d.ID); !ok || same != d {
			t.Fatalf("Deposit(%d) = %+v, %v", d.ID, same, ok)
		}
		last, used[d.Hex] = d.ID, true
		if good.Start == content.StartStaple {
			continue // A start guarantee may be anywhere.
		}
		region, ok := set.Deposits.Get(regions[claim{d.Good, province.Key}])
		if !ok || region.Weight == 0 {
			t.Fatalf("%s in %s, where it has no weight", d.Good, province.Key)
		}
		if !extractable(set, w, d) {
			t.Fatalf("no building can extract %s at %+v", d.Good, d.Hex)
		}
		counts[region.Key]++
		totals[d.Good]++
	}
	for key, r := range set.Deposits.All() {
		if counts[key] < r.Min || counts[key] > r.Max {
			t.Fatalf("region %s has %d deposits, want %d to %d", key, counts[key], r.Min, r.Max)
		}
	}
	for good, total := range totals {
		if want, _ := set.Balance.Get("deposits_" + good); total < want.Value {
			t.Fatalf("%d deposits of %s, want at least %d", total, good, want.Value)
		}
	}
	if err := w.CheckStarts(); err != nil {
		t.Fatal(err)
	}
	return counts
}

func extractable(set *content.Set, w *world.World, d world.Deposit) bool {
	name := w.Tile(d.Hex).Terrain.String()
	letter := map[string]string{
		"plains": "p", "farmland": "a", "forest": "f", "jungle": "j", "hills": "h", "mountains": "m", "desert": "d",
		"tundra": "t", "swamp": "s",
	}[name]
	for _, b := range set.Buildings.All() {
		for _, e := range b.Extracts {
			if string(e.Good) == d.Good && (b.Terrain == "" || strings.Contains(b.Terrain, letter)) &&
				(!b.Coast || slices.ContainsFunc(d.Hex.Neighbours(), func(h world.Hex) bool { return w.Tile(h).Terrain.IsSea() })) {
				return true
			}
		}
	}
	return false
}

func TestPlaceDeposits(t *testing.T) {
	set := withDeposits(t)
	for seed := range 100 {
		w := newWorld(t, set, worldtest.Nations())
		if err := w.PlaceDeposits(depositStream(t, seed)); err != nil {
			t.Fatal(err)
		}
		if counts := checkDeposits(t, w); counts["silk_home"] != 20 || counts["ore_north"]+counts["ore_south"] != 8 {
			t.Fatalf("seed %d: counts = %v", seed, counts)
		}
		if err := w.PlaceDeposits(depositStream(t, seed)); !errors.Is(err, world.ErrDepositsPlaced) {
			t.Fatalf("second call = %v", err)
		}
	}
}

func deposits(w *world.World) []world.Deposit { return slices.Collect(w.Deposits()) }

func TestDepositsDependOnlyOnTheSeed(t *testing.T) {
	set := withDeposits(t)
	place := func(seed int) []world.Deposit {
		w := newWorld(t, set, worldtest.Nations())
		if err := w.PlaceDeposits(depositStream(t, seed)); err != nil {
			t.Fatal(err)
		}
		return deposits(w)
	}
	first := place(1)
	if len(first) != 28 || !slices.Equal(first, place(1)) {
		t.Errorf("the same seed gave other deposits, or not 28: %v", first)
	}
	if slices.Equal(first, place(2)) {
		t.Error("another seed gave the same deposits")
	}
}

// TestWeights checks that extra deposits follow the weights, which are 1 and 9.
func TestWeights(t *testing.T) {
	set := withDeposits(t, "map/deposits/test.yaml", "min: 1, max: 4", "min: 0, max: 9", "balance/test.yaml",
		"deposits_ore, value: 8", "deposits_ore, value: 1")
	north := int64(0)
	const matches = 400
	for seed := range matches {
		w := newWorld(t, set, nil)
		if err := w.PlaceDeposits(depositStream(t, seed)); err != nil {
			t.Fatal(err)
		}
		north += checkDeposits(t, w)["ore_north"]
	}
	if north < 20 || north > 65 {
		t.Errorf("%d of %d deposits went to the region with a tenth of the weight", north, matches)
	}
}

func TestStaplesAreGuaranteed(t *testing.T) {
	// Without forest and jungle there is no timber, and no food if farms and ranches need jungle.
	set := withDeposits(t, "map/test.yaml", "f", "p", "map/test.yaml", "j", "p",
		"buildings/test.yaml", "terrain: a,", "terrain: j,", "buildings/test.yaml", "terrain: d,", "terrain: j,")
	w := newWorld(t, set, worldtest.Nations())
	problems, ok := errors.AsType[*world.Error](w.CheckStarts())
	if !ok || problems.Total != 48 || problems.Problems[0] != `nation "nation_a" has no bread on its own land` ||
		problems.Problems[1] != `nation "nation_a" has no wood on its own land` {
		t.Fatalf("CheckStarts = %v, want three problems for each of 16 nations", problems)
	}
	if err := w.PlaceDeposits(depositStream(t, 1)); err != nil {
		t.Fatal(err)
	}
	checkDeposits(t, w)
	counts := map[string]map[world.NationID]int{"bread": {}, "wood": {}}
	for d := range w.Deposits() {
		if province, _ := w.Province(w.Tile(d.Hex).Province); counts[d.Good] != nil {
			counts[d.Good][province.Owner]++
		}
	}
	for good, owners := range counts {
		if len(owners) != 16 || owners[0] != 0 {
			t.Errorf("%s was placed for the nations %v, want one for each", good, owners)
		}
	}
}

// TestGuaranteesOnATinyIsland has one nation on two hexes that needs three deposits.
func TestGuaranteesOnATinyIsland(t *testing.T) {
	for reach, want := range map[int]string{0: `nation "a" has no speciality within reach`, 3: ""} {
		files := fstest.MapFS{
			"map/small.yaml":     {Data: []byte(smallMap())},
			"nations/small.yaml": {Data: []byte(nation("a", "  capital: west\n  provinces: [west]\n"))},
			"goods/a.yaml": {Data: []byte("- {key: bread, name: G, tier: food, start: staple}\n- {key: wood, name: G, tier: raw, start: staple}\n" +
				"- {key: silk, name: G, tier: regional, deposit: visible, start: speciality}\n")},
			"buildings/a.yaml": {Data: []byte("- {key: farm, name: B, cost: {money: 1}, build_time: 1, terrain: a, extracts: [{good: bread, amount: 1, labour: 1}]}\n" +
				"- {key: camp, name: B, cost: {money: 1}, build_time: 1, terrain: f, extracts: [{good: wood, amount: 1, labour: 1}]}\n" +
				"- {key: garden, name: B, cost: {money: 1}, build_time: 1, extracts: [{good: silk, amount: 1, labour: 1}]}\n")},
			"map/deposits/a.yaml": {Data: []byte("- {key: silk, name: R, sources: [Test], good: silk, provinces: [west, east], weight: 1, min: 0, max: 1}\n")},
			"balance/a.yaml":      {Data: fmt.Appendf(nil, "- {key: deposits_silk, value: 1}\n- {key: start_reach_hexes, value: %d}\n", reach)},
		}
		w := newWorld(t, loadContent(t, files), []string{"a"})
		err := w.PlaceDeposits(depositStream(t, 1))
		if want == "" {
			if err != nil || len(deposits(w)) != 3 {
				t.Errorf("reach %d: error = %v with %d deposits, want 3", reach, err, len(deposits(w)))
			}
			continue
		}
		if problems, ok := errors.AsType[*world.Error](err); !ok || !slices.Equal(problems.Problems, []string{want}) {
			t.Errorf("reach %d: error = %v, want %q", reach, err, want)
		}
	}
	// Four staples do not fit on the two hexes, and free land does not count for them.
	set := loadContent(t, fstest.MapFS{
		"map/small.yaml":     {Data: []byte(smallMap())},
		"nations/small.yaml": {Data: []byte(nation("a", "  capital: west\n  provinces: [west]\n"))},
		"goods/a.yaml": {Data: []byte("- {key: w1, name: G, tier: raw, start: staple}\n- {key: w2, name: G, tier: raw, start: staple}\n" +
			"- {key: w3, name: G, tier: raw, start: staple}\n- {key: w4, name: G, tier: raw, start: staple}\n")},
		"buildings/a.yaml": {Data: []byte("- {key: b1, name: B, cost: {money: 1}, build_time: 1, terrain: f, extracts: [{good: w1, amount: 1, labour: 1}]}\n" +
			"- {key: b2, name: B, cost: {money: 1}, build_time: 1, terrain: f, extracts: [{good: w2, amount: 1, labour: 1}]}\n" +
			"- {key: b3, name: B, cost: {money: 1}, build_time: 1, terrain: f, extracts: [{good: w3, amount: 1, labour: 1}]}\n" +
			"- {key: b4, name: B, cost: {money: 1}, build_time: 1, terrain: f, extracts: [{good: w4, amount: 1, labour: 1}]}\n")},
		"balance/a.yaml": {Data: []byte("- {key: start_reach_hexes, value: 3}\n")},
	})
	w := newWorld(t, set, []string{"a"})
	err := w.PlaceDeposits(depositStream(t, 1))
	want := []string{`nation "a" has no w3 on its own land`, `nation "a" has no w4 on its own land`}
	if problems, ok := errors.AsType[*world.Error](err); !ok || !slices.Equal(problems.Problems, want) {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestPlaceDepositsWithoutContent(t *testing.T) {
	w := worldtest.New()
	if err := w.PlaceDeposits(depositStream(t, 1)); err != nil || len(deposits(w)) != 0 {
		t.Errorf("PlaceDeposits = %v with %d deposits, want none", err, len(deposits(w)))
	}
}

func TestPlaceDepositsFails(t *testing.T) {
	for name, tt := range map[string]struct {
		changes []string
		want    string
	}{
		"no room for a minimum": {
			[]string{"map/deposits/test.yaml", "weight: 1, min: 1, max: 4", "weight: 1, min: 900, max: 1000", "balance/test.yaml", "deposits_ore, value: 8", "deposits_ore, value: 900"},
			`deposit region "ore_north" has room for `,
		},
		"no speciality in reach": {
			[]string{"map/deposits/test.yaml", "province_8_4, ", ""},
			`nation "nation_o" has no speciality within reach`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, withDeposits(t, tt.changes...), worldtest.Nations())
			err := w.PlaceDeposits(depositStream(t, 1))
			problems, ok := errors.AsType[*world.Error](err)
			if !ok || problems.Total != 1 || !strings.HasPrefix(problems.Problems[0], tt.want) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
			if len(deposits(w)) != 0 {
				t.Error("a failed call left deposits")
			}
		})
	}
	t.Run("unseeded stream", func(t *testing.T) {
		w := newWorld(t, withDeposits(t), worldtest.Nations())
		if err := w.PlaceDeposits(new(kernel.Stream)); !errors.Is(err, kernel.ErrStreamState) || len(deposits(w)) != 0 {
			t.Errorf("error = %v with %d deposits", err, len(deposits(w)))
		}
	})
}

// realContent returns the content that ships with the game.
func realContent(t testing.TB) *content.Set {
	t.Helper()
	root, err := os.OpenRoot("../../../../content")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	return loadContent(t, root.FS())
}

const matchesPerCheck = 1000

// checkManyMatches generates the deposits of 1,000 matches. The nations take part in groups of a
// match's 16 seats, so that each start is also tested next to land that nobody owns.
func checkManyMatches(t *testing.T, set *content.Set) {
	t.Helper()
	var keys []string
	for key, n := range set.Nations.All() {
		if n.Capital != "" {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		t.Fatal("the content has no nation with land")
	}
	const seats, parts = 16, 8
	for part := range parts {
		t.Run(fmt.Sprintf("part %d", part), func(t *testing.T) {
			t.Parallel()
			for seed := part; seed < matchesPerCheck; seed += parts {
				var taking []string
				for seat := range min(seats, len(keys)) {
					taking = append(taking, keys[(seed+seat)%len(keys)])
				}
				w := newWorld(t, set, taking)
				if err := w.PlaceDeposits(depositStream(t, seed)); err != nil {
					t.Fatalf("seed %d: %v", seed, err)
				}
				checkDeposits(t, w)
			}
		})
	}
}

// TestContentNationsAreViable checks every nation of content/nations that has land, on the real map. To
// run it alone:
//
//	cd server && go test -count=1 -run TestContentNationsAreViable ./internal/sim/world
func TestContentNationsAreViable(t *testing.T) {
	checkManyMatches(t, realContent(t))
}

func TestDepositsSurviveARestart(t *testing.T) {
	t.Parallel()
	set := withDeposits(t)
	w := newWorld(t, set, worldtest.Nations())
	if err := w.PlaceDeposits(depositStream(t, 1)); err != nil {
		t.Fatal(err)
	}
	loop := newLoop(t, w)
	loaded, err := world.DecodeSnapshot(save(t, loop), world.Blank(set))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := deposits(loaded.World()), deposits(w); len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("deposits = %v, want %v", got, want)
	}
	if hash(t, loaded) != hash(t, loop) {
		t.Error("the hash changed")
	}
	if err := loaded.World().PlaceDeposits(depositStream(t, 1)); !errors.Is(err, world.ErrDepositsPlaced) {
		t.Errorf("placing again after a restart: %v", err)
	}
}
