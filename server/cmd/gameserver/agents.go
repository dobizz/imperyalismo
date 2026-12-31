package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/httpapi"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// newAgents returns the page where players let AI agents play, and the endpoint for these agents. The endpoint is nil while
// MCP_URL is not set. One that is only half configured is an error.
//
// Neither may know the payments, see "Fairness guard" in docs/design/monetization.md. So they get only the answer to the one
// question that they have.
func newAgents(cfg config.Config, s *store.Store, gate httpapi.Gate, logger *slog.Logger) (*httpapi.Agents, *mcpserver.Server, error) {
	entitlements := billing.NewEntitlements(s)
	hasAccess := func(ctx context.Context, user store.UserID, now time.Time) (bool, error) {
		return entitlements.Has(ctx, user, billing.MCPAccess, now)
	}
	page := httpapi.NewAgents(httpapi.AgentsConfig{
		Store: s, Gate: gate, Address: cfg.MCPURL, Client: mcpserver.DefaultClient, Scopes: mcpserver.Scopes(), HasAccess: hasAccess, Logger: logger,
	})
	if cfg.MCPURL == "" {
		return page, nil, nil
	}
	endpoint, err := mcpserver.New(mcpserver.Config{
		URL: cfg.MCPURL, Issuer: cfg.OIDCIssuer, PublicURL: cfg.PublicURL, Players: s, Grants: s, HasAccess: hasAccess, Logger: logger,
	})
	if err != nil {
		return nil, nil, err
	}
	logger.Info("agent access is on", "address", cfg.MCPURL)
	return page, endpoint, nil
}
