package paypal

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
)

// Read implements billing.Provider.
func (p *PayPal) Read(ctx context.Context, ref billing.Ref) (billing.State, error) {
	read := p.readOrder
	if ref.Recurring {
		read = p.readSubscription
	}
	return read(ctx, url.PathEscape(ref.ID))
}

// get reads a payment, and tells one that does not exist from one that cannot be read.
func (p *PayPal) get(ctx context.Context, path string, out any) error {
	err := p.call(ctx, http.MethodGet, path, "", nil, out)
	var refused *apiError
	if errors.As(err, &refused) && refused.status == http.StatusNotFound {
		return fmt.Errorf("%w: %w", billing.ErrUnknownPayment, err)
	}
	return err
}

type paypalOrder struct {
	Status        string `json:"status"`
	Intent        string `json:"intent"`
	PurchaseUnits []struct {
		CustomID string `json:"custom_id"`
		Amount   money  `json:"amount"`
		Payee    struct {
			MerchantID string `json:"merchant_id"`
		} `json:"payee"`
		Payments struct {
			Captures []capture `json:"captures"`
		} `json:"payments"`
	} `json:"purchase_units"`
}

type capture struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	StatusDetails struct {
		Reason string `json:"reason"`
	} `json:"status_details"`
	Amount     money     `json:"amount"`
	CreateTime time.Time `json:"create_time"`
}

func (p *PayPal) readOrder(ctx context.Context, id string) (billing.State, error) {
	var o paypalOrder
	if err := p.get(ctx, "/v2/checkout/orders/"+id, &o); err != nil {
		return billing.State{}, err
	}
	if len(o.PurchaseUnits) != 1 {
		return billing.State{Status: billing.Waiting, Raw: o.Status, Problem: "the order has not exactly one part"}, nil
	}
	unit := o.PurchaseUnits[0]
	s := billing.State{Raw: o.Status, Checkout: unit.CustomID}
	// Our server creates orders correctly, but a browser can create them too, with our client ID.
	switch {
	case unit.Payee.MerchantID != p.cfg.MerchantID:
		s.Problem = "it pays another account"
	case o.Intent != "CAPTURE":
		s.Problem = "it does not take the money at once"
	}
	amount := unit.Amount
	if len(unit.Payments.Captures) == 0 {
		switch o.Status {
		case "CREATED", "SAVED", "PAYER_ACTION_REQUIRED":
			s.Status = billing.Waiting
		case "APPROVED":
			s.Status = billing.Approved
		case "VOIDED":
			s.Status = billing.Expired
		case "COMPLETED": // The payment itself is not listed yet.
			s.Status = billing.Pending
		default:
			return billing.State{}, fmt.Errorf("unexpected order status %q from PayPal", o.Status)
		}
	} else {
		c := decisive(unit.Payments.Captures)
		amount = c.Amount
		s.Raw, s.PaidAt = c.Status, c.CreateTime
		var err error
		if s.Status, s.Reversal, err = paymentStatus(c.Status, c.StatusDetails.Reason); err != nil {
			return billing.State{}, err
		}
		if err := p.addDispute(ctx, &s, c.ID); err != nil {
			return billing.State{}, err
		}
	}
	var err error
	if s.Amount, err = amount.parse(); err != nil {
		return billing.State{}, err
	}
	return s, nil
}

// decisive returns the newest capture that was not refused, or else the newest.
func decisive(captures []capture) capture {
	best := captures[0]
	refused := func(c capture) bool { return c.Status == "DECLINED" || c.Status == "FAILED" }
	for _, c := range captures[1:] {
		if refused(best) || !refused(c) {
			best = c
		}
	}
	return best
}

// paymentStatus translates the status of a capture or of a payment of a subscription.
func paymentStatus(status, reason string) (billing.Status, billing.Reversal, error) {
	switch status {
	case "COMPLETED", "PARTIALLY_REFUNDED": // Support can give a part back without ending the sale.
		return billing.Paid, billing.NotReversed, nil
	case "REFUNDED":
		return billing.Paid, billing.Refunded, nil
	case "PENDING":
		switch reason {
		case "BUYER_COMPLAINT", "CHARGEBACK":
			return billing.Paid, billing.Disputed, nil
		case "REFUNDED":
			return billing.Paid, billing.Refunded, nil
		}
		return billing.Pending, billing.NotReversed, nil
	case "DECLINED", "FAILED":
		return billing.Failed, billing.NotReversed, nil
	}
	return "", "", fmt.Errorf("unexpected payment status %q from PayPal", status)
}

type subscription struct {
	Status         string `json:"status"`
	PlanID         string `json:"plan_id"`
	PlanOverridden bool   `json:"plan_overridden"`
	Quantity       string `json:"quantity"`
	CustomID       string `json:"custom_id"`
	BillingInfo    struct {
		LastPayment struct {
			Amount money     `json:"amount"`
			Time   time.Time `json:"time"`
		} `json:"last_payment"`
		NextBillingTime     time.Time `json:"next_billing_time"`
		FailedPaymentsCount int       `json:"failed_payments_count"`
	} `json:"billing_info"`
}

func (p *PayPal) readSubscription(ctx context.Context, id string) (billing.State, error) {
	var sub subscription
	if err := p.get(ctx, "/v1/billing/subscriptions/"+id, &sub); err != nil {
		return billing.State{}, err
	}
	s := billing.State{Raw: sub.Status, Checkout: sub.CustomID, Plan: sub.PlanID}
	// A browser can create a subscription with our client ID and terms of its own.
	if sub.PlanOverridden || sub.Quantity != "" && sub.Quantity != "1" {
		s.Problem = "its terms differ from the plan"
	}
	last := sub.BillingInfo.LastPayment
	paid := !last.Time.IsZero()
	switch sub.Status {
	case "APPROVAL_PENDING", "APPROVED":
		s.Status = billing.Waiting
		return s, nil
	case "ACTIVE":
		s.Status = billing.Paid
		if sub.BillingInfo.FailedPaymentsCount > 0 {
			s.Status = billing.PastDue
		}
		if !paid { // PayPal has not charged yet. We sell no free trials.
			s.Status = billing.Pending
		}
	case "SUSPENDED":
		s.Status = billing.PastDue
	case "CANCELLED", "EXPIRED":
		s.Status = billing.Canceled
	default:
		return billing.State{}, fmt.Errorf("unexpected subscription status %q from PayPal", sub.Status)
	}
	if !paid {
		return s, nil
	}
	var err error
	if s.Amount, err = last.Amount.parse(); err != nil {
		return billing.State{}, err
	}
	s.PaidAt = last.Time
	if s.Status == billing.Paid {
		s.RenewsAt = sub.BillingInfo.NextBillingTime
	}
	return s, p.addPayment(ctx, &s, id)
}

type transaction struct {
	ID     string    `json:"id"`
	Status string    `json:"status"`
	Time   time.Time `json:"time"`
}

// addPayment completes the state of a subscription with that of its newest payment. The subscription
// itself says neither whether that payment is final nor whether it went back.
func (p *PayPal) addPayment(ctx context.Context, s *billing.State, id string) error {
	const day = 24 * time.Hour
	query := url.Values{
		"start_time": {s.PaidAt.Add(-day).UTC().Format(time.RFC3339)},
		"end_time":   {s.PaidAt.Add(day).UTC().Format(time.RFC3339)},
	}
	var list struct {
		Transactions []transaction `json:"transactions"`
	}
	if err := p.call(ctx, http.MethodGet, "/v1/billing/subscriptions/"+id+"/transactions?"+query.Encode(), "", nil, &list); err != nil {
		return err
	}
	var payment *transaction
	for _, t := range list.Transactions {
		if t.Status == "DECLINED" || t.Status == "FAILED" {
			continue
		}
		if payment == nil || t.Time.Sub(s.PaidAt).Abs() < payment.Time.Sub(s.PaidAt).Abs() {
			payment = &t
		}
	}
	if payment == nil {
		s.Status = billing.Pending // Not listed yet.
		return nil
	}
	status, reversal, err := paymentStatus(payment.Status, "")
	if err != nil {
		return err
	}
	if status == billing.Pending {
		s.Status = billing.Pending
	}
	s.Reversal = reversal
	return p.addDispute(ctx, s, payment.ID)
}

// addDispute looks for disputes about a payment. The payment itself does not reliably show them.
func (p *PayPal) addDispute(ctx context.Context, s *billing.State, transaction string) error {
	if s.Reversal != billing.NotReversed || s.Status == billing.Pending || s.Status == billing.Failed {
		return nil
	}
	var list struct {
		Items []struct {
			ID    string `json:"dispute_id"`
			State string `json:"dispute_state"`
		} `json:"items"`
	}
	path := "/v1/customer/disputes"
	if err := p.call(ctx, http.MethodGet, path+"?"+url.Values{"disputed_transaction_id": {transaction}}.Encode(), "", nil, &list); err != nil {
		return fmt.Errorf("look for disputes: %w", err)
	}
	for _, d := range list.Items {
		if d.State != "RESOLVED" {
			s.Reversal = billing.Disputed
			return nil
		}
		var detail struct {
			Outcome struct {
				Code string `json:"outcome_code"`
			} `json:"dispute_outcome"`
		}
		if err := p.call(ctx, http.MethodGet, path+"/"+url.PathEscape(d.ID), "", nil, &detail); err != nil {
			return fmt.Errorf("look for the outcome of a dispute: %w", err)
		}
		// ACCEPTED is an older word for the same.
		if code := detail.Outcome.Code; code == "RESOLVED_BUYER_FAVOUR" || code == "ACCEPTED" {
			s.Reversal = billing.Refunded
		}
	}
	return nil
}
