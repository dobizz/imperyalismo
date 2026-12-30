package billing

import (
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// payWithin is how long we keep asking whether a player paid after all. A later notification
	// still counts.
	payWithin = 72 * time.Hour
	// watchFor is how long to look for a refund or dispute. 180 days to dispute is common.
	watchFor = 181 * 24 * time.Hour
	// grace is how long a subscription goes on after the paid period if the renewal failed.
	grace = 7 * 24 * time.Hour
)

// settle decides what the state of a payment means for the player. It is the only place that maps
// sales to entitlements, and it depends on nothing but its arguments. The rules are in
// docs/design/monetization.md.
func settle(p Product, c store.Checkout, st State, now time.Time) (result store.Settlement, problem string) {
	result = store.Settlement{Checkout: c, Status: c.Status, ProviderStatus: st.Raw, ReadAt: now}
	was := c.Status == store.CheckoutPaid
	age := now.Sub(c.CreatedAt)

	switch st.Status {
	case Waiting, Approved:
		result.Status = store.CheckoutOpen
		if age >= payWithin || c.Duplicate { // Nobody will take the money for a duplicate.
			result.Status = store.CheckoutExpired
		} else {
			result.NextCheck = now.Add(patience(age))
		}
	case Pending:
		result.Status, result.NextCheck = store.CheckoutPending, now.Add(patience(age))
	case Failed:
		result.Status = store.CheckoutFailed
	case Paid, PastDue, Canceled:
		if st.PaidAt.IsZero() { // Canceled before the first payment.
			result.Status = store.CheckoutExpired
			break
		}
		result.Status, problem = compare(c, st)
		result.NextCheck = nextWatch(st, now)
	default:
		result.Status = store.CheckoutExpired
	}

	if result.Status != store.CheckoutPaid {
		if !was {
			return result, problem
		}
		// It was final and is not any more, for example because the payment was reversed.
		result.Status = store.CheckoutPaid
		result.NextCheck = now.Add(24 * time.Hour)
		switch {
		case problem != "" && st.Reversal != NotReversed && st.Checkout == c.ID:
			// The newest payment is not what we sold, but it went back, and nothing else pays for now.
		case c.Plan != "" || problem != "":
			// The time already paid for stays. It ends by itself.
			return result, problem
		default:
			st.Reversal = Disputed
		}
	}

	for _, g := range p.Grants {
		grant := store.Grant{Key: string(g.Key), Item: g.Item}
		// Agent access stops with the paid period, whatever the reason.
		if c.Plan != "" && st.Status == PastDue && g.Key != MCPAccess {
			grant.Grace = grace
		}
		result.Grants = append(result.Grants, grant)
	}
	result.Revoke = st.Reversal != NotReversed
	if c.Plan != "" {
		result.Subscription = &store.Subscription{Status: subscriptionStatus[st.Status], PeriodEnd: paidUntil(p, st)}
	} else {
		result.Purchase = &store.Purchase{Status: purchaseStatus[st.Reversal], Months: p.Period.Months, Days: p.Period.Days}
	}
	return result, problem
}

// mustCancel says whether a subscription would go on charging someone who deleted their account, or who has another one that
// gives the same.
func mustCancel(c store.Checkout, st State) bool {
	return (c.User == "" || c.Duplicate) && c.Plan != "" && st.Checkout == c.ID && chargesAgain(st)
}

func chargesAgain(st State) bool {
	return st.Status == Paid || st.Status == Pending || st.Status == PastDue
}

var (
	subscriptionStatus = map[Status]string{Paid: "active", PastDue: "past_due", Canceled: "canceled"}
	purchaseStatus     = map[Reversal]string{NotReversed: "paid", Refunded: "refunded", Disputed: "disputed"}
)

// compare checks a final payment against the sale.
func compare(c store.Checkout, st State) (status, problem string) {
	switch {
	case st.Problem != "":
		problem = st.Problem
	case st.Checkout != c.ID:
		problem = "it belongs to another checkout"
	case st.Plan != c.Plan:
		problem = "it is for another plan"
	case st.Amount.Currency != c.Currency:
		problem = "it is in another currency"
	case st.Amount.Minor < c.AmountMinor:
		return store.CheckoutUnderpaid, "it is less than the price"
	default:
		// More than the price is fine: a renewal can include one that was missed.
		return store.CheckoutPaid, ""
	}
	return store.CheckoutMismatch, problem
}

// paidUntil returns when the paid period of a subscription ends. The date of the next renewal is
// exact, but means nothing once a renewal failed or none will follow.
func paidUntil(p Product, st State) time.Time {
	if st.Status == Paid && !st.RenewsAt.IsZero() {
		return st.RenewsAt
	}
	return st.PaidAt.AddDate(0, p.Period.Months, p.Period.Days)
}

// patience returns how long to wait before asking again about a payment that is not final. It grows
// with the age, so abandoned checkouts cost little. It stays below the 3 hours after which an
// approved payment that nobody takes can lapse.
func patience(age time.Duration) time.Duration {
	return min(max(age/4, 10*time.Minute), 2*time.Hour)
}

// nextWatch returns when to look at a final payment again, for lost news of a renewal, refund or
// dispute.
func nextWatch(st State, now time.Time) time.Time {
	if st.Status != Paid || st.RenewsAt.IsZero() {
		if now.After(st.PaidAt.Add(watchFor)) {
			return time.Time{}
		}
	}
	next := now.Add(24 * time.Hour)
	if soon := st.RenewsAt.Add(time.Hour); soon.After(now) && soon.Before(next) {
		next = soon
	}
	return next
}
