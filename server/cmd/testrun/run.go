package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// runVariable tells a command the name of its run. Every process that it starts inherits it, by which they are found later.
	runVariable = "IMPERYALISMO_TEST_RUN"
	// noDatabases and noContainers say what a run goes without. Such a run needs no PostgreSQL, and the second kind no Docker.
	noDatabases, noContainers = "databases", "databases,containers"
	// cleanLimit is long, because dropping a database can take half a minute on a busy machine.
	cleanLimit = 5 * time.Minute
)

// place is where runs happen: on this computer and on a PostgreSQL server, which is nil for runs without databases.
type place struct {
	server  *url.URL
	prefix  string
	without string
}

// directory returns where a run has its temporary files.
func directory(name string) string { return filepath.Join(os.TempDir(), name) }

// run starts the command and returns its exit code.
//
// A guard in a process of its own holds the lock that says that the run is alive, and removes everything once this process is
// gone. It learns that from the pipe between them, which the system closes even after kill -9.
func (p place) run(args []string) (int, error) {
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)

	self, err := os.Executable()
	if err != nil {
		return 1, err
	}
	guard := exec.Command(self, "guard") //nolint:gosec // This program.
	if p.without != "" {
		guard.Args = append(guard.Args, withoutFlag+p.without)
	}
	// A session of its own, so that neither Ctrl-C nor killing the process group of the run reaches the guard.
	guard.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	guard.Stderr = os.Stderr
	toGuard, err := guard.StdinPipe()
	if err != nil {
		return 1, err
	}
	fromGuard, err := guard.StdoutPipe()
	if err != nil {
		return 1, err
	}
	if err := guard.Start(); err != nil {
		return 1, err
	}
	line, err := bufio.NewReader(fromGuard).ReadString('\n')
	if err != nil {
		return 1, errors.Join(errors.New("the run has no guard, so it does not start"), guard.Wait())
	}
	dir := strings.TrimSuffix(line, "\n")
	name := filepath.Base(dir)

	child := exec.Command(args[0], args[1:]...) //nolint:gosec // What the developer wants to run.
	child.Env = append(os.Environ(), runVariable+"="+name, "TMPDIR="+dir)
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := child.Start(); err != nil {
		return 1, errors.Join(err, toGuard.Close(), guard.Wait())
	}
	_, _ = fmt.Fprintln(toGuard, child.Process.Pid) // If the guard is gone, the loop below notices.
	childEnd, guardEnd := make(chan int, 1), make(chan error, 1)
	go func() { childEnd <- exitCode(child.Wait()) }()
	go func() { guardEnd <- guard.Wait() }()
	for {
		select {
		case s := <-signals:
			if s != os.Interrupt { // The terminal sends that one to the command as well.
				_ = child.Process.Signal(s)
			}
		case code := <-childEnd:
			_, _ = fmt.Fprintln(toGuard, 0)
			_ = toGuard.Close()
			if err := <-guardEnd; err != nil {
				return max(code, 1), errors.Join(err, p.sweepNow(context.Background()))
			}
			return code, nil
		case err := <-guardEnd:
			// Without the lock another run may take this one for dead, so it must not go on.
			ctx, cancel := context.WithTimeout(context.Background(), cleanLimit)
			defer cancel()
			killed := kill(ctx, name, child.Process.Pid)
			<-childEnd
			return 1, errors.Join(errors.New("the guard of the run ended, so the run was stopped"), err, killed, p.sweepNow(ctx))
		}
	}
}

// sweepNow sweeps with a limit. After a guard that failed, that removes what it has left of its run, which is dead without it.
func (p place) sweepNow(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, cleanLimit)
	defer cancel()
	return p.sweep(ctx)
}

// exitCode returns what a shell would report for a command that ended with err.
func exitCode(err error) int {
	var ended *exec.ExitError
	switch {
	case err == nil:
		return 0
	case !errors.As(err, &ended):
		return 1
	case ended.ExitCode() >= 0:
		return ended.ExitCode()
	}
	if status, ok := ended.Sys().(syscall.WaitStatus); ok {
		return 128 + int(status.Signal())
	}
	return 1
}

// guard begins a run, prints its directory, and removes everything of the run once in ends. From in it reads the process of the
// command, or 0 once that has ended.
func (p place) guard(ctx context.Context, in io.Reader, out io.Writer) (err error) {
	name := fmt.Sprintf("%s%d_%s", p.prefix, time.Now().Unix(), strings.ToLower(rand.Text()[:16]))
	lost, free, err := p.begin(ctx, name)
	if err != nil {
		return err
	}
	defer free() // Last of all, after everything of the run is gone.
	root := 0
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanLimit)
		defer cancel()
		err = errors.Join(err, kill(ctx, name, root), p.clean(ctx, name))
	}()
	if err := p.sweepNow(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "testrun: removing what dead runs left behind:", err) // No fault of this run.
	}
	if _, err := fmt.Fprintln(out, directory(name)); err != nil {
		return err
	}

	roots := make(chan int)
	go func() {
		defer close(roots)
		for lines := bufio.NewScanner(in); lines.Scan(); {
			pid, _ := strconv.Atoi(lines.Text())
			roots <- pid
		}
	}()
	for {
		select {
		case pid, more := <-roots:
			if !more {
				return nil
			}
			root = pid
		case <-ctx.Done():
			return errors.New("the guard was told to stop")
		case err := <-lost:
			return fmt.Errorf("the connection that holds the lock of the run broke: %w", err)
		}
	}
}
