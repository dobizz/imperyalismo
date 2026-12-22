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
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The default uses the maintenance database, never the developer's own data.
//
//nolint:gosec // Local container password.
const defaultURL = "postgres://imperyalismo:imperyalismo@127.0.0.1:5432/postgres?sslmode=disable"

// New creates an empty database, drops it when the test ends, and returns its URL. The server is
// the one in TEST_DATABASE_URL, or the local container.
//
// If PostgreSQL is absent the test is skipped, or fails when CI is set.
func New(t testing.TB) string {
	t.Helper()
	databaseURL, drop, err := create(cmp.Or(os.Getenv("TEST_DATABASE_URL"), defaultURL))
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
	return databaseURL
}

func create(adminURL string) (databaseURL string, drop func() error, err error) {
	u, err := url.Parse(adminURL)
	if err != nil || u.Host == "" {
		return "", nil, errors.New("TEST_DATABASE_URL must be a postgres:// URL")
	}
	name := "imperyalismo_test_" + strings.ToLower(rand.Text())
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

// shouldSkip reports whether a setup error only means that PostgreSQL is absent.
// An answer from the server, such as a wrong password, is always a failure, and
// so is every error in CI, where a skipped test would go unnoticed.
func shouldSkip(err error, ci string) bool {
	var noConnection *pgconn.ConnectError
	var serverAnswer *pgconn.PgError
	return ci == "" && errors.As(err, &noConnection) && !errors.As(err, &serverAnswer)
}

func exec(databaseURL, sql string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, sql)
	return errors.Join(err, conn.Close(ctx))
}
