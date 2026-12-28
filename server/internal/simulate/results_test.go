package simulate_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots/planner"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/simulate"
)

func resultOptions(t *testing.T) simulate.Options {
	t.Helper()
	return simulate.Options{
		Content: load(t), Seed: 7, Matches: 4, Days: 7, EndTick: 3 * kernel.Tick(kernel.Economy), Parallel: 1, Mirrored: true,
		Seats: []simulate.Seat{{Nation: "japan", Level: "hard", Neutral: true}, {Level: "hard", Neutral: true, Uncontrolled: true}},
	}
}

// runWith runs o with a file of results.
func runWith(ctx context.Context, t *testing.T, path string, o simulate.Options) ([]simulate.Match, error) {
	t.Helper()
	r, err := simulate.OpenResults(path, "one", &o)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	}()
	o.Results = r
	return simulate.Run(ctx, o)
}

func TestAStoppedRunGoesOn(t *testing.T) {
	t.Parallel()
	o, path := resultOptions(t), filepath.Join(t.TempDir(), "results.jsonl")
	whole, err := simulate.Run(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := o
	stopped.Watch = func(simulate.Match) { stop() }
	if list, err := runWith(ctx, t, path, stopped); !errors.Is(err, context.Canceled) || len(list) != 1 {
		t.Fatalf("%d matches, %v", len(list), err)
	}
	// The computer failed in the middle of the next line.
	text, err := os.ReadFile(path) //nolint:gosec // Of this test.
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(text, `{"number":1,"match":{"se`...), 0o600); err != nil { //nolint:gosec // Of this test.
		t.Fatal(err)
	}

	var played []uint64
	o.Parallel, o.Watch = 2, func(m simulate.Match) { played = append(played, m.Seed) }
	again, err := runWith(t.Context(), t, path, o)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(played)
	if !slices.Equal(played, []uint64{7, 8, 8}) {
		t.Errorf("played the seeds %v", played)
	}
	if encode(t, again) != encode(t, whole) {
		t.Error("the results differ from those of a run that was not stopped")
	}
	a, b := simulate.CompareExpansion(again), simulate.CompareExpansion(whole)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("the comparison is %+v, not %+v", a, b)
	}

	played = nil
	if list, err := runWith(t.Context(), t, path, o); err != nil || played != nil || encode(t, list) != encode(t, whole) {
		t.Errorf("a file with all matches: played %v, %v", played, err)
	}
}

func TestResultsThatAreRefused(t *testing.T) {
	t.Parallel()
	o, path := resultOptions(t), filepath.Join(t.TempDir(), "results.jsonl")
	r, err := simulate.OpenResults(path, "one", &o)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	changed := func(change func(*simulate.Options)) simulate.Options {
		o := resultOptions(t)
		change(&o)
		return o
	}
	for name, other := range map[string]simulate.Options{
		"seed":     changed(func(o *simulate.Options) { o.Seed++ }),
		"matches":  changed(func(o *simulate.Options) { o.Matches += 2 }),
		"days":     changed(func(o *simulate.Options) { o.Days = 14 }),
		"end":      changed(func(o *simulate.Options) { o.EndTick++ }),
		"level":    changed(func(o *simulate.Options) { o.Seats[0].Level = "easy" }),
		"leaning":  changed(func(o *simulate.Options) { o.Seats[0].Neutral = false }),
		"control":  changed(func(o *simulate.Options) { o.Seats[1].Uncontrolled = false }),
		"turns":    changed(func(o *simulate.Options) { o.InTurn = []string{"easy"} }),
		"mirrored": changed(func(o *simulate.Options) { o.Mirrored = false }),
		"content":  changed(func(o *simulate.Options) { o.Content.Hash[0]++ }),
		"brain":    changed(func(o *simulate.Options) { o.Seats[0].Brain = planner.New }),
	} {
		if _, err := simulate.OpenResults(path, "one", &other); !errors.Is(err, simulate.ErrResults) {
			t.Errorf("other %s: %v", name, err)
		}
	}
	if _, err := simulate.OpenResults(path, "two", &o); !errors.Is(err, simulate.ErrResults) {
		t.Errorf("another program: %v", err)
	}
	none := changed(func(o *simulate.Options) { o.Matches = 0 })
	if _, err := simulate.OpenResults(path, "one", &none); !errors.Is(err, simulate.ErrOptions) {
		t.Errorf("no matches: %v", err)
	}
	if _, err := simulate.OpenResults(filepath.Join(path, "none"), "one", &o); err == nil {
		t.Error("opened a file in a file")
	}
	if r, err := simulate.OpenResults(path, "one", &o); err != nil || r.Done() != 0 || r.Close() != nil {
		t.Errorf("the same options: %v", err)
	}

	head, err := os.ReadFile(path) //nolint:gosec // Of this test.
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{
		"something else":                                         "is from other options",
		string(head) + "{\n":                                     "broken line",
		string(head) + `{"number":4}`:                            "", // Half a line is dropped.
		string(head) + "{\"number\":4}\n":                        "does not belong",
		string(head) + "{\"number\":0,\"match\":{\"seed\":8}}\n": "does not belong",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		r, err := simulate.OpenResults(path, "one", &o)
		if want == "" {
			if err != nil || r.Close() != nil {
				t.Errorf("%q: %v", text[len(head):], err)
			}
		} else if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", want, err)
		}
	}
}

func TestAMatchThatCannotBeKeptStopsTheRun(t *testing.T) {
	t.Parallel()
	o := resultOptions(t)
	r, err := simulate.OpenResults(filepath.Join(t.TempDir(), "results.jsonl"), "one", &o)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	o.Results = r
	if list, err := simulate.Run(t.Context(), o); !errors.Is(err, os.ErrClosed) || len(list) != 1 {
		t.Errorf("%d matches, %v", len(list), err)
	}
}
