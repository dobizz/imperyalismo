package main

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	someRun  = "1700000000_abcdefghijklmnop"
	otherRun = "1700000001_abcdefghijklmnop"
)

// fakeDocker stands for Docker with one container, a1, which belongs to a run until somebody removes it.
func fakeDocker(t *testing.T, run string) (container string) {
	t.Helper()
	dir := t.TempDir()
	container = filepath.Join(dir, "a1")
	script := `#!/bin/sh
[ -n "$FAKE_BROKEN" ] && exit 1
case "$1 $*" in
ps*=` + run + `) [ -f ` + container + ` ] && echo a1 ;;
ps*Label*) [ -f ` + container + ` ] && echo ` + run + ` ;;
rm*a1) mv ` + container + ` ` + container + `.removed ;;
esac
exit 0
`
	for path, text := range map[string]string{filepath.Join(dir, "docker"): script, container: ""} {
		if err := os.WriteFile(path, []byte(text), 0o700); err != nil { //nolint:gosec // A program.
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return container
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

// makeRun makes the directory of a run without databases, which is dead unless it is locked.
func makeRun(t *testing.T, name, without string, locked bool) {
	t.Helper()
	file, err := lockDirectory(directory(name), without)
	if err != nil {
		t.Fatal(err)
	}
	if locked {
		t.Cleanup(func() { _ = file.Close() })
	} else if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestClaim(t *testing.T) {
	p := newLocalPlace(t)
	name := p.prefix + someRun
	if _, _, err := claim(directory(name)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("claim() of no run = %v", err)
	}
	alive, err := lockDirectory(directory(name), noDatabases)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockDirectory(directory(name), noDatabases); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a second run with the name: %v", err)
	}
	if file, _, err := claim(directory(name)); file != nil || err != nil {
		t.Errorf("claim() of a live run = %v, %v", file, err)
	}
	if err := alive.Close(); err != nil {
		t.Fatal(err)
	}
	file, without, err := claim(directory(name))
	if file == nil || without != noDatabases || err != nil {
		t.Fatalf("claim() of a dead run = %v, %q, %v", file, without, err)
	}
	if other, _, err := claim(directory(name)); other != nil || err != nil {
		t.Errorf("a second claim() = %v, %v", other, err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

// A run that is about to begin has a directory, but not yet a lock that others can see.
func TestSweepKeepsALiveRunWithoutDatabases(t *testing.T) {
	p := newLocalPlace(t)
	makeRun(t, p.prefix+someRun, noContainers, true)
	if err := os.MkdirAll(directory(p.prefix+otherRun), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory(p.prefix+otherRun), lockFile+".new"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := directories(t); len(left) != 2 {
		t.Errorf("%v are left, want both runs", left)
	}
}

func TestSweepRemovesContainers(t *testing.T) {
	p := newLocalPlace(t)
	name := p.prefix + someRun
	container := fakeDocker(t, name)
	makeRun(t, name, noDatabases, false)
	t.Setenv("FAKE_BROKEN", "yes")
	if err := p.sweep(t.Context()); err == nil || !exists(t, directory(name)) {
		t.Errorf("sweep() without Docker = %v, and the directory is there: %v, want an error and the directory", err, exists(t, directory(name)))
	}
	t.Setenv("FAKE_BROKEN", "")
	if err := p.sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if exists(t, container) || exists(t, directory(name)) {
		t.Errorf("the container is there: %v, the directory: %v", exists(t, container), exists(t, directory(name)))
	}
}

// Go tests must also run where Docker does not.
func TestRunWithoutContainersNeedsNoDocker(t *testing.T) {
	p := newLocalPlace(t)
	fakeDocker(t, p.prefix+someRun)
	t.Setenv("FAKE_BROKEN", "yes")
	for without, want := range map[string]int{noContainers: 0, noDatabases: 1} {
		code, err := command(p.prefix, []string{"run", withoutFlag + without, "true"})
		if code != want || (err != nil) != (want != 0) {
			t.Errorf("run without %s = %d, %v, want %d", without, code, err, want)
		}
	}
}

func TestLeftRuns(t *testing.T) {
	p := newLocalPlace(t)
	dead, alive, gone := p.prefix+someRun, p.prefix+otherRun, p.prefix+"1700000002_abcdefghijklmnop"
	container := fakeDocker(t, gone)
	makeRun(t, dead, noContainers, false)
	makeRun(t, alive, noContainers, true)
	list := func(drop bool, states map[string]string) {
		t.Helper()
		var out strings.Builder
		if err := leftRuns(t.Context(), &out, drop, p.prefix, nil); err != nil {
			t.Fatal(err)
		}
		for name, state := range states {
			found := false
			for line := range strings.Lines(out.String()) {
				found = found || strings.HasPrefix(line, directory(name)+" ") && strings.HasSuffix(line, "  "+state+"\n")
			}
			if !found {
				t.Errorf("%s is not %q in\n%s", name, state, &out)
			}
		}
		if got := strings.Count(out.String(), "\n"); got != len(states) {
			t.Errorf("%d runs are listed, want %d:\n%s", got, len(states), &out)
		}
	}
	list(false, map[string]string{dead: stateDead, alive: stateAlive, gone: "containers: 1  " + stateUnknown})
	if !exists(t, directory(dead)) {
		t.Error("listing removed a run")
	}
	list(true, map[string]string{dead: "removed", alive: stateAlive, gone: stateUnknown})
	if exists(t, directory(dead)) || !exists(t, directory(alive)) || !exists(t, container) {
		t.Errorf("after dropping, %v are left, and the container of an unknown run is there: %v", directories(t), exists(t, container))
	}
	t.Setenv("FAKE_BROKEN", "yes")
	makeRun(t, dead, noDatabases, false)
	var out strings.Builder
	if err := leftRuns(t.Context(), &out, true, p.prefix, nil); err == nil || !strings.Contains(out.String(), "not removed") {
		t.Errorf("leftRuns() with a broken Docker = %v and said\n%s", err, &out)
	}
}

func TestLeftRunsWithDatabases(t *testing.T) {
	p := newPlace(t)
	dead, alive := p.prefix+someRun, p.prefix+otherRun
	for _, name := range []string{dead, alive} {
		if err := os.Mkdir(directory(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory(name), serverFile), []byte(p.server.Host), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	execute(t, p, "CREATE DATABASE "+dead+"_dev")
	if ok, err := tryLock(t.Context(), p.connect(t), alive); err != nil || !ok {
		t.Fatal(ok, err)
	}
	for _, c := range []struct {
		name    string
		drop    bool
		servers []*url.URL
		want    string
	}{
		{dead, true, nil, stateUnknown},
		{dead, false, []*url.URL{p.server}, stateDead},
		{alive, true, []*url.URL{p.server}, stateAlive},
		{dead, true, []*url.URL{p.server}, "removed"},
	} {
		if got, err := (place{prefix: p.prefix}).leftRun(t.Context(), c.drop, c.name, c.servers); got != c.want || err != nil {
			t.Errorf("leftRun(%v, %s) = %q, %v, want %q", c.drop, c.name, got, err, c.want)
		}
	}
	if left := p.databases(t); len(left) > 0 || exists(t, directory(dead)) || !exists(t, directory(alive)) {
		t.Errorf("%v and %v are left", left, directories(t))
	}
}
