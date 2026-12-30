package billing_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/httpapi"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

func (s *shop) overview() billing.Overview {
	s.t.Helper()
	o, err := s.Overview(s.t.Context(), s.user)
	if err != nil {
		s.t.Fatal(err)
	}
	return o
}

// sale returns the newest sale.
func (s *shop) sale() billing.SaleView {
	s.t.Helper()
	o := s.overview()
	if len(o.Sales) == 0 {
		s.t.Fatal("there is no sale")
	}
	return o.Sales[0]
}

func (s *shop) offer(product string) billing.Offer {
	s.t.Helper()
	for _, offer := range s.overview().Products {
		if offer.Key == product {
			return offer
		}
	}
	s.t.Fatalf("%s is not offered", product)
	return billing.Offer{}
}

func day(t *time.Time) string {
	if t == nil {
		return "none"
	}
	return t.UTC().Format(time.DateOnly)
}

func TestOverviewListsWhatIsForSale(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	o := s.overview()
	var keys []string
	for _, p := range o.Products {
		keys = append(keys, p.Key)
	}
	// In the order of the catalogue, without what is retired.
	if got := strings.Join(keys, " "); got != "sub premium agent pass flag" || !o.Open || len(o.Sales) != 0 || len(o.Has) != 0 {
		t.Errorf("Overview() = %+v", o)
	}
	encoded, err := json.Marshal(o.Products[0])
	want := `{"key":"sub","title":"Premium","price":{"minor":599,"currency":"USD","places":2},"recurring":true,"period":{"months":1,"days":0},` +
		`"gives":[{"key":"nation_pick","item":""}],"sellers":[{"key":"stub","title":"Stub Inc."}],"obstacle":"","covered_until":null}`
	if err != nil || string(encoded) != want {
		t.Errorf("a product is sent as %s, %v; want %s", encoded, err, want)
	}
}

// What the pages show at each point in the life of a subscription.
func TestOverviewOfASubscription(t *testing.T) {
	t.Parallel()
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	state := func(status billing.Status, reversal billing.Reversal) billing.State {
		return billing.State{Status: status, Reversal: reversal, PaidAt: start}
	}
	misfit := state(billing.Paid, billing.NotReversed)
	misfit.Problem = "odd"
	for _, c := range []struct {
		name              string
		news              billing.State
		at                time.Time
		status            string
		paidUntil, access string // Access is until when the player has what it gives, if they have it now.
		revoked, renews   bool
		obstacle          string
	}{
		{"not paid", billing.State{Status: billing.Waiting}, start, "open", "none", "", false, false, ""},
		{"pending", billing.State{Status: billing.Pending}, start, "pending", "none", "", false, true, "pending"},
		{"does not match", misfit, start, "mismatch", "none", "", false, true, ""},
		{"paid", state(billing.Paid, ""), start, "active", "2027-02-01", "2027-02-01", false, true, "owned"},
		{"no news of the renewal", state(billing.Paid, ""), end.Add(time.Hour), "active", "2027-02-01", "", false, true, "owned"},
		{"cancelled", state(billing.Canceled, ""), start, "canceled", "2027-02-01", "2027-02-01", false, false, "covered"},
		{"cancelled and over", state(billing.Canceled, ""), end, "canceled", "2027-02-01", "", false, false, ""},
		{"in grace", state(billing.PastDue, ""), end, "past_due", "2027-02-01", "2027-02-08", false, true, "owned"},
		{"after the grace", state(billing.PastDue, ""), end.AddDate(0, 0, 7), "past_due", "2027-02-01", "", false, true, "owned"},
		{"refunded", state(billing.Canceled, billing.Refunded), start, "canceled", "2027-02-01", "", true, false, ""},
		{"disputed", state(billing.Paid, billing.Disputed), start, "active", "2027-02-01", "", true, true, "owned"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newShop(t)
			id := s.buy("sub", c.news)
			s.mustNotify()
			s.clock = c.at
			sale := s.sale()
			access := ""
			if len(sale.Gives) == 1 && sale.Gives[0].State == "now" {
				access = day(sale.Gives[0].Until)
			}
			if sale.ID != id || sale.Title != "Premium" || sale.Seller != "Stub Inc." || sale.Price != (billing.Price{Money: billing.Money{Minor: 599, Currency: "USD"}, Places: 2}) || !sale.Recurring {
				t.Errorf("sale = %+v", sale)
			}
			if sale.Status != c.status || day(sale.PaidUntil) != c.paidUntil || access != c.access || sale.Revoked != c.revoked || sale.Renews != c.renews || sale.CanCancel != c.renews {
				t.Errorf("sale = %+v with access until %q", sale, access)
			}
			if has := s.overview().Has; (len(has) == 1) != (c.access != "") || len(has) == 1 && day(has[0].Until) != c.access {
				t.Errorf("the player has %+v, want it until %q", has, c.access)
			}
			// What the page says about buying again is what the server does.
			offer := s.offer("sub")
			want := map[string]error{"": nil, "owned": billing.ErrAlreadyOwned, "pending": billing.ErrPending, "covered": billing.ErrCovered}[c.obstacle]
			if _, err := s.Start(t.Context(), s.user, "stub", "sub"); offer.Obstacle != c.obstacle || !errors.Is(err, want) {
				t.Errorf("offer = %+v and Start() = %v, want %q", offer, err, c.obstacle)
			}
			if c.obstacle == "covered" && day(offer.CoveredUntil) != c.paidUntil {
				t.Errorf("covered until %s", day(offer.CoveredUntil))
			}
		})
	}
}

func TestNobodyPaysForWhatTheyHave(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	paid := billing.State{Status: billing.Paid, PaidAt: s.clock}
	want := func(when, product, obstacle, until string) {
		t.Helper()
		if o := s.offer(product); o.Obstacle != obstacle || day(o.CoveredUntil) != until {
			t.Errorf("%s: %s is %q until %s, want %q until %s", when, product, o.Obstacle, day(o.CoveredUntil), obstacle, until)
		}
	}
	// A pass adds to the one before, and the two follow each other without a gap.
	for range 2 {
		s.buy("pass", paid)
		s.mustNotify()
		want("with a pass", "pass", "", "none")
	}
	if sale := s.sale(); sale.Gives[0].State != "later" || day(&sale.Gives[0].From) != "2027-01-31" {
		t.Errorf("the second pass is %+v", sale)
	}
	want("with only a part of it", "premium", "", "none")
	s.buy("sub", paid)
	s.mustNotify()
	want("with a subscription for the rest", "premium", "covered", "2027-02-01")
	if has := s.overview().Has; len(has) != 2 || has[0].Key != billing.InfiniteMatch || day(has[0].Until) != "2027-03-02" {
		t.Errorf("the player has %+v, want both passes as one", has)
	}

	entitlements := billing.NewEntitlements(s.store)
	for _, key := range []billing.Key{billing.InfiniteMatch, billing.NationPick} {
		if err := entitlements.Grant(t.Context(), s.user, key, "support", s.clock, 0); err != nil {
			t.Fatal(err)
		}
	}
	want("given for ever", "premium", "covered", "none")
	want("given for ever", "pass", "covered", "none")
	s.buy("flag", billing.State{Status: billing.Pending})
	s.mustNotify()
	want("on its way", "flag", "pending", "none")
	s.report(s.stub.order, paid)
	s.mustNotify()
	want("bought", "flag", "owned", "none")
	if sale := s.sale(); sale.Status != "paid" || sale.PaidUntil != nil || sale.Renews || sale.Gives[0].Item.Item != "flag" {
		t.Errorf("a flag for ever is shown as %+v", sale)
	}
}

func TestOldAttemptsAreNotShown(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.buy("flag", billing.State{Status: billing.Failed})
	s.mustNotify()
	if sale := s.sale(); sale.Status != "failed" {
		t.Errorf("sale = %+v", sale)
	}
	s.clock = s.clock.AddDate(0, 0, 8)
	if o := s.overview(); len(o.Sales) != 0 {
		t.Errorf("after 8 days: %+v", o.Sales)
	}
}

func TestPlayerCancels(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	start := s.clock
	id := s.buy("premium", billing.State{Status: billing.Paid, PaidAt: start})
	order := s.stub.order
	s.mustNotify()
	cancel := func() error { return s.Cancel(t.Context(), s.user, id) }

	other, err := s.store.SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "bob"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"another player":    s.Cancel(t.Context(), other.ID, id),
		"no ID":             s.Cancel(t.Context(), s.user, "x"),
		"an unknown ID":     s.Cancel(t.Context(), s.user, "00000000-0000-4000-8000-000000000000"),
		"a single purchase": s.Cancel(t.Context(), s.user, s.buy("flag", billing.State{})),
	} {
		if !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", name, err)
		}
	}
	if s.stub.cancels != 0 {
		t.Errorf("the provider was asked %d times to cancel for somebody without that subscription", s.stub.cancels)
	}

	s.report(order, billing.State{Status: billing.Paid, PaidAt: start})
	s.stub.fail = errors.New("down")
	if err := cancel(); !errors.Is(err, s.stub.fail) {
		t.Errorf("provider down: %v", err)
	}
	s.stub.fail = nil
	if err := cancel(); !errors.Is(err, billing.ErrNotCancelled) || !s.overview().Sales[1].Renews {
		t.Errorf("the provider goes on charging: %v", err)
	}
	read := s.stub.read
	s.stub.read = func() (billing.State, error) { return billing.State{}, errors.New("no answer") }
	if err := cancel(); err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Errorf("the provider does not say what it did: %v", err)
	}
	s.stub.read = read

	s.report(order, billing.State{Status: billing.Canceled, PaidAt: start})
	for range 2 { // The second time changes nothing.
		if err := cancel(); err != nil {
			t.Fatal(err)
		}
	}
	if sale := s.overview().Sales[1]; sale.Status != "canceled" || sale.Renews || day(sale.PaidUntil) != "2027-02-01" {
		t.Errorf("sale = %+v", sale)
	}
	s.has(billing.NationPick, true, "cancelled, but paid for")
	s.clock = start.AddDate(0, 1, 0)
	s.has(billing.NationPick, false, "cancelled and over")
}

// While the provider is switched off, players still see what they bought, and that it cannot be cancelled here.
func TestClosedShop(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	id := s.buy("premium", billing.State{Status: billing.Paid, PaidAt: s.clock})
	s.mustNotify()
	closed, err := billing.NewService(billing.Config{Store: s.store, Now: func() time.Time { return s.clock }})
	if err != nil {
		t.Fatal(err)
	}
	o, err := closed.Overview(t.Context(), s.user)
	if err != nil || o.Open || len(o.Products) != 0 || len(o.Has) != 2 || len(o.Sales) != 1 {
		t.Fatalf("Overview() = %+v, %v", o, err)
	}
	if sale := o.Sales[0]; sale.Title != "premium" || sale.Seller != "stub" || !sale.Renews || sale.CanCancel {
		t.Errorf("sale = %+v", sale)
	}
	if _, err := closed.Start(t.Context(), s.user, "stub", "premium"); !errors.Is(err, billing.ErrClosed) {
		t.Errorf("Start() = %v", err)
	}
	if err := closed.Cancel(t.Context(), s.user, id); !errors.Is(err, billing.ErrClosed) {
		t.Errorf("Cancel() = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := closed.Overview(ctx, s.user); !errors.Is(err, context.Canceled) {
		t.Errorf("Overview() without a database: %v", err)
	}
}

func (s *site) get(path string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(s.t.Context(), http.MethodGet, path, nil)
	r.Header.Set("Cookie", "session=alice")
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w
}

func TestStoreRoutes(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	const page = "/api/billing/store"
	check := func(name string, w *httptest.ResponseRecorder, status int, body string) {
		t.Helper()
		if w.Code != status || !strings.Contains(w.Body.String(), body) {
			t.Errorf("%s: %d %s, want %d %s", name, w.Code, w.Body, status, body)
		}
	}
	signedOut := httptest.NewRecorder()
	s.handler.ServeHTTP(signedOut, httptest.NewRequestWithContext(t.Context(), http.MethodGet, page, nil))
	check("signed out", signedOut, 401, "not_signed_in")
	check("signed in", s.get(page), 200, `"open":true,"products":[{"key":"pass"`)

	header := http.Header{"Origin": {publicURL}, "Cookie": {"session=alice"}}
	cancel := func(id string) *httptest.ResponseRecorder {
		return s.post("/api/billing/checkouts/"+id+"/cancel", strings.NewReader("{}"), header)
	}
	c, _, err := s.store.CurrentCheckout(t.Context(), store.Checkout{User: s.user, Provider: "prepaid", Product: "pass", Plan: "P", AmountMinor: 500, Currency: "USD"}, time.Now(), time.Now(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	check("never reached the provider", cancel(c.ID), 404, "not_found")
	if err := s.store.AttachCheckout(t.Context(), c.ID, "invoice-x", ""); err != nil {
		t.Fatal(err)
	}
	check("other site", s.post("/api/billing/checkouts/"+c.ID+"/cancel", nil, http.Header{"Cookie": {"session=alice"}}), 403, "foreign_origin")
	s.world.SetDown(true)
	check("provider down", cancel(c.ID), 502, "unavailable")
	s.world.SetDown(false)
	check("cancelled", cancel(c.ID), 200, `"sales":[{"id":"`+c.ID)

	// A sanction keeps nobody from seeing and stopping what they pay for, but they cannot buy.
	if _, err := s.pool.Exec(t.Context(), "INSERT INTO sanctions (user_id, kind, reason) VALUES ($1, 'ban', 'test')", s.user); err != nil {
		t.Fatal(err)
	}
	check("banned", s.get(page), 200, c.ID)
	check("banned and cancelling", cancel(c.ID), 200, c.ID)
	check("banned and buying", s.order(`{"product":"pass","provider":"prepaid"}`), 401, "not_signed_in")

	for name, query := range map[string]string{
		"pending": "UPDATE checkouts SET status = 'pending', plan_ref = NULL",
		"covered": "INSERT INTO entitlements (user_id, key, source) SELECT id, 'nation_pick', 'support' FROM users",
	} {
		s := newSite(t)
		if name == "pending" {
			check("start", s.order(`{"product":"pass","provider":"prepaid"}`), 201, "url")
		}
		if _, err := s.pool.Exec(t.Context(), query); err != nil {
			t.Fatal(err)
		}
		check(name, s.order(`{"product":"pass","provider":"prepaid"}`), 409, name)
	}
	closed, err := billing.NewService(billing.Config{Store: s.store, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(t.Context(), "DELETE FROM sanctions"); err != nil {
		t.Fatal(err)
	}
	login := auth.New(auth.Config{PublicURL: publicURL}, s.store, slog.New(slog.DiscardHandler))
	s.handler = httpapi.NewHandler(s.pool, publicURL, billing.NewRoutes(closed, login))
	check("closed", s.get(page), 200, `{"open":false,"products":[],"has":[],"sales":[{`)
	check("closed and buying", s.order(`{"product":"pass","provider":"prepaid"}`), 503, "payments_off")
	check("closed and cancelling", cancel(c.ID), 503, "payments_off")
}
