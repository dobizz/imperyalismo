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
		{"paused", "now"},
		{"resume"},
		{"role", "u"},
		{"role", "u", "owner"},
	} {
		if err := run(t.Context(), args, nil, ""); !errors.Is(err, errUsage) {
			t.Errorf("run(%q) = %v, want usage", args, err)
		}
	}
	if err := run(t.Context(), []string{"grant", "u", "nation_pick", "1"}, nil, "postgres://host:bad"); err == nil {
		t.Error("a bad database URL was accepted")
	}
}

func TestRole(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	user, err := s.SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "alice"}, "")
	if err != nil || user.IsModerator() {
		t.Fatalf("%+v, %v", user, err)
	}
	role := func(id, role string) error {
		return run(t.Context(), []string{"role", id, role}, &bytes.Buffer{}, pool.Config().ConnString())
	}
	for _, c := range []struct {
		role string
		want bool
	}{{"moderator", true}, {"admin", true}, {"player", false}} {
		if err := role(string(user.ID), c.role); err != nil {
			t.Fatal(err)
		}
		if got, err := s.User(t.Context(), user.ID); err != nil || got.Role != c.role || got.IsModerator() != c.want {
			t.Errorf("%s: %+v, %v", c.role, got, err)
		}
	}
	if err := role("00000000-0000-4000-8000-000000000000", "moderator"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown player: %v", err)
	}
	var events string
	if err := pool.QueryRow(t.Context(), `
		SELECT string_agg(concat_ws(' ', action, target = 'user:' || $1::text, actor_id IS NULL, details), ', ' ORDER BY created_at) FROM audit_events`,
		string(user.ID)).Scan(&events); err != nil || events !=
		`role.set t t {"role": "moderator"}, role.set t t {"role": "admin"}, role.set t t {"role": "player"}` {
		t.Errorf("audit trail: %s, %v", events, err)
	}
}

func TestPausedAndResume(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	admin := func(args ...string) string {
		var out bytes.Buffer
		if err := run(t.Context(), args, &out, pool.Config().ConnString()); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if got := admin("paused"); got != "0 paused\n" {
		t.Errorf("paused = %q", got)
	}
	const id = "00000000-0000-4000-8000-000000000001"
	for _, sql := range []string{
		`INSERT INTO matches (id, name, status, ruleset_version, content_hash, seed) VALUES ($1, 'Test', 'paused', '1', '', '0123456789abcdef')`,
		`INSERT INTO match_pauses (match_id, tick, details) VALUES ($1, 600, '{"found": 1}')`,
	} {
		if _, err := pool.Exec(t.Context(), sql, id); err != nil {
			t.Fatal(err)
		}
	}
	if got := admin("paused"); !strings.Contains(got, id+" paused at tick 600 on ") || !strings.HasSuffix(got, `: {"found": 1}`+"\n1 paused\n") {
		t.Errorf("paused = %q", got)
	}
	if got := admin("resume", id); got != "resumed "+id+"\n" {
		t.Errorf("resume = %q", got)
	}
	if got := admin("paused"); got != "0 paused\n" {
		t.Errorf("then paused = %q", got)
	}
	if err := run(t.Context(), []string{"resume", id}, &bytes.Buffer{}, pool.Config().ConnString()); !errors.Is(err, store.ErrNotPaused) {
		t.Errorf("a second resumption: %v", err)
	}
}
