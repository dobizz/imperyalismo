package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The states of a run in the list. Only a run whose lock was free is dead.
const (
	stateDead  = "left over"
	stateAlive = "its run is alive"
	// A run that is just beginning looks like this too, or one on another server, or whose directory the system has cleaned up.
	stateUnknown = "no lock to be found, so nobody can tell whether its run is alive"
)

// leftRuns lists the runs that have a directory or a container, and removes the dead ones with drop.
func leftRuns(ctx context.Context, out io.Writer, drop bool, prefix string, servers []*url.URL) error {
	names, err := runDirectories(prefix)
	containers, dockerErr := labelled(ctx, prefix)
	err = errors.Join(err, dockerErr)
	for name := range containers {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		state, runErr := place{prefix: prefix}.leftRun(ctx, drop, name, servers)
		err = errors.Join(err, runErr)
		digits, _, _ := strings.Cut(strings.TrimPrefix(name, prefix), "_")
		seconds, _ := strconv.ParseInt(digits, 10, 64) // Only digits, see runName.
		_, _ = fmt.Fprintf(out, "%s  %s  containers: %d  %s\n", directory(name), time.Unix(seconds, 0).Format(time.DateTime), containers[name], state)
	}
	return err
}

// leftRun says whether a run is dead, and removes it then with drop.
func (p place) leftRun(ctx context.Context, drop bool, name string, servers []*url.URL) (state string, err error) {
	file, without, err := claim(directory(name))
	switch {
	case err == nil && file == nil:
		return stateAlive, nil
	case err == nil:
		defer func() { _ = file.Close() }()
		p.without = without
	case !errors.Is(err, fs.ErrNotExist):
		return stateUnknown, err
	default:
		host, readErr := os.ReadFile(filepath.Join(directory(name), serverFile))
		i := slices.IndexFunc(servers, func(u *url.URL) bool { return u.Host == string(host) })
		if readErr != nil || i < 0 {
			return stateUnknown, nil //nolint:nilerr // That it has no such file is the answer.
		}
		p.server = servers[i]
		conn, err := pgx.Connect(ctx, p.server.String())
		if err != nil {
			return stateUnknown, err
		}
		defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
		if dead, err := tryLock(ctx, conn, name); err != nil {
			return stateUnknown, err
		} else if !dead {
			return stateAlive, nil
		}
	}
	if !drop {
		return stateDead, nil
	}
	if err := p.remove(ctx, name); err != nil {
		return "not removed", err
	}
	return "removed", nil
}

// labelled counts the containers of each run.
func labelled(ctx context.Context, prefix string) (map[string]int, error) {
	docker, err := exec.LookPath("docker")
	if err != nil {
		return nil, nil //nolint:nilerr,nilnil // Then there are none.
	}
	list, err := exec.CommandContext(ctx, docker, "ps", "--all", "--filter", "label="+runVariable, //nolint:gosec // Nothing from outside.
		"--format", `{{.Label "`+runVariable+`"}}`).Output()
	if err != nil {
		return nil, fmt.Errorf("list the containers of runs: %w", err)
	}
	found := map[string]int{}
	for name := range strings.FieldsSeq(string(list)) {
		if runOf(name, prefix) == name {
			found[name]++
		}
	}
	return found, nil
}
