package billing

import (
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

func TestSettle(t *testing.T) {
	now := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)
	const day = 24 * time.Hour
	paidAt, renews := now.Add(-day), now.Add(20*day)
	product := Product{Key: "premium", Period: Period{Months: 1}, Grants: []Item{{Key: NationPick}, {Key: Cosmetic, Item: "flag"}}}
	const single, recurring = "", "P-1"

	for _, c := range []struct {
		name   string
		plan   string
		was    string
		age    time.Duration
		state  State // Checkout, Plan and Amount are filled in as sold
		change func(*State)
		double bool // Marked as a duplicate.

		status       string
		next         time.Duration // 0 means never
		subscription string
		until        time.Time
		purchase     string
		grace        time.Duration
		revoke       bool
		problem      bool
	}{
		{name: "waiting", state: State{Status: Waiting}, status: "open", next: 10 * time.Minute},
		{name: "waiting for hours", age: 4 * time.Hour, state: State{Status: Waiting}, status: "open", next: time.Hour},
		{name: "waiting for a day", age: day, state: State{Status: Waiting}, status: "open", next: 2 * time.Hour},
		{name: "waiting too long", age: 3 * day, state: State{Status: Waiting}, status: "expired"},
		{name: "approved", state: State{Status: Approved}, status: "open", next: 10 * time.Minute},
		{name: "pending for weeks", age: 30 * day, state: State{Status: Pending}, status: "pending", next: 2 * time.Hour},
		{name: "failed", state: State{Status: Failed}, status: "failed"},
		{name: "expired", state: State{Status: Expired}, status: "expired"},
		{name: "cancelled before paying", plan: recurring, state: State{Status: Canceled}, status: "expired"},

		{name: "duplicate, waiting", double: true, state: State{Status: Waiting}, status: "expired"},
		{name: "duplicate, approved", double: true, state: State{Status: Approved}, status: "expired"},
		{name: "duplicate, pending", double: true, state: State{Status: Pending}, status: "pending", next: 10 * time.Minute},
		{name: "duplicate, paid", double: true, state: State{Status: Paid, PaidAt: paidAt}, status: "paid", next: day, purchase: "paid"},
		{name: "duplicate, refunded", double: true, was: "paid", state: State{Status: Paid, Reversal: Refunded, PaidAt: paidAt}, status: "paid", next: day, purchase: "refunded", revoke: true},
		{name: "duplicate, cancelled", double: true, plan: recurring, was: "paid", state: State{Status: Canceled, PaidAt: paidAt}, status: "paid", next: day, subscription: "canceled", until: paidAt.AddDate(0, 1, 0)},
		{name: "duplicate, cancelled and refunded", double: true, plan: recurring, was: "paid", state: State{Status: Canceled, Reversal: Refunded, PaidAt: paidAt}, status: "paid", next: day, subscription: "canceled", until: paidAt.AddDate(0, 1, 0), revoke: true},
		{name: "duplicate, cancelled before paying", double: true, plan: recurring, state: State{Status: Canceled}, status: "expired"},

		{name: "bought", state: State{Status: Paid, PaidAt: paidAt}, status: "paid", next: day, purchase: "paid"},
		{name: "confirmed after it expired", was: "expired", state: State{Status: Paid, PaidAt: paidAt}, status: "paid", next: day, purchase: "paid"},
		{name: "refunded", was: "paid", state: State{Status: Paid, Reversal: Refunded, PaidAt: paidAt}, status: "paid", next: day, purchase: "refunded", revoke: true},
		{name: "disputed", was: "paid", state: State{Status: Paid, Reversal: Disputed, PaidAt: paidAt}, status: "paid", next: day, purchase: "disputed", revoke: true},
		{name: "too old to dispute", was: "paid", state: State{Status: Paid, PaidAt: now.Add(-182 * day)}, status: "paid", purchase: "paid"},
		{name: "no longer final", was: "paid", state: State{Status: Pending}, status: "paid", next: day, purchase: "disputed", revoke: true},
		{name: "failed after all", was: "paid", state: State{Status: Failed}, status: "paid", next: day, purchase: "disputed", revoke: true},

		{name: "subscribed", plan: recurring, state: State{Status: Paid, PaidAt: paidAt, RenewsAt: renews}, status: "paid", next: day, subscription: "active", until: renews},
		{name: "subscribed, renewal unknown", plan: recurring, state: State{Status: Paid, PaidAt: paidAt}, status: "paid", next: day, subscription: "active", until: paidAt.AddDate(0, 1, 0)},
		{name: "renews soon", plan: recurring, was: "paid", state: State{Status: Paid, PaidAt: paidAt, RenewsAt: now.Add(time.Hour)}, status: "paid", next: 2 * time.Hour, subscription: "active", until: now.Add(time.Hour)},
		{name: "yearly", plan: recurring, was: "paid", state: State{Status: Paid, PaidAt: now.Add(-300 * day), RenewsAt: now.Add(65 * day)}, status: "paid", next: day, subscription: "active", until: now.Add(65 * day)},
		{name: "renewal failed", plan: recurring, was: "paid", state: State{Status: PastDue, PaidAt: paidAt, RenewsAt: renews}, status: "paid", next: day, subscription: "past_due", until: paidAt.AddDate(0, 1, 0), grace: 7 * day},
		{name: "cancelled", plan: recurring, was: "paid", state: State{Status: Canceled, PaidAt: paidAt}, status: "paid", next: day, subscription: "canceled", until: paidAt.AddDate(0, 1, 0)},
		{name: "cancelled long ago", plan: recurring, was: "paid", state: State{Status: Canceled, PaidAt: now.Add(-182 * day)}, status: "paid", subscription: "canceled", until: now.Add(-182*day).AddDate(0, 1, 0)},
		{name: "renewal refunded", plan: recurring, was: "paid", state: State{Status: Paid, Reversal: Refunded, PaidAt: paidAt, RenewsAt: renews}, status: "paid", next: day, subscription: "active", until: renews, revoke: true},
		{name: "renewal pending", plan: recurring, was: "paid", state: State{Status: Pending}, status: "paid", next: day},

		{name: "another plan, refunded", plan: recurring, was: "paid", state: State{Status: PastDue, Reversal: Refunded, PaidAt: paidAt}, change: func(s *State) { s.Plan = "cheap" }, status: "paid", next: day, subscription: "past_due", until: paidAt.AddDate(0, 1, 0), grace: 7 * day, revoke: true, problem: true},
		{name: "cheaper, refunded", was: "paid", state: State{Status: Paid, Reversal: Refunded, PaidAt: paidAt}, change: func(s *State) { s.Amount.Minor-- }, status: "paid", next: day, purchase: "refunded", revoke: true, problem: true},
		{name: "another checkout, refunded", was: "paid", state: State{Status: Paid, Reversal: Refunded, PaidAt: paidAt}, change: func(s *State) { s.Checkout = "other" }, status: "paid", next: day, problem: true},
		{name: "never fitted, refunded", state: State{Status: Paid, Reversal: Refunded, PaidAt: paidAt}, change: func(s *State) { s.Amount.Minor-- }, status: "underpaid", next: day, problem: true},

		{name: "too little", state: State{Status: Paid, PaidAt: paidAt}, change: func(s *State) { s.Amount.Minor-- }, status: "underpaid", next: day, problem: true},
		{name: "with arrears", state: State{Status: Paid, PaidAt: paidAt}, change: func(s *State) { s.Amount.Minor *= 2 }, status: "paid", next: day, purchase: "paid"},
		{name: "another currency", state: State{Status: Paid, PaidAt: paidAt}, change: func(s *State) { s.Amount.Currency = "JPY" }, status: "mismatch", next: day, problem: true},
		{name: "another checkout", state: State{Status: Paid, PaidAt: paidAt}, change: func(s *State) { s.Checkout = "other" }, status: "mismatch", next: day, problem: true},
		{name: "another plan", plan: recurring, state: State{Status: Paid, PaidAt: paidAt}, change: func(s *State) { s.Plan = "cheap" }, status: "mismatch", next: day, problem: true},
		{name: "seen by the adapter", state: State{Status: Paid, PaidAt: paidAt, Problem: "x"}, status: "mismatch", next: day, problem: true},
		{name: "cheaper later", plan: recurring, was: "paid", state: State{Status: Paid, PaidAt: paidAt}, change: func(s *State) { s.Amount.Minor-- }, status: "paid", next: day, problem: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			sold := store.Checkout{ID: "c", Plan: c.plan, AmountMinor: 599, Currency: "USD", Status: c.was, Duplicate: c.double, CreatedAt: now.Add(-c.age)}
			st := c.state
			st.Checkout, st.Plan, st.Amount, st.Raw = "c", c.plan, Money{Minor: 599, Currency: "USD"}, "RAW"
			if c.change != nil {
				c.change(&st)
			}
			got, problem := settle(product, sold, st, now)
			next := time.Duration(0)
			if !got.NextCheck.IsZero() {
				next = got.NextCheck.Sub(now)
			}
			if got.Status != c.status || next != c.next || got.Revoke != c.revoke || (problem != "") != c.problem || got.ProviderStatus != "RAW" {
				t.Errorf("settle() = %+v (next check in %v), problem %q", got, next, problem)
			}
			if (got.Subscription != nil) != (c.subscription != "") || got.Subscription != nil &&
				(got.Subscription.Status != c.subscription || !got.Subscription.PeriodEnd.Equal(c.until)) {
				t.Errorf("subscription = %+v, want %s until %v", got.Subscription, c.subscription, c.until)
			}
			if (got.Purchase != nil) != (c.purchase != "") || got.Purchase != nil &&
				(got.Purchase.Status != c.purchase || got.Purchase.Months != 1) {
				t.Errorf("purchase = %+v, want %s", got.Purchase, c.purchase)
			}
			wantGrants := 0
			if c.subscription != "" || c.purchase != "" {
				wantGrants = 2
			}
			if len(got.Grants) != wantGrants || wantGrants > 0 && got.Grants[1] != (store.Grant{Key: "cosmetic", Item: "flag", Grace: c.grace}) {
				t.Errorf("grants = %v, want %d", got.Grants, wantGrants)
			}
		})
	}
}
