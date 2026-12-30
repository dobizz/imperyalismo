package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

func newCheckout(t *testing.T, s *store.Store, user store.UserID, ref string, now time.Time) store.Checkout {
	t.Helper()
	c, err := s.CreateCheckout(t.Context(), store.Checkout{User: user, Provider: "one", Product: "pass", AmountMinor: 500, Currency: "USD"}, now, now)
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
	wg.Wait()
	var last time.Time
	if err := pool.QueryRow(t.Context(), "SELECT max(ends_at) FROM entitlements").Scan(&last); err != nil {
		t.Fatal(err)
	}
	if want := now.AddDate(0, 0, 120); !last.Equal(want) {
		t.Errorf("four periods end at %v, want %v", last, want)
	}
}

func TestCheckoutQueriesReportDatabaseErrors(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	now := time.Now()
	_, createErr := s.CreateCheckout(ctx, store.Checkout{}, now, now)
	_, getErr := s.Checkout(ctx, "")
	_, reuseErr := s.ReusableCheckout(ctx, store.Checkout{}, now)
	_, salesErr := s.SalesTo(ctx, "", now)
	_, rightsErr := s.EntitlementsOf(ctx, "")
	_, claimErr := s.ClaimCheckouts(ctx, nil, now, now, 1)
	for name, err := range map[string]error{
		"create": createErr, "get": getErr, "reuse": reuseErr, "sales": salesErr, "rights": rightsErr, "claim": claimErr,
		"attach": s.AttachCheckout(ctx, "", "", ""), "settle": s.Settle(ctx, store.Settlement{}),
	} {
		wantErr(t, name, err, context.Canceled)
	}
}
