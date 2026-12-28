package content

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// techFiles returns a file with the given technologies, one on each line, and a file with their values.
// A technology without a branch, a source or a year gets one, and all are worth 100.
func techFiles(techs ...string) fstest.MapFS {
	var lines, values []string
	for _, tech := range techs {
		rest := strings.TrimPrefix(tech, "- {")
		for _, field := range []string{"available_from: 1400", "branch: warfare", "sources: [B]", "name: T"} {
			if name, _, _ := strings.Cut(field, ":"); !strings.Contains(rest, name+":") {
				rest = field + ", " + rest
			}
		}
		lines = append(lines, "- {"+rest)
		key := regexp.MustCompile(`key: (\w+)`).FindStringSubmatch(tech)[1]
		values = append(values, fmt.Sprintf("- {key: tech_value_%s, value: 100}", key))
	}
	return files("techs/a.yaml", strings.Join(lines, "\n"), "balance/values.yaml", strings.Join(values, "\n"))
}

func TestTechRules(t *testing.T) {
	tests := []struct {
		name, fields string
		want         []string
	}{
		{"year BC", "available_from: -10000", nil},
		{"last year", "available_from: 1800", nil},
		{"year 0", "available_from: 0", []string{"available_from: must be a year up to 1800, negative for BC and never 0"}},
		{"after the match", "available_from: 1801", []string{"available_from: must be a year up to 1800, negative for BC and never 0"}},
		{"unknown branch", "branch: magic", []string{"branch: must be agriculture, industry, seafaring, warfare, statecraft"}},
		{"unexplained", "ahistorical: true", []string{"ahistorical: an ahistorical entry needs an explanation"}},
		{"common", "common: true", nil},
		{"common with an effect", "common: true, effects: [{kind: output, good: x, percent: 5}]", []string{
			"effects: not allowed on a common technology, which changes nothing between nations",
		}},
		{"different effects", "effects: [{kind: output, good: x, percent: 5}, {kind: unit, class: navy, stat: speed, percent: 5}, {kind: unit, class: navy, stat: cost, percent: 5}]", nil},
		{"repeated effect", "effects: [{kind: output, good: x, percent: 5}, {kind: output, good: x, percent: 6}]", []string{
			"effects: item 1 changes the same thing as an earlier one",
		}},
		{"unknown kind", "effects: [{kind: magic, percent: 5}]", []string{
			"effects[0].kind: must be unlock_unit, unlock_building, balance, output or unit",
		}},
		{"missing fields", "effects: [{kind: unit, class: navy}]", []string{
			"effects[0].stat: needed, and not 0, for an effect of kind unit",
			"effects[0].percent: needed, and not 0, for an effect of kind unit",
		}},
		{"zero percent", "effects: [{kind: output, good: x, percent: 0}]", []string{"effects[0].percent: needed, and not 0, for an effect of kind output"}},
		{"field of another kind", "effects: [{kind: output, good: x, percent: 5, class: navy}]", []string{
			"effects[0].class: not allowed for an effect of kind output",
		}},
		{"limits", "effects: [{kind: output, good: x, percent: -50}, {kind: unit, class: navy, stat: strength, percent: 100}]", nil},
		{"below the limit", "effects: [{kind: output, good: x, percent: -51}]", []string{"effects[0].percent: must be from -50 to 100"}},
		{"above the limit", "effects: [{kind: output, good: x, percent: 101}]", []string{"effects[0].percent: must be from -50 to 100"}},
		{"number of a nation", "effects: [{kind: balance, number: capacity_base, percent: 10}]", nil},
		{"number of the match", "effects: [{kind: balance, number: rule, percent: 10}]", []string{
			"effects[0].number: must be " + strings.Join(nationNumbers, ", "),
		}},
		{"lost in rounding", "effects: [{kind: balance, number: credit_limit_hours, percent: 10}]", []string{
			`effects[0]: 10% of "credit_limit_hours", which is 24, is not a whole number`,
		}},
		{"unknown class and stat", "effects: [{kind: unit, class: magic, stat: luck, percent: 5}]", []string{
			"effects[0].class: must be infantry, ranged, cavalry, artillery, navy, transport",
			"effects[0].stat: must be cost, upkeep, recruit_time, strength, speed",
		}},
		{"unknown references", "effects: [{kind: output, good: y, percent: 5}, {kind: balance, number: tax_per_population, percent: 5}, {kind: unlock_unit, unit: y}, {kind: unlock_building, building: y}]", []string{
			`effects[0].good: no entry "y" in goods`,
			`effects[1].number: no entry "tax_per_population" in balance`,
			`effects[2].unit: no entry "y" in units`,
			`effects[3].building: no entry "y" in buildings`,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := techFiles("- {key: a, " + tt.fields + "}")
			for name, file := range files("goods/a.yaml", unitGoods, "buildings/a.yaml", unitCamp, "balance/a.yaml",
				"- {key: capacity_base, value: 100}\n- {key: credit_limit_hours, value: 24}\n- {key: rule, value: 100}\n") {
				fsys[name] = file
			}
			if tt.want == nil {
				mustLoad(t, fsys)
				return
			}
			got := problemsIn(t, fsys)
			want := make([]string, 0, len(tt.want))
			for _, w := range tt.want {
				want = append(want, "techs/a.yaml:1: "+w)
			}
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

func TestPrerequisiteRules(t *testing.T) {
	tests := []struct {
		name  string
		techs []string
		want  []string
	}{
		{"shared prerequisite", []string{
			"- {key: a}", "- {key: b, prerequisites: [a]}", "- {key: c, prerequisites: [a]}", "- {key: d, prerequisites: [b, c]}",
		}, nil},
		{"itself", []string{"- {key: a, prerequisites: [a]}"}, []string{`1: prerequisites[0]: a loop leads from "a" back to "a"`}},
		{"loop", []string{"- {key: a, prerequisites: [b]}", "- {key: b, prerequisites: [c]}", "- {key: c, prerequisites: [a]}", "- {key: d, prerequisites: [a]}"}, []string{
			`1: prerequisites[0]: a loop leads from "b" back to "a"`,
			`2: prerequisites[0]: a loop leads from "c" back to "b"`,
			`3: prerequisites[0]: a loop leads from "a" back to "c"`,
		}},
		{"same year", []string{"- {key: a, available_from: 1600}", "- {key: b, available_from: 1600, prerequisites: [a]}"}, nil},
		{"later prerequisite", []string{"- {key: a, available_from: 1601}", "- {key: b, available_from: 1600, prerequisites: [a]}"}, []string{
			`2: prerequisites[0]: "a" is available from 1601, later than 1600`,
		}},
		{"common after the start", []string{"- {key: a, available_from: 1501, common: true}"}, []string{
			"1: common: not known in 1500, because it is available from 1501",
		}},
		{"common needs what is not", []string{"- {key: a}", "- {key: b, common: true, prerequisites: [a]}"}, []string{
			`2: prerequisites[0]: "a" must be common too`,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.want == nil {
				mustLoad(t, techFiles(tt.techs...))
				return
			}
			want := make([]string, 0, len(tt.want))
			for _, w := range tt.want {
				want = append(want, "techs/a.yaml:"+w)
			}
			wantProblems(t, techFiles(tt.techs...), want...)
		})
	}
}

func TestUnlockRules(t *testing.T) {
	fsys := func(tech, unit, building string) fstest.MapFS {
		out := techFiles("- {key: a, effects: ["+tech+"]}", "- {key: b}")
		out["units/a.yaml"] = &fstest.MapFile{Data: []byte("- {key: spy, name: S" + unit + "}")}
		out["buildings/a.yaml"] = &fstest.MapFile{Data: []byte("- {key: fort, name: F, cost: {money: 1}, build_time: 1, role: fort" + building + "}")}
		return out
	}
	const both = "{kind: unlock_unit, unit: spy}, {kind: unlock_building, building: fort}"
	mustLoad(t, fsys(both, ", requires: [a]", ", requires: [a]"))
	wantProblems(t, fsys(both, "", ", requires: [b]"),
		`buildings/a.yaml:1: requires[0]: "b" has no effect that unlocks this`,
		`techs/a.yaml:1: effects[0]: "spy" in units does not require this technology`,
		`techs/a.yaml:1: effects[1]: "fort" in buildings does not require this technology`,
	)
	wantProblems(t, fsys("", ", requires: [a]", ""), `units/a.yaml:1: requires[0]: "a" has no effect that unlocks this`)
}

func TestTechValueRules(t *testing.T) {
	fsys := techFiles("- {key: a}", "- {key: b}")
	fsys["balance/values.yaml"] = &fstest.MapFile{Data: []byte("- {key: tech_value_a, value: 0}\n- {key: tech_value_c, value: 1}\n")}
	wantProblems(t, fsys,
		"balance/values.yaml:1: value: a technology must be worth more than 0",
		`balance/values.yaml:2: key: no entry "c" in techs`,
		`techs/a.yaml:2: the balance needs "tech_value_b"`,
	)
}

func TestStartRules(t *testing.T) {
	techs := []string{
		"- {key: common, common: true}", "- {key: shared}", "- {key: shared_too}", "- {key: late, available_from: 1501}",
		"- {key: first, prerequisites: [common]}", "- {key: second, prerequisites: [shared]}", "- {key: third}",
	}
	tests := []struct {
		name    string
		nations []string
		values  map[string]int
		want    []string
	}{
		{"balanced", []string{"head_start: first, regional: [shared]", "head_start: second, regional: [shared]"}, nil, nil},
		{"no head start", []string{"head_start: first, regional: [shared]", "regional: [shared]", "culture: d"}, nil, nil},
		{"same head start", []string{"head_start: first", "head_start: first"}, nil, []string{
			`2: head_start: "first" is already the head start of "n1"`,
		}},
		{"head start of another", []string{"head_start: third, regional: [first]", "head_start: first, regional: [shared]"}, nil, []string{
			`1: regional[0]: "first" is the head start of "n2", so no nation may have it as well`,
		}},
		{"twice in one nation", []string{"head_start: first, regional: [first]"}, nil, []string{
			`1: regional[0]: "first" is the head start of "n1", so no nation may have it as well`,
		}},
		{"common", []string{"head_start: common"}, nil, []string{`1: head_start: "common" is common, so every nation has it already`}},
		{"too new", []string{"head_start: late"}, nil, []string{
			`1: head_start: "late" is not known in 1500, because it is available from 1501`,
		}},
		{"too new for a region", []string{"regional: [shared, late]"}, nil, []string{
			`1: regional[1]: "late" is not known in 1500, because it is available from 1501`,
		}},
		{"missing prerequisite", []string{"head_start: second"}, nil, []string{
			`1: head_start: "second" needs "shared", which the nation does not know at the start`,
		}},
		{"5 percent", []string{"head_start: first", "head_start: third"}, map[string]int{"first": 100, "third": 105}, nil},
		{"over 5 percent", []string{"head_start: first", "head_start: third"}, map[string]int{"first": 106, "third": 100}, []string{
			`1: the starting technologies are worth 106, over 5% more than the 100 of "n2"`,
		}},
		{"regional knowledge counts", []string{"head_start: first, regional: [shared, shared_too]", "head_start: third, regional: [shared]"}, nil, []string{
			`1: the starting technologies are worth 300, over 5% more than the 200 of "n2"`,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := techFiles(techs...)
			var nations strings.Builder
			for i, fields := range tt.nations {
				if !strings.Contains(fields, "culture:") {
					fields += ", culture: c"
				}
				fmt.Fprintf(&nations, "- {key: n%d, name: N, sources: [B], leaning: {kind: trade, reason: R, sources: [B]}, %s}\n", i+1, fields)
			}
			fsys["nations/a.yaml"] = &fstest.MapFile{Data: []byte(nations.String())}
			for tech, value := range tt.values {
				values := fsys["balance/values.yaml"]
				before := "tech_value_" + tech + ", value: 100}"
				values.Data = []byte(strings.Replace(string(values.Data), before, fmt.Sprintf("tech_value_%s, value: %d}", tech, value), 1))
			}
			if tt.want == nil {
				mustLoad(t, fsys)
				return
			}
			want := make([]string, 0, len(tt.want))
			for _, w := range tt.want {
				want = append(want, "nations/a.yaml:"+w)
			}
			wantProblems(t, fsys, want...)
		})
	}
}

func TestStartingTechs(t *testing.T) {
	set := mustLoad(t, techFiles("- {key: z, common: true}", "- {key: b, common: true}", "- {key: c}", "- {key: a}", "- {key: d}"))
	for _, tt := range []struct {
		nation Nation
		want   []TechRef
	}{
		{Nation{}, []TechRef{"b", "z"}},
		{Nation{HeadStart: "c", Regional: []TechRef{"d", "a"}}, []TechRef{"a", "b", "c", "d", "z"}},
	} {
		if got := set.StartingTechs(tt.nation); !slices.Equal(got, tt.want) {
			t.Errorf("StartingTechs(%+v) = %v, want %v", tt.nation, got, tt.want)
		}
	}
}

// TestRepositoryTechs checks the technologies against docs/design/gameplay.md.
func TestRepositoryTechs(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	if n := set.Techs.Len(); n < 55 || n > 65 {
		t.Errorf("there are %d technologies, want about 60", n)
	}
	branches, common := map[string]int{}, 0
	for key, tech := range set.Techs.All() {
		branches[tech.Branch]++
		if tech.Common {
			common++
		} else if len(tech.Effects) == 0 {
			t.Errorf("%s does nothing", key)
		}
		for _, source := range tech.Sources {
			if strings.HasPrefix(source, "Wikipedia") && !strings.Contains(source, "(revision ") {
				t.Errorf("%s: no revision in %s", key, source)
			}
		}
	}
	if common == 0 {
		t.Error("no technology is common")
	}
	for _, branch := range techBranches {
		if branches[branch] < 5 {
			t.Errorf("%s has %d technologies, want at least 5", branch, branches[branch])
		}
	}
}

// TestRepositoryPrerequisites proves without the checks of Load that the graph has no loop and that
// nothing needs a newer technology: it removes what needs nothing until nothing is left.
func TestRepositoryPrerequisites(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	done := map[TechRef]int64{} // the year of each technology that can be reached
	for before := -1; before < len(done); {
		before = len(done)
		for key, tech := range set.Techs.All() {
			newest, reached := int64(math.MinInt64), true
			for _, p := range tech.Prerequisites {
				year, ok := done[p]
				newest, reached = max(newest, year), reached && ok
			}
			if !reached {
				continue
			}
			if newest > tech.AvailableFrom {
				t.Errorf("%s of %d needs a technology of %d", key, tech.AvailableFrom, newest)
			}
			done[TechRef(key)] = tech.AvailableFrom
		}
	}
	if len(done) != set.Techs.Len() {
		t.Errorf("only %d of %d technologies can be reached", len(done), set.Techs.Len())
	}
}

// TestRepositoryStartNeedsNoTechnology checks that no nation is stuck without a technology. Whatever a
// technology unlocks is an extra: nothing else needs a good that only it can make.
func TestRepositoryStartNeedsNoTechnology(t *testing.T) {
	set := mustLoad(t, repositoryFS(t))
	var locked []string
	made := map[GoodRef]bool{} // goods that someone without technology can obtain
	for key, b := range set.Buildings.All() {
		if len(b.Requires) > 0 {
			locked = append(locked, key)
			continue
		}
		for _, e := range b.Extracts {
			made[e.Good] = true
		}
		for _, r := range b.Recipes {
			for _, out := range r.Outputs {
				made[out.Good] = true
			}
		}
	}
	// These are meant: porcelain, gunpowder and cannon are secrets at the start.
	if want := []string{"cannon_foundry", "porcelain_kiln", "powder_mill"}; !slices.Equal(locked, want) {
		t.Errorf("buildings that need a technology = %v, want %v", locked, want)
	}
	check := func(name string, lists ...[]Ingredient) {
		for _, i := range slices.Concat(lists...) {
			if !made[i.Good] {
				t.Errorf("%s needs no technology, but %s does", name, i.Good)
			}
		}
	}
	for key, b := range set.Buildings.All() {
		if len(b.Requires) > 0 {
			continue
		}
		check(key, b.Cost.Goods)
		for _, r := range b.Recipes {
			check(key, r.Inputs)
		}
	}
	for key, u := range set.Units.All() {
		if len(u.Requires) == 0 {
			check(key, u.Cost.Goods, u.Supplies)
		}
	}
}
