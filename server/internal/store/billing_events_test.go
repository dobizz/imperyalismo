package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

func TestRepeatedBillingEventsAreStoredOnce(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	now := time.Now()
	event := store.BillingEvent{Provider: "one", ID: "WH-1", Payload: []byte(`{"ref": "first"}`)}
	save := func(e store.BillingEvent) bool {
		t.Helper()
		processed, err := s.SaveBillingEvent(t.Context(), e, now)
		if err != nil {
			t.Error(err)
		}
		return processed
	}

	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if save(event) {
				t.Error("an unprocessed event is reported as processed")
			}
		})
	}
	wait.Done(t, time.Minute, "the event to be stored", wg.Wait)
	if n := count(t, pool, "billing_events"); n != 1 {
		t.Fatalf("%d events stored, want 1", n)
	}
	changed := event
	changed.Payload = []byte(`{"ref": "second"}`)
	save(changed)
	if n := count(t, pool, `billing_events WHERE payload->>'ref' = 'first'`); n != 1 {
		t.Error("a copy replaced the first payload")
	}
	save(store.BillingEvent{Provider: "two", ID: "WH-1", Payload: []byte("{}")})
	if n := count(t, pool, "billing_events"); n != 2 {
		t.Errorf("%d events stored, want the same ID kept for each provider", n)
	}

	if err := s.FinishBillingEvent(t.Context(), "one", "WH-1", now); err != nil {
		t.Fatal(err)
	}
	if !save(event) {
		t.Error("a processed event is reported as new")
	}
}

func TestClaimBillingEvents(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))
	now := time.Now()
	for i := range 20 {
		if _, err := s.SaveBillingEvent(t.Context(), store.BillingEvent{Provider: "one", ID: fmt.Sprint(i), Payload: []byte("{}")}, now); err != nil {
			t.Fatal(err)
		}
	}
	for provider, due := range map[string]time.Time{"one": now.Add(time.Minute), "unknown": now} {
		if _, err := s.SaveBillingEvent(t.Context(), store.BillingEvent{Provider: provider, ID: "x", Payload: []byte("{}")}, due); err != nil {
			t.Fatal(err)
		}
	}
	claim := func(at time.Time, limit int) []store.BillingEvent {
		events, err := s.ClaimBillingEvents(t.Context(), []string{"one"}, at, now.Add(time.Hour), limit)
		if err != nil {
			t.Error(err)
		}
		return events
	}

	var claimed atomic.Int64
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { claimed.Add(int64(len(claim(now, 5)))) })
	}
	wait.Done(t, time.Minute, "the claims", wg.Wait)
	claimed.Add(int64(len(claim(now, 100))))
	if claimed.Load() != 20 {
		t.Errorf("claimed %d events, want each of the 20 due ones once", claimed.Load())
	}
	if err := s.FinishBillingEvent(t.Context(), "one", "0", now); err != nil {
		t.Fatal(err)
	}
	if again := claim(now.Add(time.Hour), 100); len(again) != 20 || string(again[0].Payload) != "{}" {
		t.Errorf("claimed %d events later, want the 19 unfinished ones and the new one", len(again))
	}
}

// TestBillingConstraints proves that the database itself refuses impossible sales.
func TestBillingConstraints(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	alice := signIn(t, store.New(pool), "alice").ID
	checkout := func(ref, amount, currency, status string) string {
		return fmt.Sprintf(`INSERT INTO checkouts (user_id, provider, provider_ref, product_key, amount_minor, currency, status)
			VALUES ('%s', 'one', %s, 'premium', %s, '%s', '%s')`, alice, ref, amount, currency, status)
	}
	var id string
	if err := pool.QueryRow(t.Context(), checkout("'A'", "500", "USD", "paid")+" RETURNING id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	subscription := func(checkout, ref, status string) string {
		return fmt.Sprintf(`INSERT INTO subscriptions (checkout_id, user_id, provider, provider_ref, plan_key, status, current_period_end)
			VALUES (%s, '%s', 'one', '%s', 'premium', '%s', now())`, checkout, alice, ref, status)
	}
	purchase := func(ref, status, ends string) string {
		return fmt.Sprintf(`INSERT INTO purchases (checkout_id, user_id, provider, provider_ref, product_key, amount_minor, currency, status, starts_at, ends_at)
			VALUES ('%s', '%s', 'one', '%s', 'premium', 500, 'USD', '%s', now(), %s)`, id, alice, ref, status, ends)
	}

	const unique, check, foreign, null = "23505", "23514", "23503", "23502"
	for _, c := range []struct{ name, sql, code string }{
		{"second current checkout of a product", checkout("NULL", "500", "USD", "open"), unique},
		{"the first is replaced", "UPDATE checkouts SET replaced_at = now()", ""},
		{"not yet known to the provider", checkout("NULL", "500", "USD", "open"), ""},
		{"that one is replaced, too", "UPDATE checkouts SET replaced_at = now()", ""},
		{"another not yet known", checkout("NULL", "500", "USD", "open"), ""},
		{"and replaced", "UPDATE checkouts SET replaced_at = now()", ""},
		{"same payment twice", checkout("'A'", "500", "USD", "open"), unique},
		{"free of charge", checkout("'B'", "0", "USD", "open"), check},
		{"currency in small letters", checkout("'B'", "500", "usd", "open"), check},
		{"unknown state", checkout("'B'", "500", "USD", "maybe"), check},
		{"event without an ID", `INSERT INTO billing_events (provider, event_id, payload) VALUES ('one', '', '{}')`, check},
		{"subscription without a checkout", subscription("NULL", "A", "active"), null},
		{"subscription of an unknown checkout", subscription("uuidv7()", "A", "active"), foreign},
		{"unknown subscription state", subscription("'"+id+"'", "A", "paused"), check},
		{"subscription", subscription("'"+id+"'", "A", "active"), ""},
		{"second subscription of a checkout", subscription("'"+id+"'", "B", "active"), unique},
		{"pending purchase", purchase("A", "pending", "NULL"), check},
		{"period that ends before it starts", purchase("A", "paid", "now() - interval '1 day'"), check},
		{"purchase", purchase("A", "paid", "NULL"), ""},
		{"second purchase of a checkout", purchase("B", "paid", "NULL"), unique},
	} {
		_, err := pool.Exec(t.Context(), c.sql)
		var answer *pgconn.PgError
		code := ""
		if errors.As(err, &answer) {
			code = answer.Code
		}
		if (err == nil) != (c.code == "") || code != c.code {
			t.Errorf("%s: error = %v, want code %q", c.name, err, c.code)
		}
	}

	if _, err := pool.Exec(t.Context(), "DELETE FROM users"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"checkouts WHERE id = '" + id + "'", "subscriptions", "purchases"} {
		if n := count(t, pool, table); n != 1 {
			t.Errorf("%d rows in %s after deleting the account, want 1", n, table)
		}
	}
}

func TestBillingEventQueriesReportDatabaseErrors(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	now := time.Now()
	_, saveErr := s.SaveBillingEvent(ctx, store.BillingEvent{}, now)
	_, claimErr := s.ClaimBillingEvents(ctx, nil, now, now, 1)
	for name, err := range map[string]error{
		"save": saveErr, "claim": claimErr, "finish": s.FinishBillingEvent(ctx, "", "", now),
	} {
		wantErr(t, name, err, context.Canceled)
	}
}
