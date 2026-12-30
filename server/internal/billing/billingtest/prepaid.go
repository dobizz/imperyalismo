package billingtest

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
)

// Prepaid is a made-up provider that behaves like a crypto payment. One transfer buys a fixed
// period. It shows up as pending and is confirmed later, or never; the player can send too little;
// an invoice that nobody pays expires; and there is no way to refund through it.
type Prepaid struct {
	mu       sync.Mutex
	invoices map[string]*invoice
	events   int
	down     bool
}

type invoice struct {
	order    billing.Order
	received int64
	status   string // new, confirming, confirmed or expired
	paidAt   time.Time
}

const (
	signatureHeader = "X-Prepaid-Signature"
	// signingKey protects nothing: the provider does not exist.
	signingKey = "made-up"
)

var errDown = errors.New("the provider does not answer")

// NewPrepaid returns a provider without invoices.
func NewPrepaid() *Prepaid { return &Prepaid{invoices: map[string]*invoice{}} }

// Name implements billing.Provider.
func (*Prepaid) Name() string { return "prepaid" }

// Title implements billing.Provider.
func (*Prepaid) Title() string { return "Prepaid" }

// Capabilities implements billing.Provider.
func (*Prepaid) Capabilities() billing.Capabilities { return billing.Capabilities{Single: true} }

// Checkout implements billing.Provider.
func (p *Prepaid) Checkout(_ context.Context, order billing.Order) (billing.Started, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.down {
		return billing.Started{}, errDown
	}
	if order.Plan != "" {
		return billing.Started{}, billing.ErrUnsupported
	}
	ref := "invoice-" + order.Checkout
	if p.invoices[ref] == nil {
		p.invoices[ref] = &invoice{order: order, status: "new"}
	}
	return billing.Started{Ref: ref, URL: "https://prepaid.example/" + ref}, nil
}

type prepaidEvent struct {
	ID      string `json:"id"`
	Invoice string `json:"invoice"`
	Order   string `json:"order"`
}

// Verify implements billing.Provider.
func (p *Prepaid) Verify(_ context.Context, header http.Header, body []byte) (billing.Event, error) {
	if !hmac.Equal([]byte(sign(body)), []byte(header.Get(signatureHeader))) {
		return billing.Event{}, billing.ErrForged
	}
	var e prepaidEvent
	if err := json.Unmarshal(body, &e); err != nil {
		return billing.Event{}, err
	}
	return billing.Event{ID: e.ID, Hint: billing.Hint{Ref: e.Invoice, Checkout: e.Order}}, nil
}

func sign(body []byte) string {
	mac := hmac.New(sha256.New, []byte(signingKey))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// Read implements billing.Provider.
func (p *Prepaid) Read(_ context.Context, ref billing.Ref) (billing.State, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.down {
		return billing.State{}, errDown
	}
	i := p.invoices[ref.ID]
	if i == nil {
		return billing.State{}, billing.ErrUnknownPayment
	}
	state := billing.State{Raw: i.status, Checkout: i.order.Checkout, Amount: i.order.Price}
	switch i.status {
	case "new":
		state.Status = billing.Waiting
	case "confirming":
		state.Status = billing.Pending
	case "confirmed":
		state.Status, state.PaidAt, state.Amount.Minor = billing.Paid, i.paidAt, i.received
	default:
		state.Status = billing.Expired
	}
	return state, nil
}

// Capture implements billing.Provider. The player sends the money, so there is nothing to take.
func (*Prepaid) Capture(context.Context, billing.Ref) error { return nil }

// Close implements billing.Provider.
func (p *Prepaid) Close(_ context.Context, ref billing.Ref) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.down {
		return errDown
	}
	if i := p.invoices[ref.ID]; i != nil && i.status == "new" {
		i.status = "expired"
	}
	return nil
}

// Cancel implements billing.Provider. Nothing here is charged again.
func (*Prepaid) Cancel(context.Context, billing.Ref) error { return nil }

// Provider implements World.
func (p *Prepaid) Provider() billing.Provider { return p }

// Plan implements World.
func (*Prepaid) Plan() string { return "" }

// Do implements World.
func (p *Prepaid) Do(ref billing.Ref, what Happening, at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.invoices[ref.ID]
	i.received, i.paidAt = i.order.Price.Minor, at
	switch what {
	case Hold:
		i.status = "confirming"
	case Pay:
		i.status = "confirmed"
	case PayTooLittle:
		i.status, i.received = "confirmed", i.received-1
	case Lapse:
		i.status = "expired"
	default:
		panic(fmt.Sprintf("a prepaid payment cannot %s", what))
	}
}

// Notification implements World.
func (p *Prepaid) Notification(ref billing.Ref, _ Happening) (http.Header, []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events++
	e := prepaidEvent{ID: fmt.Sprint("event-", p.events), Invoice: ref.ID, Order: p.invoices[ref.ID].order.Checkout}
	body, err := json.Marshal(e)
	if err != nil {
		panic(err)
	}
	return http.Header{signatureHeader: {sign(body)}}, body
}

// SetDown implements World.
func (p *Prepaid) SetDown(down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = down
}
