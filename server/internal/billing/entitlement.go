package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// Key names something that can be paid for.
type Key string

// The entitlements that exist. The database accepts no others.
const (
	NationPick    Key = "nation_pick"    // reserve a nation in the lobby
	InfiniteMatch Key = "infinite_match" // host a match without an end
	MCPAccess     Key = "mcp_access"     // connect an AI agent
	Cosmetic      Key = "cosmetic"       // use one cosmetic item
)

// ErrInvalidGrant reports a grant that could never take effect.
var ErrInvalidGrant = errors.New("invalid grant")

// Entitlements answers what a player may use. Check at the moment of use and do not keep the answer.
type Entitlements struct {
	store *store.Store
}

// NewEntitlements returns the entitlements kept in s.
func NewEntitlements(s *store.Store) *Entitlements { return &Entitlements{store: s} }

// Has reports whether the player has the entitlement at the given time. For Cosmetic it says only
// that the player owns at least one item.
func (e *Entitlements) Has(ctx context.Context, user store.UserID, key Key, now time.Time) (bool, error) {
	return e.store.HasEntitlement(ctx, user, string(key), now)
}

// Grant gives a player an entitlement from start for the given time, or for ever if lasting is 0.
// The source says why, and can give the same entitlement only once.
func (e *Entitlements) Grant(ctx context.Context, user store.UserID, key Key, source string, start time.Time, lasting time.Duration) error {
	switch key {
	case NationPick, InfiniteMatch, MCPAccess:
	default:
		return fmt.Errorf("%w: cannot grant %q", ErrInvalidGrant, key)
	}
	if lasting < 0 {
		return fmt.Errorf("%w: negative duration", ErrInvalidGrant)
	}
	grant := store.Entitlement{User: user, Key: string(key), Source: source, StartsAt: start}
	if lasting > 0 {
		grant.EndsAt = start.Add(lasting)
	}
	return e.store.GrantEntitlement(ctx, grant)
}
