package store

import (
	"context"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/store/testdb"
	"github.com/dobizz/imperyalismo/server/internal/wait"
	"github.com/dobizz/imperyalismo/server/migrations"
)

const (
	testPassword = "hunter2"
	// Port 1 is reserved and has no listener.
	unreachableURL = "postgres://someone:" + testPassword + "@127.0.0.1:1/game?sslmode=disable"
)

func assertSafeError(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("want an error, got nil")
	}
	if strings.Contains(err.Error(), testPassword) {
		t.Fatalf("error contains the password: %v", err)
	}
}

func openTestPool(t *testing.T, databaseURL string) *pgxpool.Pool {
	t.Helper()
	pool, err := OpenPool(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func openTestMigrator(t *testing.T, databaseURL string, files fs.FS) *Migrator {
	t.Helper()
	m, err := newMigrator(databaseURL, files)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Errorf("close migrator: %v", err)
		}
	})
	return m
}

func TestInvalidURLDoesNotLeakPassword(t *testing.T) {
	for _, databaseURL := range []string{
		"postgres://someone:" + testPassword + "@host:notaport/game",
		"postgres://someone:" + testPassword + "%zz@host/game",
		"host=x password = " + testPassword + " port=notaport",
		testPassword,
	} {
		_, err := OpenPool(t.Context(), databaseURL)
		assertSafeError(t, err)
		_, err = NewMigrator(databaseURL)
		assertSafeError(t, err)
	}
}

func TestUnreachableDatabase(t *testing.T) {
	// Opening succeeds because the pool connects on first use.
	pool := openTestPool(t, unreachableURL)
	assertSafeError(t, pool.Ping(t.Context()))

	m := openTestMigrator(t, unreachableURL, migrations.FS)
	_, err := m.Up(t.Context())
	assertSafeError(t, err)
	_, err = m.Down(t.Context())
	assertSafeError(t, err)
}

func TestConnectTimeout(t *testing.T) {
	if got := openTestPool(t, unreachableURL).Config().ConnConfig.ConnectTimeout; got != connectTimeout {
		t.Errorf("default connect timeout = %v, want %v", got, connectTimeout)
	}
	explicit := openTestPool(t, unreachableURL+"&connect_timeout=2")
	if got := explicit.Config().ConnConfig.ConnectTimeout.Seconds(); got != 2 {
		t.Errorf("explicit connect timeout = %vs, want 2s", got)
	}
}

func TestMigratorRejectsEmptySet(t *testing.T) {
	if _, err := newMigrator(unreachableURL, fstest.MapFS{}); err == nil {
		t.Fatal("want an error for a file system without migrations")
	}
}

// The real migrations must go up, all the way down, and up again.
func TestMigrationsUpDownUp(t *testing.T) {
	databaseURL := testdb.New(t)
	want, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewMigrator(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })

	assertUp := func(want []string) {
		t.Helper()
		got, err := m.Up(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("Up() applied %v, want %v", got, want)
		}
	}

	assertUp(want)
	assertUp(nil)
	for _, name := range slices.Backward(want) {
		got, err := m.Down(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got != name {
			t.Fatalf("Down() rolled back %q, want %q", got, name)
		}
	}
	if got, err := m.Down(t.Context()); got != "" || err != nil {
		t.Fatalf("Down() with nothing left = %q, %v; want no name and no error", got, err)
	}
	assertUp(want)
}

// The baseline creates nothing, so check the effect on the schema with sample files.
func TestMigratorChangesSchema(t *testing.T) {
	databaseURL := testdb.New(t)
	pool := openTestPool(t, databaseURL)
	m := openTestMigrator(t, databaseURL, sampleMigrations())

	assertTables := func(want ...string) {
		t.Helper()
		var got []string
		err := pool.QueryRow(t.Context(), `
			SELECT coalesce(array_agg(tablename::text ORDER BY tablename), '{}')
			FROM pg_tables WHERE tablename IN ('one', 'two')`).Scan(&got)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("tables = %v, want %v", got, want)
		}
	}

	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertTables("one", "two")
	if _, err := m.Down(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertTables("one") // Down is a single step.
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertTables("one", "two")
}

func TestUpReportsMigrationsAppliedBeforeAFailure(t *testing.T) {
	files := sampleMigrations()
	files["00002_two.sql"] = &fstest.MapFile{Data: []byte("-- +goose Up\nSELECT broken;\n")}
	m := openTestMigrator(t, testdb.New(t), files)

	applied, err := m.Up(t.Context())
	if err == nil {
		t.Fatal("want an error from the broken migration")
	}
	if want := []string{"00001_one.sql"}; !slices.Equal(applied, want) {
		t.Fatalf("Up() applied %v, want %v", applied, want)
	}
}

func TestConcurrentMigrationsApplyOnce(t *testing.T) {
	databaseURL := testdb.New(t)
	var wg sync.WaitGroup
	applied := make([][]string, 2)
	errs := make([]error, 2)
	for i := range applied {
		m := openTestMigrator(t, databaseURL, sampleMigrations())
		wg.Go(func() { applied[i], errs[i] = m.Up(context.Background()) })
	}
	wait.Done(t, 2*time.Minute, "the migrations", wg.Wait)
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := len(applied[0]) + len(applied[1]); got != 2 {
		t.Fatalf("applied %v, want each of the 2 migrations once", applied)
	}
}

func TestMigrationFileNames(t *testing.T) {
	files, err := fs.Glob(migrations.FS, "*")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if ok, _ := path.Match("[0-9][0-9][0-9][0-9][0-9]_*.sql", file); !ok {
			t.Errorf("%s does not match NNNNN_description.sql", file)
		}
	}
}

func sampleMigrations() fstest.MapFS {
	return fstest.MapFS{
		"00001_one.sql": {Data: []byte("-- +goose Up\nCREATE TABLE one (id int);\n-- +goose Down\nDROP TABLE one;\n")},
		"00002_two.sql": {Data: []byte("-- +goose Up\nCREATE TABLE two (id int);\n-- +goose Down\nDROP TABLE two;\n")},
	}
}
