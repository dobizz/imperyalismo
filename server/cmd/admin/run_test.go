package main

import (
	"bytes"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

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
	// Each event has the values of its row, and a refused grant leaves none.
	var events, same int
	if err := pool.QueryRow(t.Context(), `
		SELECT count(*), count(e.id) FROM audit_events a LEFT JOIN entitlements e
			ON a.action = 'entitlement.grant' AND a.actor_id IS NULL AND a.target = 'user:' || e.user_id
			AND a.details = to_jsonb(e) - 'id' - 'user_id' - 'item_key' - 'revoked_at' || '{"item": null}'`).Scan(&events, &same); err != nil || events != 2 || same != 2 {
		t.Errorf("%d events, %d of them like their grant, %v, want 2", events, same, err)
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
		{"grant", "u", "nation_pick"},
		{"paused", "now"},
		{"resume"},
		{"suspended", "now"},
		{"end"},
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
	const id = pausedMatch
	pauseMatch(t, pool)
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

func TestSuspendedAndEnd(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	admin := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := run(t.Context(), args, &out, pool.Config().ConnString())
		return out.String(), err
	}
	if got, err := admin("suspended"); err != nil || got != "0 suspended\n" {
		t.Errorf("suspended = %q, %v", got, err)
	}
	suspendMatch(t, pool)
	if got, err := admin("suspended"); err != nil || !strings.HasPrefix(got, suspendedMatch+" suspended at tick 900 since ") ||
		!strings.HasSuffix(got, ": it needs rules 1 with content 0a\n1 suspended\n") {
		t.Errorf("suspended = %q, %v", got, err)
	}
	if got, err := admin("end", suspendedMatch); err != nil || got != "ended "+suspendedMatch+"\n" {
		t.Errorf("end = %q, %v", got, err)
	}
	if got, err := admin("suspended"); err != nil || got != "0 suspended\n" {
		t.Errorf("then suspended = %q, %v", got, err)
	}
	if _, err := admin("end", suspendedMatch); !errors.Is(err, store.ErrNotSuspended) {
		t.Errorf("a second end: %v", err)
	}
}

const suspendedMatch = "00000000-0000-4000-8000-00000000000b"

func suspendMatch(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO matches (id, name, status, ruleset_version, content_hash, seed, current_tick, suspended_since)
		VALUES ($1, 'Old', 'running', '1', '\x0a', '0123456789abcdef', 900, now() - interval '1 hour')`, suspendedMatch); err != nil {
		t.Fatal(err)
	}
}

const pausedMatch = "00000000-0000-4000-8000-00000000000a"

func pauseMatch(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for _, sql := range []string{
		`INSERT INTO matches (id, name, status, ruleset_version, content_hash, seed) VALUES ($1, 'Test', 'paused', '1', '', '0123456789abcdef')`,
		`INSERT INTO match_pauses (match_id, tick, details) VALUES ($1, 600, '{"found": 1}')`,
	} {
		if _, err := pool.Exec(t.Context(), sql, pausedMatch); err != nil {
			t.Fatal(err)
		}
	}
}

// contents returns a hash of the rows of every table but the audit trail. It asks the database which tables exist, so it covers
// those that later migrations add.
func contents(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	rows, _ := pool.Query(t.Context(), "SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'audit_events'")
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tables) == 0 {
		t.Fatalf("tables %q, %v", tables, err)
	}
	all := map[string]string{}
	for _, table := range tables {
		var hash string
		if err := pool.QueryRow(t.Context(), "SELECT md5(coalesce(string_agg(x::text, ',' ORDER BY x::text), '')) FROM "+
			pgx.Identifier{table}.Sanitize()+" x").Scan(&hash); err != nil {
			t.Fatal(err)
		}
		all[table] = hash
	}
	return all
}

// Every command that changes anything writes one event, and changes nothing if it cannot. The event has the ID as the database
// writes it, also if the operator typed it in capitals, or nobody would find it and it would outlive a deleted account. A new command needs an example here.
func TestEveryChangeIsInTheAuditTrail(t *testing.T) {
	t.Parallel()
	examples := map[string]struct {
		args    func(user string) []string
		changes bool
	}{
		"grant":     {func(user string) []string { return []string{user, "nation_pick", "30"} }, true},
		"end":       {func(string) []string { return []string{strings.ToUpper(suspendedMatch)} }, true},
		"suspended": {func(string) []string { return nil }, false},
		"paused":    {func(string) []string { return nil }, false},
		"resume":    {func(string) []string { return []string{strings.ToUpper(pausedMatch)} }, true},
		"role":      {func(user string) []string { return []string{user, store.RoleModerator} }, true},
	}
	for name := range commands {
		if !strings.Contains(errUsage.Error(), "\n  "+name+" ") {
			t.Errorf("the usage does not explain %q", name)
		}
		example, ok := examples[name]
		if !ok {
			t.Errorf("no example for %q: add one, and say whether it changes anything", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := storetest.New(t)
			user, err := store.New(pool).SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "alice"}, "")
			if err != nil {
				t.Fatal(err)
			}
			pauseMatch(t, pool)
			suspendMatch(t, pool)
			exec := func(sql string) {
				t.Helper()
				if _, err := pool.Exec(t.Context(), sql); err != nil {
					t.Fatal(err)
				}
			}
			admin := func() error {
				return run(t.Context(), append([]string{name}, example.args(strings.ToUpper(string(user.ID)))...), &bytes.Buffer{}, pool.Config().ConnString())
			}
			before := contents(t, pool)

			exec("ALTER TABLE audit_events ADD CONSTRAINT broken CHECK (false)")
			if err := admin(); (err != nil) != example.changes {
				t.Errorf("without an audit trail: %v", err)
			}
			if !maps.Equal(contents(t, pool), before) {
				t.Error("it changed something without an event")
			}
			exec("ALTER TABLE audit_events DROP CONSTRAINT broken")

			if err := admin(); err != nil {
				t.Fatal(err)
			}
			if changed := !maps.Equal(contents(t, pool), before); changed != example.changes {
				t.Errorf("changed something: %v, want %v", changed, example.changes)
			}
			about := pausedMatch
			if name == "end" {
				about = suspendedMatch
			}
			var events, right int
			if err := pool.QueryRow(t.Context(), `
				SELECT count(*), count(*) FILTER (WHERE actor_id IS NULL AND (target = 'user:' || $1::text OR target = 'none' AND details->>'match' = $2))
				FROM audit_events`, string(user.ID), about).Scan(&events, &right); err != nil {
				t.Fatal(err)
			}
			want := 0
			if example.changes {
				want = 1
			}
			if events != want || right != want {
				t.Errorf("%d events, %d of them without an actor and about the right thing, want %d", events, right, want)
			}
		})
	}
}
