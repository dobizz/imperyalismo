package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
)

// runName matches what follows the prefix in the name of a run, or of one of its databases. Names from before this program, such
// as imperyalismo_e2e_0195b25557995789_dev, do not match: those runs held no lock, so nobody can tell whether they are alive.
var runName = regexp.MustCompile(`^([0-9]{9,11}_[a-z0-9]{16})(_[a-z0-9]+)?$`)

// runOf returns the run that a directory or database belongs to, or nothing.
func runOf(name, prefix string) string {
	rest, ok := strings.CutPrefix(name, prefix)
	if parts := runName.FindStringSubmatch(rest); ok && parts != nil {
		return prefix + parts[1]
	}
	return ""
}

// runDirectories returns the runs that have a directory here.
func runDirectories(prefix string) (names []string, err error) {
	entries, err := os.ReadDir(os.TempDir())
	for _, entry := range entries {
		if runOf(entry.Name(), prefix) == entry.Name() {
			names = append(names, entry.Name())
		}
	}
	return names, err
}

// sweep removes what dead runs left behind. A run is dead if nobody holds its lock. Age would not do: a run can take an hour on a
// busy machine, or be suspended for a night. A run without databases cannot judge those that have some, and leaves them alone.
func (p place) sweep(ctx context.Context) error {
	names, err := runDirectories(p.prefix)
	for _, name := range names {
		err = errors.Join(err, p.sweepDirectory(ctx, name))
	}
	if p.server != nil {
		err = errors.Join(err, p.sweepServer(ctx, names))
	}
	return err
}

// sweepDirectory removes a run without databases if it is dead.
func (p place) sweepDirectory(ctx context.Context, name string) error {
	file, without, err := claim(directory(name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil // It has databases, or is about to begin, or somebody else has just removed it.
	}
	if err != nil || file == nil {
		return err
	}
	defer func() { _ = file.Close() }() // Only then, so that two sweeps do not work on the same run.
	return place{prefix: p.prefix, without: without}.remove(ctx, name)
}

// sweepServer removes the dead runs with databases on this server. The names are those of the runs that have a directory.
func (p place) sweepServer(ctx context.Context, names []string) error {
	conn, err := pgx.Connect(ctx, p.server.String())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	rows, _ := conn.Query(ctx, "SELECT datname::text FROM pg_database WHERE starts_with(datname, $1)", p.prefix)
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, name := range names {
		// The lock of a run on another server is not to be seen here.
		if server, err := os.ReadFile(filepath.Join(directory(name), serverFile)); err == nil && string(server) == p.server.Host {
			found = append(found, name)
		}
	}
	for i, name := range found {
		found[i] = runOf(name, p.prefix)
	}
	slices.Sort(found)
	for _, name := range slices.Compact(found) {
		if name == "" {
			continue
		}
		dead, lockErr := tryLock(ctx, conn, name)
		if lockErr != nil {
			return errors.Join(err, lockErr)
		}
		if !dead {
			continue
		}
		// The lock stays until this connection closes, so that two sweeps do not work on the same run.
		err = errors.Join(err, p.remove(ctx, name))
	}
	return err
}

// remove removes everything of a dead run.
func (p place) remove(ctx context.Context, name string) error {
	fmt.Fprintln(os.Stderr, "testrun: removing what a dead run left behind:", name)
	return errors.Join(kill(ctx, name, 0), p.clean(ctx, name))
}

// clean removes the containers, the databases and the directory of a run whose processes are gone. The directory stays if
// something else does, because a later sweep finds the run by it.
func (p place) clean(ctx context.Context, name string) (err error) {
	if p.without != noContainers {
		err = removeContainers(ctx, name)
		if p.without == "" && errors.Is(err, exec.ErrNotFound) {
			err = nil // Without Docker the run had none.
		}
	}
	if p.server != nil {
		err = errors.Join(err, p.dropDatabases(ctx, name))
	}
	if err != nil {
		return err
	}
	return os.RemoveAll(directory(name))
}

func (p place) dropDatabases(ctx context.Context, run string) error {
	conn, err := pgx.Connect(ctx, p.server.String())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	rows, _ := conn.Query(ctx, "SELECT datname::text FROM pg_database WHERE starts_with(datname, $1)", run+"_")
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, name := range names {
		_, dropErr := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
		err = errors.Join(err, dropErr)
	}
	return err
}

// removeContainers removes the containers that have the run as a label.
func removeContainers(ctx context.Context, run string) error {
	docker, err := exec.LookPath("docker")
	if err != nil {
		return err
	}
	ids, err := exec.CommandContext(ctx, docker, "ps", "--all", "--quiet", "--filter", "label="+runVariable+"="+run).Output() //nolint:gosec // The name of a run.
	if err != nil {
		return fmt.Errorf("list the containers of the run: %w", err)
	}
	if len(ids) == 0 {
		return nil
	}
	args := append([]string{"rm", "--force", "--volumes"}, strings.Fields(string(ids))...)
	if out, err := exec.CommandContext(ctx, docker, args...).CombinedOutput(); err != nil { //nolint:gosec // IDs from Docker.
		return fmt.Errorf("remove the containers of the run: %w: %s", err, out)
	}
	return nil
}

// stopLimit is how long kill waits for processes to stop. One that hangs in the system does not.
const stopLimit = 10 * time.Second

// kill ends the processes of a run, and looks again until there are none.
//
// It stops all of them first. Otherwise one may start another between the look and its end, and that one has no parent any more by
// which it could be found.
func kill(ctx context.Context, run string, root int) error {
	stopUntil := time.Now().Add(stopLimit)
	for {
		pids, moving, err := processes(ctx, run, root)
		if err != nil {
			return fmt.Errorf("list the processes of the run: %w", err)
		}
		if len(pids) == 0 {
			return nil
		}
		signal, pause := syscall.SIGKILL, 50*time.Millisecond
		if moving && time.Now().Before(stopUntil) {
			signal, pause = syscall.SIGSTOP, time.Millisecond // To be faster than what they start.
		}
		for _, pid := range pids {
			_ = syscall.Kill(pid, signal) // It may have ended by itself.
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the processes %v of the run do not end", pids)
		case <-time.After(pause):
		}
	}
}

// processes returns those that have the run in their environment, the process root unless it is 0, and all that these started. It
// also says whether any of them is moving, which means that it is not stopped.
//
// macOS does not show the environment of its own programs, such as make and bash, so those are found only as relatives.
func processes(ctx context.Context, run string, root int) (found []int, moving bool, err error) {
	list, err := exec.CommandContext(ctx, "ps", "axeww", "-o", "pid=,ppid=,stat=,command=").Output()
	if err != nil {
		return nil, false, err
	}
	found, moving = find(string(list), run, root)
	return found, moving, nil
}

// find picks the processes out of a list with the number, the parent, the state and the command with its environment.
func find(list, run string, root int) (found []int, moving bool) {
	children := map[int][]int{}
	running, stopped := map[int]bool{}, map[int]bool{}
	for line := range strings.Lines(list) {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		parent, parentErr := strconv.Atoi(fields[1])
		if err != nil || parentErr != nil || strings.HasPrefix(fields[2], "Z") {
			continue // It has ended, and only waits for its parent.
		}
		running[pid], stopped[pid] = true, strings.HasPrefix(fields[2], "T")
		children[parent] = append(children[parent], pid)
		if slices.Contains(fields[3:], runVariable+"="+run) {
			found = append(found, pid)
		}
	}
	if running[root] && !slices.Contains(found, root) {
		found = append(found, root)
	}
	for i := 0; i < len(found); i++ {
		for _, child := range children[found[i]] {
			if !slices.Contains(found, child) {
				found = append(found, child)
			}
		}
	}
	return found, slices.ContainsFunc(found, func(pid int) bool { return !stopped[pid] })
}
