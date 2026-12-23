package content

import "testing"

func TestRiverRules(t *testing.T) {
	// a and b are next to each other, as are b and c, the latter only across a row. d is far away.
	const places = "- {key: a, name: A, sources: [Test], type: land, culture: test, town: {name: T, row: 1, col: 359}, tiles: [{row: 1, col: 359, terrain: p}]}\n" +
		"- {key: b, name: B, sources: [Test], type: land, culture: test, town: {name: T, row: 1, col: 0}, tiles: [{row: 1, col: 0, terrain: p}]}\n" +
		"- {key: c, name: C, sources: [Test], type: land, culture: test, town: {name: T, row: 2, col: 1}, tiles: [{row: 2, col: 1, terrain: p}]}\n" +
		"- {key: d, name: D, sources: [Test], type: land, culture: test, town: {name: T, row: 9, col: 9}, tiles: [{row: 9, col: 9, terrain: p}]}\n" +
		"- {key: sea, name: S, sources: [Test], type: sea, tiles: [{row: 1, col: 1, terrain: c}]}\n"
	const at = "map/rivers/a.yaml:1: "
	const start = "- {key: r, name: R, sources: [Test], provinces: "
	for name, tt := range map[string]struct {
		river string
		want  []string
	}{
		"valid":            {start + "[a, b, c]}\n", nil},
		"the other way":    {start + "[c, b, a]}\n", nil},
		"no source":        {"- {key: r, name: R, provinces: [a, b]}\n", []string{at + `missing field "sources"`}},
		"one province":     {start + "[a]}\n", []string{at + "provinces: a river links at least two"}},
		"unknown province": {start + "[a, moon]}\n", []string{at + `provinces[1]: no entry "moon" in map`}},
		"not neighbours":   {start + "[a, d]}\n", []string{at + `provinces[1]: "d" is not next to "a"`}},
		"twice":            {start + "[a, b, a]}\n", []string{at + `provinces[2]: "a" is listed more than once`}},
		"the sea":          {start + "[b, sea]}\n", []string{at + `provinces[1]: "sea" is a sea zone`}},
	} {
		t.Run(name, func(t *testing.T) {
			fsys := files("map/a.yaml", places, "map/rivers/a.yaml", tt.river)
			if tt.want == nil {
				if set := mustLoad(t, fsys); set.Rivers.Len() != 1 {
					t.Errorf("%d rivers", set.Rivers.Len())
				}
				return
			}
			wantProblems(t, fsys, tt.want...)
		})
	}
}

func TestRepositoryRivers(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	if n := set.Rivers.Len(); n < 15 || n > 25 {
		t.Errorf("%d rivers, want 15 to 25", n)
	}
}
