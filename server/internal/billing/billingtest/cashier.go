package billingtest

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
)

// Cashier is a made-up provider that sells as PayPal does: subscriptions, and single payments that the player approves and the
// server takes. It also has the page where the player pays, so that a browser can go the whole way to it and back. No real
// money and no real company is involved.
type Cashier struct {
	mu     sync.Mutex
	base   string
	bills  map[string]*bill
	events int
	down   bool
	mux    *http.ServeMux
	// Tell sends a notification to the shop. It is nil in tests that carry it there themselves.
	Tell func(ctx context.Context, header http.Header, body []byte) error
	// CannotClose makes it a provider like PayPal, whose pages stay open until somebody pays or they lapse.
	CannotClose bool
	// CannotCancel makes every request to cancel fail.
	CannotCancel bool
}

type bill struct {
	order billing.Order
	state billing.State
	// next is what an approved payment becomes once the server takes it.
	next billing.Status
}

// NewCashier returns a provider without payments, whose pages are at base, without a slash at the end.
func NewCashier(base string) *Cashier {
	c := &Cashier{base: base, bills: map[string]*bill{}, mux: http.NewServeMux()}
	c.mux.HandleFunc("GET /pay/{ref}", c.page)
	c.mux.HandleFunc("POST /pay/{ref}", c.decide)
	c.mux.HandleFunc("POST /happen/{ref}", c.happen)
	return c
}

// Name implements billing.Provider.
func (*Cashier) Name() string { return "cashier" }

// Title implements billing.Provider.
func (*Cashier) Title() string { return "Test Cashier" }

// Capabilities implements billing.Provider.
func (*Cashier) Capabilities() billing.Capabilities {
	return billing.Capabilities{Recurring: true, Single: true, Refunds: true}
}

// Checkout implements billing.Provider.
func (c *Cashier) Checkout(_ context.Context, order billing.Order) (billing.Started, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.down {
		return billing.Started{}, errDown
	}
	ref := "bill-" + order.Checkout
	if c.bills[ref] == nil {
		c.bills[ref] = &bill{order: order, state: billing.State{
			Status: billing.Waiting, Checkout: order.Checkout, Plan: order.Plan, Amount: order.Price,
		}}
	}
	return billing.Started{Ref: ref, URL: c.base + "/pay/" + ref}, nil
}

// Verify implements billing.Provider.
func (*Cashier) Verify(_ context.Context, header http.Header, body []byte) (billing.Event, error) {
	if !hmac.Equal([]byte(sign(body)), []byte(header.Get(signatureHeader))) {
		return billing.Event{}, billing.ErrForged
	}
	var e prepaidEvent
	if err := json.Unmarshal(body, &e); err != nil {
		return billing.Event{}, err
	}
	return billing.Event{ID: e.ID, Hint: billing.Hint{Ref: e.Invoice, Checkout: e.Order}}, nil
}

// Read implements billing.Provider.
func (c *Cashier) Read(_ context.Context, ref billing.Ref) (billing.State, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.down {
		return billing.State{}, errDown
	}
	b := c.bills[ref.ID]
	if b == nil {
		return billing.State{}, billing.ErrUnknownPayment
	}
	state := b.state
	state.Raw = string(state.Status)
	return state, nil
}

// Capture implements billing.Provider.
func (c *Cashier) Capture(_ context.Context, ref billing.Ref) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.down {
		return errDown
	}
	if b := c.bills[ref.ID]; b != nil && b.state.Status == billing.Approved {
		b.state.Status = b.next
	}
	return nil
}

// Close implements billing.Provider.
func (c *Cashier) Close(_ context.Context, ref billing.Ref) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.down {
		return errDown
	}
	if b := c.bills[ref.ID]; b != nil && b.state.Status == billing.Waiting && !c.CannotClose {
		b.state.Status = billing.Expired
	}
	return nil
}

// Cancel implements billing.Provider.
func (c *Cashier) Cancel(_ context.Context, ref billing.Ref) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.down || c.CannotCancel {
		return errDown
	}
	if b := c.bills[ref.ID]; b != nil && b.order.Plan != "" && b.state.Status != billing.Waiting && b.state.Status != billing.Expired {
		b.state.Status = billing.Canceled
	}
	return nil
}

// Provider implements World.
func (c *Cashier) Provider() billing.Provider { return c }

// Plan implements World.
func (*Cashier) Plan() string { return "plan-monthly" }

// Do implements World.
func (c *Cashier) Do(ref billing.Ref, what Happening, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.bills[ref.ID]
	pay := func(status billing.Status) {
		b.state.PaidAt = at
		if b.order.Plan == "" && (b.state.Status == billing.Waiting || b.state.Status == billing.Approved) {
			b.state.Status, b.next = billing.Approved, status
			return
		}
		b.state.Status = status
	}
	switch what {
	case Hold:
		pay(billing.Pending)
	case Pay:
		pay(billing.Paid)
	case PayTooLittle:
		b.state.Amount.Minor = b.order.Price.Minor - 1
		pay(billing.Paid)
	case Lapse:
		b.state.Status = billing.Expired
	case GiveBack:
		b.state.Reversal = billing.Refunded
	case Dispute:
		b.state.Reversal = billing.Disputed
	case FailRenewal:
		b.state.Status = billing.PastDue
	default:
		panic(fmt.Sprintf("a payment cannot %s", what))
	}
}

// Notification implements World.
func (c *Cashier) Notification(ref billing.Ref, _ Happening) (http.Header, []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events++
	e := prepaidEvent{ID: fmt.Sprint("event-", c.events), Invoice: ref.ID, Order: c.bills[ref.ID].order.Checkout}
	body, err := json.Marshal(e)
	if err != nil {
		panic(err)
	}
	return http.Header{signatureHeader: {sign(body)}}, body
}

// SetDown implements World.
func (c *Cashier) SetDown(down bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.down = down
}

// ServeHTTP answers the browser at the payment page. A test can also send the name of a Happening to /happen/{ref}.
func (c *Cashier) ServeHTTP(w http.ResponseWriter, r *http.Request) { c.mux.ServeHTTP(w, r) }

var paymentPage = template.Must(template.New("").Parse(`<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Test Cashier</title>
<h1>Test Cashier</h1>
<p>This is a made-up payment company. No real money is involved.</p>
<p>{{.Title}}: {{.Price.Minor}} minor units of {{.Price.Currency}}{{if .Plan}}, charged again every period{{end}}</p>
<form method="post">
<button name="do" value="pay">Agree and pay</button>
<button name="do" value="hold">Pay by slow transfer</button>
<button name="do" value="return">Pay later, but go back as if paid</button>
<button name="do" value="leave">Cancel and return to the game</button>
</form></html>`))

// closed says whether nobody can pay a bill any more, and answers the browser then.
func (c *Cashier) closed(w http.ResponseWriter, r *http.Request) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.bills[r.PathValue("ref")]
	if b == nil || b.state.Status != billing.Expired {
		return false
	}
	http.Error(w, "This payment page is closed. Nothing was paid.", http.StatusGone)
	return true
}

func (c *Cashier) order(w http.ResponseWriter, r *http.Request) (billing.Order, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.bills[r.PathValue("ref")]
	if b == nil {
		http.NotFound(w, r)
		return billing.Order{}, false
	}
	return b.order, true
}

func (c *Cashier) page(w http.ResponseWriter, r *http.Request) {
	order, ok := c.order(w, r)
	if !ok || c.closed(w, r) {
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = paymentPage.Execute(w, order)
}

// decide does what the player chose on the page, and sends the browser back.
func (c *Cashier) decide(w http.ResponseWriter, r *http.Request) {
	order, ok := c.order(w, r)
	if !ok || c.closed(w, r) {
		return
	}
	back := order.ReturnURL
	switch what := r.FormValue("do"); what {
	case "pay", "hold":
		if !c.doAndTell(w, r, Happening(what)) {
			return
		}
	case "return":
	default:
		back = order.CancelURL
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// happen lets a test do what banks, support and time do at a real provider.
func (c *Cashier) happen(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.order(w, r); !ok {
		return
	}
	what := Happening(r.FormValue("do"))
	switch what {
	case Hold, Pay, PayTooLittle, Lapse, GiveBack, Dispute, FailRenewal:
	default:
		http.Error(w, "nothing like that can happen", http.StatusBadRequest)
		return
	}
	if c.doAndTell(w, r, what) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (c *Cashier) doAndTell(w http.ResponseWriter, r *http.Request, what Happening) bool {
	ref := billing.Ref{ID: r.PathValue("ref")}
	c.Do(ref, what, time.Now())
	header, body := c.Notification(ref, what)
	if err := c.Tell(r.Context(), header, body); err != nil {
		http.Error(w, "the shop did not take the news: "+err.Error(), http.StatusBadGateway)
		return false
	}
	return true
}

// TellAt returns a function for Tell that sends notifications to the webhook of a game server, as a provider would.
func TellAt(webhook string) func(ctx context.Context, header http.Header, body []byte) error {
	return func(ctx context.Context, header http.Header, body []byte) error {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, webhook, strings.NewReader(string(body)))
		if err != nil {
			return err
		}
		r.Header = header.Clone()
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			return err
		}
		if err := res.Body.Close(); err != nil {
			return err
		}
		if res.StatusCode != http.StatusNoContent {
			return fmt.Errorf("the webhook answered %s", res.Status)
		}
		return nil
	}
}
