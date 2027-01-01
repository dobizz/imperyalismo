package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/store/testdb"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

func newCheckout(t *testing.T, s *store.Store, user store.UserID, ref string, now time.Time) store.Checkout {
	t.Helper()
	c, _, err := s.CurrentCheckout(t.Context(), store.Checkout{User: user, Provider: "one", Product: "pass", AmountMinor: 500, Currency: "USD"}, now, now, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AttachCheckout(t.Context(), c.ID, ref, "https://one.example/"+ref); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCheckouts(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))
	alice, now := signIn(t, s, "alice").ID, time.Now().UTC().Truncate(time.Microsecond)
	c := newCheckout(t, s, alice, "A", now)
	if c.Status != store.CheckoutOpen || c.Ref != "" || c.Plan != "" || !c.CreatedAt.Equal(now) {
		t.Errorf("new checkout = %+v", c)
	}
	byID, err := s.Checkout(t.Context(), c.ID)
	if err != nil || byID.Ref != "A" || byID.ApproveURL != "https://one.example/A" {
		t.Errorf("Checkout() = %+v, %v", byID, err)
	}
	byRef, err := s.CheckoutByRef(t.Context(), "one", "A")
	if err != nil || byRef.ID != c.ID {
		t.Errorf("CheckoutByRef() = %+v, %v", byRef, err)
	}
	_, err = s.CheckoutByRef(t.Context(), "two", "A")
	wantErr(t, "another provider", err, store.ErrNotFound)
	_, err = s.Checkout(t.Context(), string(unknownUser))
	wantErr(t, "unknown", err, store.ErrNotFound)
	if err := s.AttachCheckout(t.Context(), c.ID, "A", ""); err != nil {
		t.Errorf("attaching the same payment again: %v", err)
	}
	wantErr(t, "attaching another payment", s.AttachCheckout(t.Context(), c.ID, "B", ""), store.ErrNotFound)

	claim := func(at time.Time, provider string) int {
		list, err := s.ClaimCheckouts(t.Context(), []string{provider}, at, now.Add(time.Hour), 10)
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	if a, b, c, d := claim(now, "two"), claim(now, "one"), claim(now, "one"), claim(now.Add(time.Hour), "one"); a != 0 || b != 1 || c != 0 || d != 1 {
		t.Errorf("claimed %d, %d, %d, %d; want 0, 1, 0, 1", a, b, c, d)
	}
}

func TestSettleIsAllOrNothing(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	alice, now := signIn(t, s, "alice").ID, time.Now()
	c := newCheckout(t, s, alice, "A", now)
	r := store.Settlement{Status: store.CheckoutPaid, ReadAt: now, Purchase: &store.Purchase{Status: "paid"}, Grants: []store.Grant{{Key: "nation_pick"}, {Key: "gold"}}}
	r.Checkout = c
	if err := s.Settle(t.Context(), r); err == nil {
		t.Fatal("an unknown entitlement was stored")
	}
	if n := count(t, pool, "entitlements") + count(t, pool, "purchases") + count(t, pool, "checkouts WHERE version > 0"); n != 0 {
		t.Errorf("%d rows changed by a settlement that failed", n)
	}
	for _, broken := range []store.Settlement{
		{Status: "odd"},
		{Status: "paid", Subscription: &store.Subscription{Status: "odd"}},
		{Status: "paid", Purchase: &store.Purchase{Status: "odd", Days: 1}},
	} {
		broken.Checkout = c
		if err := s.Settle(t.Context(), broken); err == nil || errors.Is(err, store.ErrStale) {
			t.Errorf("Settle(%+v) = %v, want a check violation", broken, err)
		}
	}
	r.Grants = r.Grants[:1]
	if err := s.Settle(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "an older result", s.Settle(t.Context(), r), store.ErrStale)
}

// Renewals that become final at the same moment must follow each other, or the player loses time.
func TestPeriodsSettledTogetherDoNotOverlap(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	alice, now := signIn(t, s, "alice").ID, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	for _, ref := range []string{"A", "B", "C", "D"} {
		c := newCheckout(t, s, alice, ref, now)
		wg.Go(func() {
			if err := s.Settle(t.Context(), store.Settlement{
				Checkout: c, Status: store.CheckoutPaid, ReadAt: now,
				Purchase: &store.Purchase{Status: "paid", Days: 30}, Grants: []store.Grant{{Key: "nation_pick"}},
			}); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Done(t, time.Minute, "the periods to be settled", wg.Wait)
	var last time.Time
	if err := pool.QueryRow(t.Context(), "SELECT max(ends_at) FROM entitlements").Scan(&last); err != nil {
		t.Fatal(err)
	}
	if want := now.AddDate(0, 0, 120); !last.Equal(want) {
		t.Errorf("four periods end at %v, want %v", last, want)
	}
}

func TestCurrentCheckout(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	alice, bob, now := signIn(t, s, "alice").ID, signIn(t, s, "bob").ID, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	pass := store.Checkout{User: alice, Provider: "one", Product: "pass", AmountMinor: 500, Currency: "USD"}
	get := func(c store.Checkout) (store.Checkout, *store.Checkout) {
		t.Helper()
		current, replaced, err := s.CurrentCheckout(t.Context(), c, now.Add(-time.Hour), now, now)
		if err != nil {
			t.Fatal(err)
		}
		return current, replaced
	}
	first, replaced := get(pass)
	if again, _ := get(pass); again != first || replaced != nil {
		t.Errorf("again: %+v instead of %+v, replacing %v", again, first, replaced)
	}
	flag, theirs := pass, pass
	flag.Product, theirs.User = "flag", bob
	for name, c := range map[string]store.Checkout{"another product": flag, "another player": theirs} {
		if current, replaced := get(c); current.ID == first.ID || replaced != nil {
			t.Errorf("%s: %+v, replacing %v", name, current, replaced)
		}
	}
	// Whatever differs from the open one takes its place, wherever it is sold.
	before := first
	for _, change := range []func(*store.Checkout){
		func(c *store.Checkout) { c.Provider = "two" }, func(c *store.Checkout) { c.Plan = "P" },
		func(c *store.Checkout) { c.AmountMinor++ }, func(c *store.Checkout) { c.Currency = "EUR" },
	} {
		change(&pass)
		current, replaced := get(pass)
		if current.ID == before.ID || replaced == nil || replaced.ID != before.ID {
			t.Errorf("%+v replaced %+v, want %s", current, replaced, before.ID)
		}
		before = current
	}
	now = now.Add(time.Hour)
	last, replaced := get(pass)
	if last.ID == before.ID || replaced == nil {
		t.Errorf("an hour later: %+v, replacing %v", last, replaced)
	}
	if err := s.Settle(t.Context(), store.Settlement{Checkout: last, Status: store.CheckoutFailed, ReadAt: now}); err != nil {
		t.Fatal(err)
	}
	if current, replaced := get(pass); current.ID == last.ID || replaced != nil {
		t.Errorf("after a failure: %+v, replacing %v", current, replaced)
	}
	if open, err := s.OpenCheckouts(t.Context(), first, 10); err != nil || len(open) != 0 {
		t.Errorf("OpenCheckouts() = %+v, %v; want none that the provider does not know", open, err)
	}
	if err := s.AttachCheckout(t.Context(), before.ID, "X", ""); err != nil {
		t.Fatal(err)
	}
	if open, err := s.OpenCheckouts(t.Context(), first, 10); err != nil || len(open) != 1 || open[0].ID != before.ID {
		t.Errorf("OpenCheckouts() = %+v, %v", open, err)
	}
}

func TestClaimCapture(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	alice, bob := signIn(t, s, "alice").ID, signIn(t, s, "bob").ID
	a, b, theirs := newCheckout(t, s, alice, "A", now), newCheckout(t, s, alice, "B", now), newCheckout(t, s, bob, "C", now)
	claim := func(c store.Checkout, at time.Time) (store.Checkout, error) {
		return s.ClaimCapture(t.Context(), c, at, at, at.Add(-time.Hour))
	}
	claimed, err := claim(a, now)
	if err != nil || claimed.Version != a.Version+1 {
		t.Fatalf("ClaimCapture() = %+v, %v", claimed, err)
	}
	_, err = claim(b, now)
	wantErr(t, "while the other has it", err, store.ErrBusy)
	_, err = claim(a, now)
	wantErr(t, "as it was before", err, store.ErrStale)
	if _, err := claim(theirs, now); err != nil {
		t.Errorf("another player: %v", err)
	}
	if claimed, err = claim(claimed, now); err != nil {
		t.Errorf("the same once more: %v", err)
	}
	if err := s.Settle(t.Context(), store.Settlement{Checkout: claimed, Status: store.CheckoutOpen, ReadAt: now}); err != nil {
		t.Fatal(err)
	}
	if b, err = claim(b, now); err != nil {
		t.Errorf("after a result for the other: %v", err)
	}
	if a, err = s.Checkout(t.Context(), a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := claim(a, now.Add(2*time.Hour)); err != nil {
		t.Errorf("after the right of the other lapsed: %v", err)
	}
	marked, err := s.MarkDuplicate(t.Context(), b, now, now)
	if err != nil || !marked.Duplicate {
		t.Errorf("MarkDuplicate() = %+v, %v", marked, err)
	}
	_, err = s.MarkDuplicate(t.Context(), b, now, now)
	wantErr(t, "marking an old version", err, store.ErrStale)
}

// The migration has to cope with the open checkouts that the bug left behind.
func TestMigrationKeepsNewestCheckout(t *testing.T) {
	t.Parallel()
	url := testdb.New(t)
	migrator, err := store.NewMigrator(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = migrator.Close() }()
	if _, err := migrator.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	for name := ""; name != "00021_one_open_checkout.sql"; {
		if name, err = migrator.Down(t.Context()); err != nil || name == "" {
			t.Fatalf("Down() = %q, %v", name, err)
		}
	}
	pool, err := store.OpenPool(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(t.Context(), `
		WITH a AS (INSERT INTO users DEFAULT VALUES RETURNING id), b AS (INSERT INTO users DEFAULT VALUES RETURNING id)
		INSERT INTO checkouts (user_id, provider, provider_ref, product_key, amount_minor, currency, status, created_at)
		SELECT id, 'one', ref, product, 500, 'USD', status, '2027-01-01'::timestamptz + age * interval '1 hour'
		FROM (
			SELECT a.id, v.* FROM a, (VALUES ('old', 'sub', 'paid', 0), ('same time 1', 'sub', 'open', 1), ('same time 2', 'sub', 'open', 1), ('flag', 'flag', 'open', 0)) v (ref, product, status, age)
			UNION ALL SELECT b.id, 'bob', 'sub', 'open', 0 FROM b
			UNION ALL SELECT NULL, v.ref, 'sub', 'paid', 0 FROM (VALUES ('deleted 1'), ('deleted 2')) v (ref)
		) rows`); err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, "checkouts WHERE replaced_at IS NOT NULL AND provider_ref IN ('old', 'same time 1', 'same time 2')"); n != 2 {
		t.Errorf("%d of 3 checkouts of one product are replaced, want 2", n)
	}
	if n := count(t, pool, "checkouts WHERE replaced_at IS NOT NULL"); n != 2 {
		t.Errorf("%d checkouts are replaced in all, want 2", n)
	}
	if n := count(t, pool, "checkouts WHERE provider_ref = 'old' AND replaced_at IS NOT NULL AND status = 'paid'"); n != 1 {
		t.Error("the oldest one was not replaced, or lost its state")
	}
}

func TestCheckoutQueriesReportDatabaseErrors(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	now := time.Now()
	_, _, currentErr := s.CurrentCheckout(ctx, store.Checkout{}, now, now, now)
	_, getErr := s.Checkout(ctx, "")
	_, openErr := s.OpenCheckouts(ctx, store.Checkout{}, 1)
	_, captureErr := s.ClaimCapture(ctx, store.Checkout{}, now, now, now)
	_, markErr := s.MarkDuplicate(ctx, store.Checkout{}, now, now)
	_, salesErr := s.SalesTo(ctx, "", now)
	_, rightsErr := s.EntitlementsOf(ctx, "")
	_, claimErr := s.ClaimCheckouts(ctx, nil, now, now, 1)
	for name, err := range map[string]error{
		"current": currentErr, "get": getErr, "open": openErr, "capture": captureErr, "mark": markErr, "sales": salesErr, "rights": rightsErr, "claim": claimErr,
		"attach": s.AttachCheckout(ctx, "", "", ""), "settle": s.Settle(ctx, store.Settlement{}),
	} {
		wantErr(t, name, err, context.Canceled)
	}
}
