package testdb

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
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

func runNew(f *fakeTB) (databaseURL string) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		databaseURL = New(f)
	}()
	<-done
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
			runNew(f)
			if f.outcome != tt.outcome || !strings.Contains(f.message, tt.message) {
				t.Errorf("New() ended with %s %q, want %s %q", f.outcome, f.message, tt.outcome, tt.message)
			}
		})
	}
}

func TestDatabaseIsDropped(t *testing.T) {
	New(t) // Skips here if PostgreSQL is absent.
	f := &fakeTB{TB: t}
	databaseURL := runNew(f)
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

func TestServerRefusalIsNeverSkipped(t *testing.T) {
	err := errors.Join(exec(unreachableURL, "SELECT 1"), &pgconn.PgError{Code: "28P01"})
	if shouldSkip(err, "") {
		t.Error("a wrong password would skip the test")
	}
}
