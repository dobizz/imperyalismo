// Package paypal sells through PayPal: subscriptions for recurring plans, orders for single payments.
// The player pays on PayPal's own pages.
//
// It was written from these pages, read in December 2026, and from the OpenAPI files they are made of
// (https://github.com/paypal/paypal-rest-api-specifications):
//
//   - Access tokens: https://developer.paypal.com/api/rest/authentication
//   - Repeating a request safely: https://developer.paypal.com/api/rest/reference/idempotency
//   - Orders: https://developer.paypal.com/api/orders/v2/
//   - Approved orders that nobody captures: https://developer.paypal.com/payment-methods/uncaptured-payments
//   - Subscriptions: https://developer.paypal.com/api/subscriptions/v1/
//   - Failed renewals: https://developer.paypal.com/subscriptions/payment-failure-retry
//   - Disputes: https://developer.paypal.com/api/customer-disputes/v1/
//   - Webhooks: https://developer.paypal.com/api/rest/webhooks/rest
//   - Webhook events: https://developer.paypal.com/api/rest/webhooks/event-names
//   - Currencies: https://developer.paypal.com/reference/currency-codes
//
// What docs/runbooks/payments.md lists as untested follows the documentation but has never met the
// real service.
package paypal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/dobizz/imperyalismo/server/internal/billing"
)

const (
	sandboxURL = "https://api-m.sandbox.paypal.com"
	liveURL    = "https://api-m.paypal.com"

	// requestTimeout limits one request to PayPal, including its body.
	requestTimeout = 10 * time.Second
	// maxVerifying limits how many notifications are checked at once. Anyone can send one, and each
	// costs a request to PayPal, which may rate limit us.
	maxVerifying = 8
)

// Config is an app in PayPal's developer dashboard.
type Config struct {
	ClientID     string
	ClientSecret string
	// WebhookID names our webhook address at PayPal. Without it a signature proves nothing.
	WebhookID string
	// MerchantID is the account that receives the money. Anyone who knows the client ID, which is
	// not secret, can create an order that pays someone else.
	MerchantID string
	// Live uses real money instead of the sandbox.
	Live bool
}

// PayPal implements billing.Provider. It is safe for concurrent use.
type PayPal struct {
	cfg       Config
	base      string
	http      *http.Client
	verifying chan struct{}

	tokenMu sync.Mutex
	token   *oauth2.Token
}

var _ billing.Provider = (*PayPal)(nil)

// New returns a provider. It does not contact PayPal yet.
func New(cfg Config) (*PayPal, error) {
	for name, value := range map[string]string{
		"client ID": cfg.ClientID, "client secret": cfg.ClientSecret,
		"webhook ID": cfg.WebhookID, "merchant ID": cfg.MerchantID,
	} {
		if value == "" {
			return nil, fmt.Errorf("PayPal needs a %s", name)
		}
	}
	base := sandboxURL
	if cfg.Live {
		base = liveURL
	}
	return &PayPal{
		cfg:  cfg,
		base: base,
		http: &http.Client{
			Timeout: requestTimeout,
			// The API does not redirect. Following one could carry the token elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		verifying: make(chan struct{}, maxVerifying),
	}, nil
}

// Name implements billing.Provider.
func (*PayPal) Name() string { return "paypal" }

// Title implements billing.Provider.
func (*PayPal) Title() string { return "PayPal" }

// Capabilities implements billing.Provider.
func (*PayPal) Capabilities() billing.Capabilities {
	return billing.Capabilities{Recurring: true, Single: true, Refunds: true}
}

type link struct {
	Href string `json:"href"`
	Rel  string `json:"rel"`
}

// Checkout implements billing.Provider.
func (p *PayPal) Checkout(ctx context.Context, o billing.Order) (billing.Started, error) {
	path, body := "/v1/billing/subscriptions", any(subscriptionRequest(o))
	if o.Plan == "" {
		request, err := orderRequest(o)
		if err != nil {
			return billing.Started{}, err
		}
		path, body = "/v2/checkout/orders", request
	}
	var created struct {
		ID    string `json:"id"`
		Links []link `json:"links"`
	}
	// The checkout ID as request ID makes PayPal answer a repeated request with the same payment. It
	// allows 38 characters, and remembers them for hours.
	if err := p.call(ctx, http.MethodPost, path, o.Checkout, body, &created); err != nil {
		return billing.Started{}, err
	}
	for _, l := range created.Links {
		if l.Rel == "approve" || l.Rel == "payer-action" {
			if !onPayPal(l.Href) || !safeID.MatchString(created.ID) {
				break
			}
			return billing.Started{Ref: created.ID, URL: l.Href}, nil
		}
	}
	return billing.Started{}, errors.New("PayPal answered without a payment page")
}

type object map[string]any

func subscriptionRequest(o billing.Order) object {
	return object{
		"plan_id":   o.Plan,
		"custom_id": o.Checkout, // At most 127 characters.
		"application_context": object{
			"shipping_preference": "NO_SHIPPING",
			"user_action":         "SUBSCRIBE_NOW",
			"return_url":          o.ReturnURL,
			"cancel_url":          o.CancelURL,
		},
	}
}

func orderRequest(o billing.Order) (object, error) {
	value, err := formatAmount(o.Price)
	if err != nil {
		return nil, err
	}
	return object{
		"intent": "CAPTURE",
		"purchase_units": []object{{
			"custom_id":   o.Checkout, // At most 255 characters.
			"description": o.Title,    // Cut after 127.
			"amount":      object{"currency_code": o.Price.Currency, "value": value},
		}},
		"payment_source": object{"paypal": object{"experience_context": object{
			"shipping_preference": "NO_SHIPPING",
			"user_action":         "PAY_NOW",
			"return_url":          o.ReturnURL,
			"cancel_url":          o.CancelURL,
		}}},
	}, nil
}

// Capture implements billing.Provider.
func (p *PayPal) Capture(ctx context.Context, ref billing.Ref) error {
	if ref.Recurring {
		return nil // PayPal charges subscriptions by itself.
	}
	err := p.call(ctx, http.MethodPost, "/v2/checkout/orders/"+url.PathEscape(ref.ID)+"/capture", "", object{}, nil)
	var refused *apiError
	if errors.As(err, &refused) && refused.status == http.StatusUnprocessableEntity {
		return nil // Already captured, or the bank refused. The state of the order says which.
	}
	return err
}

// Close implements billing.Provider. PayPal has nothing for it, so it does nothing. The Orders API has no operation that voids
// an order, but an approved order costs nothing until we capture it. The Subscriptions API refuses to cancel a subscription that
// is not "active or suspended" (SUBSCRIPTION_STATUS_INVALID at https://developer.paypal.com/api/subscriptions/v1/subscriptions-cancel),
// so one that waits for approval can still be approved, and is then charged.
func (*PayPal) Close(context.Context, billing.Ref) error { return nil }

// Cancel implements billing.Provider.
func (p *PayPal) Cancel(ctx context.Context, ref billing.Ref) error {
	if !ref.Recurring {
		return nil
	}
	reason := object{"reason": "Cancelled in the game, or by it: the account was deleted, or has another subscription for the same."}
	err := p.call(ctx, http.MethodPost, "/v1/billing/subscriptions/"+url.PathEscape(ref.ID)+"/cancel", "", reason, nil)
	var refused *apiError
	if errors.As(err, &refused) && refused.status == http.StatusUnprocessableEntity {
		return nil // Already cancelled or expired. The state of the subscription says which.
	}
	return err
}

// safeID matches what PayPal uses as IDs. Nothing else goes into an address.
var safeID = regexp.MustCompile(`^[A-Za-z0-9-]{1,50}$`)

// onPayPal reports whether an address is a secure one on PayPal's own hosts.
func onPayPal(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Port() == "" &&
		strings.HasSuffix(u.Hostname(), ".paypal.com")
}

// headers of a notification, with the longest value that PayPal documents.
var signatureHeaders = []struct {
	name, field string
	max         int
}{
	{"Paypal-Auth-Algo", "auth_algo", 100},
	{"Paypal-Cert-Url", "cert_url", 500},
	{"Paypal-Transmission-Id", "transmission_id", 50},
	{"Paypal-Transmission-Sig", "transmission_sig", 500},
	{"Paypal-Transmission-Time", "transmission_time", 100},
}

// Verify implements billing.Provider.
//
// It asks PayPal's verify-webhook-signature endpoint, the simpler of the two documented ways. The other
// one is to check the signature here with a certificate from an address in the request. That needs a
// guarded download, a cache and rules for the certificate chain, which PayPal does not document, and a
// wrong guess would refuse real news. The price is one request to PayPal for each notification, and
// that events of the webhook simulator cannot be checked.
func (p *PayPal) Verify(ctx context.Context, header http.Header, body []byte) (billing.Event, error) {
	question := map[string]string{"webhook_id": p.cfg.WebhookID}
	for _, h := range signatureHeaders {
		value := header.Get(h.name)
		if value == "" || len(value) > h.max {
			return billing.Event{}, fmt.Errorf("%w: %s is missing or too long", billing.ErrForged, h.name)
		}
		question[h.field] = value
	}
	// We never open this address, but there is no need to ask about somebody else's.
	if !onPayPal(question["cert_url"]) {
		return billing.Event{}, fmt.Errorf("%w: the certificate is not PayPal's", billing.ErrForged)
	}
	var message webhookEvent
	if err := json.Unmarshal(body, &message); err != nil || message.ID == "" || len(message.ID) > 255 {
		return billing.Event{}, fmt.Errorf("%w: it is not an event", billing.ErrForged)
	}
	if err := p.askIfGenuine(ctx, question, body); err != nil {
		return billing.Event{}, err
	}
	return billing.Event{ID: message.ID, Hint: message.hint()}, nil
}

func (p *PayPal) askIfGenuine(ctx context.Context, question map[string]string, body []byte) error {
	select {
	case p.verifying <- struct{}{}:
		defer func() { <-p.verifying }()
	case <-ctx.Done():
		return ctx.Err()
	}
	encoded, err := json.Marshal(question)
	if err != nil {
		return err
	}
	// The signature covers every byte of the body, and encoding it again would change some. It is
	// known to be one complete JSON value here, so it cannot reach outside its field.
	raw := append(encoded[:len(encoded)-1], `,"webhook_event":`...)
	raw = append(append(raw, body...), '}')
	var answer struct {
		Status string `json:"verification_status"`
	}
	if err := p.send(ctx, http.MethodPost, "/v1/notifications/verify-webhook-signature", "", raw, &answer); err != nil {
		var refused *apiError
		if errors.As(err, &refused) && (refused.status == http.StatusBadRequest || refused.status == http.StatusUnprocessableEntity) {
			return fmt.Errorf("%w: PayPal cannot read it: %w", billing.ErrForged, err)
		}
		return err
	}
	if answer.Status != "SUCCESS" {
		return fmt.Errorf("%w: PayPal did not sign it", billing.ErrForged)
	}
	return nil
}

// webhookEvent holds the fields that lead to a payment. Which one is set depends on the event.
type webhookEvent struct {
	ID       string `json:"id"`
	Type     string `json:"event_type"`
	Resource struct {
		ID       string `json:"id"`
		CustomID string `json:"custom_id"`
		// Sales, which are the payments of a subscription.
		Custom             string `json:"custom"`
		BillingAgreementID string `json:"billing_agreement_id"`
		// Captures.
		SupplementaryData struct {
			RelatedIDs struct {
				OrderID string `json:"order_id"`
			} `json:"related_ids"`
		} `json:"supplementary_data"`
		// Orders.
		OrderID       string `json:"order_id"`
		PurchaseUnits []struct {
			CustomID string `json:"custom_id"`
		} `json:"purchase_units"`
		// Disputes.
		DisputedTransactions []struct {
			Custom string `json:"custom"`
		} `json:"disputed_transactions"`
	} `json:"resource"`
}

func (e webhookEvent) hint() billing.Hint {
	r := e.Resource
	var hint billing.Hint
	switch {
	case strings.HasPrefix(e.Type, "BILLING.SUBSCRIPTION."):
		hint = billing.Hint{Ref: r.ID, Checkout: r.CustomID}
	case strings.HasPrefix(e.Type, "PAYMENT.SALE."):
		hint = billing.Hint{Ref: r.BillingAgreementID, Checkout: r.Custom}
	case strings.HasPrefix(e.Type, "PAYMENT.CAPTURE."):
		hint = billing.Hint{Ref: r.SupplementaryData.RelatedIDs.OrderID, Checkout: r.CustomID}
	case strings.HasPrefix(e.Type, "CHECKOUT."):
		hint.Ref = r.OrderID
		if hint.Ref == "" {
			hint.Ref = r.ID
		}
		if len(r.PurchaseUnits) > 0 {
			hint.Checkout = r.PurchaseUnits[0].CustomID
		}
	case strings.HasPrefix(e.Type, "CUSTOMER.DISPUTE.") && len(r.DisputedTransactions) > 0:
		hint.Checkout = r.DisputedTransactions[0].Custom
	}
	if !safeID.MatchString(hint.Ref) {
		hint.Ref = ""
	}
	if !safeID.MatchString(hint.Checkout) {
		hint.Checkout = ""
	}
	return hint
}
