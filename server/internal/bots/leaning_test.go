package bots_test

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/content"
)

func TestLeaningsOfTheNations(t *testing.T) {
	set := load(t)
	used := map[string]int{}
	for nation, n := range set.Playable() {
		used[n.Leaning.Kind]++
		for _, name := range bots.Levels {
			plain, err := bots.LevelOf(set, name)
			if err != nil {
				t.Fatal(err)
			}
			leaning, err := bots.LevelFor(set, name, nation)
			if err != nil || leaning == plain || leaning.Interval != plain.Interval {
				t.Errorf("%s plays %s like %+v, %v", name, nation, leaning, err)
			}
		}
	}
	for _, kind := range content.Leanings {
		if used[kind] < 2 {
			t.Errorf("%d nations have the leaning %s", used[kind], kind)
		}
	}
	for _, nation := range []string{"brunei", "atlantis", ""} {
		plain, _ := bots.LevelOf(set, "hard")
		if l, err := bots.LevelFor(set, "hard", nation); err != nil || l != plain {
			t.Errorf("%q has a leaning: %+v, %v", nation, l, err)
		}
	}
}

// withLeanings returns the balance of the levels with other numbers for the leanings, and one nation that likes trade.
func withLeanings(t *testing.T, numbers string) *content.Set {
	t.Helper()
	levels, err := os.ReadFile("../../../content/balance/bots.yaml")
	if err != nil {
		t.Fatal(err)
	}
	set, err := content.Load(fstest.MapFS{
		"balance/bots.yaml":     {Data: levels},
		"balance/leanings.yaml": {Data: []byte(numbers)},
		"nations/test.yaml":     {Data: []byte("- {key: n, name: N, culture: c, sources: [Test], leaning: {kind: trade, reason: Test, sources: [Test]}}\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestWhatAShiftChanges(t *testing.T) {
	set := withLeanings(t, "- {key: leaning_trade_granary_hours, value: 99}\n- {key: leaning_trade_spies, value: 99}\n- {key: leaning_trade_proposals, value: -99}\n"+
		"- {key: leaning_trade_surveys, value: 2}\n- {key: leaning_trade_interval_ticks, value: 5}\n- {key: leaning_caution_courts, value: 5}\n")
	want, _ := bots.LevelOf(set, "easy")
	want.Granary, want.Proposals, want.Surveys = 72, 1, want.Surveys+2 // This level has no spies.
	if got, err := bots.LevelFor(set, "easy", "n"); err != nil || got != want {
		t.Errorf("it plays like %+v, %v, want %+v", got, err, want)
	}
	if got, err := bots.LevelFor(set, "insane", "n"); err != nil || got.Spies != 4 {
		t.Errorf("%d spies, %v", got.Spies, err)
	}
}

func TestNumbersOfLeaningsThatMakeNoSense(t *testing.T) {
	good := ""
	for _, kind := range content.Leanings {
		good += "- {key: leaning_" + kind + "_courts, value: 1}\n"
	}
	if err := bots.CheckLevels(withLeanings(t, good)); err != nil {
		t.Fatal(err)
	}
	for numbers, want := range map[string]string{
		good + "- {key: leaning_trade_spies, value: 0}\n":                         "leaning_trade_spies = 0 shifts nothing",
		good + "- {key: leaning_trade_luck, value: 3}\n":                          "leaning_trade_luck = 3 shifts nothing",
		good + "- {key: leaning_sloth_spies, value: 3}\n":                         "leaning_sloth_spies = 3 shifts nothing",
		good + "- {key: leaning_trade_interval_ticks, value: 3}\n":                "leaning_trade_interval_ticks = 3 shifts nothing",
		strings.Replace(good, "- {key: leaning_trade_courts, value: 1}\n", "", 1): "no number of the leaning trade",
	} {
		if err := bots.CheckLevels(withLeanings(t, numbers)); !errors.Is(err, bots.ErrLevels) || !strings.Contains(fmt.Sprint(err), want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
	if !slices.IsSorted(content.Leanings) {
		t.Error("the leanings are not in order")
	}
}
