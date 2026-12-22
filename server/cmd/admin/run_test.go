package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

func TestGrant(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	user, err := s.SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "alice"}, "")
	if err != nil {
		t.Fatal(err)
	}
	databaseURL := pool.Config().ConnString()
	grant := func(id, key, days string) (string, error) {
		var out bytes.Buffer
		err := run(t.Context(), []string{"grant", id, key, days}, &out, databaseURL)
		return out.String(), err
	}

	if out, err := grant(string(user.ID), "nation_pick", "30"); err != nil || !strings.Contains(out, "for 30 days") {
		t.Fatalf("grant = %q, %v", out, err)
	}
	if out, err := grant(string(user.ID), "mcp_access", "forever"); err != nil || !strings.Contains(out, "for ever") {
		t.Fatalf("grant = %q, %v", out, err)
	}
	e := billing.NewEntitlements(s)
	for _, c := range []struct {
		key  billing.Key
		days int
		want bool
	}{{billing.NationPick, 29, true}, {billing.NationPick, 31, false}, {billing.MCPAccess, 9999, true}} {
		if got, err := e.Has(t.Context(), user.ID, c.key, time.Now().AddDate(0, 0, c.days)); err != nil || got != c.want {
			t.Errorf("%s after %d days = %v, %v, want %v", c.key, c.days, got, err, c.want)
		}
	}
	if _, err := grant("00000000-0000-4000-8000-000000000000", "nation_pick", "1"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown player: %v", err)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"grant"},
		{"revoke", "u", "nation_pick", "1"},
		{"grant", "u", "nation_pick", "0"},
		{"grant", "u", "nation_pick", "3651"},
		{"grant", "u", "nation_pick", "soon"},
	} {
		if err := run(t.Context(), args, nil, ""); !errors.Is(err, errUsage) {
			t.Errorf("run(%q) = %v, want usage", args, err)
		}
	}
	if err := run(t.Context(), []string{"grant", "u", "nation_pick", "1"}, nil, "postgres://host:bad"); err == nil {
		t.Error("a bad database URL was accepted")
	}
}
