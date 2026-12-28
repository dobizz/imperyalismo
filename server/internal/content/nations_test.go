package content_test

import (
	"fmt"
	"io/fs"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// playable lists the nations that docs/design/world-and-history.md offers to players.
var playable = []string{
	"austria", "ayutthaya", "aztec_triple_alliance", "castile_and_aragon", "delhi_sultanate", "denmark",
	"england", "ethiopia", "france", "inca_empire", "japan", "joseon_korea", "kongo", "mamluk_sultanate",
	"ming_china", "morocco", "muscovy", "ottoman_empire", "poland_lithuania", "portugal", "safavid_persia",
	"songhai", "venice", "vijayanagara",
}

func repositoryContent(t *testing.T) *content.Set {
	t.Helper()
	set, err := content.Load(os.DirFS("../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// TestRepositoryNations checks that the real content is complete for every playable nation. That
// each has a source is a rule of Load.
func TestRepositoryNations(t *testing.T) {
	set := repositoryContent(t)
	leanings := map[string]int{}
	for _, key := range playable {
		n, ok := set.Nations.Get(key)
		if !ok {
			t.Errorf("%s is missing", key)
			continue
		}
		if len(n.Rulers) == 0 {
			t.Errorf("%s has no ruler", key)
		}
		leanings[n.Leaning.Kind]++
		for _, r := range n.Rulers {
			if r.From > 1500 && !n.Ahistorical {
				t.Errorf("%s: %s ruled only from %d, but nothing says that this is ahistorical", key, r.Name, r.From)
			}
		}
		// A second source guards against a mistake in one encyclopedia.
		if !slices.ContainsFunc(n.Sources, func(s string) bool { return !strings.HasPrefix(s, "Wikipedia") }) {
			t.Errorf("%s cites only Wikipedia", key)
		}
		for _, s := range slices.Concat(n.Sources, n.Leaning.Sources) {
			if strings.HasPrefix(s, "Wikipedia") && !strings.Contains(s, "(revision ") {
				t.Errorf("%s: no revision in %s", key, s)
			}
		}
		// Foreign provinces cost more to govern, so a misspelt culture would punish the nation.
		if !slices.ContainsFunc(n.Provinces, func(ref content.ProvinceRef) bool {
			p, _ := set.Map.Get(string(ref))
			return p.Culture == n.Culture
		}) {
			t.Errorf("%s has the culture %q, but none of its provinces do", key, n.Culture)
		}
	}
	for _, kind := range content.Leanings {
		if leanings[kind] < 2 {
			t.Errorf("%d nations have the leaning %s, want several", leanings[kind], kind)
		}
	}
}

// TestRepositoryStartingTechs checks the starting technologies of the playable nations without relying on
// the checks of Load. The table of head starts in docs/design/world-and-history.md must match this one.
func TestRepositoryStartingTechs(t *testing.T) {
	set := repositoryContent(t)
	want := map[string]content.TechRef{
		"austria": "imperial_post", "ayutthaya": "deep_water_rice", "aztec_triple_alliance": "chinampa_farming",
		"castile_and_aragon": "merino_wool", "delhi_sultanate": "persian_wheel_irrigation", "denmark": "sound_toll",
		"england": "broadcloth_finishing", "ethiopia": "highland_plough_farming", "france": "standing_cavalry_companies",
		"inca_empire": "royal_road", "japan": "tatara_steelmaking", "joseon_korea": "metal_movable_type",
		"kongo": "raffia_cloth", "mamluk_sultanate": "furusiyya", "ming_china": "gunpowder", "morocco": "fine_leather",
		"muscovy": "service_estate_cavalry", "ottoman_empire": "janissary_corps", "poland_lithuania": "river_grain_trade",
		"portugal": "ocean_going_caravel", "safavid_persia": "carpet_workshops", "songhai": "niger_river_fleet",
		"venice": "double_entry_banking", "vijayanagara": "crucible_steel",
	}
	knownBy := map[content.TechRef][]string{}
	least, most := int64(math.MaxInt64), int64(0)
	for _, key := range playable {
		n, _ := set.Nations.Get(key)
		if n.HeadStart == "" || n.HeadStart != want[key] {
			t.Errorf("the head start of %s is %q, want %q", key, n.HeadStart, want[key])
		}
		value := int64(0)
		for _, ref := range set.StartingTechs(n) {
			tech, _ := set.Techs.Get(string(ref))
			if tech.AvailableFrom > 1500 {
				t.Errorf("%s knows %s, which dates from %d", key, ref, tech.AvailableFrom)
			}
			knownBy[ref] = append(knownBy[ref], key)
			if !tech.Common {
				p, _ := set.Balance.Get(content.TechValuePrefix + string(ref))
				value += p.Value
			}
		}
		least, most = min(least, value), max(most, value)
	}
	if least <= 0 || most*100 > least*105 {
		t.Errorf("the starting packages are worth from %d to %d, which is over 5%% apart", least, most)
	}
	// Each nation has exactly one technology that no other nation knows: its head start.
	exclusive := map[string][]content.TechRef{}
	for ref, nations := range knownBy {
		if len(nations) == 1 {
			exclusive[nations[0]] = append(exclusive[nations[0]], ref)
		}
	}
	for _, key := range playable {
		if got := exclusive[key]; !slices.Equal(got, []content.TechRef{want[key]}) {
			t.Errorf("only %s knows %v, want just %s", key, got, want[key])
		}
	}
	// Whatever is old enough is known to someone, so that no technology of the time is lost.
	for key, tech := range set.Techs.All() {
		if tech.AvailableFrom <= 1500 && len(knownBy[content.TechRef(key)]) == 0 {
			t.Errorf("nobody knows %s, although it dates from %d", key, tech.AvailableFrom)
		}
	}
}

// TestRepositoryWorld builds a world in which every playable nation takes part. World.New checks
// that no province has two owners.
func TestRepositoryWorld(t *testing.T) {
	set := repositoryContent(t)
	w, err := world.New(set, playable)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for n := range w.Nations() {
		count++
		capital, ok := w.Province(n.Capital)
		if !ok || capital.Owner != n.ID || capital.Town == 0 {
			t.Errorf("the capital of %s is %+v", n.Key, capital)
		}
	}
	if want := len(playable) + len(minor); count != want {
		t.Errorf("%d nations take part, want %d", count, want)
	}
}

// minor lists the minor nations of the content.
var minor = []string{
	"aceh", "adal", "bahmani_sultanate", "bengal", "benin", "bornu", "brunei", "calicut", "dai_viet", "florence",
	"gajapati_empire", "genoa", "gujarat", "hafsid_sultanate", "hanthawaddy", "hormuz", "hungary", "kartli", "kiche",
	"kilwa", "kotte", "malacca", "mali", "mapuche", "maynila_and_tondo", "mewar", "moldavia", "muisca", "mutapa",
	"naples", "papal_states", "peten_itza", "purepecha", "ryukyu", "scotland", "sulu", "swiss_confederacy",
	"tahirid_yemen", "ternate", "teutonic_order", "timurid_khorasan", "tlemcen", "tutul_xiu", "wallachia",
}

// TestEveryProvinceHasPeople checks that no land counts as empty: a province has an owner, or a people that a
// source names.
func TestEveryProvinceHasPeople(t *testing.T) {
	set := repositoryContent(t)
	owned := map[content.ProvinceRef]bool{}
	for _, n := range set.Nations.All() {
		for _, ref := range n.Provinces {
			owned[ref] = true
		}
	}
	nobody := regexp.MustCompile(`^$|(^|_)(empty|nobody|none|unclaimed|uninhabited|unknown|wilderness)(_|$)`)
	free := 0
	for key, p := range set.Map.All() {
		if p.Type != "land" || owned[content.ProvinceRef(key)] {
			continue
		}
		free++
		if nobody.MatchString(p.Culture) || len(p.Sources) == 0 {
			t.Errorf("%s has no owner, and its people are %q by %d sources", key, p.Culture, len(p.Sources))
		}
	}
	if free == 0 {
		t.Error("every province has an owner, so this test checked nothing")
	}
}

// TestRepositoryMinorNations checks what the rules of Load do not.
func TestRepositoryMinorNations(t *testing.T) {
	set := repositoryContent(t)
	if len(minor) < 40 {
		t.Errorf("%d minor nations, want at least 40", len(minor))
	}
	var got, seats []string
	for key, n := range set.Nations.All() {
		if !n.Minor {
			continue
		}
		got = append(got, key)
		if !slices.ContainsFunc(n.Sources, func(s string) bool { return !strings.HasPrefix(s, "Wikipedia") }) {
			t.Errorf("%s cites only Wikipedia", key)
		}
		for _, s := range n.Sources {
			if !strings.Contains(s, "(revision ") {
				t.Errorf("%s: no revision in %s", key, s)
			}
		}
		for _, r := range n.Rulers {
			if r.From > 1500 {
				t.Errorf("%s: %s ruled only from %d", key, r.Name, r.From)
			}
		}
		// Its provinces may have other cultures too, but a culture that none of them has is misspelt.
		if !slices.ContainsFunc(n.Provinces, func(ref content.ProvinceRef) bool {
			p, _ := set.Map.Get(string(ref))
			return p.Culture == n.Culture
		}) {
			t.Errorf("%s has the culture %q, but none of its provinces do", key, n.Culture)
		}
	}
	for key := range set.Playable() {
		seats = append(seats, key)
	}
	if !slices.Equal(got, minor) || !slices.Equal(seats, playable) {
		t.Errorf("minor nations %v and playable ones %v", got, seats)
	}
}

func minorNation(key, provinces, more string) string {
	return "- {key: " + key + ", name: N, culture: test, sources: [\"Test fixture, not a real source\"], minor: true, provinces: [" +
		provinces + "]" + more + "}\n"
}

func TestMinorNationRules(t *testing.T) {
	const free, alsoFree, taken = "province_2_2", "province_3_2", "province_1_0"
	for name, tt := range map[string]struct {
		yaml string
		want []string
	}{
		"valid":       {minorNation("small", free, ", capital: "+free), nil},
		"no capital":  {minorNation("small", "", ""), []string{"a minor nation needs one"}},
		"has a start": {minorNation("small", free, ", capital: "+free+", head_start: wheel, regional: [wheel]"), []string{"head_start: a minor", "regional: a minor"}},
		"has a leaning": {
			minorNation("small", free, ", capital: "+free+", leaning: {kind: trade, reason: R, sources: [B]}"), []string{"leaning: a minor nation has no bot"},
		},
		"land of a player": {
			minorNation("small", free+", "+taken, ", capital: "+free), []string{`provinces[1]: "province_1_0" belongs to "nation_b"`},
		},
		"land of another": {
			minorNation("small", free, ", capital: "+free) + minorNation("tiny", alsoFree+", "+free, ", capital: "+alsoFree),
			[]string{`provinces[1]: "province_2_2" belongs to "small"`},
		},
	} {
		files := worldtest.Files()
		files["nations/minor.yaml"] = &fstest.MapFile{Data: []byte(tt.yaml)}
		_, err := content.Load(files)
		if (err == nil) != (tt.want == nil) {
			t.Errorf("%s: %v", name, err)
		}
		for _, want := range tt.want {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %v, want %q", name, err, want)
			}
		}
	}
}

func TestMostMinorNations(t *testing.T) {
	load := func(count int) error {
		var b strings.Builder
		for i := range count {
			// All in one province, which is another problem than their number.
			b.WriteString(minorNation(fmt.Sprintf("small_%c%c", 'a'+i/26, 'a'+i%26), "province_2_2", ", capital: province_2_2"))
		}
		files := worldtest.Files()
		files["nations/minor.yaml"] = &fstest.MapFile{Data: []byte(b.String())}
		_, err := content.Load(files)
		return err
	}
	const problem = "at most 47 minor nations"
	if err := load(content.MostMinorNations); strings.Contains(err.Error(), problem) {
		t.Error(err)
	}
	if err := load(content.MostMinorNations + 1); !strings.Contains(err.Error(), problem) {
		t.Error(err)
	}
}

func TestEventsHaveNoMinorActors(t *testing.T) {
	files := fstest.MapFS{}
	if err := fs.WalkDir(os.DirFS("../../../content"), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile("../../../content/" + name) //nolint:gosec // A file of the repository.
		files[name] = &fstest.MapFile{Data: data}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	files["events/test.yaml"] = &fstest.MapFile{Data: []byte(`- key: test_event
  name: Test
  sources: ["Test fixture, not a real source"]
  text: Test
  window: {from: 1500, to: 1500}
  actors: [venice, kilwa]
  effects: [{kind: transfer_money, nation: venice, other: kilwa, money: 100}]
`)}
	if _, err := content.Load(files); err == nil || !strings.Contains(err.Error(), `actors[1]: "kilwa" is a minor nation`) {
		t.Errorf("Load() = %v", err)
	}
}
