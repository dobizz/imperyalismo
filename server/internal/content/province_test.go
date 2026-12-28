package content

import "testing"

func TestProvinceRules(t *testing.T) {
	const (
		head = "- key: a\n  name: A\n  " + source
		land = head + "  type: land\n  culture: c\n  town: {name: T, row: 1, col: 5}\n"
		sea  = head + "  type: sea\n"
		ok   = "  tiles: [{row: 1, col: 5, terrain: p}]\n"
	)
	tests := []struct {
		name, yaml string
		want       []string
	}{
		{"unknown type", head + "  type: air\n" + ok, []string{"map/a.yaml:4: type: must be land or sea"}},
		{"land without culture and town", head + "  type: land\n" + ok, []string{
			"map/a.yaml:1: culture: a land province needs a culture",
			"map/a.yaml:1: town: a land province needs a town",
		}},
		{
			"town before its tiles", land + "  tiles: [{row: 1, col: 6, terrain: pp}]\n",
			[]string{"map/a.yaml:6: town: the town is not on a tile of its province"},
		},
		{
			"town after its tiles", land + "  tiles: [{row: 1, col: 3, terrain: pp}]\n",
			[]string{"map/a.yaml:6: town: the town is not on a tile of its province"},
		},
		{
			"town in another row", land + "  tiles: [{row: 2, col: 5, terrain: p}]\n",
			[]string{"map/a.yaml:6: town: the town is not on a tile of its province"},
		},
		{"sea with culture and town", sea + "  culture: c\n  town: {name: T, row: 1, col: 5}\n  tiles: [{row: 1, col: 5, terrain: o}]\n", []string{
			"map/a.yaml:5: culture: only allowed on land",
			"map/a.yaml:6: town: only allowed on land",
		}},
		{
			"sea terrain on land", land + "  tiles: [{row: 1, col: 5, terrain: pc}]\n",
			[]string{"map/a.yaml:7: tiles: row 1 has sea terrain in a land province"},
		},
		{
			"land terrain at sea", sea + "  tiles: [{row: 1, col: 5, terrain: op}]\n",
			[]string{"map/a.yaml:5: tiles: row 1 has land terrain in a sea province"},
		},
		{"off the map", sea + "  tiles: [{row: 150, col: 360, terrain: o}, {row: -1, col: -1, terrain: o}]\n", []string{
			"map/a.yaml:5: tiles[0].col: must be from 0 to 359",
			"map/a.yaml:5: tiles[0].row: must be from 0 to 149",
			"map/a.yaml:5: tiles[1].col: must be from 0 to 359",
			"map/a.yaml:5: tiles[1].row: must be from 0 to 149",
		}},
		{
			"past the edge", sea + "  tiles: [{row: 1, col: 359, terrain: oo}]\n",
			[]string{"map/a.yaml:5: tiles[0].terrain: runs past the eastern edge of the map"},
		},
		{
			"unknown terrain", sea + "  tiles: [{row: 1, col: 5, terrain: ox}]\n",
			[]string{"map/a.yaml:5: tiles[0].terrain: has an unknown terrain letter"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { wantProblems(t, files("map/a.yaml", tt.yaml), tt.want...) })
	}
	t.Run("last column and row", func(t *testing.T) {
		mustLoad(t, files("map/a.yaml", sea+"  tiles: [{row: 149, col: 359, terrain: o}]\n"))
	})
}

func TestNationCapital(t *testing.T) {
	const (
		places = "- key: a\n  name: A\n  " + source + "  type: sea\n  tiles: [{row: 1, col: 5, terrain: o}]\n"
		nation = "- key: n\n  name: N\n  culture: c\n  leaning: {kind: trade, reason: R, sources: [B]}\n  " + source
	)
	const notOwned = "capital: must be one of the nation's provinces"
	wantProblems(t, files("map/a.yaml", places, "nations/n.yaml", nation+"  capital: a\n"), "nations/n.yaml:6: "+notOwned)
	wantProblems(t, files("map/a.yaml", places, "nations/n.yaml", nation+"  provinces: [a]\n"), "nations/n.yaml:1: "+notOwned)
	wantProblems(t, files("map/a.yaml", places, "nations/n.yaml", nation+"  capital: b\n  provinces: [b]\n"),
		`nations/n.yaml:6: capital: no entry "b" in map`, `nations/n.yaml:7: provinces[0]: no entry "b" in map`)
}

func TestNationRules(t *testing.T) {
	const (
		start = "- key: n\n  name: N\n"
		head  = "- key: n\n  name: N\n  leaning: {kind: trade, reason: R, sources: [B]}\n"
	)
	for _, tt := range []struct {
		name, yaml string
		want       []string
	}{
		{"nothing but a key and name", start, []string{
			"nations/n.yaml:1: leaning: a nation that a player can have needs one",
			`nations/n.yaml:1: missing field "culture"`,
			`nations/n.yaml:1: missing field "sources"`,
		}},
		{"no sources", head + "  culture: c\n  sources: []\n", []string{"nations/n.yaml:5: sources: must have at least one item"}},
		{"empty ruler", head + "  culture: c\n  " + source + "  rulers: [{}]\n", []string{
			`nations/n.yaml:6: missing field "rulers[0].from"`,
			`nations/n.yaml:6: missing field "rulers[0].name"`,
			`nations/n.yaml:6: missing field "rulers[0].title"`,
		}},
		{
			"bad year", head + "  culture: c\n  " + source + "  rulers:\n    - {name: R, title: King, from: 0}\n",
			[]string{"nations/n.yaml:7: rulers[0].from: must be greater than 0"},
		},
		{"unknown leaning", start + "  culture: c\n  " + source + "  leaning: {kind: sloth, reason: R, sources: [B]}\n", []string{
			"nations/n.yaml:5: leaning.kind: must be one of caution, diplomacy, expansion, learning, trade",
		}},
		{"leaning without a source", start + "  culture: c\n  " + source + "  leaning: {kind: trade, reason: R}\n", []string{
			`nations/n.yaml:5: missing field "leaning.sources"`,
		}},
		{"leaning without a reason", start + "  culture: c\n  " + source + "  leaning: {kind: trade, sources: []}\n", []string{
			"nations/n.yaml:5: leaning.sources: must have at least one item", `nations/n.yaml:5: missing field "leaning.reason"`,
		}},
	} {
		t.Run(tt.name, func(t *testing.T) { wantProblems(t, files("nations/n.yaml", tt.yaml), tt.want...) })
	}
	t.Run("no known ruler", func(t *testing.T) {
		mustLoad(t, files("nations/n.yaml", head+"  culture: c\n  "+source))
	})
}
