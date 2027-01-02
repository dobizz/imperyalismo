package content

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

const source = "sources: [A book]\n"

// files builds a file system from path and content pairs.
func files(pairs ...string) fstest.MapFS {
	out := fstest.MapFS{}
	for pair := range slices.Chunk(pairs, 2) {
		out[pair[0]] = &fstest.MapFile{Data: []byte(pair[1])}
	}
	return out
}

func mustLoad(t *testing.T, fsys fs.FS) *Set {
	t.Helper()
	set, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// problemsIn loads invalid content and returns its problems as text.
func problemsIn(t *testing.T, fsys fs.FS) []string {
	t.Helper()
	set, err := Load(fsys)
	invalid, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("Load() error = %v, want *Error", err)
	}
	if set != nil {
		t.Error("Load() returned a set with an error")
	}
	var out []string
	for _, p := range invalid.Problems {
		out = append(out, p.String())
	}
	return out
}

func wantProblems(t *testing.T, fsys fs.FS, want ...string) {
	t.Helper()
	if got := problemsIn(t, fsys); !slices.Equal(got, want) {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLoadValidSet(t *testing.T) {
	set := mustLoad(t, os.DirFS("testdata/valid"))

	sources := []string{"Test fixture, not a real source"}
	tech, ok := set.Techs.Get("example_tech")
	want := Tech{
		Header: Header{Key: "example_tech", Name: "Example technology"},
		Historical: Historical{Sources: sources, Accuracy: Accuracy{
			Ahistorical: true,
			Explanation: "This technology exists only in tests.\nIt never existed anywhere.\n",
		}},
		Branch:        BranchIndustry,
		AvailableFrom: 1500,
		Effects: []TechEffect{
			{Kind: TechEffectUnlockBuilding, Building: "port"},
			{Kind: TechEffectBalance, Number: "capacity_base", Percent: 10},
			{Kind: TechEffectOutput, Good: "lumber", Percent: -5},
		},
	}
	if !ok || !reflect.DeepEqual(tech, want) {
		t.Errorf("tech = %+v, want %+v", tech, want)
	}
	if advance, _ := set.Techs.Get("example_advance"); !slices.Equal(advance.Prerequisites, []TechRef{"example_tech"}) {
		t.Errorf("prerequisites = %v", advance.Prerequisites)
	}
	if nation, _ := set.Nations.Get("example_nation"); nation.HeadStart != "example_tech" || !slices.Equal(nation.Regional, []TechRef{"example_custom"}) || !nation.Circa || nation.Culture != "example" {
		t.Errorf("nation = %+v", nation)
	} else if want := []Ruler{{"Example Ruler", "Queen", 1490, true}, {"Second Ruler", "King", 1495, false}}; !slices.Equal(nation.Rulers, want) {
		t.Errorf("rulers = %+v, want %+v", nation.Rulers, want)
	}
	if nation, _ := set.Nations.Get("example_nation"); !reflect.DeepEqual(nation.Leaning, Leaning{"learning", "It exists only in tests.", sources}) {
		t.Errorf("leaning = %+v", nation.Leaning)
	}
	mill, _ := set.Buildings.Get("sawmill")
	recipes := []Recipe{{Inputs: []Ingredient{{"timber", 2000}}, Outputs: []Ingredient{{"lumber", 1000}}, Labour: 1500}}
	if !reflect.DeepEqual(mill.Recipes, recipes) {
		t.Errorf("recipes = %+v, want %+v", mill.Recipes, recipes)
	}
	if lumber, _ := set.Goods.Get("lumber"); lumber.Text != "It exists only in tests." || !slices.Equal(lumber.Sources, sources) {
		t.Errorf("good = %+v", lumber)
	}
	// A folded text keeps its paragraphs as lines.
	if topic, _ := set.Topics.Get("example_topic"); !reflect.DeepEqual(topic, Topic{
		Header{"example_topic", "Example topic"}, Historical{Sources: sources}, "First paragraph, in two lines.\nSecond paragraph.",
	}) {
		t.Errorf("topic = %+v", topic)
	}
	if p, ok := set.Balance.Get("example_number"); !ok || p.Value != -5 {
		t.Errorf("parameter = %+v, %v", p, ok)
	}
	if _, ok := set.Goods.Get("missing"); ok {
		t.Error("Get() found a missing key")
	}
	if set.Map.Len() != 2 || set.Nations.Len() != 2 || set.Units.Len() != 1 || set.Events.Len() != 2 {
		t.Error("wrong number of entries")
	}
}

func TestLoadEmpty(t *testing.T) {
	empty := mustLoad(t, fstest.MapFS{})
	placeholders := mustLoad(t, files("goods/.gitkeep", "", "map/.DS_Store", "\x00", "README.md", "# Hi"))
	if empty.Hash != placeholders.Hash {
		t.Error("files without data changed the hash")
	}
	if empty.Goods.Len() != 0 {
		t.Error("empty set has goods")
	}
}

func TestLoadUnreadableRoot(t *testing.T) {
	_, err := Load(os.DirFS(filepath.Join(t.TempDir(), "missing")))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error = %v, want fs.ErrNotExist", err)
	}
}

func TestIterationIsSorted(t *testing.T) {
	set := mustLoad(t, files(
		"units/a.yaml", "- {key: wool, name: W}\n- {key: coal, name: C}\n",
		"units/b.yaml", "- {key: tin, name: T}\n- {key: a1, name: A}\n- {key: a_b, name: A}\n",
	))
	var got []string
	for key, good := range set.Units.All() {
		if key != good.Key {
			t.Errorf("key %q has entry %q", key, good.Key)
		}
		got = append(got, key)
	}
	if want := []string{"a1", "a_b", "coal", "tin", "wool"}; !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
	for range set.Units.All() {
		break // stopping early must not panic
	}
}

func TestInvalidEntries(t *testing.T) {
	long := strings.Repeat("a", maxKeyLength+1)
	badKey := " use lowercase words joined by _, starting with a letter, at most 64 characters"
	const cost = "  cost: {money: 1}\n  build_time: 1\n"
	tests := []struct {
		name, file, data string
		want             []string
	}{
		{"unknown field", "units/a.yaml", "- key: a\n  name: A\n  colour: red\n", []string{`3: unknown field "colour"`}},
		{"unknown nested field", "buildings/a.yaml", "- key: a\n  name: A\n" + cost + "  recipes:\n  - tool: 1\n", []string{
			`6: missing field "recipes[0].inputs"`,
			`6: missing field "recipes[0].labour"`,
			`6: missing field "recipes[0].outputs"`,
			`6: unknown field "recipes[0].tool"`,
		}},
		{"merge key", "units/a.yaml", "- key: a\n  name: A\n  <<: {}\n", []string{`3: unknown field "<<"`}},
		{"missing fields", "techs/a.yaml", "- key: a\n", []string{
			`1: missing field "available_from"`, `1: missing field "branch"`, `1: missing field "name"`, `1: missing field "sources"`,
		}},
		{"missing key", "units/a.yaml", "- name: A\n", []string{`1: missing field "key"`}},
		{"duplicate YAML key", "units/a.yaml", "- key: a\n  name: A\n  name: B\n", []string{
			"3: name: field is given more than once, first on line 2",
		}},
		{"duplicate content key", "units/a.yaml", "- {key: a, name: A}\n- {key: a, name: B}\n", []string{
			`2: duplicate key "a" in units, first defined at units/a.yaml:1`,
		}},
		{"uppercase key", "units/a.yaml", "- {key: Iron, name: A}\n", []string{`1: bad key "Iron":` + badKey}},
		{"dashed key", "units/a.yaml", "- {key: iron-ore, name: A}\n", []string{`1: bad key "iron-ore":` + badKey}},
		{"numeric start", "units/a.yaml", "- {key: 1a, name: A}\n", []string{`1: bad key "1a":` + badKey}},
		{"trailing newline in key", "units/a.yaml", "- {key: \"a\\n\", name: A}\n", []string{`1: bad key "a\n":` + badKey}},
		{"long key", "units/a.yaml", "- {key: " + long + ", name: A}\n", []string{`1: bad key "` + long + `":` + badKey}},
		{"entry is text", "units/a.yaml", "- iron\n", []string{`1: must be a set of named fields, not "iron"`}},
		{"field name is a list", "units/a.yaml", "- key: a\n  name: A\n  ? [b]\n  : 1\n", []string{
			"3: a field name must be text, not a list",
		}},
		{"unquoted number as text", "units/a.yaml", "- key: a\n  name: 1500\n", []string{
			"2: name: must be text, but YAML reads 1500 as another type: put it in quotes",
		}},
		{"empty text", "units/a.yaml", "- key: a\n  name:\n", []string{"2: name: must be text, not an empty value"}},
		{"blank text", "units/a.yaml", "- key: a\n  name: ' '\n", []string{"2: name: must not be blank"}},
		{"mapping as text", "units/a.yaml", "- key: a\n  name: {b: c}\n", []string{
			"2: name: must be text, not a set of named fields",
		}},
		{"control character", "units/a.yaml", "- key: a\n  name: \"a\\0b\"\n", []string{
			"2: name: must not contain control characters",
		}},
		{"text as list", "units/a.yaml", "- key: a\n  name: A\n  sources: B\n", []string{`3: sources: must be a list, not "B"`}},
		{"bad boolean", "units/a.yaml", "- key: a\n  name: A\n  circa: yes\n", []string{
			`3: circa: must be true or false, not "yes"`,
		}},
		{"anchor", "units/a.yaml", "- key: a\n  name: &n A\n", []string{"2: name: YAML anchors and aliases are not allowed"}},
		{"alias", "units/a.yaml", "- key: a\n  &k name: *k\n", []string{
			`1: missing field "name"`, "2: YAML anchors and aliases are not allowed",
		}},
		{"tag", "units/a.yaml", "- key: a\n  name: !!str 5\n", []string{"2: name: YAML tags are not allowed"}},
		{"short tag", "units/a.yaml", "- key: a\n  name: ! 5\n", []string{"2: name: YAML tags are not allowed"}},
		{"tagged file", "units/a.yaml", "!x [{key: a, name: A}]\n", []string{"1: YAML tags are not allowed"}},
		{"file is a mapping", "units/a.yaml", "key: a\n", []string{"1: must be a list of entries, not a set of named fields"}},
		{"empty file", "units/a.yaml", "", []string{" file has no entries"}},
		{"only a comment", "units/a.yaml", "# nothing\n", []string{" file has no entries"}},
		{"only a marker", "units/a.yaml", "---\n", []string{" file has no entries"}},
		{"empty list", "units/a.yaml", "[]\n", []string{" file has no entries"}},
		{"second document", "units/a.yaml", "- {key: a, name: A}\n---\n- {key: b, name: B}\n", []string{
			"2: a file must hold one YAML document, but another starts here",
		}},
		{"invalid UTF-8", "units/a.yaml", "- {key: a, name: \xff}\n", []string{" file is not valid UTF-8"}},
		{"UTF-16", "units/a.yaml", "\xff\xfe-\x00", []string{" file is not valid UTF-8"}},
		{"no source", "nations/a.yaml", "- key: a\n  name: A\n  culture: c\n  leaning: {kind: trade, reason: R, sources: [B]}\n", []string{`1: missing field "sources"`}},
		{"empty sources", "nations/a.yaml", "- key: a\n  name: A\n  sources: []\n  culture: c\n  leaning: {kind: trade, reason: R, sources: [B]}\n", []string{"3: sources: must have at least one item"}},
		{"blank source", "nations/a.yaml", "- key: a\n  name: A\n  sources: [B, '']\n  culture: c\n  leaning: {kind: trade, reason: R, sources: [B]}\n", []string{"3: sources[1]: must not be blank"}},
		{"unexplained ahistorical", "units/a.yaml", "- key: a\n  name: A\n  ahistorical: true\n", []string{
			"3: ahistorical: an ahistorical entry needs an explanation",
		}},
		{"explanation without flag", "nations/a.yaml", "- key: a\n  name: A\n  explanation: B\n  culture: c\n  leaning: {kind: trade, reason: R, sources: [B]}\n  " + source, []string{
			"3: explanation: only allowed when ahistorical is true",
		}},
		{"missing references", "techs/a.yaml", "- key: a\n  name: A\n  branch: warfare\n  available_from: 1\n  " + source +
			"  prerequisites:\n  - a\n  - b\n  - a\n", []string{
			`8: prerequisites[1]: no entry "b" in techs`,
			`9: prerequisites[2]: "a" is listed more than once`,
		}},
		{"recipe rules", "buildings/a.yaml", "- key: a\n  name: A\n" + cost + "  recipes:\n  - inputs:\n    - {good: x, amount: 0}\n" +
			"    - {good: x, amount: 1}\n    outputs: []\n    labour: 1\n", []string{
			`6: recipes[0].inputs: good "x" is listed more than once`,
			"7: recipes[0].inputs[0].amount: must be greater than 0",
			`7: recipes[0].inputs[0].good: no entry "x" in goods`,
			`8: recipes[0].inputs[1].good: no entry "x" in goods`,
			"9: recipes[0].outputs: must have at least one item",
		}},
		{"no rule for a malformed field", "buildings/a.yaml", "- key: a\n  name: A\n" + cost + "  recipes:\n  - inputs: [{good: 1, amount: x}]\n" +
			"    outputs: 5\n    labour: 1\n", []string{
			`6: recipes[0].inputs[0].amount: must be a whole number, not "x"`,
			"6: recipes[0].inputs[0].good: must be text, but YAML reads 1 as another type: put it in quotes",
			`7: recipes[0].outputs: must be a list, not "5"`,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var want []string
			for _, w := range tt.want {
				want = append(want, tt.file+":"+w)
			}
			wantProblems(t, files(tt.file, tt.data), want...)
		})
	}
}

func TestInvalidYAML(t *testing.T) {
	for name, tt := range map[string]struct{ data, prefix string }{
		"syntax":             {"- key: a\n- b: c: d\n", "units/a.yaml:2: invalid YAML: "},
		"later document":     {"- {key: a, name: A}\n---\n- b: c: d\n", "units/a.yaml:3: invalid YAML: "},
		"unknown alias":      {"- *x\n", "units/a.yaml:1: invalid YAML: "},
		"nested too deep":    {strings.Repeat("[", 200_000), "units/a.yaml:1: invalid YAML: "},
		"raw control":        {"- \x00\n", "units/a.yaml: invalid YAML: "},
		"billion laughs":     {"- &a [x]\n- &b [*a, *a]\n- [*b, *b]\n", "units/a.yaml:1: YAML anchors"},
		"content after dots": {"- {key: a, name: A}\n...\nhidden\n", "units/a.yaml:3: a file must hold one YAML document"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := problemsIn(t, files("units/a.yaml", tt.data)); !strings.HasPrefix(got[0], tt.prefix) {
				t.Errorf("problem = %.200q, want prefix %q", got[0], tt.prefix)
			}
		})
	}
}

func TestIntegers(t *testing.T) {
	for text, want := range map[string]int64{
		"0": 0, "7": 7, "-7": -7, "9223372036854775807": 1<<63 - 1, "-9223372036854775808": -1 << 63,
	} {
		p, _ := mustLoad(t, files("balance/a.yaml", "- {key: a, value: "+text+"}")).Balance.Get("a")
		if p.Value != want {
			t.Errorf("%s = %d, want %d", text, p.Value, want)
		}
	}
	for _, text := range []string{
		"1.0", "1.5", "1e3", ".inf", ".nan", "0x10", "0o10", "010", "+1", "-0", "1_000", "9223372036854775808",
		"-9223372036854775809", "'1'", "true", "~", "[1]", "2000-01-01",
	} {
		got := problemsIn(t, files("balance/a.yaml", "- {key: a, value: "+text+"}"))
		if len(got) != 1 || !strings.HasPrefix(got[0], "balance/a.yaml:1: value: ") {
			t.Errorf("%s: problems = %q", text, got)
		}
	}
}

func TestFileRules(t *testing.T) {
	good := "- {key: a, name: A}\n"
	link := &fstest.MapFile{Data: []byte("../secret"), Mode: fs.ModeSymlink}
	const badName = "unexpected file: data file names use a-z, 0-9, _ and -, and end in .yaml"

	wantProblems(t, files("good/a.yaml", good), "good: unknown content directory")
	wantProblems(t, files("a.yaml", good), "a.yaml: data files belong in the directory of their kind")
	wantProblems(t, files("goods/a.yml", good), "goods/a.yml: "+badName)
	wantProblems(t, files("goods/A.yaml", good), "goods/A.yaml: "+badName)
	wantProblems(t, files("goods/.a.yaml", good), "goods/.a.yaml: "+badName)
	wantProblems(t, files("goods/a.json", "{}"), "goods/a.json: "+badName)
	wantProblems(t, files("goods/B c/a.yaml", good), "goods/B c: directory names may use only a-z, 0-9, _ and -")
	wantProblems(t, fstest.MapFS{"goods/a.yaml": link}, "goods/a.yaml: symbolic links are not allowed")
	wantProblems(t, fstest.MapFS{"goods": link}, "goods: symbolic links are not allowed")
	wantProblems(t, fstest.MapFS{"goods/a.yaml": {Mode: fs.ModeNamedPipe}}, "goods/a.yaml: not a regular file")
}

func TestSymlinkOnDiskIsNotFollowed(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.yaml")
	if err := os.WriteFile(outside, []byte("- {key: a, name: A}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "units"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "units", "a.yaml")); err != nil {
		t.Skipf("cannot create symbolic links here: %v", err)
	}
	wantProblems(t, os.DirFS(dir), "units/a.yaml: symbolic links are not allowed")
}

func TestFileSize(t *testing.T) {
	entry := "- {key: a, name: A}\n"
	full := entry + "#" + strings.Repeat("x", MaxFileSize-len(entry)-1)
	mustLoad(t, files("units/a.yaml", full))
	wantProblems(t, files("units/a.yaml", full+"x"), "units/a.yaml: file is larger than 1048576 bytes")
}

// brokenFS fails to open some names or to read them.
type brokenFS struct {
	fstest.MapFS
	open, read string
}

type brokenFile struct{ fs.File }

var errBroken = errors.New("broken disk")

func (brokenFile) Read([]byte) (int, error) { return 0, errBroken }

func (b brokenFS) Open(name string) (fs.File, error) {
	if name == b.open {
		return nil, errBroken
	}
	f, err := b.MapFS.Open(name)
	if name == b.read {
		return brokenFile{f}, err
	}
	return f, err
}

func (b brokenFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == b.open {
		return nil, errBroken
	}
	return b.MapFS.ReadDir(name)
}

func TestReadErrors(t *testing.T) {
	good := files("units/a.yaml", "- {key: a, name: A}\n")
	wantProblems(t, brokenFS{MapFS: good, open: "units/a.yaml"}, "units/a.yaml: cannot open: broken disk")
	wantProblems(t, brokenFS{MapFS: good, read: "units/a.yaml"}, "units/a.yaml: cannot read: broken disk")
	wantProblems(t, brokenFS{MapFS: good, open: "units"}, "units: cannot read directory: broken disk")
}

func TestAllProblemsAreReportedInOrder(t *testing.T) {
	wantProblems(t, files(
		"techs/b.yaml", "- key: t\n  name: T\n  available_from: 1.5\n  branch: warfare\n  extra: 1\n  prerequisites: [none]\n",
		"nations/a.yaml", "- key: n\n  name: N\n  head_start: gone\n  culture: c\n  leaning: {kind: trade, reason: R, sources: [B]}\n  "+source,
		"units/b.yaml", "- {key: a, name: A}\n",
		"units/a.yaml", "\n- {key: a, name: A}\n",
	),
		`nations/a.yaml:3: head_start: no entry "gone" in techs`,
		`techs/b.yaml:1: missing field "sources"`,
		"techs/b.yaml:3: available_from: must be a whole number in plain decimal digits, not 1.5",
		`techs/b.yaml:5: unknown field "extra"`,
		`techs/b.yaml:6: prerequisites[0]: no entry "none" in techs`,
		`units/b.yaml:1: duplicate key "a" in units, first defined at units/a.yaml:2`,
	)
}

// A key may be missing only because its file is broken, so references to that kind are not judged.
func TestUnreadableEntriesDoNotCascade(t *testing.T) {
	nation := "- key: n\n  name: N\n  head_start: t\n  culture: c\n  leaning: {kind: trade, reason: R, sources: [B]}\n  " + source
	for name, tt := range map[string]struct{ data, want string }{
		"unreadable file":  {"[]", "techs/a.yaml: file has no entries"},
		"unreadable entry": {"- t", `techs/a.yaml:1: must be a set of named fields, not "t"`},
	} {
		t.Run(name, func(t *testing.T) {
			wantProblems(t, files("techs/a.yaml", tt.data, "nations/a.yaml", nation), tt.want)
		})
	}
	// An entry with a known key but another problem still counts as present.
	wantProblems(t, files("techs/a.yaml", "- {key: t, name: T, branch: warfare, sources: [B]}", "nations/a.yaml", nation),
		`techs/a.yaml:1: missing field "available_from"`)
}

func TestSameKeyInTwoKinds(t *testing.T) {
	mustLoad(t, files("balance/a.yaml", "- {key: a, value: 1}", "units/a.yaml", "- {key: a, name: A}"))
}

func TestTextsNeedSources(t *testing.T) {
	wantProblems(t, files(
		"goods/a.yaml", "- {key: a, name: A, tier: raw, text: It was old.}",
		"topics/a.yaml", "- {key: a, name: A, text: It was old.}\n- {key: b, name: B, sources: [A book]}",
	),
		"goods/a.yaml:1: text: a text about history needs sources",
		"topics/a.yaml:1: missing field \"sources\"",
		"topics/a.yaml:2: missing field \"text\"",
	)
	// Nations and technologies have sources in any case.
	set := mustLoad(t, files("techs/a.yaml", "- {key: a, name: A, sources: [A book], branch: warfare, available_from: 1400, text: It was old.}",
		"balance/a.yaml", "- {key: tech_value_a, value: 1}"))
	if tech, _ := set.Techs.Get("a"); tech.Text != "It was old." {
		t.Errorf("tech = %+v", tech)
	}
}

func TestErrorText(t *testing.T) {
	_, err := Load(files("units/a.yaml", "- {key: a}", "units/b.yaml", ""))
	want := "invalid content, problems found: 2\nunits/a.yaml:1: missing field \"name\"\nunits/b.yaml: file has no entries"
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %s", err, want)
	}
}

func TestHashIgnoresPresentation(t *testing.T) {
	want := mustLoad(t, files(
		"units/a.yaml", "- key: a\n  name: Big A\n  sources: [X, Y]\n- key: b\n  name: B\n  ahistorical: true\n  explanation: |\n    one\n    two\n",
		"balance/a.yaml", "- {key: u, value: 1}\n",
	)).Hash
	for name, fsys := range map[string]fstest.MapFS{
		"other files and order": files(
			"units/z/b.yaml", "- {key: a, name: Big A, sources: [X, Y]}\n",
			"units/a.yaml", "- key: b\n  name: B\n  ahistorical: true\n  explanation: \"one\\ntwo\\n\"\n",
			"balance/x.yaml", "- {key: u, value: 1}\n",
		),
		"comments, field order and defaults": files(
			"units/a.yaml", "# note\n- sources: # note\n    - 'X'\n    - \"Y\"\n  circa: false\n  name: Big A\n  key: a\n"+
				"- explanation: |\n    one\n    two\n  ahistorical: true\n  name: B\n  key: b\n  sources: []\n",
			"balance/a.yaml", "- {value: 1, key: u}\n",
		),
		"Windows line endings and byte order mark": files(
			"units/a.yaml", "\ufeff- key: a\r\n  name: Big A\r\n  sources: [X, Y]\r\n- key: b\r\n  name: B\r\n"+
				"  ahistorical: true\r\n  explanation: |\r\n    one\r\n    two\r\n",
			"balance/a.yaml", "- {key: u, value: 1}\r\n",
		),
	} {
		if got := mustLoad(t, fsys).Hash; got != want {
			t.Errorf("%s: hash = %s, want %s", name, got, want)
		}
	}
}

func TestHashChangesWithEveryValue(t *testing.T) {
	seen := map[Hash]string{}
	check := func(name string, fsys fs.FS) {
		t.Helper()
		h := mustLoad(t, fsys).Hash
		if other, ok := seen[h]; ok {
			t.Errorf("%q has the same hash as %q", name, other)
		}
		seen[h] = name
	}
	valid := files()
	if err := fs.WalkDir(os.DirFS("testdata/valid"), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(os.DirFS("testdata/valid"), name)
		valid[name] = &fstest.MapFile{Data: data}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	check("original", valid)
	for _, c := range [][3]string{
		{"map/places.yaml", "Old", "Older"},
		{"map/places.yaml", "example_sea", "example_lake"},
		{"map/places.yaml", "terrain: hm", "terrain: hh"},
		{"map/places.yaml", "[Test fixture, not", "[Test fixture not"}, // two sources become one
		{"nations/major.yaml", "\n  circa: true", "\n  circa: false"},
		{"nations/major.yaml", "culture: example", "culture: other"},
		{"nations/major.yaml", "from: 1495", "from: 1496"},
		{"nations/major.yaml", "kind: learning", "kind: caution"},
		{"nations/major.yaml", "1490, circa: true", "1490"},
		{"nations/major.yaml", "  regional: [example_custom]\n", ""},
		{"nations/major.yaml", "  head_start: example_tech\n", ""},
		{"goods/raw.yaml", "name: Timber", "name: timber"},
		{"buildings/buildings.yaml", "2000", "2001"},
		{"buildings/buildings.yaml", "good: timber", "good: iron_ore"},
		{"buildings/buildings.yaml", "1500", "1501"},
		{"buildings/buildings.yaml", "money: 50000", "money: 50001"},
		{"buildings/buildings.yaml", "build_time: 15", "build_time: 16"},
		{"buildings/buildings.yaml", "upkeep: 100", "upkeep: 101"},
		{"buildings/buildings.yaml", "terrain: fj", "terrain: f"},
		{"buildings/buildings.yaml", "labour: 2500", "labour: 2501"},
		{"buildings/buildings.yaml", "  coast: true\n", ""},
		{"buildings/buildings.yaml", "role: port", "role: road"},
		{"goods/raw.yaml", "tier: raw", "tier: food"},
		{"goods/raw.yaml", "deposit: hidden", "deposit: visible"},
		{"goods/raw.yaml", "8000", "8001"},
		{"goods/made.yaml", "luxury: true", "luxury: false"},
		{"goods/made.yaml", "only in tests", "in tests"},
		{"topics/topics.yaml", "First paragraph", "One paragraph"},
		{"units/units.yaml", "Example unit", "Example units"},
		{"techs/techs.yaml", "1600", "1601"},
		{"techs/techs.yaml", "branch: industry", "branch: warfare"},
		{"techs/techs.yaml", "  common: true\n", ""},
		{"techs/techs.yaml", "percent: 20", "percent: 21"},
		{"techs/techs.yaml", "stat: speed", "stat: cost"},
		{"techs/techs.yaml", "only in tests", "in tests"},
		{"techs/techs.yaml", "  prerequisites: [example_tech]\n", ""},
		{"events/events.yaml", "Example event", "Example"},
		{"events/events.yaml", "from: 1510", "from: 1511"},
		{"events/events.yaml", "example_nation, example_minor]", "example_minor, example_nation]"},
		{"events/events.yaml", ", not: true", ""},
		{"events/events.yaml", "times: 3", "times: 4"},
		{"events/events.yaml", "default: refuse", "default: pay"},
		{"events/events.yaml", "percent: 25", "percent: 26"},
		{"balance/balance.yaml", "-5", "5"},
		{"balance/balance.yaml", "value: 0", "value: 1"},
		{"balance/balance.yaml", "- key: example_zero\n  value: 0\n", ""},
	} {
		before := string(valid[c[0]].Data)
		after := strings.Replace(before, c[1], c[2], 1)
		if after == before {
			t.Fatalf("%s does not contain %q", c[0], c[1])
		}
		changed := maps.Clone(valid)
		changed[c[0]] = &fstest.MapFile{Data: []byte(after)}
		check(c[0]+": "+c[1]+" → "+c[2], changed)
	}
	// The order of a list and the limits between texts all count.
	check("unit", files("units/a.yaml", "- {key: a, name: A, sources: [x]}"))
	check("list order 1", files("units/a.yaml", "- {key: a, name: A, sources: [x, y]}"))
	check("list order 2", files("units/a.yaml", "- {key: a, name: A, sources: [y, x]}"))
	check("joined text", files("units/a.yaml", "- {key: a, name: A, sources: [xy]}"))
	check("text limits 1", files("units/a.yaml", "- {key: a, name: A, sources: [xy, z]}"))
	check("text limits 2", files("units/a.yaml", "- {key: a, name: A, sources: [x, yz]}"))
}

// TestHashEncoding compares the hash with bytes written by hand from the package documentation.
func TestHashEncoding(t *testing.T) {
	n := func(i int) string { return strings.Repeat("\x00", 7) + fmt.Sprintf("%c", i) }
	text := func(s string) string { return n(len(s)) + s }
	want := "imperyalismo-content-v1\n" +
		"m" + n(2) +
		text("balance") + "l" + n(1) + "m" + n(2) +
		text("key") + "s" + text("p") +
		text("value") + "i" + strings.Repeat("\xff", 7) + "\xfe" +
		text("units") + "l" + n(1) + "m" + n(3) +
		text("circa") + "b\x01" +
		text("key") + "s" + text("g") +
		text("name") + "s" + text("G")
	set := mustLoad(t, files("balance/a.yaml", "- {key: p, value: -2}", "units/a.yaml", "- {key: g, name: G, circa: true}"))
	if set.Hash != sha256.Sum256([]byte(want)) {
		t.Error("hash does not match the documented encoding")
	}
	// The hash of a running match is stored in the database, so it must not change by accident.
	const golden = "c795d633e7492bf276ac21b08332aae29872c601e0f364ecff87a27b65ff1cb7"
	if got := mustLoad(t, os.DirFS("testdata/valid")).Hash.String(); got != golden {
		t.Errorf("fixture hash = %s, want %s: change hashVersion if the encoding changed", got, golden)
	}
	if got := appendValue(nil, reflect.ValueOf(false)); !bytes.Equal(got, []byte{'b', 0}) {
		t.Errorf("false = %q", got)
	}
}

// TestSchemaIsSupported checks every type that Load can reach, so an unsupported field fails here
// and not when content first uses it.
func TestSchemaIsSupported(t *testing.T) {
	var check func(reflect.Type, string)
	check = func(typ reflect.Type, at string) {
		if typ.Implements(reflect.TypeFor[reference]()) {
			kind := reflect.Zero(typ).Interface().(reference).refersTo()
			known := slices.ContainsFunc((&Set{}).kinds(), func(k kindTable) bool { return k.kind == kind })
			if typ.Kind() != reflect.String || !known {
				t.Errorf("%s: bad reference type %s", at, typ)
			}
		}
		switch typ.Kind() {
		case reflect.String, reflect.Bool, reflect.Int64:
		case reflect.Slice:
			check(typ.Elem(), at+"[]")
		case reflect.Struct:
			names := map[string]bool{}
			for _, f := range schemaOf(typ) {
				field := typ.FieldByIndex(f.index)
				if !field.IsExported() || !keyPattern.MatchString(f.name) || names[f.name] {
					t.Errorf("%s: field %s needs to be exported and have a unique content tag", at, field.Name)
				}
				if tag := field.Tag.Get("content"); tag != f.name && tag != f.name+",optional" {
					t.Errorf("%s: bad tag %q", at, tag)
				}
				names[f.name] = true
				check(field.Type, at+"."+f.name)
			}
		default:
			t.Errorf("%s: unsupported type %s", at, typ)
		}
	}
	for _, k := range (&Set{}).kinds() {
		check(k.table.entryType(), string(k.kind))
	}
}

func TestUnsupportedTypesPanic(t *testing.T) {
	mustPanic := func(name string, f func()) {
		defer func() {
			if recover() == nil {
				t.Errorf("%s accepted a float", name)
			}
		}()
		f()
	}
	root, _, err := parse([]byte("1.5"))
	if err != nil {
		t.Fatal(err)
	}
	var number float64
	mustPanic("decode", func() { (&decoder{}).decode(root, reflect.ValueOf(&number).Elem(), "") })
	mustPanic("appendValue", func() { appendValue(nil, reflect.ValueOf(number)) })
}

func FuzzLoad(f *testing.F) {
	for _, seed := range []string{
		"", "[]", "- {key: a, name: A}", "- key: a\n  value: 1.5\n", "- &a [*a]", "- ? {a: b}\n  : c", "---\n---\n",
		"- key: a\n  name: A\n  sources: [B]\n  branch: warfare\n  available_from: 1500\n  prerequisites: [a]\n  effects: [{kind: balance, number: a, percent: 1}]\n",
		"- key: a\n  name: A\n  recipes: [{inputs: [{good: a, amount: 1}], outputs: []}]\n",
		"%YAML 1.2\n--- !!seq\n- |+\n  x\n...\n", "- <<: *a", "\ufeff- \"\\ud800\"",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, k := range (&Set{}).kinds() {
			fsys := files(string(k.kind)+"/a.yaml", string(data))
			set, err := Load(fsys)
			again, errAgain := Load(fsys)
			if err != nil {
				invalid, ok := errors.AsType[*Error](err)
				if !ok || len(invalid.Problems) == 0 || set != nil {
					t.Fatalf("Load() = %v, %v", set, err)
				}
				if errAgain == nil || err.Error() != errAgain.Error() {
					t.Fatalf("errors differ: %v, %v", err, errAgain)
				}
				continue
			}
			if errAgain != nil || set.Hash != again.Hash {
				t.Fatal("two loads of the same content differ")
			}
		}
	})
}
