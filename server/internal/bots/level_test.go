package bots_test

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/content"
)

func load(t *testing.T) *content.Set {
	t.Helper()
	set, err := content.Load(os.DirFS("../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestLevelsOfTheGame(t *testing.T) {
	set := load(t)
	if err := bots.CheckLevels(set); err != nil {
		t.Fatal(err)
	}
	last := int64(1 << 60)
	for _, name := range bots.Levels {
		l, err := bots.LevelOf(set, name)
		if err != nil || l.Interval >= last {
			t.Errorf("%s decides every %d ticks, the level before it every %d, %v", name, l.Interval, last, err)
		}
		last = l.Interval
	}
	unknown, err := bots.LevelOf(set, "divine")
	if medium, _ := bots.LevelOf(set, "medium"); err != nil || unknown != medium {
		t.Errorf("an unknown level plays like %+v, %v", unknown, err)
	}
	used := 0
	for key := range set.Balance.All() {
		if strings.HasPrefix(key, bots.Prefix) {
			used++
		}
	}
	if used != bots.Numbers*len(bots.Levels) {
		t.Errorf("%d balance numbers of bots, want %d for each of %d levels", used, bots.Numbers, len(bots.Levels))
	}
}

func TestNumbersOfLevelsThatMakeNoSense(t *testing.T) {
	text, err := os.ReadFile("../../../content/balance/bots.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// with returns the numbers with one of them changed, or left out if the value is empty.
	with := func(key, value string) *content.Set {
		lines := strings.Split(string(text), "\n")
		for i, line := range lines {
			if strings.HasPrefix(line, "- key: "+key+" ") {
				lines[i+1] = "  value: " + value
				if value == "" {
					lines[i], lines[i+1] = "", ""
				}
			}
		}
		set, err := content.Load(fstest.MapFS{"balance/bots.yaml": {Data: []byte(strings.Join(lines, "\n"))}})
		if err != nil {
			t.Fatal(err)
		}
		return set
	}
	for _, tt := range [][2]string{{"interval_ticks", "0"}, {"interval_ticks", "3001"}, {"proposals", "0"}, {"war_cause", "2"}, {"weighs_events", "2"}, {"spies", ""}} {
		key := "bot_hard_" + tt[0]
		set := with(key, tt[1])
		if err := bots.CheckLevels(set); !errors.Is(err, bots.ErrLevels) || !strings.Contains(fmt.Sprint(err), key) {
			t.Errorf("%s = %q: %v", key, tt[1], err)
		}
		if _, err := bots.LevelOf(set, "easy"); err != nil {
			t.Errorf("%s = %q makes easy invalid: %v", key, tt[1], err)
		}
	}
}
