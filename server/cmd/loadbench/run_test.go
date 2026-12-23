package main

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"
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
	for _, want := range []string{"16 nations, 3200 units, 30 ticks", "tick p50", "tick p99", "copy for a snapshot"} {
		if got := strings.Count(out.String(), want); got != len(scenarios) {
			t.Errorf("%q is there %d times, want %d:\n%s", want, got, len(scenarios), &out)
		}
	}
	if strings.Contains(out.String(), "paths planned               0") {
		t.Errorf("nothing moved:\n%s", &out)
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
