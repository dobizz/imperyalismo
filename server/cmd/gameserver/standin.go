//go:build e2e

package main

import (
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/billing/billingtest"
	"github.com/dobizz/imperyalismo/server/internal/config"
)

// This file is only in the program that `make test-e2e` builds for tests/e2e/store.spec.ts. Everybody can pay there without
// money, so the tag keeps it out of the game: no setting can turn it on.
func init() {
	standIn = func(cfg config.Config) (billing.Provider, error) {
		addr := os.Getenv("E2E_CASHIER_ADDR")
		if addr == "" {
			return nil, errors.New("E2E_CASHIER_ADDR is not set")
		}
		if cfg.PayPal != (config.PayPal{Environment: cfg.PayPal.Environment}) {
			return nil, errors.New("a server with the stand-in must not know a real provider")
		}
		cashier := billingtest.NewCashier("http://" + addr)
		cashier.Tell = billingtest.TellAt("http://" + cfg.HTTPAddr + "/api/billing/webhooks/" + cashier.Name())
		pages := &http.Server{Addr: addr, Handler: cashier, ReadHeaderTimeout: 5 * time.Second}
		go func() { panic(pages.ListenAndServe()) }() // It ends with the program.
		return cashier, nil
	}
}
