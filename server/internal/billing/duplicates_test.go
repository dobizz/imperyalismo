package billing_test

import (
	"bytes"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/billing/billingtest"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

const tillProducts = `{"products": [
	{"key": "premium", "title": "Premium", "price": {"minor": 599, "currency": "USD"}, "recurring": true,
		"period": {"months": 1}, "grants": [{"key": "nation_pick"}, {"key": "infinite_match"}], "providers": {"cashier": "P-1"}},
	{"key": "small", "title": "Small", "price": {"minor": 299, "currency": "USD"}, "recurring": true,
		"period": {"months": 1}, "grants": [{"key": "nation_pick"}], "providers": {"cashier": "P-2"}},
	{"key": "pass", "title": "Pass", "price": {"minor": 699, "currency": "USD"},
		"period": {"days": 30}, "grants": [{"key": "nation_pick"}, {"key": "infinite_match"}], "providers": {"cashier": ""}},
	{"key": "flag", "title": "Flag", "price": {"minor": 100, "currency": "USD"},
		"grants": [{"key": "cosmetic", "item": "flag"}], "providers": {"cashier": ""}}]}`

// till is a shop with the stand-in that has payment pages, so that several of them can be open at once. It has two servers on
// one database.
type till struct {
	t       *testing.T
	servers [2]*billing.Service
	cashier *billingtest.Cashier
	pool    *pgxpool.Pool
	store   *store.Store
	user    store.UserID

	mu    sync.Mutex
	clock time.Time
	logs  bytes.Buffer
}

const pages = "https://cashier.example"

// newTill returns a shop whose provider cannot close a page, as PayPal cannot.
func newTill(t *testing.T) *till {
	t.Helper()
	s := &till{t: t, cashier: billingtest.NewCashier(pages), pool: storetest.New(t), clock: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	s.cashier.CannotClose = true
	s.store = store.New(s.pool)
	catalogue, err := billing.ReadCatalogue(strings.NewReader(tillProducts))
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(&s.logs, nil))
	for i := range s.servers {
		if s.servers[i], err = billing.NewService(billing.Config{
			Store: s.store, Catalogue: catalogue, Providers: []billing.Provider{s.cashier}, PublicURL: "https://play.example", Logger: logger, Now: s.now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	user, err := s.store.SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "alice"}, "")
	if err != nil {
		t.Fatal(err)
	}
	s.user = user.ID
	return s
}

func (s *till) now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clock
}

func (s *till) advance(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = s.clock.Add(d)
}

// open starts a sale and returns its payment, whose page the player keeps open.
func (s *till) open(product string) billing.Ref {
	s.t.Helper()
	url, err := s.servers[0].Start(s.t.Context(), s.user, "cashier", product)
	if err != nil {
		s.t.Fatal(err)
	}
	return billing.Ref{ID: strings.TrimPrefix(url, pages+"/pay/"), Recurring: product == "premium" || product == "small"}
}

// openTwice opens a page, and another one after the time in which the first is given out again.
func (s *till) openTwice(product string) (first, second billing.Ref) {
	s.t.Helper()
	first = s.open(product)
	s.advance(2 * time.Hour)
	return first, s.open(product)
}

// pay is what the player does on the page. Nobody hears of it yet.
func (s *till) pay(ref billing.Ref) { s.cashier.Do(ref, billingtest.Pay, s.now()) }

// tell delivers the news about payments, and all of it once more.
func (s *till) tell(refs ...billing.Ref) {
	s.t.Helper()
	for range 2 {
		for _, ref := range refs {
			header, body := s.cashier.Notification(ref, billingtest.Pay)
			for _, server := range s.servers { // The same event at each.
				if err := server.Notify(s.t.Context(), "cashier", header, body); err != nil {
					s.t.Fatal(err)
				}
			}
		}
	}
}

func (s *till) statuses(refs ...billing.Ref) string {
	s.t.Helper()
	var list []string
	for _, ref := range refs {
		state, err := s.cashier.Read(s.t.Context(), ref)
		if err != nil {
			s.t.Fatal(err)
		}
		list = append(list, string(state.Status))
	}
	return strings.Join(list, " ")
}

func (s *till) count(table string) (n int) {
	s.t.Helper()
	if err := s.pool.QueryRow(s.t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func (s *till) has(key billing.Key, want bool, when string) {
	s.t.Helper()
	if got, err := billing.NewEntitlements(s.store).Has(s.t.Context(), s.user, key, s.now()); err != nil || got != want {
		s.t.Errorf("%s: Has(%s) = %v, %v, want %v", when, key, got, err, want)
	}
}

// Two tabs, on two servers.
func TestStartAtTheSameMoment(t *testing.T) {
	t.Parallel()
	for _, product := range []string{"premium", "pass", "flag"} {
		s := newTill(t)
		urls := make([]string, 8)
		var wg sync.WaitGroup
		for i := range urls {
			wg.Go(func() {
				var err error
				if urls[i], err = s.servers[i%2].Start(t.Context(), s.user, "cashier", product); err != nil {
					t.Error(err)
				}
			})
		}
		wait.Done(t, time.Minute, "the payment pages", wg.Wait)
		slices.Sort(urls)
		if n := len(slices.Compact(urls)); n != 1 || s.count("checkouts") != 1 {
			t.Errorf("%s: %d payment pages and %d checkouts, want one", product, n, s.count("checkouts"))
		}
	}
}

// checkout returns the ID of the checkout that a payment belongs to.
func checkout(ref billing.Ref) string { return strings.TrimPrefix(ref.ID, "bill-") }

// sale returns what the store shows about a payment.
func (s *till) sale(ref billing.Ref) billing.SaleView {
	s.t.Helper()
	o, err := s.servers[0].Overview(s.t.Context(), s.user)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, sale := range o.Sales {
		if sale.ID == checkout(ref) {
			return sale
		}
	}
	s.t.Fatalf("the store does not show %s", ref.ID)
	return billing.SaleView{}
}

func (s *till) wantSale(ref billing.Ref, status string, duplicate bool) {
	s.t.Helper()
	if sale := s.sale(ref); sale.Status != status || sale.Duplicate != duplicate {
		s.t.Errorf("sale = %+v, want %s, duplicate %v", sale, status, duplicate)
	}
}

// refunds returns how often somebody was asked to decide about a refund.
func (s *till) refunds() int { return strings.Count(s.logs.String(), "decide about a refund") }

func (s *till) reconcile() billing.Report {
	s.t.Helper()
	report, err := s.servers[0].Reconcile(s.t.Context(), 100)
	if err != nil {
		s.t.Fatal(err)
	}
	return report
}

func TestOnlyOneOfTwoSubscriptionsRenews(t *testing.T) {
	t.Parallel()
	for _, order := range [][2]int{{0, 1}, {1, 0}} {
		s := newTill(t)
		start := s.now()
		var refs [2]billing.Ref
		refs[0], refs[1] = s.openTwice("premium")
		kept, extra := refs[order[0]], refs[order[1]]
		s.pay(kept)
		s.pay(extra)
		s.tell(kept, extra)
		if got := s.statuses(kept, extra); got != "paid canceled" {
			t.Errorf("news in the order %v: the subscriptions are %s, want only the first to renew", order, got)
		}
		s.wantSale(kept, "active", false)
		s.wantSale(extra, "canceled", true)
		if n := s.refunds(); n != 1 {
			t.Errorf("somebody was asked %d times about a refund, want once", n)
		}
		// What was paid is not added up. The time after the first month needs a renewal.
		s.advance(start.AddDate(0, 1, 0).Add(2 * time.Hour).Sub(s.now()))
		s.has(billing.NationPick, false, "after the month that both paid for")
		s.pay(kept)
		s.tell(kept)
		s.has(billing.NationPick, true, "renewed")
	}
}

// Two servers hear of two payments at the same moment.
func TestDuplicatesAtTheSameMoment(t *testing.T) {
	t.Parallel()
	for product, want := range map[string]string{"premium": "canceled paid", "flag": "approved paid"} {
		s := newTill(t)
		var refs [2]billing.Ref
		refs[0], refs[1] = s.openTwice(product)
		var wg sync.WaitGroup
		for i, ref := range refs {
			s.pay(ref)
			header, body := s.cashier.Notification(ref, billingtest.Pay)
			wg.Go(func() {
				if err := s.servers[i].Notify(t.Context(), "cashier", header, body); err != nil {
					t.Error(err)
				}
			})
		}
		wait.Done(t, time.Minute, "the two notifications", wg.Wait)
		// The one that had to wait for the other is looked at again.
		s.advance(15 * time.Minute)
		s.reconcile()
		got := strings.Fields(s.statuses(refs[0], refs[1]))
		slices.Sort(got)
		if strings.Join(got, " ") != want {
			t.Errorf("%s: the payments are %s, want %s", product, got, want)
		}
		if n := s.count("checkouts WHERE duplicate_at IS NOT NULL"); n != 1 {
			t.Errorf("%s: %d duplicates, want 1", product, n)
		}
	}
}

func TestRefundOfOneOfTwoSubscriptions(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		first, second bool // Which of them is refunded.
		has           bool
	}{
		{"the duplicate", false, true, true},
		{"the one that is kept", true, false, true},
		{"both", true, true, false},
	} {
		s := newTill(t)
		first, second := s.openTwice("premium")
		s.pay(first)
		s.pay(second)
		s.tell(first, second)
		for ref, refunded := range map[billing.Ref]bool{first: c.first, second: c.second} {
			if refunded {
				s.cashier.Do(ref, billingtest.GiveBack, s.now())
				s.tell(ref)
			}
		}
		s.has(billing.NationPick, c.has, c.name+" is refunded")
		s.advance(32 * 24 * time.Hour)
		s.has(billing.NationPick, false, c.name+" is refunded and the paid time is over")
		if s.statuses(second) != "canceled" {
			t.Errorf("%s is refunded: the duplicate is %s", c.name, s.statuses(second))
		}
	}
}

// The provider does not answer when the duplicate has to be cancelled.
func TestDuplicateIsCancelledLater(t *testing.T) {
	t.Parallel()
	s := newTill(t)
	first, second := s.openTwice("premium")
	s.pay(first)
	s.tell(first)
	s.pay(second)
	s.cashier.CannotCancel = true
	header, body := s.cashier.Notification(second, billingtest.Pay)
	if err := s.servers[0].Notify(t.Context(), "cashier", header, body); err == nil {
		t.Error("Notify() succeeded, so the provider would not send it again")
	}
	s.wantSale(second, "active", true)
	s.cashier.CannotCancel = false
	s.advance(11 * time.Minute)
	s.reconcile()
	s.wantSale(second, "canceled", true)
	if s.statuses(first, second) != "paid canceled" || s.refunds() != 1 {
		t.Errorf("the subscriptions are %s after %d questions about a refund", s.statuses(first, second), s.refunds())
	}
}

// The second subscription is approved, but the money is still on its way.
func TestPendingDuplicateIsCancelled(t *testing.T) {
	t.Parallel()
	s := newTill(t)
	first, second := s.openTwice("premium")
	s.pay(first)
	s.tell(first)
	s.cashier.Do(second, billingtest.Hold, s.now())
	s.tell(second)
	if got := s.statuses(first, second); got != "paid canceled" {
		t.Errorf("the subscriptions are %s", got)
	}
}

func TestNothingIsTakenTwiceForEver(t *testing.T) {
	t.Parallel()
	s := newTill(t)
	first, second := s.openTwice("flag")
	s.pay(first)
	s.pay(second)
	s.tell(second, first)
	if got := s.statuses(second, first); s.count("purchases") != 1 || got != "paid approved" {
		t.Errorf("%d payments were taken for one flag, which are %s; want 1", s.count("purchases"), got)
	}
	s.wantSale(second, "paid", false)
	s.wantSale(first, "expired", true)
	if s.refunds() != 0 {
		t.Error("nothing was taken, and somebody is asked about a refund")
	}
	// Nobody expects the old agreement to cost anything once the first payment went back.
	s.cashier.Do(second, billingtest.GiveBack, s.now())
	s.tell(second, first)
	s.has(billing.Cosmetic, false, "refunded")
	if got := s.statuses(first); got != "approved" {
		t.Errorf("after a refund of the other one it is %s", got)
	}
	// Buying it again is no problem.
	third := s.open("flag")
	s.pay(third)
	s.tell(third)
	s.has(billing.Cosmetic, true, "bought again")
}

// A provider without Capture has the money before we hear of it.
func TestPaidTwiceForEver(t *testing.T) {
	t.Parallel()
	s := newTill(t)
	first, second := s.openTwice("flag")
	for _, ref := range []billing.Ref{first, second} {
		s.pay(ref)
		if err := s.cashier.Capture(t.Context(), ref); err != nil {
			t.Fatal(err)
		}
	}
	s.tell(first, second)
	s.wantSale(first, "paid", false)
	s.wantSale(second, "paid", true)
	if s.refunds() != 1 {
		t.Errorf("somebody was asked %d times about a refund, want once", s.refunds())
	}
	s.cashier.Do(second, billingtest.GiveBack, s.now())
	s.tell(second)
	s.has(billing.Cosmetic, true, "the duplicate is refunded")
}

// As long as the first payment is not final, the second one waits.
func TestCaptureWaitsForAPendingPayment(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		then billingtest.Happening
		want string
	}{{"final", billingtest.Pay, "paid approved"}, {"nothing", billingtest.Lapse, "expired paid"}} {
		s := newTill(t)
		first, second := s.openTwice("flag")
		s.cashier.Do(first, billingtest.Hold, s.now())
		s.tell(first)
		s.pay(second)
		s.tell(second)
		if got := s.statuses(first, second); got != "pending approved" {
			t.Errorf("the payments are %s", got)
		}
		s.cashier.Do(first, c.then, s.now())
		s.tell(first)
		s.advance(time.Hour)
		s.reconcile()
		if got := s.statuses(first, second); got != c.want {
			t.Errorf("the first becomes %s: the payments are %s, want %s", c.name, got, c.want)
		}
	}
}

// Products that give the same in part or for a time only.
func TestSalesThatOverlap(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		first, second string
		cancelFirst   bool
		want          string // Of the second payment.
		duplicate     bool
	}{
		{"a pass during a subscription", "premium", "pass", false, "approved", true},
		{"a pass in the rest of a cancelled subscription", "premium", "pass", true, "approved", true},
		{"a pass during a subscription for a part", "small", "pass", false, "paid", false},
		{"a second pass", "pass", "pass", false, "paid", false},
		{"a subscription for a part of another", "premium", "small", false, "canceled", true},
		{"a subscription for more than another", "small", "premium", false, "paid", false},
		{"a subscription during a pass, which ends", "pass", "premium", false, "paid", false},
		{"a subscription in the rest of a cancelled one", "premium", "premium", true, "paid", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newTill(t)
			first := s.open(c.first)
			s.advance(2 * time.Hour)
			second := s.open(c.second)
			s.pay(first)
			s.tell(first)
			if c.cancelFirst {
				if err := s.servers[0].Cancel(t.Context(), s.user, checkout(first)); err != nil {
					t.Fatal(err)
				}
			}
			s.pay(second)
			s.tell(second)
			if got := s.statuses(second); got != c.want || s.sale(second).Duplicate != c.duplicate {
				t.Errorf("the second payment is %s and the sale %+v, want %s, duplicate %v", got, s.sale(second), c.want, c.duplicate)
			}
			s.has(billing.NationPick, true, "with both")
		})
	}
}

func TestOldPagesAreClosed(t *testing.T) {
	t.Parallel()
	s := newTill(t)
	s.cashier.CannotClose = false
	first, second := s.openTwice("premium")
	if got := s.statuses(first, second); got != "expired waiting" {
		t.Errorf("after a new page the two are %s", got)
	}
	s.wantSale(first, "expired", false)
	s.pay(second)
	s.tell(second)

	// Another page that is still open when one is paid.
	s = newTill(t)
	first, second = s.openTwice("flag")
	s.cashier.CannotClose = false
	s.pay(first)
	s.tell(first)
	if got := s.statuses(first, second); got != "paid expired" {
		t.Errorf("after paying one page the two are %s", got)
	}

	// More time can always be bought, so the other page may stay.
	s = newTill(t)
	first, second = s.openTwice("pass")
	s.cashier.CannotClose = false
	s.pay(first)
	s.tell(first)
	if got := s.statuses(first, second); got != "paid waiting" {
		t.Errorf("after paying one pass the two are %s", got)
	}
}

// The player paid on the old page, and nobody told us before they came back for a new one.
func TestStartFindsLostPayment(t *testing.T) {
	t.Parallel()
	for _, product := range []string{"premium", "flag"} {
		s := newTill(t)
		ref := s.open(product)
		s.pay(ref)
		s.advance(2 * time.Hour)
		if _, err := s.servers[0].Start(t.Context(), s.user, "cashier", product); !errors.Is(err, billing.ErrAlreadyOwned) {
			t.Errorf("%s: Start() = %v, want ErrAlreadyOwned", product, err)
		}
		if got := s.statuses(ref); got != "paid" {
			t.Errorf("%s: the payment is %s", product, got)
		}
	}
}

// A server that stopped while it took the money must not let another payment through before the first is looked at.
func TestCaptureAfterACrash(t *testing.T) {
	t.Parallel()
	s := newTill(t)
	first, second := s.openTwice("flag")
	s.pay(first)
	s.pay(second)
	c, err := s.store.Checkout(t.Context(), checkout(first))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.ClaimCapture(t.Context(), c, s.now(), s.now().Add(10*time.Minute), s.now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	s.tell(second)
	if got := s.statuses(first, second); got != "approved approved" {
		t.Errorf("the payments are %s, want both to wait", got)
	}
	s.advance(11 * time.Minute)
	s.reconcile()
	s.advance(11 * time.Minute)
	s.reconcile()
	if got := s.statuses(first, second); s.count("purchases") != 1 || !strings.Contains(got, "approved") {
		t.Errorf("%d purchases, and the payments are %s; want one", s.count("purchases"), got)
	}
}
