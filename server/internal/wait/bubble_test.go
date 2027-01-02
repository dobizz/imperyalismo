package wait

import (
	"context"
	"go/ast"
	"go/token"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// tick starts a timer that goes on until the test ends, like that of a match.
func tick(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background()) // Not t.Context(), which ends before the cleanups.
	var all sync.WaitGroup
	all.Go(func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
			case <-ctx.Done():
				return
			}
		}
	})
	t.Cleanup(func() {
		cancel()
		Done(t, time.Minute, "the ticker to stop", all.Wait)
	})
}

// neverReturns is a broken call. It is not inlined, so that a stack names it.
//
//go:noinline
func neverReturns(until <-chan struct{}) {
	<-until // Ends without a limit: whoever calls it wants to see what happens then.
}

func TestWatched(t *testing.T) {
	type late = <-chan struct{}
	for _, c := range []struct {
		name string
		test func(t *testing.T, late late)
		took time.Duration
		said bool
	}{
		{"in time", func(*testing.T, late) { time.Sleep(59 * time.Second) }, 59 * time.Second, false},
		{"a call that never returns", func(_ *testing.T, late late) { neverReturns(late) }, time.Minute, true},
		{"a cleanup that never returns", func(t *testing.T, late late) {
			t.Helper()
			t.Cleanup(func() { neverReturns(late) })
		}, time.Minute, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var took time.Duration
			var said string
			var end chan struct{}
			watched(t, time.Minute, func(t *testing.T) {
				end = make(chan struct{})
				tick(t)
				start := time.Now()
				t.Cleanup(func() { took = time.Since(start) })
				c.test(t, end)
			}, func(text string) { said = text; close(end) })
			if took != c.took || (said != "") != c.said {
				t.Errorf("it took %v and said %q, want %v", took, said, c.took)
			}
			if begin := t.Name() + " has not ended after 1m0s on the clock of its bubble. It is here:\n\ngoroutine "; c.said &&
				(!strings.HasPrefix(said, begin) || !strings.Contains(said, "wait.neverReturns(")) {
				t.Errorf("it said %q, want %q and the stack of the call", said, begin)
			}
		})
	}
}

// hang is set for the run of TestBubbleEndsTheRun that hangs.
const hang = "IMPERYALISMO_TEST_HANG"

// A bubble that hangs ends its run, although the ticker goes on and nobody can end the call.
func TestBubbleEndsTheRun(t *testing.T) {
	if os.Getenv(hang) != "" {
		Bubble(t, func(t *testing.T) {
			tick(t)
			neverReturns(make(chan struct{}))
		})
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	run := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBubbleEndsTheRun$") //nolint:gosec // This test itself.
	run.Env = append(os.Environ(), hang+"=yes")
	out, err := run.CombinedOutput()
	if text := string(out); err == nil || ctx.Err() != nil || !strings.Contains(text, "panic: TestBubbleEndsTheRun has not ended after 30m0s") ||
		!strings.Contains(text, "wait.neverReturns(") || !strings.Contains(text, "wait.tick") {
		t.Errorf("the run ended with %v and said %s", err, text)
	}
}

// unwatched returns the lines of a file that name synctest.Test, which has no limit if a timer goes on for ever.
func unwatched(files *token.FileSet, file *ast.File) (lines []int) {
	excused := excuses(files, file)
	ast.Inspect(file, func(n ast.Node) bool {
		x, ok := n.(*ast.SelectorExpr)
		if !ok || x.Sel.Name != "Test" {
			return true
		}
		if on, ok := x.X.(*ast.Ident); ok && on.Name == "synctest" {
			if line := files.Position(x.Pos()).Line; !excused[line] {
				lines = append(lines, line)
			}
		}
		return true
	})
	return lines
}

func TestUnwatched(t *testing.T) {
	for _, c := range []struct {
		name, code string
		want       bool
	}{
		{"starts a bubble", "synctest.Test(t, func(t *testing.T) {})", true},
		{"starts a bubble in a subtest", "t.Run(name, func(t *testing.T) { synctest.Test(t, run) })", true},
		{"gives the function away", "start := synctest.Test", true},

		{"is watched", "wait.Bubble(t, func(t *testing.T) { synctest.Wait() })", false},
		{"is excused", "synctest.Test(t, run) " + reason + "no timer goes on.", false},
	} {
		files, file := parsed(t, c.code)
		if got := len(unwatched(files, file)) > 0; got != c.want {
			t.Errorf("code that %s: unwatched = %v, want %v", c.name, got, c.want)
		}
	}
}
