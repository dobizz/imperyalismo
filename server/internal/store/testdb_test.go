package store

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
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
const defaultTestDatabaseURL = "postgres://imperyalismo:imperyalismo@127.0.0.1:5432/postgres?sslmode=disable"

// newTestDatabase creates an empty database, drops it when the test ends, and
// returns its URL. Task P0-03 replaces this with the shared storetest package.
func newTestDatabase(t *testing.T) string {
	t.Helper()
	adminURL := cmp.Or(os.Getenv("TEST_DATABASE_URL"), defaultTestDatabaseURL)
	u, err := url.Parse(adminURL)
	if err != nil || u.Host == "" {
		t.Fatal("TEST_DATABASE_URL must be a postgres:// URL")
	}
	name := "imperyalismo_test_" + strings.ToLower(rand.Text())
	if err := adminExec(adminURL, "CREATE DATABASE "+name); err != nil {
		if shouldSkip(err, os.Getenv("CI")) {
			t.Skipf("PostgreSQL is not reachable; run `make up` or set TEST_DATABASE_URL: %v", err)
		}
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		if err := adminExec(adminURL, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("drop test database %s: %v", name, err)
		}
	})
	u.Path = "/" + name
	return u.String()
}

// shouldSkip reports whether a setup error only means that PostgreSQL is absent.
// An answer from the server, such as a wrong password, is always a failure, and
// so is every error in CI, where a skipped test would go unnoticed.
func shouldSkip(err error, ci string) bool {
	var noConnection *pgconn.ConnectError
	var serverAnswer *pgconn.PgError
	return ci == "" && errors.As(err, &noConnection) && !errors.As(err, &serverAnswer)
}

func adminExec(databaseURL, sql string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, sql)
	return errors.Join(err, conn.Close(ctx))
}

func TestShouldSkip(t *testing.T) {
	unreachable := adminExec(unreachableURL, "SELECT 1")
	if unreachable == nil {
		t.Fatal("connected to an unreachable address")
	}
	tests := []struct {
		name string
		err  error
		ci   string
		want bool
	}{
		{"unreachable on a laptop", unreachable, "", true},
		{"unreachable in CI", unreachable, "true", false},
		{"server refused", errors.Join(unreachable, &pgconn.PgError{Code: "28P01"}), "", false},
		{"other error", errors.New("other"), "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shouldSkip(tt.err, tt.ci); got != tt.want {
				t.Errorf("shouldSkip(%v, %q) = %v, want %v", tt.err, tt.ci, got, tt.want)
			}
		})
	}
}
