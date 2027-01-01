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

	"github.com/jackc/pgx/v5"
)

const (
	// runVariable tells a command the name of its run. Every process that it starts inherits it, by which they are found later.
	runVariable = "IMPERYALISMO_TEST_RUN"
	// serverFile is in the directory of a run and names the PostgreSQL server that has the lock of the run.
	serverFile = "server"
	// cleanLimit is long, because dropping a database can take half a minute on a busy machine.
	cleanLimit = 5 * time.Minute
)

// place is where runs happen: on this computer and on a PostgreSQL server.
type place struct {
	server *url.URL
	prefix string
}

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
				return max(code, 1), errors.Join(err, p.sweepNow())
			}
			return code, nil
		case err := <-guardEnd:
			// Without the lock another run may take this one for dead, so it must not go on.
			ctx, cancel := context.WithTimeout(context.Background(), cleanLimit)
			defer cancel()
			killed := kill(ctx, name, child.Process.Pid)
			<-childEnd
			return 1, errors.Join(errors.New("the guard of the run ended, so the run was stopped"), err, killed, p.sweepNow())
		}
	}
}

// sweepNow removes what a guard that failed has left of its run, which is dead without it.
func (p place) sweepNow() error {
	ctx, cancel := context.WithTimeout(context.Background(), cleanLimit)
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
	lock, err := pgx.Connect(ctx, p.server.String())
	if err != nil {
		return fmt.Errorf("PostgreSQL for tests, see `make test-database`: %w", err)
	}
	watch, stopWatching := context.WithCancel(context.WithoutCancel(ctx))
	lost := make(chan error, 1)
	watching := false
	// Last of all, after everything of the run is gone.
	defer func() {
		stopWatching()
		for watching {
			_, watching = <-lost
		}
		_ = lock.Close(context.WithoutCancel(ctx))
	}()
	name := fmt.Sprintf("%s%d_%s", p.prefix, time.Now().Unix(), strings.ToLower(rand.Text()[:16]))
	// Before anything else of the run exists, so that whatever exists without a lock belongs to a dead run.
	if alive, err := tryLock(ctx, lock, name); err != nil || !alive {
		return errors.Join(errors.New("cannot lock the name of the run"), err)
	}
	root := 0
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanLimit)
		defer cancel()
		err = errors.Join(err, kill(ctx, name, root), p.clean(ctx, name))
	}()
	dir := filepath.Join(os.TempDir(), name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, serverFile), []byte(p.server.Host), 0o600); err != nil {
		return err
	}
	if err := p.sweep(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "testrun: removing what dead runs left behind:", err) // No fault of this run.
	}
	if _, err := fmt.Fprintln(out, dir); err != nil {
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
	// Nobody notifies, so this returns when the connection breaks, and the lock with it.
	go func() {
		defer close(lost)
		_, err := lock.WaitForNotification(watch)
		lost <- err
	}()
	watching = true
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

// tryLock takes the lock that says that a run is alive, unless another connection has it. PostgreSQL gives it back when the
// connection ends, for whatever reason.
func tryLock(ctx context.Context, conn *pgx.Conn, name string) (ok bool, err error) {
	err = conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended($1, 0))", name).Scan(&ok)
	return ok, err
}
