package billing_test

import (
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/billing/billingtest"
	"github.com/dobizz/imperyalismo/server/internal/httpapi"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

const publicURL = "http://play.example"

type site struct {
	t       *testing.T
	handler http.Handler
	pool    *pgxpool.Pool
	store   *store.Store
	world   *billingtest.Prepaid
	user    store.UserID
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := storetest.New(t)
	s := &site{t: t, pool: pool, store: store.New(pool), world: billingtest.NewPrepaid()}
	catalogue, err := billing.ReadCatalogue(strings.NewReader(`{"products": [{"key": "pass", "title": "Pass",
		"price": {"minor": 500, "currency": "USD"}, "grants": [{"key": "nation_pick"}], "providers": {"prepaid": ""}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	service, err := billing.NewService(billing.Config{
		Store: s.store, Catalogue: catalogue, Providers: []billing.Provider{s.world}, PublicURL: publicURL, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	login := auth.New(auth.Config{PublicURL: publicURL}, s.store, logger)
	s.handler = httpapi.NewHandler(pool, publicURL, billing.NewRoutes(service, login))
	user, err := s.store.SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "alice"}, "")
	if err != nil {
		t.Fatal(err)
	}
	s.user = user.ID
	hash := sha256.Sum256([]byte("alice"))
	if err := s.store.CreateSession(t.Context(), user.ID, hash[:], "", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *site) post(path string, body io.Reader, header http.Header) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(s.t.Context(), http.MethodPost, path, body)
	r.Header = header
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w
}

func (s *site) order(body string) *httptest.ResponseRecorder {
	return s.post("/api/billing/checkouts", strings.NewReader(body), http.Header{"Origin": {publicURL}, "Cookie": {"session=alice"}})
}

type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, errors.New("the connection broke") }

func TestCheckoutRoute(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	const order = `{"product":"pass","provider":"prepaid"}`
	check := func(name string, w *httptest.ResponseRecorder, status int, body string) {
		t.Helper()
		if w.Code != status || !strings.Contains(w.Body.String(), body) {
			t.Errorf("%s: %d %s, want %d %s", name, w.Code, w.Body, status, body)
		}
	}
	check("signed out", s.post("/api/billing/checkouts", strings.NewReader(order), http.Header{"Origin": {publicURL}}), 401, "not_signed_in")
	check("other site", s.post("/api/billing/checkouts", strings.NewReader(order), http.Header{"Cookie": {"session=alice"}}), 403, "foreign_origin")
	check("no JSON", s.order("x"), 400, "invalid_request")
	check("too long", s.order(`{"product":"`+strings.Repeat("x", 5000)+`"}`), 400, "invalid_request")
	check("unknown product", s.order(`{"product":"x","provider":"prepaid"}`), 404, "not_for_sale")
	s.world.SetDown(true)
	check("provider down", s.order(order), 502, "unavailable")
	s.world.SetDown(false)
	// The client cannot set a price.
	w := s.order(`{"product":"pass","provider":"prepaid","price":{"minor":1,"currency":"USD"}}`)
	check("bought", w, 201, `"url":"https://prepaid.example/invoice-`)
	id := strings.TrimSuffix(strings.SplitN(w.Body.String(), "invoice-", 2)[1], "\"}\n")
	if c, err := s.store.Checkout(t.Context(), id); err != nil || c.AmountMinor != 500 || c.User != s.user {
		t.Errorf("checkout = %+v, %v; want our price and the player of the session", c, err)
	}

	ref := billing.Ref{ID: "invoice-" + id}
	s.world.Do(ref, billingtest.Pay, time.Now())
	header, event := s.world.Notification(ref, billingtest.Pay)
	const hook = "/api/billing/webhooks/prepaid"
	check("unknown provider", s.post("/api/billing/webhooks/x", strings.NewReader("{}"), header), 404, "not_found")
	check("forged", s.post(hook, strings.NewReader("{}"), header), 400, "not_genuine")
	check("cut off", s.post(hook, brokenBody{}, header), 400, "invalid_request")
	check("much too long", s.post(hook, strings.NewReader(strings.Repeat(" ", 300<<10)), header), 400, "invalid_request")
	s.world.SetDown(true)
	check("not processed", s.post(hook, strings.NewReader(string(event)), header), 503, "unavailable")
	s.world.SetDown(false)
	check("processed", s.post(hook, strings.NewReader(string(event)), header), 204, "")
	if has, err := billing.NewEntitlements(s.store).Has(t.Context(), s.user, billing.NationPick, time.Now()); err != nil || !has {
		t.Errorf("Has() = %v, %v after paying", has, err)
	}
	check("already owned", s.order(order), 409, "already_owned")
}
