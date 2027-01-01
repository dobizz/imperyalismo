package billing_test

import (
	"errors"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

func TestHas(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))
	e := billing.NewEntitlements(s)
	user, err := s.SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "alice"}, "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "bob"}, "")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	revoked := start.Add(time.Hour)
	check := func(name string, who store.UserID, key billing.Key, at time.Time, want bool) {
		t.Helper()
		if got, err := e.Has(t.Context(), who, key, at); err != nil || got != want {
			t.Errorf("%s: Has() = %v, %v, want %v", name, got, err, want)
		}
	}
	grant := func(key billing.Key, source string, lasting time.Duration) {
		t.Helper()
		if err := e.Grant(t.Context(), user.ID, key, source, start, lasting); err != nil {
			t.Fatal(err)
		}
	}

	check("nothing granted", user.ID, billing.NationPick, start, false)
	grant(billing.NationPick, "sub:1", 24*time.Hour)
	check("not yet started", user.ID, billing.NationPick, start.Add(-time.Microsecond), false)
	check("first moment", user.ID, billing.NationPick, start, true)
	check("last moment", user.ID, billing.NationPick, end.Add(-time.Microsecond), true)
	check("expired", user.ID, billing.NationPick, end, false)
	check("another key", user.ID, billing.MCPAccess, start, false)
	check("another player", other.ID, billing.NationPick, start, false)

	grant(billing.InfiniteMatch, "sub:1", 0)
	check("without an end", user.ID, billing.InfiniteMatch, start.AddDate(50, 0, 0), true)

	if err := s.RevokeEntitlements(t.Context(), user.ID, "sub:1", revoked); err != nil {
		t.Fatal(err)
	}
	check("before it was revoked", user.ID, billing.NationPick, revoked.Add(-time.Microsecond), true)
	check("revoked", user.ID, billing.NationPick, revoked, false)
	check("revoked with the same source", user.ID, billing.InfiniteMatch, revoked, false)

	grant(billing.NationPick, "sub:2", time.Hour*24)
	check("another source still counts", user.ID, billing.NationPick, revoked, true)
}

func TestGrantRefusals(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	e := billing.NewEntitlements(s)
	user, err := s.SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "alice"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Grant(t.Context(), user.ID, billing.MCPAccess, "a", time.Date(2027, 1, 1, 0, 0, 0, 1999, time.UTC), time.Hour); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		user    store.UserID
		key     billing.Key
		lasting time.Duration
		want    error
	}{
		{"same source twice", user.ID, billing.MCPAccess, time.Hour, store.ErrDuplicate},
		{"unknown player", "00000000-0000-4000-8000-000000000000", billing.MCPAccess, 0, store.ErrNotFound},
		{"unknown key", user.ID, "gold", 0, billing.ErrInvalidGrant},
		{"cosmetic without an item", user.ID, billing.Cosmetic, 0, billing.ErrInvalidGrant},
		{"negative time", user.ID, billing.NationPick, -1, billing.ErrInvalidGrant},
	} {
		if err := e.Grant(t.Context(), c.user, c.key, "a", time.Now(), c.lasting); !errors.Is(err, c.want) {
			t.Errorf("%s: error = %v, want %v", c.name, err, c.want)
		}
	}
	// The first grant has more digits than the database keeps. Its event has the times of the row.
	var events, same int
	if err := pool.QueryRow(t.Context(), `
		SELECT count(*), count(e.id) FROM audit_events a LEFT JOIN entitlements e
			ON e.starts_at = (a.details->>'starts_at')::timestamptz AND e.ends_at = (a.details->>'ends_at')::timestamptz`).
		Scan(&events, &same); err != nil || events != 1 || same != 1 {
		t.Errorf("%d events, %d of them like their grant, %v, want only that of the first grant", events, same, err)
	}
}
