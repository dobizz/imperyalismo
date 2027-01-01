// Package billingtest checks that a payment provider behaves as billing needs it to. Every adapter
// has to pass Run. The package also has two made-up providers for tests that need one: Prepaid, and Cashier with a payment page.
package billingtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

// Happening is something that players, banks or support do at the provider.
type Happening string

// What can happen to a payment.
const (
	Hold         Happening = "hold"           // the player pays, but the money is not final
	Pay          Happening = "pay"            // the money is final
	PayTooLittle Happening = "pay too little" // the payment is final, but below the price
	Lapse        Happening = "lapse"          // the payment ends without money
	GiveBack     Happening = "give back"      // the money goes back; only with Capabilities.Refunds
	Dispute      Happening = "dispute"        // the player disputes the payment; same
	FailRenewal  Happening = "fail a renewal" // a subscription is not paid again; only Cashier can do it
)

// World is a provider together with the outside world, which the suite controls.
type World interface {
	Provider() billing.Provider
	// Plan returns a recurring plan that charges Price every month, if the provider has those.
	Plan() string
	// Do makes something happen to a payment.
	Do(ref billing.Ref, what Happening, at time.Time)
	// Notification returns the genuine message that the provider sends after something happened.
	// Every call returns a new event.
	Notification(ref billing.Ref, after Happening) (http.Header, []byte)
	// SetDown makes the provider stop answering us. It can still send notifications.
	SetDown(down bool)
}

// Price is what every product in the suite costs.
var Price = billing.Money{Minor: 599, Currency: "USD"}

// Run checks a provider alone, and then together with billing and a database. Each test gets a new
// world.
func Run(t *testing.T, newWorld func(t *testing.T) World) {
	can := newWorld(t).Provider().Capabilities()
	if !can.Recurring && !can.Single {
		t.Fatal("the provider cannot sell anything")
	}
	t.Run("unsupported", func(t *testing.T) { checkUnsupported(t, newWorld(t)) })
	for _, mode := range []struct {
		name      string
		supported bool
		recurring bool
	}{{"single", can.Single, false}, {"recurring", can.Recurring, true}} {
		if !mode.supported {
			continue
		}
		t.Run(mode.name, func(t *testing.T) {
			t.Run("adapter", func(t *testing.T) { checkAdapter(t, newWorld(t), mode.recurring) })
			for _, c := range cases() {
				if c.reverses && !can.Refunds {
					continue
				}
				t.Run(c.name, func(t *testing.T) {
					t.Parallel()
					c.run(newSale(t, newWorld(t), mode.recurring))
				})
			}
		})
	}
}

func order(w World, recurring bool) billing.Order {
	o := billing.Order{
		Checkout: "0198c6a0-0000-7000-8000-000000000001", Title: "Test", Price: Price,
		ReturnURL: "https://play.example/store?result=returned", CancelURL: "https://play.example/store?result=cancelled",
	}
	if recurring {
		o.Plan = w.Plan()
	}
	return o
}

func checkUnsupported(t *testing.T, w World) {
	p := w.Provider()
	can := p.Capabilities()
	if p.Name() == "" || p.Name() != strings.ToLower(p.Name()) {
		t.Errorf("Name() = %q, want small letters", p.Name())
	}
	plan := order(w, true)
	plan.Plan = "some-plan"
	if _, err := p.Checkout(t.Context(), plan); !can.Recurring && !errors.Is(err, billing.ErrUnsupported) {
		t.Errorf("recurring checkout: %v, want ErrUnsupported", err)
	}
	if _, err := p.Checkout(t.Context(), order(w, false)); !can.Single && !errors.Is(err, billing.ErrUnsupported) {
		t.Errorf("single checkout: %v, want ErrUnsupported", err)
	}
}

func checkAdapter(t *testing.T, w World, recurring bool) {
	p, o := w.Provider(), order(w, recurring)
	started, err := p.Checkout(t.Context(), o)
	must(t, err)
	if !strings.HasPrefix(started.URL, "https://") || started.Ref == "" {
		t.Errorf("Checkout() = %+v, want a reference and a secure page", started)
	}
	again, err := p.Checkout(t.Context(), o)
	if err != nil || again.Ref != started.Ref {
		t.Errorf("Checkout() again = %+v, %v; want the same payment", again, err)
	}
	ref := billing.Ref{ID: started.Ref, Recurring: recurring}
	read := func(want billing.Status) billing.State {
		t.Helper()
		state, err := p.Read(t.Context(), ref)
		if err == nil && state.Status == billing.Approved {
			must(t, p.Capture(t.Context(), ref))
			must(t, p.Capture(t.Context(), ref)) // Taking it twice is harmless.
			state, err = p.Read(t.Context(), ref)
		}
		must(t, err)
		if state.Status != want || state.Checkout != o.Checkout || state.Plan != o.Plan || state.Problem != "" || state.Raw == "" {
			t.Errorf("Read() = %+v, want %s and what was ordered", state, want)
		}
		return state
	}
	read(billing.Waiting)
	at := time.Now().UTC().Truncate(time.Second)
	w.Do(ref, Hold, at)
	read(billing.Pending)
	w.Do(ref, Pay, at)
	if state := read(billing.Paid); state.Amount != Price || !state.PaidAt.Equal(at) || state.Reversal != billing.NotReversed {
		t.Errorf("Read() = %+v, want %v paid at %v", state, Price, at)
	}

	_, err = p.Read(t.Context(), billing.Ref{ID: "UNKNOWN", Recurring: recurring})
	if !errors.Is(err, billing.ErrUnknownPayment) {
		t.Errorf("reading an unknown payment: %v, want ErrUnknownPayment", err)
	}

	must(t, p.Close(t.Context(), ref)) // Too late, which is harmless.
	read(billing.Paid)

	header, body := w.Notification(ref, Pay)
	event, err := p.Verify(t.Context(), header, body)
	if err != nil || event.ID == "" || event.Hint.Ref != started.Ref && event.Hint.Checkout != o.Checkout {
		t.Errorf("Verify() = %+v, %v; want a hint at the payment", event, err)
	}
	for name, f := range forgeries(header, body) {
		if _, err := p.Verify(t.Context(), f.header, f.body); !errors.Is(err, billing.ErrForged) {
			t.Errorf("%s: %v, want ErrForged", name, err)
		}
	}

	must(t, p.Cancel(t.Context(), ref))
	must(t, p.Cancel(t.Context(), ref)) // Cancelling twice is harmless.
	afterwards := billing.Paid
	if recurring {
		afterwards = billing.Canceled
	}
	if state := read(afterwards); !state.PaidAt.Equal(at) {
		t.Errorf("Read() after cancelling = %+v, want the payment to stay", state)
	}

	o.Checkout = "0198c6a0-0000-7000-8000-000000000002"
	unused, err := p.Checkout(t.Context(), o)
	must(t, err)
	page := billing.Ref{ID: unused.Ref, Recurring: recurring}
	must(t, p.Close(t.Context(), page))
	must(t, p.Close(t.Context(), page)) // Closing twice is harmless.
	if state, err := p.Read(t.Context(), page); err != nil || state.Status != billing.Expired && state.Status != billing.Waiting {
		t.Errorf("Read() after closing = %+v, %v; want nothing paid", state, err)
	}

	w.SetDown(true)
	_, checkoutErr := p.Checkout(t.Context(), o)
	_, readErr := p.Read(t.Context(), ref)
	for name, err := range map[string]error{"checkout": checkoutErr, "read": readErr} {
		if err == nil || errors.Is(err, billing.ErrUnknownPayment) || errors.Is(err, billing.ErrUnsupported) {
			t.Errorf("%s while the provider is down: %v, want another error", name, err)
		}
	}
}

type message struct {
	header http.Header
	body   []byte
}

func forgeries(header http.Header, body []byte) map[string]message {
	return map[string]message{
		"changed body": {header, bytes.Replace(body, []byte(`"id":"`), []byte(`"id":"X`), 1)},
		"not signed":   {http.Header{}, body},
		"empty":        {header, nil},
		"not JSON":     {header, []byte("<xml/>")},
	}
}

// testCase is one way in which news about a payment can arrive.
type testCase struct {
	name string
	// reverses is set if money goes back, which not every provider can do.
	reverses bool
	run      func(s *sale)
}

func cases() []testCase {
	return []testCase{
		{"in order", false, func(s *sale) {
			s.want(false, "before paying, also when the browser is back at the return page")
			s.deliver(s.do(Hold))
			s.want(false, "while the payment is pending")
			s.deliver(s.do(Pay))
			s.want(true, "after paying")
		}},
		{"replayed", false, func(s *sale) {
			m := s.do(Pay)
			s.deliver(m)
			before := s.entitlement()
			s.advance(time.Hour)
			s.deliver(m, m)
			if after := s.entitlement(); after != before {
				s.t.Errorf("copies changed the entitlement from %s to %s", before, after)
			}
			s.wantRows(1, "billing_events")
			s.want(true, "after copies")
		}},
		{"reordered", false, func(s *sale) {
			held, paid := s.do(Hold), s.do(Pay)
			s.deliver(paid, held)
			s.want(true, "with the older news last")
		}},
		{"refund overtakes payment", true, func(s *sale) {
			paid := s.do(Pay)
			s.capture() // The money has to arrive before it can go back.
			refunded := s.do(GiveBack)
			s.deliver(refunded, paid)
			s.want(false, "with the payment reported after its refund")
		}},
		{"refunded", true, func(s *sale) {
			s.deliver(s.do(Pay))
			s.want(true, "after paying")
			s.deliver(s.do(GiveBack))
			s.want(false, "after a refund")
		}},
		{"disputed", true, func(s *sale) {
			s.deliver(s.do(Pay))
			s.deliver(s.do(Dispute))
			s.want(false, "during a dispute")
		}},
		{"forged", false, func(s *sale) {
			m := s.do(Pay)
			for name, f := range forgeries(m.header, m.body) {
				if err := s.Notify(s.t.Context(), s.provider, f.header, f.body); !errors.Is(err, billing.ErrForged) {
					s.t.Errorf("%s: Notify() = %v, want ErrForged", name, err)
				}
			}
			s.wantRows(0, "billing_events")
			s.want(false, "after forged news")
			s.deliver(m)
			s.want(true, "after genuine news")
		}},
		{"lost", false, func(s *sale) {
			s.do(Pay)
			s.want(false, "before anyone looks")
			s.reconcile(0)
			s.want(false, "before the payment is due for a check")
			s.advance(15 * time.Minute)
			s.reconcile(1)
			s.want(true, "after the regular check")
		}},
		{"lost refund", true, func(s *sale) {
			s.deliver(s.do(Pay))
			s.do(GiveBack)
			s.advance(24 * time.Hour)
			s.reconcile(1)
			s.want(false, "after the regular check")
		}},
		{"same moment", false, func(s *sale) {
			m, other := s.do(Pay), s.notification(Pay)
			var wg sync.WaitGroup
			for i := range 4 {
				wg.Go(func() { s.deliver([]message{m, other}[i%2]) })
			}
			// As wait.Done, which this package may not import: TestPaymentAndMatchesShareNoCode keeps the list of what it knows short.
			taken := make(chan struct{})
			go func() { wg.Wait(); close(taken) }()
			select {
			case <-taken:
			case <-time.After(time.Minute):
				s.t.Fatal("still waiting for the copies to be taken after a minute")
			}
			s.want(true, "after copies at the same moment")
			s.wantRows(1, "entitlements")
			s.wantRows(2, "billing_events WHERE processed_at IS NOT NULL")
		}},
		{"crash between storing and processing", false, func(s *sale) {
			m := s.do(Pay)
			_, err := s.store.SaveBillingEvent(s.t.Context(), s.verify(m), s.now().Add(10*time.Minute))
			must(s.t, err)
			s.want(false, "after the crash")
			// Only the event is left to lead to the payment.
			s.exec("UPDATE checkouts SET next_check_at = NULL")
			s.advance(10 * time.Minute)
			s.reconcile(1)
			s.want(true, "after the next start")
			s.wantRows(0, "billing_events WHERE processed_at IS NULL")
		}},
		{"crash before storing the provider's answer", false, func(s *sale) {
			s.exec("UPDATE checkouts SET provider_ref = NULL, approve_url = NULL")
			s.deliver(s.do(Pay))
			s.want(true, "because the payment carries our ID")
		}},
		{"provider down", false, func(s *sale) {
			m := s.do(Pay)
			s.world.SetDown(true)
			if err := s.Notify(s.t.Context(), s.provider, m.header, m.body); err == nil || errors.Is(err, billing.ErrForged) {
				s.t.Errorf("Notify() = %v, want an error that asks for another try", err)
			}
			s.want(false, "without an answer from the provider")
			s.world.SetDown(false)
			s.deliver(m)
			s.want(true, "after another try")
		}},
		{"paid too little", false, func(s *sale) {
			s.deliver(s.do(PayTooLittle))
			s.want(false, "after paying too little")
		}},
		{"account deleted", false, func(s *sale) {
			s.deliver(s.do(Pay))
			s.deleteUser()
			s.advance(time.Minute)
			due := 0 // A single payment needs nothing from us.
			if s.ref.Recurring {
				due = 1
			}
			s.reconcile(due)
			s.wantNoRenewal()
		}},
		{"paid after deleting the account", false, func(s *sale) {
			s.deleteUser()
			s.deliver(s.do(Pay))
			s.wantNoRenewal()
			s.wantRows(0, "entitlements")
		}},
		{"two pages paid", false, func(s *sale) {
			first := s.ref
			s.again()
			second := s.ref
			for range 2 { // The second round changes nothing.
				for _, ref := range []billing.Ref{first, second} {
					s.ref = ref
					s.deliver(s.do(Pay))
				}
				if !s.ref.Recurring { // It would be another payment.
					break
				}
			}
			s.want(true, "after paying twice")
			if s.ref.Recurring {
				s.wantRows(1, "subscriptions WHERE status = 'active'")
				s.wantNoRenewal() // Of the second.
				return
			}
			s.wantRows(2, "purchases")
			s.advance(45 * 24 * time.Hour)
			s.want(true, "in the time of the second payment")
		}},
		{"never paid", false, func(s *sale) {
			s.deliver(s.do(Lapse))
			s.want(false, "without a payment")
			s.wantRows(1, "checkouts WHERE status = 'expired' AND next_check_at IS NULL")
		}},
		{"final only after days", false, func(s *sale) {
			s.do(Hold)
			s.advance(15 * time.Minute)
			s.reconcile(1)
			s.advance(5 * 24 * time.Hour)
			s.reconcile(1)
			s.want(false, "while the payment is still pending")
			s.do(Pay)
			s.advance(2 * time.Hour)
			s.reconcile(1)
			s.want(true, "once it is final")
		}},
	}
}

// sale is a player on the payment page, with everything around it.
type sale struct {
	*billing.Service
	t        *testing.T
	world    World
	pool     *pgxpool.Pool
	store    *store.Store
	user     store.UserID
	provider string
	ref      billing.Ref

	mu    sync.Mutex
	clock time.Time
}

func newSale(t *testing.T, w World, recurring bool) *sale {
	t.Helper()
	s := &sale{t: t, world: w, pool: storetest.New(t), provider: w.Provider().Name(), clock: time.Now().UTC().Truncate(time.Second)}
	s.store = store.New(s.pool)
	plan := ""
	if recurring {
		plan = w.Plan()
	}
	list := fmt.Sprintf(`{"products": [{
		"key": "premium", "title": "Premium", "price": {"minor": %d, "currency": %q}, "recurring": %v,
		"period": {"months": 1}, "grants": [{"key": "nation_pick"}], "providers": {%q: %q}}]}`,
		Price.Minor, Price.Currency, recurring, s.provider, plan)
	catalogue, err := billing.ReadCatalogue(strings.NewReader(list))
	must(t, err)
	s.Service, err = billing.NewService(billing.Config{
		Store: s.store, Catalogue: catalogue, Providers: []billing.Provider{w.Provider()},
		PublicURL: "https://play.example", Logger: slog.New(slog.DiscardHandler), Now: s.now,
	})
	must(t, err)
	user, err := s.store.SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "alice"}, "")
	must(t, err)
	s.user = user.ID
	_, err = s.Start(t.Context(), s.user, s.provider, "premium")
	must(t, err)
	must(t, s.pool.QueryRow(t.Context(), "SELECT provider_ref FROM checkouts").Scan(&s.ref.ID))
	s.ref.Recurring = recurring
	return s
}

// again lets the player open another payment page, after the time in which the first is given out again.
func (s *sale) again() {
	s.t.Helper()
	s.advance(2 * time.Hour)
	_, err := s.Start(s.t.Context(), s.user, s.provider, "premium")
	must(s.t, err)
	must(s.t, s.pool.QueryRow(s.t.Context(), "SELECT provider_ref FROM checkouts WHERE replaced_at IS NULL").Scan(&s.ref.ID))
}

func (s *sale) now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clock
}

func (s *sale) advance(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = s.clock.Add(d)
}

// do makes something happen and returns the notification about it, which may never arrive.
func (s *sale) do(what Happening) message {
	s.world.Do(s.ref, what, s.now())
	return s.notification(what)
}

func (s *sale) notification(after Happening) message {
	header, body := s.world.Notification(s.ref, after)
	return message{header, body}
}

func (s *sale) deliver(messages ...message) {
	s.t.Helper()
	for _, m := range messages {
		if err := s.Notify(s.t.Context(), s.provider, m.header, m.body); err != nil {
			s.t.Errorf("Notify() = %v", err)
		}
	}
}

func (s *sale) verify(m message) store.BillingEvent {
	event, err := s.world.Provider().Verify(s.t.Context(), m.header, m.body)
	must(s.t, err)
	payload, err := json.Marshal(event.Hint)
	must(s.t, err)
	return store.BillingEvent{Provider: s.provider, ID: event.ID, Payload: payload}
}

// capture takes the money without storing anything about it.
func (s *sale) capture() { must(s.t, s.world.Provider().Capture(s.t.Context(), s.ref)) }

func (s *sale) exec(sql string) {
	_, err := s.pool.Exec(s.t.Context(), sql)
	must(s.t, err)
}

// reconcile runs the regular check, which must handle the given number of events and payments.
func (s *sale) reconcile(want int) {
	s.t.Helper()
	report, err := s.Reconcile(s.t.Context(), 100)
	if err != nil || report.Failed != 0 || report.Events+report.Checkouts != want {
		s.t.Errorf("Reconcile() = %+v, %v; want %d handled", report, err, want)
	}
}

func (s *sale) want(want bool, when string) {
	s.t.Helper()
	has, err := billing.NewEntitlements(s.store).Has(s.t.Context(), s.user, billing.NationPick, s.now())
	if err != nil || has != want {
		s.t.Errorf("%s: entitled = %v, %v, want %v", when, has, err, want)
	}
}

func (s *sale) deleteUser() { must(s.t, s.store.DeleteUser(s.t.Context(), s.user)) }

// wantNoRenewal checks that nobody will be charged again, and that we know it.
func (s *sale) wantNoRenewal() {
	s.t.Helper()
	if !s.ref.Recurring {
		return
	}
	if state, err := s.world.Provider().Read(s.t.Context(), s.ref); err != nil || state.Status != billing.Canceled {
		s.t.Errorf("Read() = %+v, %v; want a cancelled subscription", state, err)
	}
	s.wantRows(1, "subscriptions WHERE status = 'canceled'")
}

func (s *sale) wantRows(want int, table string) {
	s.t.Helper()
	var n int
	must(s.t, s.pool.QueryRow(s.t.Context(), "SELECT count(*) FROM "+table).Scan(&n))
	if n != want {
		s.t.Errorf("%d rows in %s, want %d", n, table, want)
	}
}

func (s *sale) entitlement() string {
	s.t.Helper()
	var row string
	must(s.t, s.pool.QueryRow(s.t.Context(), "SELECT e::text FROM entitlements e").Scan(&row))
	return row
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
