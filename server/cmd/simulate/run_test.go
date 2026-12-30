package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/simulate"
)

const contentDir = "../../../content"

func TestRunPrintsTheSameResults(t *testing.T) {
	t.Parallel()
	profile := filepath.Join(t.TempDir(), "cpu.out")
	var texts []string
	for _, more := range []string{"-parallel=1", "-parallel=2", "-cpuprofile=" + profile} {
		var out, info strings.Builder
		err := run(t.Context(), contentDir, []string{"-seed", "3", "-matches", "2", "-hours", "0.05", "-seats", "japan:insane, :hard", more}, &out, &info)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(info.String(), "2 of 2: seed ") || !strings.Contains(info.String(), "days a minute") || strings.Contains(out.String(), "minute") {
			t.Errorf("the output is\n%s\nand besides\n%s", &out, &info)
		}
		texts = append(texts, out.String())
	}
	if texts[0] != texts[1] || texts[0] != texts[2] {
		t.Error("the results differ")
	}
	if file, err := os.Stat(profile); err != nil || file.Size() == 0 {
		t.Errorf("no profile: %v", err)
	}
	var results struct{ Matches []simulate.Match }
	if err := json.Unmarshal([]byte(texts[0]), &results); err != nil {
		t.Fatal(err)
	}
	if m := results.Matches; len(m) != 2 || m[0].Seed != 3 || m[1].Seed != 4 || m[0].Tick != 900 || m[0].Seats[0].Nation != "japan" || m[0].Hash == m[1].Hash {
		t.Errorf("results %+v", m)
	}
}

func TestAStopPrintsWhatThereIs(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	stop()
	var out, info strings.Builder
	if err := run(ctx, contentDir, nil, &out, &info); !errors.Is(err, context.Canceled) || strings.TrimSpace(out.String()) != "{\n  \"matches\": []\n}" {
		t.Errorf("%v, printed %q", err, &out)
	}
}

func TestSeatsThatAreDrawn(t *testing.T) {
	t.Parallel()
	o, err := parse([]string{"-nations", "5", "-levels", "easy, insane", "-days", "30", "-hours", "720"}, &strings.Builder{})
	if err != nil {
		t.Fatal(err)
	}
	levels := ""
	for _, s := range o.Seats {
		levels += s.Nation + s.Level + " "
	}
	if levels != "easy insane easy insane easy " || o.EndTick != 30*simulate.TicksPerDay || o.Parallel < 1 {
		t.Errorf("%s, %+v", levels, o)
	}
}

func TestTwoLevelsAreCompared(t *testing.T) {
	t.Parallel()
	args := strings.Fields("-seed 4 -matches 2 -nations 4 -hours 0.05 -compare easy,medium -least")
	var out, info strings.Builder
	if err := run(t.Context(), contentDir, append(args, "0"), &out, &info); err != nil {
		t.Fatal(err)
	}
	var results struct {
		Matches    []simulate.Match
		Comparison simulate.Comparison
	}
	if err := json.Unmarshal([]byte(out.String()), &results); err != nil {
		t.Fatal(err)
	}
	m, c := results.Matches, results.Comparison
	if len(m) != 2 || m[0].Seed != 4 || m[1].Seed != 4 || !m[1].Mirrored || m[0].Seats[0].Level != "easy" || m[1].Seats[0].Level != "medium" ||
		c.Matches != 2 || c.Low.Level != "easy" || c.High.Level != "medium" || c.Low.Wins+c.High.Wins != 2 {
		t.Errorf("results %+v", results)
	}
	if !strings.Contains(info.String(), "medium beat easy in ") || !strings.Contains(info.String(), "\neasy    place ") {
		t.Errorf("it says\n%s", &info)
	}
	out.Reset()
	if err := run(t.Context(), contentDir, append(args, "100.5"), &out, &info); !errors.Is(err, errRate) || !strings.Contains(out.String(), "comparison") {
		t.Errorf("error %v, printed %q", err, &out)
	}
}

func TestLeaningsAreCompared(t *testing.T) {
	t.Parallel()
	var out, info strings.Builder
	args := strings.Fields("-seed 4 -matches 2 -nations 8 -hours 0.1 -levels hard,insane -leanings")
	if err := run(t.Context(), contentDir, args, &out, &info); err != nil {
		t.Fatal(err)
	}
	var results struct {
		Matches  []simulate.Match
		Leanings simulate.Leanings
	}
	if err := json.Unmarshal([]byte(out.String()), &results); err != nil {
		t.Fatal(err)
	}
	m, l := results.Matches, results.Leanings
	if len(m) != 2 || len(m[0].Neutral) != 4 || len(m[1].Neutral) != 4 || slices.Contains(m[1].Neutral, m[0].Neutral[0]) ||
		m[0].Seats[1].Level != "hard" || m[0].Seats[2].Level != "insane" || m[1].Seats[2].Level != "insane" {
		t.Errorf("matches %+v", m)
	}
	if l.Seeds != 1 || l.All.Pairs != 8 || len(l.ByNation) != 8 || !strings.Contains(info.String(), "all        8 pairs, better with it in ") ||
		len(l.Cells) < 5 || !strings.Contains(info.String(), "\nall        hard        4 ") {
		t.Errorf("leanings %+v, it says\n%s", l, &info)
	}
}

func TestTheBalanceIsMeasured(t *testing.T) {
	t.Parallel()
	var out, info strings.Builder
	args := strings.Fields("-seed 4 -matches 2 -nations 2 -hours 0.1 -levels easy,hard -one-level -balance")
	if err := run(t.Context(), contentDir, args, &out, &info); err != nil {
		t.Fatal(err)
	}
	var results struct {
		Matches []simulate.Match
		Balance simulate.Balance
	}
	if err := json.Unmarshal([]byte(out.String()), &results); err != nil {
		t.Fatal(err)
	}
	m, b := results.Matches, results.Balance
	if m[0].Seats[1].Level != "easy" || m[1].Seats[0].Level != "hard" || b.All.Matches != 2 || len(b.ByLevel) != 2 || len(b.All.Paths) != 3 || len(b.All.Nations) < 2 {
		t.Errorf("balance %+v", b)
	}
	for _, text := range []string{"\nLevel all, 2 matches.", "\nLevel hard, 1 matches.", "| " + m[0].Winner + " | 1 | ", "\n| military | ", "\nThe win rates are ", "\nNot proven, ", "\nNo limit is broken."} {
		if !strings.Contains(info.String(), text) {
			t.Errorf("%q is missing in\n%s", text, &info)
		}
	}
}

func TestExpansionIsMeasured(t *testing.T) {
	t.Parallel()
	for _, seats := range []string{"-nations 4 -levels hard", "-seats japan:hard,joseon_korea:hard,ming_china:hard,ayutthaya:hard"} {
		var out, info strings.Builder
		args := append(strings.Fields("-seed 4 -matches 2 -hours 0.1 -expansion"), strings.Fields(seats)...)
		if err := run(t.Context(), contentDir, args, &out, &info); !errors.Is(err, errLimit) || !strings.Contains(err.Error(), "did not get more land") { // So soon nobody has.
			t.Fatal(err)
		}
		var results struct {
			Matches   []simulate.Match
			Expansion simulate.Expansion
		}
		if err := json.Unmarshal([]byte(out.String()), &results); err != nil {
			t.Fatal(err)
		}
		m, e := results.Matches, results.Expansion
		if len(m) != 2 || len(m[0].Uncontrolled) != 2 || len(m[0].Neutral) != 2 || !slices.Contains(m[1].Uncontrolled, m[0].Neutral[0]) || e.Seeds != 1 || e.Uncontrolled.Nations != 4 {
			t.Errorf("matches %+v", m)
		}
		if !strings.Contains(info.String(), "\n| uncontrolled | ") || !strings.Contains(info.String(), "\n| 1 | measured | ") || !strings.Contains(info.String(), "\nBroken limits:\n") {
			t.Errorf("it says\n%s", &info)
		}
	}
}

func TestWhatRunRefuses(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "missing", "cpu.out")
	for args, want := range map[string]string{
		"-speed 3":                        "not defined",
		"now":                             `"now" is not a flag`,
		"-matches 0":                      "0 matches",
		"-parallel 0":                     "0 matches at a time",
		"-days 8":                         "7, 14 or 30",
		"-hours 0":                        "more than 0 and at most 168 hours",
		"-hours NaN":                      "more than 0",
		"-days 14 -hours 337":             "at most 336 hours",
		"-nations 17":                     "from 1 to 16",
		"-levels divine":                  `no level "divine", there are [easy medium hard insane]`,
		"-seats kongo":                    `"kongo" is not like nation:level`,
		"-seats atlantis:easy":            `no nation "atlantis"`,
		"-seats kongo:easy -levels":       "flag needs an argument",
		"-seats :easy -nations 3":         "cannot go together",
		"-compare easy":                   "two different levels",
		"-compare easy,easy":              "two different levels",
		"-compare easy,hard -levels easy": "without -seats and -levels",
		"-least 65":                       "-least needs -compare",
		"-compare easy,hard":              "1 mirrored matches",
		"-leanings":                       "1 mirrored matches",
		"-leanings -compare easy,hard":    "cannot go together",
		"-expansion":                      "1 mirrored matches",
		"-expansion -balance":             "cannot go together",
		"-one-level -seats :easy":         "cannot go together",
		"-one-level -levels easy,divine":  `no level "divine"`,
		"-cpuprofile " + missing:          "missing",
		"-hours 0.01 -matches -1000":      "-1000 matches",
	} {
		var out strings.Builder
		err := run(t.Context(), contentDir, strings.Fields(args), &out, &strings.Builder{})
		if err == nil || !strings.Contains(err.Error(), want) || out.Len() > 0 {
			t.Errorf("%s: %v, printed %q", args, err, &out)
		}
	}
	if err := run(t.Context(), "missing", nil, &strings.Builder{}, &strings.Builder{}); err == nil {
		t.Error("it ran without game data")
	}
	if err := run(t.Context(), t.TempDir(), nil, &strings.Builder{}, &strings.Builder{}); err == nil {
		t.Error("it ran with an empty directory")
	}
	var help strings.Builder
	if err := run(t.Context(), contentDir, []string{"-h"}, &strings.Builder{}, &help); !errors.Is(err, flag.ErrHelp) || !strings.Contains(help.String(), "-parallel") {
		t.Errorf("%v, help %q", err, &help)
	}
}

func TestARunGoesOnFromItsFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "results.jsonl")
	args := []string{"-seed", "3", "-matches", "4", "-hours", "0.05", "-nations", "2", "-levels", "easy,hard", "-one-level"}
	var whole, out, info strings.Builder
	if err := run(t.Context(), contentDir, args, &whole, &info); err != nil {
		t.Fatal(err)
	}
	args = append(args, "-results", path)
	if err := run(t.Context(), contentDir, args, &out, &info); err != nil || out.String() != whole.String() {
		t.Fatalf("with a file: %v, the same results %t", err, out.String() == whole.String())
	}
	// Leave the first two matches, as if the run had been stopped there.
	text, err := os.ReadFile(path) //nolint:gosec // Of this test.
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(text), "\n")
	if len(lines) != 6 {
		t.Fatalf("the file has %d lines", len(lines)-1)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines[:3], "")), 0o600); err != nil { //nolint:gosec // Of this test.
		t.Fatal(err)
	}
	out.Reset()
	info.Reset()
	if err := run(t.Context(), contentDir, args, &out, &info); err != nil || out.String() != whole.String() {
		t.Errorf("continued: %v, the same results %t", err, out.String() == whole.String())
	}
	if got := info.String(); !strings.HasPrefix(got, "2 of 4 matches are in ") || !strings.Contains(got, "\n4 of 4: seed ") || !strings.Contains(got, "\n2 matches, ") {
		t.Errorf("printed\n%s", got)
	}
	if err := run(t.Context(), contentDir, append(args, "-seed", "4"), &out, &info); !errors.Is(err, simulate.ErrResults) {
		t.Errorf("another seed: %v", err)
	}
}
