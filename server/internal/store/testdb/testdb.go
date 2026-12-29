// Package testdb gives a test an empty PostgreSQL database of its own. Most tests want storetest
// instead, which also applies the migrations.
package testdb

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The default is the server for tests alone, never the one with the developer's own data.
//
//nolint:gosec // Local container password.
const defaultURL = "postgres://imperyalismo:imperyalismo@127.0.0.1:5433/postgres?sslmode=disable"

const (
	// namePrefix starts the name of every test database. The time of creation and a random part follow.
	namePrefix = "imperyalismo_test_"
	// timeLimit is long because every DROP DATABASE waits for a checkpoint of the whole server, which
	// can take half a minute on a busy machine whose server syncs to disk.
	timeLimit = 2 * time.Minute
	// staleAfter is much longer than the tests of a package may take, so an older database is a leftover.
	staleAfter = 6 * time.Hour
)

var (
	// nameEnd is what follows the prefix of a name.
	nameEnd = regexp.MustCompile(`^([0-9]{1,12})_[a-z0-9]+$`)
	// sweepOnce lets each test program look for leftovers once.
	sweepOnce sync.Once
)

// New creates an empty database, drops it when the test ends, and returns its URL. The server is
// the one in TEST_DATABASE_URL, or the local container.
//
// The first call in a program also drops what killed runs left behind hours ago.
//
// If PostgreSQL is absent the test is skipped, or fails when CI is set.
func New(t testing.TB) string {
	t.Helper()
	adminURL := cmp.Or(os.Getenv("TEST_DATABASE_URL"), defaultURL)
	databaseURL, drop, err := create(adminURL)
	if err != nil {
		if shouldSkip(err, os.Getenv("CI")) {
			t.Skipf("PostgreSQL is not reachable; run `make up` or set TEST_DATABASE_URL: %v", err)
		}
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		if err := drop(); err != nil {
			t.Errorf("drop test database: %v", err)
		}
	})
	sweepOnce.Do(func() {
		if err := sweep(adminURL, namePrefix, time.Now()); err != nil {
			t.Logf("drop old test databases: %v", err) // No fault of this test.
		}
	})
	return databaseURL
}

func create(adminURL string) (databaseURL string, drop func() error, err error) {
	u, err := url.Parse(adminURL)
	if err != nil || u.Host == "" {
		return "", nil, errors.New("TEST_DATABASE_URL must be a postgres:// URL")
	}
	name := fmt.Sprintf("%s%d_%s", namePrefix, time.Now().Unix(), strings.ToLower(rand.Text()))
	if err := exec(adminURL, "CREATE DATABASE "+name); err != nil {
		return "", nil, err
	}
	u.Path = "/" + name
	return u.String(), func() error {
		if err := exec(adminURL, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}, nil
}

// sweep drops the databases with this prefix that are older than staleAfter. It leaves any that has a
// connection, so a run that was suspended for hours keeps what it uses.
func sweep(adminURL, prefix string, now time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeLimit)
	defer cancel()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return err
	}
	rows, _ := conn.Query(ctx, "SELECT datname::text FROM pg_database WHERE starts_with(datname, $1)", prefix)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, name := range names {
		if !stale(name, prefix, now) {
			continue
		}
		// Not with FORCE, so PostgreSQL refuses while somebody is connected. IF EXISTS, because other
		// programs sweep at the same time.
		_, dropErr := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+name)
		if answer, ok := errors.AsType[*pgconn.PgError](dropErr); ok && answer.Code == objectInUse {
			continue
		}
		err = errors.Join(err, dropErr)
	}
	return errors.Join(err, conn.Close(ctx))
}

// objectInUse is PostgreSQL's code for a database that has connections.
const objectInUse = "55006"

// stale reports whether the name has a time of creation that is long ago.
func stale(name, prefix string, now time.Time) bool {
	parts := nameEnd.FindStringSubmatch(strings.TrimPrefix(name, prefix))
	if parts == nil {
		return false
	}
	created, err := strconv.ParseInt(parts[1], 10, 64)
	return err == nil && now.Sub(time.Unix(created, 0)) > staleAfter
}

// shouldSkip reports whether a setup error only means that PostgreSQL is absent.
// An answer from the server, such as a wrong password, is always a failure, and
// so is every error in CI, where a skipped test would go unnoticed.
func shouldSkip(err error, ci string) bool {
	var noConnection *pgconn.ConnectError
	var serverAnswer *pgconn.PgError
	return ci == "" && errors.As(err, &noConnection) && !errors.As(err, &serverAnswer)
}

func exec(databaseURL, sql string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeLimit)
	defer cancel()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, sql)
	return errors.Join(err, conn.Close(ctx))
}
