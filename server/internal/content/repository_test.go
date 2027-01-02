package content

import (
	"io/fs"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// These tests check the real game data against docs/design/gameplay.md. Rules that any content must
// follow are in Load.

func repositoryFS(t *testing.T) fs.FS {
	t.Helper()
	root, err := os.OpenRoot("../../../content")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root.FS()
}

// TestRepositoryContent keeps the real game data loadable. Load itself proves that every good can
// be obtained and that no recipe loop exists.
func TestRepositoryContent(t *testing.T) { mustLoad(t, repositoryFS(t)) }

func TestRepositoryGoods(t *testing.T) {
	want := map[string]string{
		TierFood:     "fish grain livestock",
		TierRaw:      "coal copper cotton horses iron_ore saltpeter sulfur timber tin wool",
		TierRegional: "cacao coffee furs porcelain_clay silk spices sugar tea tobacco",
		TierPrecious: "gems gold silver",
		TierMaterial: "bronze fabric gunpowder iron lumber paper steel",
		TierFinished: "arms cannon clothing furniture porcelain refined_sugar tools",
	}
	got := map[string]string{}
	for key, good := range mustLoad(t, repositoryFS(t)).Goods.All() {
		got[good.Tier] = strings.TrimSpace(got[good.Tier] + " " + key)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("goods = %v\nwant %v", got, want)
	}
}

// TestRepositoryTexts lists what still has no text, so that nobody takes the encyclopedia for complete.
func TestRepositoryTexts(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	empty := map[Kind][]string{}
	check := func(kind Kind, key, text string, sources []string) {
		if text == "" {
			empty[kind] = append(empty[kind], key)
			return
		}
		if len(sources) == 0 {
			t.Errorf("%s %s has no source", kind, key)
		}
		for paragraph := range strings.SplitSeq(text, "\n") {
			if !strings.HasSuffix(paragraph, ".") || strings.TrimSpace(paragraph) != paragraph || strings.Contains(paragraph, "  ") {
				t.Errorf("%s %s has a paragraph that is no whole sentence: %q", kind, key, paragraph)
			}
		}
	}
	for key, g := range set.Goods.All() {
		check(KindGoods, key, g.Text, g.Sources)
	}
	for key, n := range set.Nations.All() {
		check(KindNations, key, n.Text, n.Sources)
	}
	for key, tech := range set.Techs.All() {
		check(KindTechs, key, tech.Text, tech.Sources)
	}
	for key, topic := range set.Topics.All() {
		check(KindTopics, key, topic.Text, topic.Sources)
	}
	want := map[Kind][]string{
		// Their sources could not be opened when the texts were written.
		KindTechs: {"highland_plough_farming", "sweet_potato_cultivation"},
	}
	if !reflect.DeepEqual(empty, want) {
		t.Errorf("without a text: %v, want %v", empty, want)
	}
	// docs/design/world-and-history.md promises this one.
	if topic, ok := set.Topics.Get("trade_in_enslaved_people"); !ok || !topic.Ahistorical {
		t.Errorf("the trade in enslaved people = %+v", topic)
	}
}

func TestRepositoryExampleRecipes(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	type list = []Ingredient
	for output, want := range map[GoodRef][][2]list{
		"lumber":    {{{{"timber", 2000}}, {{"lumber", 1000}}}},
		"fabric":    {{{{"wool", 2000}}, {{"fabric", 1000}}}, {{{"cotton", 2000}}, {{"fabric", 1000}}}},
		"iron":      {{{{"iron_ore", 1000}, {"coal", 1000}}, {{"iron", 1000}}}},
		"bronze":    {{{{"copper", 1000}, {"tin", 1000}}, {{"bronze", 2000}}}},
		"gunpowder": {{{{"saltpeter", 2000}, {"sulfur", 1000}, {"coal", 1000}}, {{"gunpowder", 3000}}}},
	} {
		var got [][2]list
		for _, b := range set.Buildings.All() {
			for _, r := range b.Recipes {
				if slices.ContainsFunc(r.Outputs, func(i Ingredient) bool { return i.Good == output }) {
					got = append(got, [2]list{r.Inputs, r.Outputs})
				}
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("recipes for %s = %v, want %v", output, got, want)
		}
	}
}

// TestRepositoryGoodsAreUsed checks that each good is eaten, enjoyed, coined, worked, built with or used by units.
func TestRepositoryGoodsAreUsed(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	used := map[GoodRef]bool{}
	for _, b := range set.Buildings.All() {
		lists := [][]Ingredient{b.Cost.Goods}
		for _, r := range b.Recipes {
			lists = append(lists, r.Inputs)
		}
		for _, i := range slices.Concat(lists...) {
			used[i.Good] = true
		}
	}
	for _, u := range set.Units.All() {
		for _, i := range slices.Concat(u.Cost.Goods, u.Supplies) {
			used[i.Good] = true
		}
	}
	for key, good := range set.Goods.All() {
		if !used[GoodRef(key)] && good.Tier != TierFood && !good.Luxury && good.CoinValue == 0 {
			t.Errorf("%s has no use", key)
		}
	}
}

// TestRepositoryNeedsNoRareGoods checks that a nation without any regional or precious deposit can
// still construct every building and make every good that is not itself made of regional goods.
func TestRepositoryNeedsNoRareGoods(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	lacking := map[GoodRef]bool{}
	for key, good := range set.Goods.All() {
		if good.Tier == TierRegional || good.Tier == TierPrecious {
			lacking[GoodRef(key)] = true
		}
	}
	goods, buildings := obtainable(set, lacking)
	for key := range set.Buildings.All() {
		if !buildings[key] {
			t.Errorf("building %s needs a regional or precious good", key)
		}
	}
	for key, good := range set.Goods.All() {
		if want := good.Natural() && !lacking[GoodRef(key)] || !good.Natural() && key != "refined_sugar" && key != "porcelain"; goods[GoodRef(key)] != want {
			t.Errorf("%s: obtainable = %v, want %v", key, !want, want)
		}
	}
}

// TestRepositoryBalance checks the numbers that gameplay.md states.
func TestRepositoryBalance(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	for key, want := range map[string]int64{
		"province_building_slots":           8,
		"food_per_population":               1000,
		"labour_per_laborer":                1000,
		"labour_per_artisan":                2000,
		"labour_per_master":                 4000,
		"credit_limit_hours":                24,
		"bankruptcy_hours":                  24,
		"liquidation_price_maximum_percent": 300,
		"population_minimum":                1000,
		"recruitment_queue_limit":           8,
		"morale_loss_unpaid":                1,
		"morale_recovery_home":              100,
		"morale_recovery_away":              34,
		"morale_rest":                       1,
		"morale_rally":                      300,
		"rout_look_ticks":                   150,
		"combat_spread":                     30,
		"combat_least_strength":             50,
		"combat_least_morale":               50,
		"combat_morale_loss":                150,
		"combat_cover_hills":                75,
		"stack_limit_land":                  10,
		"stack_limit_sea":                   6,
		"engage_distance":                   3,
		"leash_distance":                    6,
		"guard_distance":                    2,
		"load_per_province":                 10,
		"load_per_population":               1,
		"load_distance_hexes":               5,
		"load_sea_distance_percent":         50,
		"load_new_province":                 10,
		"load_new_province_hours":           24,
		"load_foreign_culture":              5,
		"capacity_base":                     100,
		"unrest_decay_per_hour":             5,
		"capacity_per_governor_seat":        25,
		"tax_efficiency_minimum_percent":    20,
		"overextension_per_unrest":          10,
		"overextension_per_upkeep_percent":  2,
		"bot_easy_interval_ticks":           60 * 5,
		"bot_medium_interval_ticks":         20 * 5,
		"bot_hard_interval_ticks":           5 * 5,
		"bot_insane_interval_ticks":         1 * 5,
		"unrest_rebellion":                  100,
		"score_economy_net_worth":           40,
		"score_economy_income":              30,
		"score_economy_food_security":       15,
		"score_economy_luxury_supply":       15,
		"score_diplomacy_reputation":        30,
		"score_diplomacy_treaties":          25,
		"score_diplomacy_vassals":           25,
		"score_diplomacy_congress":          20,
		"score_military_strength":           40,
		"score_military_war":                40,
		"score_military_borders":            20,
		"score_military_war_full":           300,
		"score_supply_hours":                24,
		"score_delay_hours":                 6,
		"score_band_weak":                   200,
		"score_band_average":                400,
		"score_band_strong":                 600,
		"score_band_leading":                800,
		"score_season_days":                 30,
	} {
		if p, ok := set.Balance.Get(key); !ok || p.Value != want {
			t.Errorf("%s = %d (exists: %v), want %d", key, p.Value, ok, want)
		}
	}
}

// TestRepositoryLiquidationPrices checks that a bankrupt nation can sell every good, and that there is no price for more.
func TestRepositoryLiquidationPrices(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	prices := 0
	for key := range set.Balance.All() {
		if strings.HasPrefix(key, "liquidation_price_") {
			prices++
		}
	}
	for key := range set.Goods.All() {
		if p, ok := set.Balance.Get("liquidation_price_" + key); !ok || p.Value <= 0 {
			t.Errorf("%s has no price", key)
		}
	}
	if prices != set.Goods.Len()+1 { // And the limit.
		t.Errorf("%d numbers for %d goods", prices, set.Goods.Len())
	}
}

// TestRepositoryBalanceUnits checks that every balance key has a comment, which gives its unit.
func TestRepositoryBalanceUnits(t *testing.T) {
	fsys := repositoryFS(t)
	names, err := fs.Glob(fsys, "balance/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	keyLine, commented, keys := regexp.MustCompile(`\bkey:`), regexp.MustCompile(`^- key: \w+ # \w`), 0
	for _, name := range names {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if !keyLine.MatchString(line) || strings.HasPrefix(line, "#") {
				continue
			}
			keys++
			if !commented.MatchString(line) {
				t.Errorf("%s:%d: write the unit after the key: - key: name # unit", name, i+1)
			}
		}
	}
	if total := mustLoad(t, fsys).Balance.Len(); keys != total {
		t.Errorf("checked %d keys of %d", keys, total)
	}
}
