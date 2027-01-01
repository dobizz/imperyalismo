package wait

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
	"testing/synctest"
	"time"
)

func TestReceive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		answers, closed, never := make(chan int), make(chan int), make(chan int)
		go func() { time.Sleep(time.Second); answers <- 7 }()
		close(closed)
		for _, c := range []struct {
			name string
			from <-chan int
			got  int
			took time.Duration
			said string
		}{
			{"later", answers, 7, time.Second, ""},
			{"closed", closed, 0, 0, ""},
			{"never", never, 0, time.Minute, "still waiting for a miracle after 1m0s"},
		} {
			got, start := 0, time.Now()
			said := ending(t, func(t testing.TB) { got = Receive(t, time.Minute, "a miracle", c.from) })
			if took := time.Since(start); got != c.got || took != c.took || said != c.said {
				t.Errorf("%s: got %d after %v and said %q, want %d, %v and %q", c.name, got, took, said, c.got, c.took, c.said)
			}
		}
	})
}

func TestDone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		never := make(chan struct{})
		defer close(never) // Or the bubble would not end.
		for _, c := range []struct {
			name  string
			block func()
			took  time.Duration
			said  string
		}{
			{"later", func() { time.Sleep(time.Second) }, time.Second, ""},
			// Ends without a limit: the test closes never.
			{"never", func() { <-never }, time.Minute, "still waiting for the server to stop after 1m0s"},
		} {
			start := time.Now()
			said := ending(t, func(t testing.TB) { Done(t, time.Minute, "the server to stop", c.block) })
			if took := time.Since(start); took != c.took || said != c.said {
				t.Errorf("%s: took %v and said %q, want %v and %q", c.name, took, said, c.took, c.said)
			}
		}
	})
}

func TestUseUp(t *testing.T) {
	for _, c := range []struct {
		name               string
		left, times, calls int
		said               string
	}{
		{"nothing left", 0, 0, 1, ""},
		{"some left", 3, 3, 4, ""},
		{"no budget at all", 1 << 30, 0, mostCalls, "the budget for orders is not used up after 500 calls"},
	} {
		times, calls := 0, 0
		said := ending(t, func(t testing.TB) {
			times = UseUp(t, "the budget for orders", func() bool { calls++; return calls <= c.left })
		})
		if times != c.times || calls != c.calls || said != c.said {
			t.Errorf("%s: granted %d of %d calls and said %q, want %d of %d and %q", c.name, times, calls, said, c.times, c.calls, c.said)
		}
	}
}

// ending runs a part of a test that may fail, and returns what it says then.
func ending(t *testing.T, part func(t testing.TB)) string {
	t.Helper()
	f, done := &failing{TB: t}, make(chan struct{})
	go func() {
		defer close(done)
		part(f)
	}()
	Receive(t, time.Hour, "the part to end", done)
	return f.said
}

// blocked returns the lines of a file where a test blocks without a limit: where it receives from a channel outside of a select, or
// calls the Wait of a wait group or a process. It leaves out
//
//   - other goroutines, because whoever waits for them has a limit, and what Done calls;
//   - <-time.After(...), which ends, and <-ctx.Done(), with which a stand-in waits until its caller gives up.
//
// What is written in a bubble of testing/synctest counts too. There a wait that cannot end is a deadlock, which ends the test, but not
// if a timer goes on for ever, such as that of a match. A limit in a bubble is on its clock and costs no time.
//
// Like endless it goes by names and sees no types, and does not see a range over a channel or a select that lacks a case for the limit.
func blocked(files *token.FileSet, file *ast.File) (lines []int) {
	excused := excuses(files, file)
	var look func(n ast.Node) bool
	parts := func(nodes ...ast.Node) {
		for _, n := range nodes {
			ast.Inspect(n, look)
		}
	}
	// others looks at what is given to a function, but not into the functions among it.
	others := func(call *ast.CallExpr) bool {
		parts(call.Fun)
		for _, x := range call.Args {
			if _, ok := x.(*ast.FuncLit); !ok {
				parts(x)
			}
		}
		return false
	}
	note := func(n ast.Node) {
		if line := files.Position(n.Pos()).Line; !excused[line] {
			lines = append(lines, line)
		}
	}
	look = func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.GoStmt:
			if _, ok := x.Call.Fun.(*ast.FuncLit); ok {
				for _, a := range x.Call.Args {
					parts(a)
				}
				return false
			}
		case *ast.CommClause:
			for _, s := range x.Body { // Not x.Comm, which the select waits for.
				parts(s)
			}
			return false
		case *ast.UnaryExpr:
			if x.Op == token.ARROW && !endsItself(x.X) {
				note(x)
			}
		case *ast.CallExpr:
			on, name := called(x)
			switch {
			case on == "wait" && name == "Done", name == "Go":
				return others(x)
			case name == "Wait" && on != "synctest" && len(x.Args) == 0:
				note(x)
			}
		}
		return true
	}
	parts(file)
	return lines
}

// endsItself reports whether a channel is that of time.After or of a context.
func endsItself(from ast.Expr) bool {
	on, name := called(from)
	if on == "time" && name == "After" || on == "ctx" && name == "Done" {
		return true
	}
	if name != "Done" {
		return false
	}
	_, of := called(from.(*ast.CallExpr).Fun.(*ast.SelectorExpr).X)
	return of == "Context"
}

// asking returns the lines of the loops that do nothing but ask, until the answer is another one, and do not count how often. If it
// never is, they do not end, and in a bubble nobody notices, because they never block.
func asking(files *token.FileSet, file *ast.File) (lines []int) {
	excused := excuses(files, file)
	ast.Inspect(file, func(n ast.Node) bool {
		loop, ok := n.(*ast.ForStmt)
		if !ok || loop.Cond == nil || limited(loop) || excused[files.Position(loop.Pos()).Line] {
			return true
		}
		for _, s := range loop.Body.List {
			if next, ok := s.(*ast.BranchStmt); !ok || next.Tok != token.CONTINUE {
				return true
			}
		}
		asks := false
		ast.Inspect(loop.Cond, func(n ast.Node) bool {
			if _, ok := n.(*ast.CallExpr); ok {
				asks = true
			}
			return true
		})
		if asks {
			lines = append(lines, files.Position(loop.Pos()).Line)
		}
		return true
	})
	return lines
}

// parsed returns a file with statements in a function.
func parsed(t *testing.T, statements string) (*token.FileSet, *ast.File) {
	t.Helper()
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, "", `package p
func f() {
`+statements+"\n}", parser.ParseComments)
	if err != nil {
		t.Fatalf("%s: %v", statements, err)
	}
	return files, file
}

func TestBlocked(t *testing.T) {
	for _, c := range []struct {
		name, code string
		want       bool
	}{
		{"receives", "<-done", true},
		{"receives a value", "if err := <-done; err != nil { t.Fatal(err) }", true},
		{"receives in a helper", "stop = func() { cancel(); <-done }", true},
		{"receives at the end", "defer func() { <-done }()", true},
		{"receives after a select", "select { case <-a: <-b; case <-c: }", true},
		{"waits for a match", "<-match.Done()", true},
		{"waits for a wait group", "all.Wait()", true},
		{"waits for a process", "err := l.cmd.Wait()", true},
		{"receives in a bubble", "synctest.Test(t, func(t *testing.T) { <-done })", true},
		{"receives in a bubble of a helper", "inBubble(t, func(t *testing.T) { <-done })", true},
		{"waits for a wait group in a bubble", "synctest.Test(t, func(t *testing.T) { all.Wait() })", true},
		{"receives in a subtest", "t.Run(name, func(t *testing.T) { <-done })", true},
		{"receives what it starts something with", "go run(<-first)", true},
		{"has another reason", "<-done // It ends.", true},

		{"selects", "select { case <-done: case <-time.After(1): }", false},
		{"has a limit", `wait.Receive(t, 1, "it", done)`, false},
		{"has a limit for a wait group", `wait.Done(t, 1, "it", all.Wait)`, false},
		{"has a limit for a process", `wait.Done(t, 1, "it", func() { err = cmd.Wait() })`, false},
		{"sleeps", "<-time.After(1)", false},
		{"is a stand-in", "<-ctx.Done()", false},
		{"is a handler", "<-r.Context().Done()", false},
		{"has a limit in a bubble", `synctest.Test(t, func(t *testing.T) { wait.Receive(t, 1, "it", done) })`, false},
		{"is another goroutine in a bubble", "synctest.Test(t, func(t *testing.T) { go func() { <-start }() })", false},
		{"lets a bubble settle", "synctest.Wait()", false},
		{"is another goroutine", "go func() { <-start }()", false},
		{"is a goroutine of a wait group", "all.Go(func() { <-start })", false},
		{"is excused before it", reason + "the test closes it.\n<-done", false},
		{"is excused in its line", "<-done " + reason + "the test closes it.", false},
	} {
		files, file := parsed(t, c.code)
		if got := len(blocked(files, file)) > 0; got != c.want {
			t.Errorf("code that %s: blocked = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAsking(t *testing.T) {
	for _, c := range []struct {
		name, loop string
		want       bool
	}{
		{"has an empty body", "for l.Preview(1) {}", true},
		{"only goes on", "for l.Agent(1) == nil { continue }", true},
		{"only counts", "for n := 0; l.Preview(1); n++ {}", true},

		{"counts to a limit", "for n := 0; n < 5 && l.Preview(1); n++ {}", false},
		{"does something", "for l.Preview(1) { step() }", false},
		{"asks nobody", "for ; n > 0; n-- {}", false},
		{"is a benchmark", "for b.Loop() {}", false},
		{"is excused", reason + "there are ten.\nfor l.Preview(1) {}", false},
	} {
		files, file := parsed(t, c.loop)
		if got := len(asking(files, file)) > 0; got != c.want {
			t.Errorf("a loop that %s: asking = %v, want %v", c.name, got, c.want)
		}
	}
}
