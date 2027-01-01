package testdb

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// Port 1 is reserved and has no listener.
const unreachableURL = "postgres://someone@127.0.0.1:1/game?sslmode=disable"

// fakeTB records how New ends a test without ending this one.
type fakeTB struct {
	testing.TB
	outcome, message string
	cleanup          func()
}

func (*fakeTB) Helper()            {}
func (f *fakeTB) Cleanup(c func()) { f.cleanup = c }
func (f *fakeTB) Errorf(format string, args ...any) {
	f.outcome, f.message = "error", fmt.Sprintf(format, args...)
}

func (f *fakeTB) Skipf(format string, args ...any) {
	f.outcome, f.message = "skip", fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func (f *fakeTB) Fatalf(format string, args ...any) {
	f.outcome, f.message = "fatal", fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func runNew(t *testing.T, f *fakeTB) (databaseURL string) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		databaseURL = New(f)
	}()
	wait.Receive(t, time.Minute, "New to return", done)
	return databaseURL
}

func TestNewWithoutPostgreSQL(t *testing.T) {
	tests := []struct{ name, url, ci, outcome, message string }{
		{"skips on a laptop", unreachableURL, "", "skip", "make up"},
		{"fails in CI", unreachableURL, "true", "fatal", "create test database"},
		{"bad URL", "nonsense", "", "fatal", "must be a postgres:// URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TEST_DATABASE_URL", tt.url)
			t.Setenv("CI", tt.ci)
			f := &fakeTB{TB: t}
			runNew(t, f)
			if f.outcome != tt.outcome || !strings.Contains(f.message, tt.message) {
				t.Errorf("New() ended with %s %q, want %s %q", f.outcome, f.message, tt.outcome, tt.message)
			}
		})
	}
}

func TestDatabaseIsDropped(t *testing.T) {
	New(t) // Skips here if PostgreSQL is absent.
	f := &fakeTB{TB: t}
	databaseURL := runNew(t, f)
	if err := exec(databaseURL, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	f.cleanup()
	if f.outcome != "" {
		t.Fatalf("cleanup reported %q", f.message)
	}
	var answer *pgconn.PgError
	if err := exec(databaseURL, "SELECT 1"); !errors.As(err, &answer) || answer.Code != "3D000" {
		t.Errorf("connecting after cleanup: %v, want database does not exist", err)
	}
	f.cleanup()
	if f.outcome != "error" {
		t.Error("dropping twice was not reported")
	}
}

func TestSweep(t *testing.T) {
	own, err := url.Parse(New(t)) // Skips here if PostgreSQL is absent.
	if err != nil {
		t.Fatal(err)
	}
	adminURL := cmp.Or(os.Getenv("TEST_DATABASE_URL"), defaultURL)
	// A prefix of its own, so that neither this test nor the sweep of another program touches the other's.
	prefix := "imperyalismo_sweep_" + strings.ToLower(rand.Text()) + "_"
	now := time.Now()
	old := now.Add(-staleAfter - time.Minute).Unix()
	databases := []struct {
		name string
		kept bool
	}{
		{fmt.Sprintf("%s%d_a", prefix, old), false},
		{fmt.Sprintf("%s%d_used", prefix, old), true},
		{fmt.Sprintf("%s%d_new", prefix, now.Unix()), true},
		{prefix + "notime", true},
	}
	databaseURL := func(name string) string {
		u := *own
		u.Path = "/" + name
		return u.String()
	}
	for _, d := range databases {
		if err := exec(adminURL, "CREATE DATABASE "+d.name); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := exec(adminURL, "DROP DATABASE IF EXISTS "+d.name+" WITH (FORCE)"); err != nil {
				t.Error(err)
			}
		})
	}
	user, err := pgx.Connect(t.Context(), databaseURL(databases[1].name))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = user.Close(t.Context()) }()

	if err := sweep(adminURL, prefix, now); err != nil {
		t.Fatal(err)
	}
	if err := user.Ping(t.Context()); err != nil {
		t.Errorf("the sweep cut off a run that still works: %v", err)
	}
	for _, d := range databases {
		if err := exec(databaseURL(d.name), "SELECT 1"); (err == nil) != d.kept {
			t.Errorf("%s: connecting gives %v, want kept = %v", d.name, err, d.kept)
		}
	}
}

func TestSweepWithoutPostgreSQL(t *testing.T) {
	if err := sweep(unreachableURL, namePrefix, time.Now()); err == nil {
		t.Error("no error without a server")
	}
}

func TestStale(t *testing.T) {
	now := time.Unix(2_000_000_000, 0)
	tests := []struct {
		name string
		want bool
	}{
		{namePrefix + "1900000000_abc", true},
		{namePrefix + "1999999000_abc", false},
		{namePrefix + "2100000000_abc", false}, // From a clock that is ahead.
		{namePrefix + "6lyx4lr57nhakzc4de7awwhg52", false},
		{namePrefix + "1900000000_a;b", false},
		{namePrefix + "1900000000", false},
		{"imperyalismo", false},
	}
	for _, tt := range tests {
		if got := stale(tt.name, namePrefix, now); got != tt.want {
			t.Errorf("stale(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestServerRefusalIsNeverSkipped(t *testing.T) {
	err := errors.Join(exec(unreachableURL, "SELECT 1"), &pgconn.PgError{Code: "28P01"})
	if shouldSkip(err, "") {
		t.Error("a wrong password would skip the test")
	}
}
