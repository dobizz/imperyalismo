package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/billing/paypal"
	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// newPayments returns the shop, or nil while no payment provider is configured. A new provider gets
// its entry here. A provider that is only half configured is an error, because players would notice
// it before we do.
func newPayments(cfg config.Config, s *store.Store, logger *slog.Logger) (*billing.Service, error) {
	off := config.PayPal{Environment: cfg.PayPal.Environment}
	if cfg.PayPal == off {
		return nil, nil
	}
	if e := cfg.PayPal.Environment; e != "sandbox" && e != "live" {
		return nil, fmt.Errorf("PAYPAL_ENVIRONMENT is %q, want sandbox or live", e)
	}
	provider, err := paypal.New(paypal.Config{
		ClientID:     cfg.PayPal.ClientID,
		ClientSecret: cfg.PayPal.ClientSecret.Reveal(),
		WebhookID:    cfg.PayPal.WebhookID,
		MerchantID:   cfg.PayPal.MerchantID,
		Live:         cfg.PayPal.Environment == "live",
	})
	if err != nil {
		return nil, err
	}
	if cfg.BillingCatalogue == "" {
		return nil, errors.New("BILLING_CATALOGUE is not set")
	}
	file, err := os.Open(cfg.BillingCatalogue)
	if err != nil {
		return nil, fmt.Errorf("open BILLING_CATALOGUE: %w", err)
	}
	defer func() { _ = file.Close() }()
	catalogue, err := billing.ReadCatalogue(file)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", cfg.BillingCatalogue, err)
	}
	logger.Info("payments are on", "provider", provider.Name(), "environment", cfg.PayPal.Environment)
	return billing.NewService(billing.Config{
		Store: s, Catalogue: catalogue, Providers: []billing.Provider{provider}, PublicURL: cfg.PublicURL, Logger: logger,
	})
}
