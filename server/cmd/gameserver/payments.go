package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/billing/paypal"
	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	reconcileEvery = 5 * time.Minute
	reconcileLimit = 100
)

// reconciler is the part of billing.Service that keepReconciling needs.
type reconciler interface {
	Reconcile(ctx context.Context, limit int) (billing.Report, error)
}

// keepReconciling checks payments now and then every so often, until ctx ends. This finds what a
// lost notification or a stop of this server left unfinished.
func keepReconciling(ctx context.Context, payments reconciler, every time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		report, err := payments.Reconcile(ctx, reconcileLimit)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			logger.ErrorContext(ctx, "payments not checked", "error", err)
		case report != billing.Report{}:
			logger.InfoContext(ctx, "payments checked",
				"events", report.Events, "checkouts", report.Checkouts, "failed", report.Failed)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// standIn returns a made-up provider for the browser tests. It is nil in the game: only a program built with the tag "e2e" has
// it, see standin.go.
var standIn func(config.Config) (billing.Provider, error)

// newPayments returns the shop. It is closed while no payment provider is configured, but still shows what was bought.
func newPayments(cfg config.Config, s *store.Store, logger *slog.Logger) (*billing.Service, error) {
	shop := billing.Config{Store: s, PublicURL: cfg.PublicURL, Logger: logger}
	provider, err := newProvider(cfg)
	if err != nil {
		return nil, err
	}
	if provider != nil {
		shop.Providers = []billing.Provider{provider}
	}
	// A shop that closed for a time still knows the titles of what it sold.
	if provider != nil || cfg.BillingCatalogue != "" {
		if shop.Catalogue, err = readCatalogue(cfg.BillingCatalogue); err != nil {
			return nil, err
		}
	}
	payments, err := billing.NewService(shop)
	if err == nil && provider != nil {
		logger.Info("payments are on", "provider", provider.Name(), "environment", cfg.PayPal.Environment)
	}
	return payments, err
}

// newProvider returns the payment provider, or nil while none is configured. A new provider gets its entry here. One that is
// only half configured is an error, because players would notice it before we do.
func newProvider(cfg config.Config) (billing.Provider, error) {
	if standIn != nil {
		return standIn(cfg)
	}
	if off := (config.PayPal{Environment: cfg.PayPal.Environment}); cfg.PayPal == off {
		return nil, nil
	}
	if e := cfg.PayPal.Environment; e != "sandbox" && e != "live" {
		return nil, fmt.Errorf("PAYPAL_ENVIRONMENT is %q, want sandbox or live", e)
	}
	return paypal.New(paypal.Config{
		ClientID:     cfg.PayPal.ClientID,
		ClientSecret: cfg.PayPal.ClientSecret.Reveal(),
		WebhookID:    cfg.PayPal.WebhookID,
		MerchantID:   cfg.PayPal.MerchantID,
		Live:         cfg.PayPal.Environment == "live",
	})
}

func readCatalogue(path string) (billing.Catalogue, error) {
	if path == "" {
		return billing.Catalogue{}, errors.New("BILLING_CATALOGUE is not set")
	}
	file, err := os.Open(path) //nolint:gosec // The operator chooses it.
	if err != nil {
		return billing.Catalogue{}, fmt.Errorf("open BILLING_CATALOGUE: %w", err)
	}
	defer func() { _ = file.Close() }()
	catalogue, err := billing.ReadCatalogue(file)
	if err != nil {
		return billing.Catalogue{}, fmt.Errorf("%s: %w", path, err)
	}
	return catalogue, nil
}
