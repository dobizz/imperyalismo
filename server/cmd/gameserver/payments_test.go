package main

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/config"
)

// catalogueFile writes the example of the runbook to a file, so the example always works.
func catalogueFile(t *testing.T) string {
	t.Helper()
	text, err := os.ReadFile("../../../docs/runbooks/payments.md")
	if err != nil {
		t.Fatal(err)
	}
	example := regexp.MustCompile("(?s)```json\n(.*?)```").FindSubmatch(text)
	if example == nil {
		t.Fatal("the runbook has no example")
	}
	path := filepath.Join(t.TempDir(), "catalogue.json")
	if err := os.WriteFile(path, example[1], 0o600); err != nil { //nolint:gosec // A temporary path.
		t.Fatal(err)
	}
	return path
}

func TestPayments(t *testing.T) {
	catalogue := catalogueFile(t)
	broken := filepath.Join(t.TempDir(), "broken.json")
	if err := os.WriteFile(broken, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	full := config.PayPal{Environment: "sandbox", ClientID: "a", ClientSecret: "s3cret", WebhookID: "c", MerchantID: "d"}
	for _, c := range []struct {
		name    string
		change  func(*config.Config)
		on      bool
		wantErr string
	}{
		{"off", func(c *config.Config) { c.PayPal = config.PayPal{Environment: "sandbox"} }, false, ""},
		{"on", func(*config.Config) {}, true, ""},
		{"half configured", func(c *config.Config) { c.PayPal.WebhookID = "" }, false, "webhook ID"},
		{"misspelled environment", func(c *config.Config) { c.PayPal.Environment = "Live" }, false, "PAYPAL_ENVIRONMENT"},
		{"no catalogue", func(c *config.Config) { c.BillingCatalogue = "" }, false, "BILLING_CATALOGUE"},
		{"missing catalogue", func(c *config.Config) { c.BillingCatalogue += "x" }, false, "BILLING_CATALOGUE"},
		{"broken catalogue", func(c *config.Config) { c.BillingCatalogue = broken }, false, "read catalogue"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := testConfig()
			cfg.PayPal, cfg.BillingCatalogue = full, catalogue
			c.change(&cfg)
			a, err := newApp(t.Context(), cfg, slog.New(slog.DiscardHandler))
			if err != nil {
				if c.wantErr == "" || !strings.Contains(err.Error(), c.wantErr) || strings.Contains(err.Error(), "s3cret") {
					t.Errorf("newApp() = %v, want an error about %q", err, c.wantErr)
				}
				return
			}
			defer func() {
				a.db.Close()
				_ = a.public.listener.Close()
				_ = a.metrics.listener.Close()
			}()
			if c.wantErr != "" {
				t.Fatalf("newApp() succeeded, want an error about %q", c.wantErr)
			}
			// PayPal sends no Origin. Without its headers this is refused before anyone is asked.
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/billing/webhooks/paypal", strings.NewReader("{}"))
			w := httptest.NewRecorder()
			a.public.server.Handler.ServeHTTP(w, r)
			want := http.StatusNotFound
			if c.on {
				want = http.StatusBadRequest
			}
			if w.Code != want {
				t.Errorf("webhook answered %d, want %d", w.Code, want)
			}
		})
	}
}
