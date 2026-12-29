package billing_test

import (
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// TestSituations has the rows of the table under "How it works" in docs/design/monetization.md that are about payments:
// what premium and the agent add-on, each paid by the month from 1 January, give at the edge of each deadline. All times
// are UTC. What the rows mean for a match is in the package lobby.
//
// Every piece of news arrives twice, and once more with an ID of its own, as copies and late older events do.
func TestSituations(t *testing.T) {
	t.Parallel()
	at := func(month time.Month, day, hour int) time.Time {
		return time.Date(2027, month, day, hour, 0, 0, 0, time.UTC)
	}
	const instant = time.Microsecond // The database knows no shorter time.
	start, end := at(1, 1, 0), at(2, 1, 0)
	graceEnd := at(2, 8, 0)

	state := func(status billing.Status, reversal billing.Reversal, paid time.Time) *billing.State {
		s := &billing.State{Status: status, Reversal: reversal, PaidAt: paid}
		if status == billing.Paid {
			s.RenewsAt = paid.AddDate(0, 1, 0)
		}
		return s
	}
	paid := func(on time.Time) *billing.State { return state(billing.Paid, billing.NotReversed, on) }
	canceled := state(billing.Canceled, billing.NotReversed, start)
	failed := state(billing.PastDue, billing.NotReversed, start)
	misfit := state(billing.Paid, billing.Refunded, start)
	misfit.Problem = "its terms differ from the plan"

	type step struct {
		at             time.Time
		news           *billing.State // What the provider says from now on, or nil if nothing changes.
		premium, agent bool
	}
	for _, c := range []struct {
		row, name string
		steps     []step
	}{
		{"subscription ends mid-match", "cancelled", []step{
			{at(1, 10, 0), canceled, true, true},
			{end.Add(-instant), nil, true, true},
			{end, nil, false, false},
			{end.Add(instant), nil, false, false},
		}},
		{"subscription ends mid-match", "cancelled, and the news comes after the end", []step{
			{at(2, 3, 0), canceled, false, false},
		}},
		{"subscription ends mid-match", "cancelled and then renewed", []step{
			{at(1, 10, 0), canceled, true, true},
			{at(2, 3, 0), nil, false, false},
			{at(2, 4, 0), paid(at(2, 4, 0)), true, true},
			{at(3, 4, 0).Add(-instant), nil, true, true},
			{at(3, 4, 0), nil, false, false},
		}},

		{"payment fails", "never paid", []step{
			{end, failed, true, false},
			{graceEnd.Add(-instant), nil, true, false},
			{graceEnd, nil, false, false},
			{graceEnd.Add(instant), nil, false, false},
		}},
		{"payment fails", "before the paid period is over", []step{
			{at(1, 31, 0), failed, true, true},
			{end.Add(-instant), nil, true, true},
			{end, nil, true, false},
			{graceEnd, nil, false, false},
		}},
		{"payment fails", "the news comes late, but does not move the deadline", []step{
			{end, nil, false, false},
			{at(2, 5, 0), failed, true, false},
			{graceEnd.Add(-instant), nil, true, false},
			{graceEnd, nil, false, false},
		}},
		{"payment fails", "the news comes after the grace", []step{{at(2, 9, 0), failed, false, false}}},
		{"payment fails", "paid during the grace", []step{
			{end, failed, true, false},
			{at(2, 5, 0), paid(at(2, 5, 0)), true, true},
			{at(3, 5, 0).Add(-instant), nil, true, true},
			{at(3, 5, 0), nil, false, false},
		}},
		{"payment fails", "paid after the grace", []step{
			{end, failed, true, false},
			{at(2, 20, 0), nil, false, false},
			{at(2, 20, 1), paid(at(2, 20, 1)), true, true},
		}},
		{"payment fails", "cancelled during the grace", []step{
			{end, failed, true, false},
			{at(2, 3, 0), canceled, false, false},
		}},

		{"refund or dispute", "refunded", []step{
			{at(1, 10, 0), state(billing.Paid, billing.Refunded, start), false, false},
			{at(1, 31, 0), nil, false, false},
		}},
		{"refund or dispute", "refunded and cancelled", []step{
			{at(1, 10, 0), state(billing.Canceled, billing.Refunded, start), false, false},
		}},
		{"refund or dispute", "refunded during the grace", []step{
			{end, failed, true, false},
			{at(2, 3, 0), state(billing.PastDue, billing.Refunded, start), false, false},
		}},
		{"refund or dispute", "refunded, and the renewal fails", []step{
			{at(1, 10, 0), state(billing.Paid, billing.Refunded, start), false, false},
			{end, state(billing.PastDue, billing.Refunded, start), false, false},
		}},
		{"refund or dispute", "refunded after the end", []step{
			{at(1, 10, 0), canceled, true, true},
			{at(2, 5, 0), state(billing.Canceled, billing.Refunded, start), false, false},
		}},
		{"refund or dispute", "refunded, and the payment no longer fits the sale", []step{
			{at(1, 10, 0), misfit, false, false},
		}},
		{"refund or dispute", "refunded and then renewed", []step{
			{at(1, 10, 0), state(billing.Paid, billing.Refunded, start), false, false},
			{end, paid(end), true, true},
		}},
		{"refund or dispute", "disputed and won", []step{
			{at(1, 10, 0), state(billing.Paid, billing.Disputed, start), false, false},
			{at(1, 20, 0), paid(start), true, true},
			{end, nil, false, false},
		}},
		{"refund or dispute", "disputed, and won after the end", []step{
			{at(1, 10, 0), state(billing.Canceled, billing.Disputed, start), false, false},
			{at(2, 5, 0), canceled, false, false},
		}},
	} {
		t.Run(c.row+"/"+c.name, func(t *testing.T) {
			t.Parallel()
			s := newShop(t)
			orders := map[string]billing.Order{}
			for _, product := range []string{"premium", "agent"} {
				s.buy(product, *paid(start))
				s.mustNotify()
				orders[product] = s.stub.order
			}
			for _, step := range c.steps {
				s.clock = step.at
				for product, order := range orders {
					if step.news == nil {
						continue
					}
					s.report(order, *step.news)
					s.mustNotify()
					s.mustNotify()
					s.stub.event.ID = "late-" + product + step.at.String()
					s.mustNotify()
				}
				when := step.at.Format(time.RFC3339Nano)
				s.has(billing.NationPick, step.premium, when)
				s.has(billing.InfiniteMatch, step.premium, when)
				s.has(billing.MCPAccess, step.agent, when)
			}
		})
	}
}

// Nobody tells us that a renewal failed. The regular check finds out, and the grace is the same.
func TestGraceWithoutNews(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	end := s.clock.AddDate(0, 1, 0)
	s.buy("premium", billing.State{Status: billing.Paid, PaidAt: s.clock, RenewsAt: end})
	order, paidAt := s.stub.order, s.clock
	s.mustNotify()
	s.report(order, billing.State{Status: billing.PastDue, PaidAt: paidAt})
	s.clock = end.Add(time.Hour)
	if report, err := s.Reconcile(t.Context(), 10); err != nil || report != (billing.Report{Checkouts: 1}) {
		t.Errorf("Reconcile() = %+v, %v", report, err)
	}
	s.has(billing.NationPick, true, "in the grace")
	if got := s.query("SELECT status || ' ' || (current_period_end = '2027-02-01T00:00:00Z') FROM subscriptions"); got != "past_due true" {
		t.Errorf("subscription is %s, want the end of what was paid for", got)
	}
	s.clock = end.AddDate(0, 0, 7)
	s.has(billing.NationPick, false, "after the grace")
}

// A refund takes back what this sale gave and nothing else: neither does another sale fill the gap, nor does it end.
func TestRefundTakesBackOneSale(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	start := s.clock
	paid := billing.State{Status: billing.Paid, PaidAt: start}
	refunded := paid
	refunded.Reversal = billing.Refunded
	var orders []billing.Order
	for range 2 { // Days 1 to 30, and 31 to 60.
		s.buy("pass", paid)
		s.mustNotify()
		orders = append(orders, s.stub.order)
	}
	refund := func(o billing.Order) {
		s.report(o, refunded)
		s.mustNotify()
	}
	s.clock = start.Add(time.Hour)
	refund(orders[0])
	s.has(billing.InfiniteMatch, false, "the first pass is refunded")
	s.clock = start.AddDate(0, 0, 30)
	s.has(billing.InfiniteMatch, true, "in the time of the second pass")
	refund(orders[1])
	s.has(billing.InfiniteMatch, false, "both passes are refunded")
	if err := billing.NewEntitlements(s.store).Grant(t.Context(), s.user, billing.InfiniteMatch, "support", s.clock, 0); err != nil {
		t.Fatal(err)
	}
	refund(orders[0])
	s.has(billing.InfiniteMatch, true, "given by hand, which no refund takes back")
}

// The rule of docs/design/anti-cheat.md: a sanction does not touch payments and entitlements.
func TestSanctionsLeaveEntitlementsAlone(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	state := billing.State{Status: billing.Paid, PaidAt: s.clock}
	s.buy("premium", state)
	s.mustNotify()
	order := s.stub.order
	if _, err := s.pool.Exec(t.Context(), `INSERT INTO sanctions (user_id, kind, reason, starts_at) VALUES ($1, 'ban', 'test', '2020-01-01')`, s.user); err != nil {
		t.Fatal(err)
	}
	if user, err := s.store.User(t.Context(), s.user); err != nil || user.Status == store.StatusActive {
		t.Fatalf("the account is %s, %v", user.Status, err)
	}
	s.has(billing.NationPick, true, "banned")
	s.clock = s.clock.AddDate(0, 1, 0)
	s.report(order, billing.State{Status: billing.Paid, PaidAt: s.clock})
	s.mustNotify()
	s.has(billing.NationPick, true, "renewed while banned")
}
