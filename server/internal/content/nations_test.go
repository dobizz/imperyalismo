package content_test

import (
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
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
	for _, key := range playable {
		n, ok := set.Nations.Get(key)
		if !ok {
			t.Errorf("%s is missing", key)
			continue
		}
		if len(n.Rulers) == 0 {
			t.Errorf("%s has no ruler", key)
		}
		for _, r := range n.Rulers {
			if r.From > 1500 && !n.Ahistorical {
				t.Errorf("%s: %s ruled only from %d, but nothing says that this is ahistorical", key, r.Name, r.From)
			}
		}
		// A second source guards against a mistake in one encyclopedia.
		if !slices.ContainsFunc(n.Sources, func(s string) bool { return !strings.HasPrefix(s, "Wikipedia") }) {
			t.Errorf("%s cites only Wikipedia", key)
		}
		for _, s := range n.Sources {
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
	if count != 24 {
		t.Errorf("%d nations take part, want 24", count)
	}
}
