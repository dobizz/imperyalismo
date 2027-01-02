package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/jackc/pgx/v5"
)

const (
	// serverFile is in the directory of a run with databases and names the PostgreSQL server that has the lock of the run.
	serverFile = "server"
	// lockFile is in the directory of a run without databases. Its guard holds a lock on it, which the system frees when the
	// guard ends, for whatever reason. It says what the run goes without.
	lockFile = "lock"
)

// begin makes the directory of a run and takes the lock that says that the run is alive. That lock comes before anything that others
// could take for a part of a dead run. What it returns tells that the lock is lost, and frees the lock.
func (p place) begin(ctx context.Context, name string) (lost <-chan error, free func(), err error) {
	dir := directory(name)
	if p.server == nil {
		file, err := lockDirectory(dir, p.without)
		if err != nil {
			return nil, nil, err
		}
		return nil, func() { _ = file.Close() }, nil // Nobody can take this lock away.
	}
	conn, err := pgx.Connect(ctx, p.server.String())
	if err != nil {
		return nil, nil, fmt.Errorf("PostgreSQL for tests, see `make test-database`: %w", err)
	}
	alive, err := tryLock(ctx, conn, name)
	if err == nil && !alive {
		err = errors.New("cannot lock the name of the run")
	}
	if err == nil {
		err = os.Mkdir(dir, 0o700)
	}
	if err == nil {
		if err = os.WriteFile(filepath.Join(dir, serverFile), []byte(p.server.Host), 0o600); err != nil {
			err = errors.Join(err, os.RemoveAll(dir))
		}
	}
	if err != nil {
		return nil, nil, errors.Join(err, conn.Close(context.WithoutCancel(ctx)))
	}
	watch, stopWatching := context.WithCancel(context.WithoutCancel(ctx))
	broken := make(chan error, 1)
	// Nobody notifies, so this returns when the connection breaks, and the lock with it.
	go func() {
		defer close(broken)
		_, err := conn.WaitForNotification(watch)
		broken <- err
	}()
	return broken, func() {
		stopWatching()
		for range broken { // Until nobody uses the connection any more.
		}
		_ = conn.Close(context.WithoutCancel(ctx))
	}, nil
}

// tryLock takes the lock that says that a run with databases is alive, unless another connection has it. PostgreSQL gives it back
// when the connection ends, for whatever reason.
func tryLock(ctx context.Context, conn *pgx.Conn, name string) (ok bool, err error) {
	err = conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended($1, 0))", name).Scan(&ok)
	return ok, err
}

// lockDirectory makes the directory of a run without databases and locks it until the file is closed.
func lockDirectory(dir, without string) (*os.File, error) {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, lockFile)
	file, err := os.OpenFile(path+".new", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // In the directory of the run.
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(dir))
	}
	_, err = file.WriteString(without)
	// It gets its name once it is locked, because whoever can lock a file with that name takes the run for dead.
	err = errors.Join(err, flock(file))
	if err == nil {
		err = os.Rename(path+".new", path)
	}
	if err != nil {
		return nil, errors.Join(err, file.Close(), os.RemoveAll(dir))
	}
	return file, nil
}

// claim takes the lock of a run without databases, which is then dead, and says what the run went without. Without a file the run
// is alive. The error is fs.ErrNotExist if the directory has no such lock, so that nobody can tell.
func claim(dir string) (file *os.File, without string, err error) {
	if file, err = os.Open(filepath.Join(dir, lockFile)); err != nil { //nolint:gosec // In the directory of a run.
		return nil, "", err
	}
	err = flock(file)
	if err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			err = nil
		}
		return nil, "", err
	}
	text, err := os.ReadFile(file.Name())
	if err != nil {
		return nil, "", errors.Join(err, file.Close())
	}
	return file, string(text), nil
}

// flock locks a file until it is closed, unless somebody else has it. Programs that this one starts do not inherit the lock.
func flock(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) //nolint:gosec // Descriptors are small.
}
