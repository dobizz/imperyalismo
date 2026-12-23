package content

import "testing"

func TestGoodRules(t *testing.T) {
	tests := []struct {
		name, fields string
		want         []string
	}{
		{"unknown tier", "tier: rare", []string{"tier: must be food, raw, regional, precious, material or finished"}},
		{"regional without deposit", "tier: regional", []string{"deposit: a regional good needs a deposit"}},
		{"precious without deposit", "tier: precious", []string{"deposit: a precious good needs a deposit"}},
		{"material with deposit", "tier: material, deposit: hidden", []string{"deposit: not allowed on a good that is made by a recipe"}},
		{"finished with deposit", "tier: finished, deposit: visible", []string{"deposit: not allowed on a good that is made by a recipe"}},
		{"unknown deposit", "tier: raw, deposit: deep", []string{"deposit: must be visible or hidden"}},
		{"unknown start", "tier: raw, start: maybe", []string{"start: must be staple or speciality"}},
		{"staple with deposit", "tier: raw, deposit: visible, start: staple", []string{"start: a staple must be a natural good that needs no deposit"}},
		{"made staple", "tier: material, start: staple", []string{"start: a staple must be a natural good that needs no deposit"}},
		{"speciality without deposit", "tier: raw, start: speciality", []string{"start: a speciality needs a deposit"}},
		{"negative coin value", "tier: precious, deposit: hidden, coin_value: -1", []string{"coin_value: must not be negative"}},
		{"coin value elsewhere", "tier: raw, coin_value: 1", []string{"coin_value: only allowed on precious goods"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := make([]string, 0, len(tt.want))
			for _, w := range tt.want {
				want = append(want, "goods/a.yaml:1: "+w)
			}
			wantProblems(t, files("goods/a.yaml", "- {key: a, name: A, "+tt.fields+"}"), want...)
		})
	}
}

func TestBuildingRules(t *testing.T) {
	const (
		goods = "- {key: x, name: X, tier: raw}\n"
		ok    = "cost: {money: 1}, build_time: 1"
	)
	tests := []struct {
		name, fields string
		want         []string
	}{
		{"no purpose", ok, []string{"a building needs extracts, recipes or a role"}},
		{"unknown role", ok + ", role: palace", []string{"role: must be governor, road, port or fort"}},
		{"no time", "cost: {money: 1}, build_time: 0, role: port", []string{"build_time: must be greater than 0"}},
		{"negative upkeep", ok + ", upkeep: -1, role: port", []string{"upkeep: must not be negative"}},
		{"free", "cost: {money: 0}, build_time: 1, role: port", []string{"cost.money: must be greater than 0"}},
		{"sea terrain", ok + ", terrain: pc, role: port", []string{"terrain: 'c' is not a land terrain letter"}},
		{"terrain that is not a letter", ok + ", terrain: é, role: port", []string{"terrain: 'é' is not a land terrain letter"}},
		{"repeated terrain", ok + ", terrain: pap, role: port", []string{"terrain: 'p' is listed more than once"}},
		{
			"repeated cost", "cost: {money: 1, goods: [{good: x, amount: 1}, {good: x, amount: 1}]}, build_time: 1, role: port",
			[]string{`cost.goods: good "x" is listed more than once`},
		},
		{
			"repeated extraction", ok + ", extracts: [{good: x, amount: 1, labour: 1}, {good: x, amount: 1, labour: 1}]",
			[]string{`extracts: good "x" is listed more than once`},
		},
		{"empty extraction", ok + ", extracts: [{good: x, amount: 0, labour: 0}]", []string{
			"extracts[0].amount: must be greater than 0",
			"extracts[0].labour: must be greater than 0",
		}},
		{
			"recipe without labour", ok + ", recipes: [{inputs: [{good: x, amount: 1}], outputs: [{good: x, amount: 1}], labour: 0}]",
			[]string{"recipes[0].labour: must be greater than 0"},
		},
		{
			"recipe from nothing", ok + ", recipes: [{inputs: [], outputs: [{good: x, amount: 1}], labour: 1}]",
			[]string{"recipes[0].inputs: must have at least one item"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := make([]string, 0, len(tt.want))
			for _, w := range tt.want {
				want = append(want, "buildings/a.yaml:1: "+w)
			}
			wantProblems(t, files("goods/a.yaml", goods, "buildings/a.yaml", "- {key: a, name: A, "+tt.fields+"}"), want...)
		})
	}
}

// TestEconomyRules starts from a camp that extracts wood and adds one flaw at a time.
func TestEconomyRules(t *testing.T) {
	const (
		wood  = "- {key: wood, name: W, tier: raw}\n"
		camp  = "- {key: camp, name: C, cost: {money: 1}, build_time: 1, extracts: [{good: wood, amount: 1, labour: 1}]}\n"
		start = "- {key: b, name: B, build_time: 1, "
	)
	made := func(key string) string { return "- {key: " + key + ", name: M, tier: material}\n" }
	recipe := func(in, out string) string { return "{inputs: [" + in + "], outputs: [" + out + "], labour: 1}" }
	tests := []struct {
		name, goods, building string
		want                  []string
	}{
		{
			"extracted material", made("plank"), start + "cost: {money: 1}, extracts: [{good: plank, amount: 1, labour: 1}]}",
			[]string{`buildings/a.yaml:2: extracts[0]: "plank" is a material good, which only a recipe can make`},
		},
		{
			"made raw good", "- {key: ore, name: O, tier: raw}\n",
			start + "cost: {money: 1}, recipes: [" + recipe("{good: wood, amount: 1}", "{good: ore, amount: 1}") + "]}",
			[]string{`buildings/a.yaml:2: recipes[0]: "ore" is a raw good, which a recipe cannot make`},
		},
		{
			"undecided extraction", "- {key: ore, name: O, tier: raw, deposit: hidden}\n",
			start + "cost: {money: 1}, extracts: [{good: ore, amount: 1, labour: 1}, {good: wood, amount: 1, labour: 1}]}",
			[]string{`buildings/a.yaml:2: extracts[1]: "wood" needs no deposit, so it must be the only good of its building`},
		},
		{
			"good without a source", made("plank"), "",
			[]string{`goods/a.yaml:2: "plank" can never be obtained from a building that can be built`},
		},
		{
			"building that costs its own product", made("plank"),
			start + "cost: {money: 1, goods: [{good: plank, amount: 1}, {good: wood, amount: 1}]}, recipes: [" +
				recipe("{good: wood, amount: 2}", "{good: plank, amount: 1}") + "]}",
			[]string{
				`buildings/a.yaml:2: can never be built, because its cost includes "plank", which cannot be obtained first`,
				`goods/a.yaml:2: "plank" can never be obtained from a building that can be built`,
			},
		},
		{
			"recipe that needs its own product", made("plank"),
			start + "cost: {money: 1}, recipes: [" +
				recipe("{good: wood, amount: 2}, {good: plank, amount: 1}", "{good: plank, amount: 2}") + "]}",
			[]string{
				`buildings/a.yaml:2: recipes[0]: a recipe loop leads from "plank" back to "plank"`,
				`goods/a.yaml:2: "plank" can never be obtained from a building that can be built`,
			},
		},
		{
			"loop that gains goods", made("plank") + made("board"),
			start + "cost: {money: 1}, recipes: [" + recipe("{good: wood, amount: 1}", "{good: plank, amount: 1}") + ", " +
				recipe("{good: plank, amount: 1}", "{good: board, amount: 2}") + ", " +
				recipe("{good: board, amount: 1}", "{good: plank, amount: 1}") + "]}",
			[]string{
				`buildings/a.yaml:2: recipes[1]: a recipe loop leads from "board" back to "plank"`,
				`buildings/a.yaml:2: recipes[2]: a recipe loop leads from "plank" back to "board"`,
			},
		},
		{
			// Each loop alone returns 0.6 of the plank, but both together return 1.2.
			"split output that gains goods", made("plank") + made("board") + made("chip"),
			start + "cost: {money: 1}, recipes: [" + recipe("{good: wood, amount: 1}", "{good: plank, amount: 1}") + ", " +
				recipe("{good: plank, amount: 10}", "{good: board, amount: 10}, {good: chip, amount: 10}") + ", " +
				recipe("{good: board, amount: 10}", "{good: plank, amount: 6}") + ", " +
				recipe("{good: chip, amount: 10}", "{good: plank, amount: 6}") + "]}",
			[]string{
				`buildings/a.yaml:2: recipes[1]: a recipe loop leads from "board" back to "plank"`,
				`buildings/a.yaml:2: recipes[1]: a recipe loop leads from "chip" back to "plank"`,
				`buildings/a.yaml:2: recipes[2]: a recipe loop leads from "plank" back to "board"`,
				`buildings/a.yaml:2: recipes[3]: a recipe loop leads from "plank" back to "chip"`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantProblems(t, files("goods/a.yaml", wood+tt.goods, "buildings/a.yaml", camp+tt.building), tt.want...)
		})
	}
	t.Run("two ways to one good are not a loop", func(t *testing.T) {
		mustLoad(t, files("goods/a.yaml", wood+made("plank")+made("board"), "buildings/a.yaml", camp+
			start+"cost: {money: 1}, recipes: ["+recipe("{good: wood, amount: 1}", "{good: plank, amount: 1}")+", "+
			recipe("{good: wood, amount: 1}, {good: plank, amount: 1}", "{good: board, amount: 3}")+"]}"))
	})
}
