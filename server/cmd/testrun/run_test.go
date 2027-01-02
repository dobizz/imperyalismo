package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dobizz/imperyalismo/server/internal/store/testdb"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// prefixVariable makes the test program behave as testrun, for runs with this prefix.
const prefixVariable = "TESTRUN_TEST_PREFIX"

const limit = time.Minute

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "stand-in" { // A server that a run starts. It ends by itself if a test forgets it.
		time.Sleep(5 * time.Minute)
		return
	}
	if prefix := os.Getenv(prefixVariable); prefix != "" {
		code, err := command(prefix, os.Args[1:])
		if err != nil {
			fmt.Fprintln(os.Stderr, "testrun:", err)
		}
		os.Exit(code)
	}
	os.Exit(m.Run())
}

// newPlace returns a place that no other test and no real run shares: names of its own and a directory of its own.
func newPlace(t *testing.T) place {
	t.Helper()
	testdb.New(t) // Skips the test without PostgreSQL.
	server, err := maintenance(cmp.Or(os.Getenv("TEST_DATABASE_URL"), testServer))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", t.TempDir())
	p := place{server: server, prefix: "imperyalismo_sweep_" + strings.ToLower(rand.Text()[:8]) + "_"}
	t.Setenv(prefixVariable, p.prefix)
	t.Cleanup(func() {
		for _, name := range p.databases(t) {
			execute(t, p, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		}
	})
	return p
}

// newLocalPlace is newPlace for runs without databases and containers, and needs no PostgreSQL.
func newLocalPlace(t *testing.T) place {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TEST_DATABASE_URL", "nonsense")
	p := place{prefix: "imperyalismo_sweep_" + strings.ToLower(rand.Text()[:8]) + "_", without: noContainers}
	t.Setenv(prefixVariable, p.prefix)
	return p
}

// forEachPlace runs a test for runs with databases and for those without.
func forEachPlace(t *testing.T, test func(t *testing.T, p place)) {
	t.Helper()
	t.Run("with databases", func(t *testing.T) { test(t, newPlace(t)) })
	t.Run("without databases", func(t *testing.T) { test(t, newLocalPlace(t)) })
}

func (p place) connect(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), p.server.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func execute(t *testing.T, p place, sql string) {
	t.Helper()
	if _, err := p.connect(t).Exec(context.Background(), sql); err != nil {
		t.Errorf("%s: %v", sql, err)
	}
}

func (p place) databases(t *testing.T) []string {
	t.Helper()
	rows, _ := p.connect(t).Query(context.Background(), "SELECT datname::text FROM pg_database WHERE starts_with(datname, $1) ORDER BY 1", p.prefix)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func directories(t *testing.T) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// running says whether a process still works. One that ended and waits for its parent does not.
func running(t *testing.T, pid int) bool {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output() //nolint:gosec // A number.
	return err == nil && !strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}

// live is a run of testrun in a process group of its own.
type live struct {
	cmd *exec.Cmd
	// name of the run, and the processes of its guard, its command and a server that the command started in another session.
	name                   string
	guard, command, server int
	// said is the file with what it printed. A pipe would keep Wait waiting for the server of a killed run.
	said *os.File
}

// end waits for the run to end, and returns what its Wait does.
func (l *live) end(t *testing.T) (err error) {
	t.Helper()
	wait.Done(t, limit, "the run to end", func() { err = l.cmd.Wait() })
	return err
}

func (l *live) output(t *testing.T) string {
	t.Helper()
	text, err := os.ReadFile(l.said.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// start begins a run that makes a database, a file and a server, and then works until somebody ends it. The shell stands for make,
// whose environment macOS hides, and this program in the role of sleep for a server.
func start(t *testing.T, p place) *live {
	t.Helper()
	ready := filepath.Join(t.TempDir(), "ready")
	said, err := os.Create(ready + ".said") //nolint:gosec // In the directory of the test.
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = said.Close() }()
	l := &live{said: said}
	args := []string{"run"}
	if p.without != "" {
		args = append(args, withoutFlag+p.without)
	}
	args = append(args, "/bin/sh", "-c",
		`"$1" stand-in & echo "$IMPERYALISMO_TEST_RUN $$ $!" > "$2.new"; mv "$2.new" "$2"; wait; :`, "sh", os.Args[0], ready)
	l.cmd = exec.Command(os.Args[0], args...) //nolint:gosec // This program.
	l.cmd.Stderr = said
	l.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := l.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-l.cmd.Process.Pid, syscall.SIGKILL)
		_ = l.end(t)
	})
	wait.Until(t, limit, "the run to start", func() bool {
		text, err := os.ReadFile(ready) //nolint:gosec // In the directory of the test.
		if err != nil {
			return false
		}
		_, err = fmt.Sscan(string(text), &l.name, &l.command, &l.server)
		return err == nil
	})
	guards, err := exec.CommandContext(t.Context(), "pgrep", "-P", strconv.Itoa(l.cmd.Process.Pid), "-f", "guard").Output() //nolint:gosec // A number.
	if err != nil {
		t.Fatal(err)
	}
	if l.guard, err = strconv.Atoi(strings.TrimSpace(string(guards))); err != nil {
		t.Fatal(err)
	}
	if p.server != nil {
		execute(t, p, "CREATE DATABASE "+l.name+"_dev")
	}
	return l
}

// check says whether everything of a run is there, or nothing.
func (l *live) check(t *testing.T, p place, there bool) {
	t.Helper()
	parts := map[string]bool{
		"the server":    running(t, l.server),
		"the command":   running(t, l.command),
		"the directory": slices.Contains(directories(t), l.name),
	}
	if p.server != nil {
		parts["the database"] = slices.Contains(p.databases(t), l.name+"_dev")
	}
	for what, got := range parts {
		if got != there {
			t.Errorf("%s of %s is there: %v, want %v", what, l.name, got, there)
		}
	}
}

func (l *live) guardEnds(t *testing.T) {
	t.Helper()
	wait.Until(t, limit, "the guard to end", func() bool { return !running(t, l.guard) })
}

func TestKilledRunLeavesNothing(t *testing.T) { forEachPlace(t, killedRunLeavesNothing) }

func killedRunLeavesNothing(t *testing.T, p place) {
	t.Helper()
	other := start(t, p)
	for name, target := range map[string]func(*live) int{
		"the process": func(l *live) int { return l.cmd.Process.Pid },
		"its group":   func(l *live) int { return -l.cmd.Process.Pid },
	} {
		t.Run(name, func(t *testing.T) {
			l := start(t, p)
			l.check(t, p, true)
			if err := syscall.Kill(target(l), syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
			l.guardEnds(t)
			l.check(t, p, false)
			other.check(t, p, true)
		})
	}
}

func TestNextRunRemovesWhatADeadRunLeft(t *testing.T) {
	forEachPlace(t, nextRunRemovesWhatADeadRunLeft)
}

func nextRunRemovesWhatADeadRunLeft(t *testing.T, p place) {
	t.Helper()
	alive, dead := start(t, p), start(t, p)
	// The guard first, so that it cannot clean up.
	for _, pid := range []int{dead.guard, dead.cmd.Process.Pid} {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	_ = dead.end(t)
	// The run may have had the time to notice, or not. So leave something for certain.
	if err := os.MkdirAll(filepath.Join(os.TempDir(), dead.name), 0o700); err != nil {
		t.Fatal(err)
	}
	file, text := lockFile, noContainers
	if p.server != nil {
		file, text = serverFile, p.server.Host
	}
	if err := os.WriteFile(filepath.Join(os.TempDir(), dead.name, file), []byte(text), 0o600); err != nil { //nolint:gosec // The directory of the test.
		t.Fatal(err)
	}
	code, err := p.run([]string{"true"})
	if code != 0 || err != nil {
		t.Errorf("run() = %d, %v", code, err)
	}
	dead.check(t, p, false)
	alive.check(t, p, true)
}

func TestSweepKeepsWhatItCannotJudge(t *testing.T) {
	p := newPlace(t)
	id := "1700000000_abcdefghijklmnop"
	// From before the locks, of another server, without a server, and of somebody else.
	kept := []string{p.prefix + "0195b25557995789", p.prefix + id, p.prefix + "1700000001_abcdefghijklmnop", "1700000000_abcdefghijklmnop"}
	for i, name := range kept {
		if err := os.Mkdir(filepath.Join(os.TempDir(), name), 0o700); err != nil {
			t.Fatal(err)
		}
		server := []string{p.server.Host, "elsewhere:5433", "", p.server.Host}[i]
		if err := os.WriteFile(filepath.Join(os.TempDir(), name, serverFile), []byte(server), 0o600); err != nil { //nolint:gosec // The directory of the test.
			t.Fatal(err)
		}
	}
	old := p.prefix + "0195b25557995789_dev"
	execute(t, p, "CREATE DATABASE "+old)
	if err := p.sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := len(directories(t)); got != len(kept) {
		t.Errorf("%d directories are left, want %d", got, len(kept))
	}
	if got := p.databases(t); len(got) != 1 || got[0] != old {
		t.Errorf("the databases are %v, want %s", got, old)
	}
}

func TestRunWithoutItsGuardStops(t *testing.T) { forEachPlace(t, runWithoutItsGuardStops) }

func runWithoutItsGuardStops(t *testing.T, p place) {
	t.Helper()
	l := start(t, p)
	if err := syscall.Kill(l.guard, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err := l.end(t); err == nil || !strings.Contains(l.output(t), "the run was stopped") {
		t.Errorf("the run ended with %v and said %q", err, l.output(t))
	}
	l.check(t, p, false)
}

func TestRunWithoutItsLockStops(t *testing.T) {
	p := newPlace(t)
	l := start(t, p)
	var ended bool
	// Finds the connection by the lock that it holds.
	if err := p.connect(t).QueryRow(t.Context(), `SELECT pg_terminate_backend(pid) FROM pg_locks, hashtextextended($1, 0) AS key
		WHERE locktype = 'advisory' AND (classid::bigint << 32 | objid::bigint) = key`, l.name).Scan(&ended); err != nil || !ended {
		t.Fatal(ended, err)
	}
	if err := l.end(t); err == nil || !strings.Contains(l.output(t), "the lock of the run broke") {
		t.Errorf("the run ended with %v and said %q", err, l.output(t))
	}
	l.check(t, p, false)
}

func TestRunPassesSignalsOn(t *testing.T) { forEachPlace(t, runPassesSignalsOn) }

func runPassesSignalsOn(t *testing.T, p place) {
	t.Helper()
	l := start(t, p)
	if err := l.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	var ended *exec.ExitError
	if err := l.end(t); !errors.As(err, &ended) || ended.ExitCode() != 128+int(syscall.SIGTERM) {
		t.Errorf("the run ended with %v and said %q", err, l.output(t))
	}
	l.check(t, p, false)
}

func TestRunReturnsTheExitCode(t *testing.T) {
	p := newPlace(t)
	for script, want := range map[string]int{
		`test -d "$TMPDIR" && test "${TMPDIR##*/}" = "$IMPERYALISMO_TEST_RUN"`: 0,
		"exit 3":                          3,
		"kill -9 $$":                      137,
		"'" + os.Args[0] + "' stand-in &": 0, // A process that outlives its command.
	} {
		if code, err := p.run([]string{"sh", "-c", script}); code != want || err != nil {
			t.Errorf("%s: run() = %d, %v, want %d", script, code, err, want)
		}
	}
	if code, err := p.run([]string{"no such program"}); code != 1 || err == nil {
		t.Errorf("run() without a program = %d, %v", code, err)
	}
	if left := directories(t); len(left) > 0 {
		t.Errorf("directories are left: %v", left)
	}
}

// The guard in this process, where the coverage is measured.
func TestGuard(t *testing.T) {
	p := newPlace(t)
	guard := func(ctx context.Context) (name string, in io.Closer, end <-chan error) {
		r, w := io.Pipe()
		out, said := io.Pipe()
		result := make(chan error, 1)
		go func() { result <- p.guard(ctx, r, said) }()
		var dir string
		if _, err := fmt.Fscanln(out, &dir); err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintln(w, 0); err != nil {
			t.Fatal(err)
		}
		execute(t, p, "CREATE DATABASE "+filepath.Base(dir)+"_dev")
		return filepath.Base(dir), w, result
	}
	_, in, end := guard(t.Context())
	stopped, stop := context.WithCancel(t.Context())
	_, _, otherEnd := guard(stopped)
	if got := p.databases(t); len(got) != 2 {
		t.Errorf("the databases of two runs are %v", got)
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	if err := wait.Receive(t, limit, "the guard to end", end); err != nil {
		t.Errorf("the guard ended with %v", err)
	}
	stop()
	if err := wait.Receive(t, limit, "the guard that is stopped to end", otherEnd); err == nil {
		t.Error("a guard that is stopped reports no error")
	}
	if got, left := p.databases(t), directories(t); len(got)+len(left) > 0 {
		t.Errorf("%v and %v are left", got, left)
	}
}

// Each shell starts the next one and waits for it, and macOS hides what they are. One that is started while the others are killed has
// no parent any more, and would go on unseen. On a very busy computer the last one may end before all are stopped, which is fine too.
func TestKillMissesNoNewProcess(t *testing.T) {
	p := newLocalPlace(t)
	dir := t.TempDir()
	script, count := filepath.Join(dir, "next"), filepath.Join(dir, "count")
	if err := os.WriteFile(script, []byte(`[ "$1" -gt 40 ] || { echo "$1" > "$2"; sleep 0.03; /bin/sh "$0" $(($1 + 1)) "$2"; }; :`), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		shell := exec.Command("/bin/sh", script, "0", count) //nolint:gosec // The script above.
		if err := shell.Start(); err != nil {
			t.Fatal(err)
		}
		wait.Until(t, limit, "some shells to start", func() bool {
			text, err := os.ReadFile(count) //nolint:gosec // In the directory of the test.
			return err == nil && strings.TrimSpace(string(text)) > "1"
		})
		ended := make(chan error, 1)
		go func() { ended <- shell.Wait() }()
		if err := kill(t.Context(), p.prefix+someRun, shell.Process.Pid); err != nil {
			t.Fatal(err)
		}
		if err := wait.Receive(t, limit, "the first shell to end", ended); err == nil {
			t.Fatal("the shells ended by themselves, so this tests nothing")
		}
		if left, err := exec.CommandContext(t.Context(), "pgrep", "-f", script).Output(); err == nil { //nolint:gosec // In the directory of the test.
			t.Errorf("shells go on: %s", strings.Fields(string(left)))
			_ = exec.CommandContext(t.Context(), "pkill", "-9", "-f", script).Run() //nolint:gosec // In the directory of the test.
		}
		if err := os.Remove(count); err != nil {
			t.Fatal(err)
		}
	}
}

func TestContainersOfARun(t *testing.T) {
	docker := filepath.Join(t.TempDir(), "docker")
	calls := docker + ".calls"
	script := "#!/bin/sh\necho \"$@\" >> " + calls + "\n[ \"$1\" = ps ] && echo \"$FAKE_IDS\"\nexit ${FAKE_EXIT:-0}\n"
	if err := os.WriteFile(docker, []byte(script), 0o700); err != nil { //nolint:gosec // A program.
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	t.Setenv("PATH", filepath.Dir(docker)+":"+path)
	t.Setenv("FAKE_IDS", "a1\nb2")
	if err := removeContainers(t.Context(), "some_run"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(calls) //nolint:gosec // Written above.
	if want := "ps --all --quiet --filter label=IMPERYALISMO_TEST_RUN=some_run\nrm --force --volumes a1 b2\n"; err != nil || string(got) != want {
		t.Errorf("docker was called with %q, %v, want %q", got, err, want)
	}
	t.Setenv("FAKE_EXIT", "1")
	if err := removeContainers(t.Context(), "some_run"); err == nil {
		t.Error("no error when Docker fails")
	}
	t.Setenv("PATH", t.TempDir())
	if err := removeContainers(t.Context(), "some_run"); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("without Docker: %v", err)
	}
	if err := kill(t.Context(), "some_run", 0); err == nil {
		t.Error("no error when the processes cannot be listed")
	}
}

func TestFind(t *testing.T) {
	const list = `
    1     0 Ss   /sbin/init
   10     1 S    gameserver IMPERYALISMO_TEST_RUN=mine HOME=/
   11     1 T    gameserver IMPERYALISMO_TEST_RUN=mine_too HOME=/
   12     1 Z    (gameserver) IMPERYALISMO_TEST_RUN=mine
   20     1 S    make
   21    20 S    bash
   22    21 S    sleep
   30    10 S    child
  bad line here now
`
	for _, c := range []struct {
		run  string
		root int
		want string
	}{
		{"mine", 0, "[10 30] true"},
		{"mine", 20, "[10 20 30 21 22] true"},
		{"mine", 99, "[10 30] true"},
		{"mine_too", 0, "[11] false"},
		{"mine_too", 20, "[11 20 21 22] true"},
		{"nobody", 0, "[] false"},
	} {
		found, moving := find(list, c.run, c.root)
		if got := fmt.Sprint(found, moving); got != c.want {
			t.Errorf("find(%s, %d) = %s, want %s", c.run, c.root, got, c.want)
		}
	}
}

func TestRunOf(t *testing.T) {
	for name, want := range map[string]string{
		"p_1700000000_abcdefghijklmnop":           "p_1700000000_abcdefghijklmnop",
		"p_1700000000_abcdefghijklmnop_dev":       "p_1700000000_abcdefghijklmnop",
		"p_1700000000_abcdefghijklmnop_dev;":      "",
		"q_1700000000_abcdefghijklmnop_dev":       "",
		"p_0195b25557995789_dev":                  "",
		"p_agents_0123456789ab":                   "",
		"p_1700000000_abcdefghijklmnopq":          "",
		"imperyalismo":                            "",
		"x_p_1700000000_abcdefghijklmnop_preview": "",
	} {
		if got := runOf(name, "p_"); got != want {
			t.Errorf("runOf(%s) = %q, want %q", name, got, want)
		}
	}
}

func TestLeftovers(t *testing.T) {
	p := newPlace(t)
	old, used := p.prefix+"old", p.prefix+"used"
	dead, alive := p.prefix+"1700000000_abcdefghijklmnop", p.prefix+"1700000001_abcdefghijklmnop"
	for _, name := range []string{old, used, dead + "_dev", alive + "_dev"} {
		execute(t, p, "CREATE DATABASE "+name)
	}
	if ok, err := tryLock(t.Context(), p.connect(t), alive); err != nil || !ok {
		t.Fatal(ok, err)
	}
	user := *p.server
	user.Path = "/" + used
	(place{server: &user}).connect(t)
	names := regexp.MustCompile("^" + p.prefix)

	list := func(drop bool, now time.Time) string {
		var out strings.Builder
		if err := p.leftovers(t.Context(), &out, drop, names, now); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	expect := func(text string, states map[string]string) {
		t.Helper()
		for name, state := range states {
			if !regexp.MustCompile(`(?m)^  ` + name + ` .*  ` + state + `$`).MatchString(text) {
				t.Errorf("%s is not %q in\n%s", name, state, text)
			}
		}
	}
	expect(list(false, time.Now()), map[string]string{
		old: "new, a run may need it", used: "in use", dead + "_dev": "left over", alive + "_dev": "its run is alive",
	})
	later := time.Now().Add(oldAfter + time.Hour)
	expect(list(false, later), map[string]string{old: "left over"})
	if got := p.databases(t); len(got) != 4 {
		t.Errorf("listing left %v", got)
	}
	expect(list(true, later), map[string]string{old: "dropped", used: "in use", dead + "_dev": "dropped", alive + "_dev": "its run is alive"})
	if got := p.databases(t); len(got) != 2 {
		t.Errorf("dropping left %v, want the one in use and that of the live run", got)
	}
}

func TestOldDirectories(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	old, agents, other := "imperyalismo_e2e_0195b25557995789", "imperyalismo-agents-ab_12", "imperyalismo_e2e_1700000000_abcdefghijklmnop"
	for _, name := range []string{old, agents, other} {
		if err := os.MkdirAll(filepath.Join(os.TempDir(), name, "inside"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	later := time.Now().Add(oldAfter + time.Hour)
	for _, c := range []struct {
		drop bool
		now  time.Time
		said string
		left int
	}{
		{true, time.Now(), "new, a run may need it", 3},
		{false, later, "left over", 3},
		{true, later, "removed", 1},
	} {
		var out strings.Builder
		if err := oldDirectories(&out, c.drop, c.now); err != nil {
			t.Fatal(err)
		}
		if got := len(directories(t)); got != c.left || strings.Count(out.String(), c.said) != 2 {
			t.Errorf("%d directories are left, want %d, and it said\n%s", got, c.left, &out)
		}
	}
	t.Setenv("TMPDIR", filepath.Join(os.TempDir(), "missing"))
	if err := oldDirectories(io.Discard, false, later); err == nil {
		t.Error("no error without a directory for temporary files")
	}
}

func TestKeepBrokenDatabases(t *testing.T) {
	for want, d := range map[string]database{"": {Name: "a", Broken: true}, "unknown age": {Name: "a"}} {
		if got, err := (place{prefix: "p_"}).keep(t.Context(), nil, d, time.Now()); err != nil || got != want {
			t.Errorf("keep(%+v) = %q, %v, want %q", d, got, err, want)
		}
	}
}

func TestListedNames(t *testing.T) {
	for name, want := range map[string]bool{
		"imperyalismo": false, "keycloak": false, "postgres": false, "imperyalismo_copy": false, "imperyalismo_test": false,
		"my_imperyalismo_test_a": false, "imperyalismo_test_6lyx4lr57nhakzc4de7awwhg52": true, "imperyalismo_e2e_0195b25557995789_dev": true,
	} {
		if got := testName.MatchString(name); got != want {
			t.Errorf("%s is listed: %v, want %v", name, got, want)
		}
	}
}

func TestRefusals(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir()) // The list is not about the real leftovers.
	const nowhere = "postgres://u@127.0.0.1:1/x?sslmode=disable"
	t.Setenv("TEST_DATABASE_URL", nowhere)
	t.Setenv("DATABASE_URL", nowhere)
	for _, args := range [][]string{nil, {"run"}, {"guard", "x"}, {"leftovers", "-all"}, {"drop"}, {"run", "-without=databases"}, {"run", "-without=files", "true"}} {
		if code, err := command(runPrefix, args); code != 2 || !errors.Is(err, errUsage) {
			t.Errorf("command(%q) = %d, %v, want usage", args, code, err)
		}
	}
	for _, arg := range []string{"guard", "leftovers"} {
		if code, err := command(runPrefix, []string{arg}); code != 1 || err == nil {
			t.Errorf("%s without a server = %d, %v", arg, code, err)
		}
	}
	t.Setenv(prefixVariable, runPrefix)
	if code, err := command(runPrefix, []string{"run", "true"}); code != 1 || err == nil || !strings.Contains(err.Error(), "no guard") {
		t.Errorf("a run without a server = %d, %v", code, err)
	}
	server, err := url.Parse(nowhere)
	if err != nil {
		t.Fatal(err)
	}
	if err := (place{server: server, prefix: runPrefix}).clean(t.Context(), "no_run"); err == nil {
		t.Error("no error when the databases cannot be dropped")
	}
	t.Setenv("DATABASE_URL", "nonsense")
	if code, err := command(runPrefix, []string{"leftovers"}); code != 1 || err == nil {
		t.Errorf("a bad DATABASE_URL = %d, %v", code, err)
	}
	t.Setenv("TEST_DATABASE_URL", "nonsense")
	if code, err := command(runPrefix, []string{"leftovers"}); code != 1 || err == nil {
		t.Errorf("a bad TEST_DATABASE_URL = %d, %v", code, err)
	}
}
