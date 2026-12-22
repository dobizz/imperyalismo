// Package storetest gives a test a migrated PostgreSQL database of its own, so tests can run in
// parallel without seeing each other's rows.
package storetest

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/testdb"
)

// New returns a pool on a new database with every migration applied. The database is dropped when
// the test ends. If PostgreSQL is absent the test is skipped, or fails when CI is set.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	databaseURL := testdb.New(t)
	migrator, err := store.NewMigrator(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := migrator.Close(); err != nil {
		t.Fatal(err)
	}
	pool, err := store.OpenPool(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
