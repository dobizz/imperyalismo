package billing_test

import (
	"bytes"
	"context"
	"errors"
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
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// stub is a provider whose answers a test writes by hand.
type stub struct {
	mu       sync.Mutex
	can      billing.Capabilities
	order    billing.Order
	orders   int
	captures int
	cancels  int
	closes   int
	read     func() (billing.State, error)
	event    billing.Event
	busy     func(billing.Order) // What happens elsewhere during Checkout.
	fail     error               // from Checkout, Capture, Close and Cancel
}

func (*stub) Name() string                         { return "stub" }
func (*stub) Title() string                        { return "Stub Inc." }
func (s *stub) Capabilities() billing.Capabilities { return s.can }

func (s *stub) Checkout(_ context.Context, o billing.Order) (billing.Started, error) {
	s.order = o
	s.orders++
	if s.busy != nil {
		s.busy(o)
	}
	return billing.Started{Ref: "ref-" + o.Checkout, URL: "https://stub.example/" + o.Checkout}, s.fail
}

func (s *stub) Verify(context.Context, http.Header, []byte) (billing.Event, error) {
	return s.event, nil
}

func (s *stub) Read(context.Context, billing.Ref) (billing.State, error) {
	s.mu.Lock()
	read := s.read
	s.mu.Unlock()
	if read == nil {
		return billing.State{Status: billing.Waiting}, nil
	}
	return read()
}

func (s *stub) Close(context.Context, billing.Ref) error {
	s.closes++
	return s.fail
}

func (s *stub) Capture(context.Context, billing.Ref) error {
	s.captures++
	return s.fail
}

func (s *stub) Cancel(context.Context, billing.Ref) error {
	s.cancels++
	return s.fail
}

const stubProducts = `{"products": [
	{"key": "sub", "title": "Premium", "price": {"minor": 599, "currency": "USD"}, "recurring": true,
		"period": {"months": 1}, "grants": [{"key": "nation_pick"}], "providers": {"stub": "P-1", "switched_off": "x"}},
	{"key": "premium", "title": "Premium", "price": {"minor": 599, "currency": "USD"}, "recurring": true,
		"period": {"months": 1}, "grants": [{"key": "nation_pick"}, {"key": "infinite_match"}], "providers": {"stub": "P-2"}},
	{"key": "agent", "title": "Agent access", "price": {"minor": 299, "currency": "USD"}, "recurring": true,
		"period": {"months": 1}, "grants": [{"key": "mcp_access"}], "providers": {"stub": "P-3"}},
	{"key": "pass", "title": "Pass", "price": {"minor": 500, "currency": "USD"},
		"period": {"days": 30}, "grants": [{"key": "infinite_match"}], "providers": {"stub": ""}},
	{"key": "flag", "title": "Flag", "price": {"minor": 100, "currency": "USD"},
		"grants": [{"key": "cosmetic", "item": "flag"}], "providers": {"stub": ""}},
	{"key": "old", "title": "Old", "price": {"minor": 100, "currency": "USD"}, "retired": true,
		"grants": [{"key": "mcp_access"}], "providers": {"stub": ""}}]}`

type shop struct {
	*billing.Service
	t     *testing.T
	stub  *stub
	pool  *pgxpool.Pool
	store *store.Store
	user  store.UserID
	clock time.Time
	logs  bytes.Buffer
}

func newShop(t *testing.T) *shop {
	t.Helper()
	s := &shop{
		t: t, pool: storetest.New(t), clock: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		stub: &stub{can: billing.Capabilities{Recurring: true, Single: true}},
	}
	s.store = store.New(s.pool)
	catalogue, err := billing.ReadCatalogue(strings.NewReader(stubProducts))
	if err != nil {
		t.Fatal(err)
	}
	s.Service, err = billing.NewService(billing.Config{
		Store: s.store, Catalogue: catalogue, Providers: []billing.Provider{s.stub}, PublicURL: "https://play.example",
		Logger: slog.New(slog.NewTextHandler(&s.logs, nil)), Now: func() time.Time { return s.clock },
	})
	if err != nil {
		t.Fatal(err)
	}
	user, err := s.store.SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "alice"}, "")
	if err != nil {
		t.Fatal(err)
	}
	s.user = user.ID
	return s
}

// buy starts a sale that the provider then reports as changed by state.
func (s *shop) buy(product string, state billing.State) string {
	s.t.Helper()
	if _, err := s.Start(s.t.Context(), s.user, "stub", product); err != nil {
		s.t.Fatal(err)
	}
	s.report(s.stub.order, state)
	return s.stub.order.Checkout
}

func (s *shop) report(o billing.Order, state billing.State) {
	state.Checkout, state.Plan, state.Amount = o.Checkout, o.Plan, o.Price
	s.stub.read = func() (billing.State, error) { return state, nil }
	s.stub.event = billing.Event{ID: "event-" + o.Checkout + string(state.Status) + string(state.Reversal) + s.clock.String(), Hint: billing.Hint{Ref: "ref-" + o.Checkout}}
}

func (s *shop) notify() error { return s.Notify(s.t.Context(), "stub", nil, nil) }

func (s *shop) mustNotify() {
	s.t.Helper()
	if err := s.notify(); err != nil {
		s.t.Fatal(err)
	}
}

func (s *shop) query(sql string) string {
	s.t.Helper()
	var value string
	if err := s.pool.QueryRow(s.t.Context(), "SELECT coalesce(("+sql+")::text, 'NULL')").Scan(&value); err != nil {
		s.t.Fatal(err)
	}
	return value
}

func (s *shop) has(key billing.Key, want bool, when string) {
	s.t.Helper()
	if got, err := billing.NewEntitlements(s.store).Has(s.t.Context(), s.user, key, s.clock); err != nil || got != want {
		s.t.Errorf("%s: Has(%s) = %v, %v, want %v", when, key, got, err, want)
	}
}

func TestNewServiceChecksCapabilities(t *testing.T) {
	catalogue, err := billing.ReadCatalogue(strings.NewReader(stubProducts))
	if err != nil {
		t.Fatal(err)
	}
	for _, can := range []billing.Capabilities{{Recurring: true}, {Single: true}} {
		_, err := billing.NewService(billing.Config{Catalogue: catalogue, Providers: []billing.Provider{&stub{can: can}}})
		if !errors.Is(err, billing.ErrUnsupported) {
			t.Errorf("NewService() with %+v: %v, want ErrUnsupported", can, err)
		}
	}
}

func TestStart(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	start := func(product string) (string, error) { return s.Start(t.Context(), s.user, "stub", product) }

	for _, c := range [][2]string{{"stub", "nothing"}, {"stub", "old"}, {"switched_off", "sub"}, {"unknown", "sub"}} {
		if _, err := s.Start(t.Context(), s.user, c[0], c[1]); !errors.Is(err, billing.ErrNotForSale) {
			t.Errorf("Start(%v) = %v, want ErrNotForSale", c, err)
		}
	}
	url, err := start("sub")
	o := s.stub.order
	if err != nil || url != "https://stub.example/"+o.Checkout {
		t.Errorf("Start() = %q, %v", url, err)
	}
	if o.Plan != "P-1" || o.Title != "Premium" || o.Price != (billing.Money{Minor: 599, Currency: "USD"}) ||
		o.ReturnURL != "https://play.example/store?checkout="+o.Checkout+"&result=returned" ||
		o.CancelURL != "https://play.example/store?checkout="+o.Checkout+"&result=cancelled" {
		t.Errorf("order = %+v", o)
	}
	if again, err := start("sub"); err != nil || again != url || s.stub.orders != 1 {
		t.Errorf("trying again gave %q, %v after %d orders; want the same page", again, err, s.stub.orders)
	}
	s.clock = s.clock.Add(time.Hour)
	if later, err := start("sub"); err != nil || later == url {
		t.Errorf("an hour later: %q, %v; want a new page", later, err)
	}

	s.stub.fail = errors.New("down")
	if _, err := start("flag"); !errors.Is(err, s.stub.fail) {
		t.Errorf("provider down: %v", err)
	}
	if got := s.query("SELECT status FROM checkouts WHERE product_key = 'flag' AND provider_ref IS NULL"); got != "open" {
		t.Errorf("checkout without an answer is %s", got)
	}
}

// PayPal may refuse the second of two requests for the same payment at the same moment.
func TestStartWaitsForAFasterCall(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	const page = "https://stub.example/faster"
	s.stub.fail = errors.New("in progress")
	s.stub.busy = func(o billing.Order) {
		if err := s.store.AttachCheckout(t.Context(), o.Checkout, "ref", page); err != nil {
			t.Error(err)
		}
	}
	if url, err := s.Start(t.Context(), s.user, "stub", "flag"); err != nil || url != page {
		t.Errorf("Start() = %q, %v, want the page of the faster call", url, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	s.stub.busy = func(billing.Order) { cancel() }
	if _, err := s.Start(ctx, s.user, "stub", "sub"); !errors.Is(err, s.stub.fail) {
		t.Errorf("Start() = %v, want the provider's error", err)
	}
}

func TestStartRefusesWhatThePlayerHas(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	paid := billing.State{Status: billing.Paid, PaidAt: s.clock}
	for product, want := range map[string]error{"sub": billing.ErrAlreadyOwned, "flag": billing.ErrAlreadyOwned, "pass": nil} {
		s.buy(product, paid)
		s.mustNotify()
		if _, err := s.Start(t.Context(), s.user, "stub", product); !errors.Is(err, want) {
			t.Errorf("buying %s again: %v, want %v", product, err, want)
		}
	}
}

func TestSubscriptionLife(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	first := s.clock
	s.buy("sub", billing.State{Status: billing.Paid, PaidAt: first, RenewsAt: first.AddDate(0, 1, 0)})
	order := s.stub.order
	s.mustNotify()
	s.has(billing.NationPick, true, "subscribed")

	s.clock = first.AddDate(0, 1, 0)
	s.has(billing.NationPick, false, "period over, renewal not reported")
	// The notification about the renewal is lost.
	s.report(order, billing.State{Status: billing.Paid, PaidAt: s.clock, RenewsAt: first.AddDate(0, 2, 0)})
	if report, err := s.Reconcile(t.Context(), 10); err != nil || report != (billing.Report{Checkouts: 1}) {
		t.Errorf("Reconcile() = %+v, %v", report, err)
	}
	s.has(billing.NationPick, true, "renewed")

	s.report(order, billing.State{Status: billing.Canceled, PaidAt: s.clock})
	s.mustNotify()
	s.has(billing.NationPick, true, "cancelled, but paid for")
	s.clock = s.clock.AddDate(0, 1, 0)
	s.has(billing.NationPick, false, "cancelled and over")
	if got := s.query("SELECT status || ' ' || (SELECT count(*) FROM entitlements) FROM subscriptions"); got != "canceled 1" {
		t.Errorf("subscription and grants: %s", got)
	}
}

func TestDisputeWonGivesBack(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	paid := billing.State{Status: billing.Paid, PaidAt: s.clock}
	s.buy("flag", paid)
	s.mustNotify()
	disputed := paid
	disputed.Reversal = billing.Disputed
	s.clock = s.clock.Add(time.Hour)
	s.report(s.stub.order, disputed)
	s.mustNotify()
	s.has(billing.Cosmetic, false, "disputed")
	s.clock = s.clock.Add(time.Hour)
	s.report(s.stub.order, paid)
	s.mustNotify()
	s.has(billing.Cosmetic, true, "won")
	if got := s.query("SELECT status FROM purchases WHERE ends_at IS NULL"); got != "paid" {
		t.Errorf("purchase is %s", got)
	}
}

func TestPrepaidPeriodsFollowEachOther(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	start := s.clock
	paid := billing.State{Status: billing.Paid, PaidAt: s.clock}
	for range 2 {
		s.buy("pass", paid)
		s.mustNotify()
		s.clock = s.clock.Add(24 * time.Hour)
	}
	s.clock = start.AddDate(0, 0, 60).Add(-time.Minute)
	s.has(billing.InfiniteMatch, true, "at the end of the second period")
	s.clock = s.clock.Add(time.Minute)
	s.has(billing.InfiniteMatch, false, "after both periods")

	s.buy("pass", paid)
	s.mustNotify()
	s.has(billing.InfiniteMatch, true, "renewed after a break")
}

// An answer that was read before a newer one was stored must not win, however late it arrives.
func TestSlowOldAnswerLoses(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	paid := billing.State{Status: billing.Paid, PaidAt: s.clock}
	s.buy("flag", paid)
	order := s.stub.order
	oldEvent := s.stub.event
	read, release := make(chan struct{}), make(chan struct{})
	paid.Checkout, paid.Amount = order.Checkout, order.Price
	refunded := paid
	refunded.Reversal = billing.Refunded
	s.stub.read = func() (billing.State, error) {
		s.stub.mu.Lock()
		s.stub.read = func() (billing.State, error) { return refunded, nil }
		s.stub.mu.Unlock()
		close(read)
		// Ends without a limit: the test closes release, and has a limit itself.
		<-release
		return paid, nil
	}
	slow := make(chan error, 1)
	go func() { slow <- s.notify() }()
	wait.Receive(t, time.Minute, "the provider to be asked", read)
	s.stub.event = billing.Event{ID: "newer", Hint: oldEvent.Hint}
	s.mustNotify()
	close(release)
	if err := wait.Receive(t, time.Minute, "the slow answer to be taken", slow); err != nil {
		t.Fatal(err)
	}
	s.has(billing.Cosmetic, false, "refunded while the old answer was on its way")
	if got := s.query("SELECT status FROM purchases"); got != "refunded" {
		t.Errorf("purchase is %s, want refunded", got)
	}
}

func TestCaptureOnlyWhatWeSold(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	id := s.buy("flag", billing.State{Status: billing.Approved, Problem: "it pays someone else"})
	s.mustNotify()
	if s.stub.captures != 0 || !strings.Contains(s.logs.String(), "payment not taken") {
		t.Errorf("captured %d times, log %s", s.stub.captures, &s.logs)
	}

	s.clock = s.clock.Add(time.Second)
	s.report(s.stub.order, billing.State{Status: billing.Approved})
	s.mustNotify()
	if got := s.query("SELECT status FROM checkouts"); s.stub.captures != 1 || got != "open" {
		t.Errorf("captured %d times and the checkout is %s; want one try and an open checkout", s.stub.captures, got)
	}
	s.clock = s.clock.Add(time.Second)
	s.report(s.stub.order, billing.State{Status: billing.Approved})
	s.stub.fail = errors.New("down")
	if err := s.notify(); !errors.Is(err, s.stub.fail) || !strings.Contains(err.Error(), id) {
		t.Errorf("capture failed: Notify() = %v", err)
	}

	s.stub.fail, s.stub.captures = nil, 0
	if _, err := s.pool.Exec(t.Context(), "DELETE FROM users"); err != nil {
		t.Fatal(err)
	}
	s.mustNotify()
	if s.stub.captures != 0 {
		t.Error("took money from a deleted account")
	}
	s.report(s.stub.order, billing.State{Status: billing.Paid, PaidAt: s.clock})
	s.mustNotify()
	if got := s.query("SELECT count(*) || ' ' || (SELECT count(*) FROM entitlements) FROM purchases WHERE user_id IS NULL"); got != "1 0" {
		t.Errorf("purchases and grants of a deleted account: %s, want 1 0", got)
	}
}

func TestEventsAboutSomethingElse(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	id := s.buy("flag", billing.State{Status: billing.Paid, PaidAt: s.clock})
	if _, err := s.pool.Exec(t.Context(), `INSERT INTO checkouts (id, provider, product_key, amount_minor, currency)
		VALUES ('00000000-0000-4000-8000-00000000000a', 'other', 'flag', 1, 'USD')`); err != nil {
		t.Fatal(err)
	}
	for name, hint := range map[string]billing.Hint{
		"nothing":                 {},
		"unknown payment":         {Ref: "x"},
		"no UUID":                 {Ref: "x", Checkout: "x"},
		"unknown checkout":        {Ref: "x", Checkout: "00000000-0000-4000-8000-000000000000"},
		"another provider's":      {Ref: "x", Checkout: "00000000-0000-4000-8000-00000000000a"},
		"checkout with other ref": {Ref: "x", Checkout: id},
	} {
		s.stub.event = billing.Event{ID: name, Hint: hint}
		s.mustNotify()
	}
	if got := s.query("SELECT count(*) || ' ' || (SELECT count(*) FROM purchases) FROM billing_events WHERE processed_at IS NOT NULL"); got != "6 0" {
		t.Errorf("processed events and purchases: %s, want 6 0", got)
	}
	s.stub.event = billing.Event{ID: "only our ID", Hint: billing.Hint{Checkout: id}}
	s.mustNotify()
	s.has(billing.Cosmetic, true, "found by our own ID")
	if err := s.Notify(t.Context(), "unknown", nil, nil); !errors.Is(err, billing.ErrUnknownProvider) {
		t.Errorf("unknown provider: %v", err)
	}
}

func TestForgottenPayments(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.buy("flag", billing.State{Status: billing.Paid, PaidAt: s.clock})
	unknown := func() (billing.State, error) { return billing.State{}, billing.ErrUnknownPayment }
	s.stub.read = unknown
	s.mustNotify()
	if got := s.query("SELECT status || ' ' || provider_status FROM checkouts"); got != "open unknown" {
		t.Errorf("checkout is %s", got)
	}
	s.report(s.stub.order, billing.State{Status: billing.Paid, PaidAt: s.clock})
	s.stub.event.ID = "paid"
	s.mustNotify()
	s.stub.read = unknown
	s.stub.event.ID = "forgotten"
	if err := s.notify(); !errors.Is(err, billing.ErrUnknownPayment) {
		t.Errorf("a paid sale disappeared: %v, want an error", err)
	}
	s.has(billing.Cosmetic, true, "the provider forgot a paid sale")
}

func TestReconcile(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.stub.fail = errors.New("down")
	if _, err := s.Start(t.Context(), s.user, "stub", "flag"); err == nil {
		t.Fatal("want a failed start")
	}
	s.stub.fail = nil
	reconcile := func(want billing.Report) {
		t.Helper()
		if got, err := s.Reconcile(t.Context(), 10); err != nil || got != want {
			t.Errorf("Reconcile() = %+v, %v, want %+v", got, err, want)
		}
	}
	reconcile(billing.Report{})
	s.clock = s.clock.Add(73 * time.Hour)
	reconcile(billing.Report{Checkouts: 1})
	if got := s.query("SELECT status || (next_check_at IS NULL) FROM checkouts"); got != "expiredtrue" {
		t.Errorf("a checkout that the provider never knew is %s", got)
	}

	s.buy("sub", billing.State{})
	s.stub.read = func() (billing.State, error) { return billing.State{}, errors.New("down") }
	if _, err := s.store.SaveBillingEvent(t.Context(), store.BillingEvent{Provider: "stub", ID: "odd", Payload: []byte("[]")}, s.clock); err != nil {
		t.Fatal(err)
	}
	s.clock = s.clock.Add(10 * time.Minute)
	reconcile(billing.Report{Events: 1, Checkouts: 1, Failed: 2})
	reconcile(billing.Report{}) // Not before a pause.
	if !strings.Contains(s.logs.String(), "payment not checked") {
		t.Error("the failure is not in the log")
	}

	if _, err := s.pool.Exec(t.Context(), "UPDATE checkouts SET product_key = 'removed' WHERE product_key = 'sub'"); err != nil {
		t.Fatal(err)
	}
	s.report(s.stub.order, billing.State{Status: billing.Paid, PaidAt: s.clock})
	if err := s.notify(); err == nil || !strings.Contains(err.Error(), "removed") {
		t.Errorf("product missing from the catalogue: %v, want an error that names it", err)
	}
}

func TestDeletedAccountIsNotCharged(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.buy("sub", billing.State{Status: billing.Paid, PaidAt: s.clock})
	s.mustNotify()
	// The account goes while a check that loaded the checkout before is still reading.
	read := s.stub.read
	s.stub.read = func() (billing.State, error) {
		if s.user != "" {
			if err := s.store.DeleteUser(t.Context(), s.user); err != nil {
				t.Error(err)
			}
			s.user = ""
		}
		return read()
	}
	s.stub.event.ID, s.stub.fail = "again", errors.New("down")
	if err := s.notify(); !errors.Is(err, s.stub.fail) || s.stub.cancels != 1 {
		t.Errorf("Notify() = %v after %d tries to cancel, want the provider's error after one", err, s.stub.cancels)
	}
	// The provider agrees, but still calls the subscription live. We ask again another day.
	s.stub.fail = nil
	s.mustNotify()
	if s.stub.cancels != 2 {
		t.Errorf("%d tries to cancel, want 2", s.stub.cancels)
	}
	s.clock = s.clock.Add(24 * time.Hour)
	if report, err := s.Reconcile(t.Context(), 10); err != nil || report != (billing.Report{Checkouts: 1}) || s.stub.cancels != 3 {
		t.Errorf("Reconcile() = %+v, %v after %d tries to cancel, want a third", report, err, s.stub.cancels)
	}
	// Someone else's subscription is not ours to cancel.
	s.stub.read = func() (billing.State, error) {
		return billing.State{Status: billing.Paid, PaidAt: s.clock, Checkout: "another"}, nil
	}
	s.stub.event.ID = "foreign"
	s.mustNotify()
	if s.stub.cancels != 3 {
		t.Error("a subscription that belongs to another checkout was cancelled")
	}
}

func TestMismatchIsLogged(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.buy("flag", billing.State{Status: billing.Paid, PaidAt: s.clock, Problem: "it pays someone else"})
	s.mustNotify()
	if got := s.query("SELECT status FROM checkouts"); got != "mismatch" || !strings.Contains(s.logs.String(), "someone has to look at it") {
		t.Errorf("checkout is %s, log: %s", got, &s.logs)
	}
	s.has(billing.Cosmetic, false, "mismatch")
}

func TestGivesUpWhenAlwaysStale(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	id := s.buy("flag", billing.State{})
	s.stub.read = func() (billing.State, error) {
		_, err := s.pool.Exec(context.Background(), "UPDATE checkouts SET version = version + 1")
		return billing.State{Status: billing.Waiting, Checkout: id}, err
	}
	if err := s.notify(); err == nil || !strings.Contains(err.Error(), "too often") {
		t.Errorf("Notify() = %v, want to give up", err)
	}
}

func TestDatabaseErrors(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.buy("flag", billing.State{Status: billing.Paid, PaidAt: s.clock})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, startErr := s.Start(ctx, s.user, "stub", "sub")
	_, passErr := s.Start(ctx, s.user, "stub", "pass")
	_, reconcileErr := s.Reconcile(ctx, 1)
	for name, err := range map[string]error{
		"start": startErr, "start without owning": passErr, "reconcile": reconcileErr, "notify": s.Notify(ctx, "stub", nil, nil),
	} {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v, want the database error", name, err)
		}
	}
	// The connection breaks between two steps.
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	state, _ := s.stub.read()
	s.stub.read = func() (billing.State, error) { cancel(); return state, nil }
	if err := s.Notify(ctx, "stub", nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("settling: %v, want the database error", err)
	}
	s.has(billing.Cosmetic, false, "settling failed")
}
