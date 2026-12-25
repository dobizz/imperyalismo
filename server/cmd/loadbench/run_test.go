package main

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const contentDir = "../../../content"

// failing is a writer that never works.
type failing struct{}

var errFull = errors.New("the disk is full")

func (failing) Write([]byte) (int, error) { return 0, errFull }

func TestRun(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	if err := run(contentDir, 30, 10, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"16 nations, 3200 units, 30 ticks", "tick p50", "tick p99", "copy for a snapshot", "copy for a preview", "whole preview"} {
		if got := strings.Count(out.String(), want); got != len(scenarios) {
			t.Errorf("%q is there %d times, want %d:\n%s", want, got, len(scenarios), &out)
		}
	}
	if strings.Contains(out.String(), "  0\n") {
		t.Errorf("nothing moved:\n%s", &out)
	}
}

// In the scenario of a battle units strike each other in every round, and none is lost for good.
func TestBattle(t *testing.T) {
	t.Parallel()
	set, err := content.Load(os.DirFS(contentDir))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(scenarios, func(s scenario) bool { return s.battle })
	c, err := newCrowd(set, scenarios[i])
	if err != nil {
		t.Fatal(err)
	}
	hurt := 0
	const rounds, roundTicks = 6, 5
	for range rounds {
		if _, err := measure(c, roundTicks, 1000); err != nil {
			t.Fatal(err)
		}
		for u := range c.State().World.Units() {
			if u.Strength < u.FullStrength {
				hurt++
			}
		}
	}
	if err := c.heal(); err != nil {
		t.Fatal(err)
	}
	for _, x := range c.walkers {
		if u, ok := c.State().World.Unit(x.unit); !ok || u.Strength != u.FullStrength || u.Morale != world.FullMorale {
			t.Fatalf("unit %+v is not as at the start", u)
		}
	}
	if hurt < 50*rounds || c.fallen == 0 {
		t.Errorf("%d units were hurt and %d fell in %d rounds, which is no battle", hurt, c.fallen, rounds)
	}
}

func TestRunRefuses(t *testing.T) {
	t.Parallel()
	if err := run(contentDir, 0, 1, &strings.Builder{}); !errors.Is(err, errTicks) {
		t.Errorf("without ticks: %v", err)
	}
	if err := run("missing", 1, 1, &strings.Builder{}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("without content: %v", err)
	}
	if err := run(t.TempDir(), 1, 1, &strings.Builder{}); err == nil {
		t.Error("want an error for content without a map")
	}
	if err := run(contentDir, 1, 1, failing{}); !errors.Is(err, errFull) {
		t.Errorf("without a place to write: %v", err)
	}
}

func TestResult(t *testing.T) {
	t.Parallel()
	r := result{}
	for i := range 200 {
		r.ticks = append(r.ticks, time.Duration(200-i)*time.Millisecond)
	}
	got := r.String()
	for _, want := range []string{"tick p50              100.000 ms", "tick p99              198.000 ms", "tick max              200.000 ms", "MISSED"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "snapshot") {
		t.Errorf("a snapshot that was not taken is reported:\n%s", got)
	}
	if one := percentile([]time.Duration{7}, 50); one != 7 {
		t.Errorf("the median of one value is %d", one)
	}
}
