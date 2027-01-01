package wait

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// failing is a test that may fail.
type failing struct {
	testing.TB
	said string
}

func (*failing) Helper() {}

func (f *failing) Fatalf(format string, args ...any) {
	f.said = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func TestUntil(t *testing.T) {
	never := func() bool { return false }
	for _, c := range []struct {
		name     string
		happened func(start time.Time) bool
		seen     []func() string
		took     time.Duration
		said     string
	}{
		{"at once", func(time.Time) bool { return true }, nil, 0, ""},
		{"later", func(start time.Time) bool { return time.Since(start) >= time.Second }, nil, time.Second, ""},
		{"never", func(time.Time) bool { return never() }, nil, time.Minute, "still waiting for a miracle after 1m0s"},
		{
			"never, with the state", func(time.Time) bool { return never() },
			[]func() string{func() string { return "tick 5" }, func() string { return "tick 10" }},
			time.Minute, "still waiting for a miracle after 1m0s: tick 5, tick 10",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f, start, done := &failing{TB: t}, time.Now(), make(chan struct{})
				go func() {
					defer close(done)
					Until(f, time.Minute, "a miracle", func() bool { return c.happened(start) }, c.seen...)
				}()
				<-done
				if took := time.Since(start); took != c.took || f.said != c.said {
					t.Errorf("it took %v and said %q, want %v and %q", took, f.said, c.took, c.said)
				}
			})
		})
	}
}

// reason begins a comment right before a loop or another wait, or in its first line, that says why it ends without a limit.
const reason = "// Ends without a limit: "

// excuses returns the lines of a file that a reason is for.
func excuses(files *token.FileSet, file *ast.File) map[int]bool {
	excused := map[int]bool{}
	for _, group := range file.Comments {
		for _, c := range group.List {
			if strings.HasPrefix(c.Text, reason) {
				excused[files.Position(c.Pos()).Line] = true
				excused[files.Position(group.End()).Line+1] = true
			}
		}
	}
	return excused
}

// endless returns the lines of the loops in a file that wait without a limit. A loop waits if it sleeps, lets a bubble settle or
// receives from time.After. It has a limit if a condition in it reads the clock or compares what it counts, or if it is that of a
// benchmark. This is no proof. It is to remind whoever writes such a loop.
func endless(files *token.FileSet, file *ast.File) (lines []int) {
	excused := excuses(files, file)
	ast.Inspect(file, func(n ast.Node) bool {
		loop, ok := n.(*ast.ForStmt)
		if !ok {
			return true
		}
		if line := files.Position(loop.Pos()).Line; waits(loop) && !limited(loop) && !excused[line] {
			lines = append(lines, line)
		}
		return true
	})
	return lines
}

// called returns the package or value and the name of what is called, if it has both.
func called(n ast.Node) (on, name string) {
	call, ok := n.(*ast.CallExpr)
	if !ok {
		return "", ""
	}
	function, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", ""
	}
	if x, ok := function.X.(*ast.Ident); ok {
		on = x.Name
	}
	return on, function.Sel.Name
}

func waits(loop *ast.ForStmt) (found bool) {
	ast.Inspect(loop, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false // It may run anywhere.
		}
		switch on, name := called(n); {
		case on == "time" && (name == "Sleep" || name == "After"), on == "synctest" && name == "Wait", name == "settle", name == "pause":
			found = true
		}
		return true
	})
	return found
}

func limited(loop *ast.ForStmt) (found bool) {
	counter := ""
	switch post := loop.Post.(type) {
	case *ast.IncDecStmt:
		if x, ok := post.X.(*ast.Ident); ok {
			counter = x.Name
		}
	case *ast.AssignStmt:
		if x, ok := post.Lhs[0].(*ast.Ident); ok && post.Tok != token.ASSIGN {
			counter = x.Name
		}
	}
	judge := func(condition ast.Node) {
		if condition == nil {
			return
		}
		ast.Inspect(condition, func(n ast.Node) bool {
			on, name := called(n)
			if on == "time" && (name == "Since" || name == "Now" || name == "Until") || name == "Loop" {
				found = true
			}
			compared, ok := n.(*ast.BinaryExpr)
			if !ok || counter == "" || !slices.Contains([]token.Token{token.LSS, token.LEQ, token.GTR, token.GEQ}, compared.Op) {
				return true
			}
			for _, side := range []ast.Expr{compared.X, compared.Y} {
				if x, ok := side.(*ast.Ident); ok && x.Name == counter {
					found = true
				}
			}
			return true
		})
	}
	judge(loop.Cond)
	ast.Inspect(loop.Body, func(n ast.Node) bool {
		if branch, ok := n.(*ast.IfStmt); ok {
			judge(branch.Init)
			judge(branch.Cond)
		}
		return true
	})
	return found
}

func TestEndless(t *testing.T) {
	for _, c := range []struct {
		name, loop string
		want       bool
	}{
		{"sleeps until something happens", "for !happened() { time.Sleep(1) }", true},
		{"sleeps after each round", "for ; !happened(); time.Sleep(1) {}", true},
		{"has no condition", "for { if happened() { break }; time.Sleep(1) }", true},
		{"receives", "for !happened() { <-time.After(1) }", true},
		{"lets a bubble settle", "for !happened() { synctest.Wait() }", true},
		{"lets an arena settle", "for !happened() { a.pause(1) }", true},
		{"only counts", "for n := 0; !happened(); n++ { time.Sleep(1) }", true},
		{"only measures", "for !happened() { time.Sleep(1); took = time.Since(start) }", true},
		{"has another reason", "for !happened() { // It ends.\n time.Sleep(1) }", true},

		{"has a deadline", "for !happened() { if time.Now().After(deadline) { t.Fatal() }; time.Sleep(1) }", false},
		{"measures and gives up", "for { if d := time.Since(start); d > limit { return }; time.Sleep(1) }", false},
		{"has a limit in its condition", "for time.Since(start) < limit { time.Sleep(1) }", false},
		{"counts to a limit", "for n := 0; n < 5; n++ { time.Sleep(1) }", false},
		{"counts and gives up", "for n := 0; !happened(); n++ { if n > 5 { t.Fatal() }; time.Sleep(1) }", false},
		{"adds up to a limit", "for d := 0; !happened(); d += 5 { if d > 50 { t.Fatal() }; time.Sleep(1) }", false},
		{"is a benchmark", "for b.Loop() { time.Sleep(1) }", false},
		{"ranges", "for range 5 { time.Sleep(1) }", false},
		{"does not wait", "for !happened() { step() }", false},
		{"only starts something", "for !happened() { start(func() { time.Sleep(1) }) }", false},
		{"is excused before it", reason + "the test closes stop.\nfor !happened() { time.Sleep(1) }", false},
		{"is excused in its line", "for !happened() { " + reason + "the test closes stop.\n time.Sleep(1) }", false},
	} {
		files := token.NewFileSet()
		file, err := parser.ParseFile(files, "", "package p\nfunc f() {\n"+c.loop+"\n}", parser.ParseComments)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := len(endless(files, file)) > 0; got != c.want {
			t.Errorf("a loop that %s: endless = %v, want %v", c.name, got, c.want)
		}
	}
}

// No test of the server may wait without a limit. One that did ran for 25 minutes in CI and said nothing. The helpers that tests
// share are read too, which are the other files that import testing.
func TestNoTestWaitsForEver(t *testing.T) {
	files, packages, read := token.NewFileSet(), map[string][]*ast.File{}, 0
	err := filepath.WalkDir("../..", func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") {
			return err
		}
		file, err := parser.ParseFile(files, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(file.Imports, func(i *ast.ImportSpec) bool { return i.Path.Value == `"testing"` }) || strings.HasSuffix(path, "_test.go") {
			read++
			packages[filepath.Dir(path)] = append(packages[filepath.Dir(path)], file)
		}
		return nil
	})
	if err != nil || read < 100 {
		t.Errorf("%d files with tests were read, %v", read, err)
	}
	for _, pkg := range packages {
		inBubble := bubbles(pkg)
		for _, file := range pkg {
			for use, lines := range map[string][]int{
				"waits in a loop without a limit. Use wait.Until":         endless(files, file),
				"waits without a limit. Use wait.Receive or wait.Done":    blocked(files, file, inBubble),
				"asks in a loop until the answer changes. Use wait.UseUp": asking(files, file),
			} {
				for _, line := range lines {
					t.Errorf("%s:%d %s, or say in a comment why it ends: %s...", files.Position(file.Pos()).Filename, line, use, reason)
				}
			}
		}
	}
}
