package billing_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/billing/billingtest"
	"github.com/dobizz/imperyalismo/server/internal/httpapi"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

// impatient is a provider whose player leaves the moment a payment page is ready.
type impatient struct {
	*billingtest.Prepaid
	leave context.CancelFunc
}

func (i *impatient) Checkout(ctx context.Context, order billing.Order) (billing.Started, error) {
	started, err := i.Prepaid.Checkout(ctx, order)
	i.leave()
	return started, err
}

// This is the worst moment to leave: the provider knows of the sale, and we have not stored its answer. The sale is kept, and the
// player who tries again gets the same page and not a second one.
func TestPlayerLeavesDuringCheckout(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	provider := &impatient{Prepaid: s.world}
	catalogue, err := billing.ReadCatalogue(strings.NewReader(`{"products": [{"key": "pass", "title": "Pass",
		"price": {"minor": 500, "currency": "USD"}, "grants": [{"key": "nation_pick"}], "providers": {"prepaid": ""}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var logs strings.Builder
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	service, err := billing.NewService(billing.Config{
		Store: s.store, Catalogue: catalogue, Providers: []billing.Provider{provider}, PublicURL: publicURL, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	login := auth.New(auth.Config{PublicURL: publicURL}, s.store, logger)
	handler := telemetry.Middleware(logger, telemetry.NewMetrics(), httpapi.NewHandler(s.pool, publicURL, billing.NewRoutes(service, login)))
	order := func(ctx context.Context) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/billing/checkouts", strings.NewReader(`{"product":"pass","provider":"prepaid"}`))
		r.Header = http.Header{"Origin": {publicURL}, "Cookie": {"session=alice"}}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	stored := func(attached bool) (id string) {
		t.Helper()
		var has bool
		if err := s.pool.QueryRow(t.Context(), "SELECT id::text, approve_url IS NOT NULL FROM checkouts").Scan(&id, &has); err != nil || has != attached {
			t.Errorf("the checkout has a page: %t, %v, want %t", has, err, attached)
		}
		return id
	}

	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	provider.leave = leave
	order(ctx)
	if log := logs.String(); strings.Contains(log, "level=ERROR") || !strings.Contains(log, "status=499") {
		t.Errorf("log = %s, want status 499 and no error", log)
	}
	id := stored(false)

	provider.leave = func() {}
	if w := order(t.Context()); w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), "invoice-"+id) {
		t.Errorf("trying again: %d %s, want the page of checkout %s", w.Code, w.Body, id)
	}
	if again := stored(true); again != id {
		t.Errorf("checkout %s, want still %s", again, id)
	}
	var sales int
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM checkouts").Scan(&sales); err != nil || sales != 1 {
		t.Errorf("%d checkouts, %v, want 1", sales, err)
	}
}
