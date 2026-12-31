package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// newAgents returns the endpoint for AI agents, or nil while MCP_URL is not set. One that is only half configured is an error.
//
// The endpoint must not know the payments, see "Fairness guard" in docs/design/monetization.md. So it gets only the answer to
// the one question that it has.
func newAgents(cfg config.Config, s *store.Store, logger *slog.Logger) (*mcpserver.Server, error) {
	if cfg.MCPURL == "" {
		return nil, nil
	}
	entitlements := billing.NewEntitlements(s)
	agents, err := mcpserver.New(mcpserver.Config{
		URL: cfg.MCPURL, Issuer: cfg.OIDCIssuer, PublicURL: cfg.PublicURL, Players: s, Logger: logger,
		HasAccess: func(ctx context.Context, user store.UserID, now time.Time) (bool, error) {
			return entitlements.Has(ctx, user, billing.MCPAccess, now)
		},
	})
	if err == nil {
		logger.Info("agent access is on", "address", cfg.MCPURL)
	}
	return agents, err
}
