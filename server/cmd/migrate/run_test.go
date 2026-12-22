package main

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

type fakeMigrator struct {
	applied    []string
	rolledBack string
	err        error
	closed     bool
}

func (f *fakeMigrator) Up(context.Context) ([]string, error) { return f.applied, f.err }
func (f *fakeMigrator) Down(context.Context) (string, error) { return f.rolledBack, f.err }
func (f *fakeMigrator) Close() error                         { f.closed = true; return nil }

func TestRun(t *testing.T) {
	errBroken := errors.New("broken")
	tests := []struct {
		name    string
		command string
		m       fakeMigrator
		wantOut string
		wantErr error
	}{
		{"up", "up", fakeMigrator{applied: []string{"1.sql", "2.sql"}}, "applied 1.sql\napplied 2.sql\n", nil},
		{"up with nothing pending", "up", fakeMigrator{}, "already up to date\n", nil},
		{"up fails halfway", "up", fakeMigrator{applied: []string{"1.sql"}, err: errBroken}, "applied 1.sql\n", errBroken},
		{"up fails at once", "up", fakeMigrator{err: errBroken}, "", errBroken},
		{"down", "down", fakeMigrator{rolledBack: "2.sql"}, "rolled back 2.sql\n", nil},
		{"down with nothing applied", "down", fakeMigrator{}, "nothing to roll back\n", nil},
		{"down fails", "down", fakeMigrator{err: errBroken}, "", errBroken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := run(t.Context(), []string{tt.command}, &out, func() (migrator, error) { return &tt.m, nil })
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want %v", err, tt.wantErr)
			}
			if out.String() != tt.wantOut {
				t.Errorf("output = %q, want %q", out.String(), tt.wantOut)
			}
			if !tt.m.closed {
				t.Error("the migrator was not closed")
			}
		})
	}
}

func TestRunUsage(t *testing.T) {
	open := func() (migrator, error) {
		t.Error("opened the database for a wrong command")
		return nil, errors.New("unexpected")
	}
	for _, args := range [][]string{nil, {"sideways"}, {"up", "down"}} {
		if err := run(t.Context(), args, &bytes.Buffer{}, open); !errors.Is(err, errUsage) {
			t.Errorf("run(%q) = %v, want the usage error", args, err)
		}
	}
}

func TestRunOpenError(t *testing.T) {
	want := errors.New("bad URL")
	err := run(t.Context(), []string{"up"}, &bytes.Buffer{}, func() (migrator, error) { return nil, want })
	if !errors.Is(err, want) {
		t.Errorf("error = %v, want %v", err, want)
	}
}
