package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/wait"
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
	if standIn != nil {
		t.Error("the game has a payment provider that takes no money")
	}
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
			if (a.payments != nil) != c.on {
				t.Errorf("payments are checked = %v, want %v", a.payments != nil, c.on)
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

type reconcileFunc func(ctx context.Context, limit int) (billing.Report, error)

func (f reconcileFunc) Reconcile(ctx context.Context, limit int) (billing.Report, error) {
	return f(ctx, limit)
}

func TestKeepReconciling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		runs := 0
		payments := reconcileFunc(func(context.Context, int) (billing.Report, error) {
			runs++
			switch runs {
			case 1:
				return billing.Report{}, errors.New("no database")
			case 2:
				return billing.Report{Checkouts: 3, Failed: 1}, nil
			}
			return billing.Report{}, nil
		})
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			keepReconciling(ctx, payments, 5*time.Minute, slog.New(slog.NewTextHandler(&logs, nil)))
		}()
		time.Sleep(16 * time.Minute)
		stop()
		wait.Receive(t, time.Minute, "the checks to stop", done)
		if runs != 4 {
			t.Errorf("%d checks in 16 minutes, want one at the start and three after", runs)
		}
		text := logs.String()
		if strings.Count(text, "\n") != 2 || !strings.Contains(text, "no database") || !strings.Contains(text, "checkouts=3 failed=1") {
			t.Errorf("log = %s, want the error and the one check that found something", text)
		}
	})
}

func TestServerWaitsForPaymentCheck(t *testing.T) {
	a, err := newApp(t.Context(), testConfig(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	started, finished := make(chan struct{}), false
	a.payments = reconcileFunc(func(ctx context.Context, _ int) (billing.Report, error) {
		close(started)
		<-ctx.Done()
		finished = true
		return billing.Report{}, ctx.Err()
	})
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- a.serve(ctx) }()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("serve() = %v before the first check", err)
	case <-time.After(15 * time.Second):
		t.Fatal("no check has started")
	}
	stop()
	if err := waitFor(t, done); err != nil || !finished {
		t.Errorf("serve() = %v with the check finished = %v", err, finished)
	}
}
