package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrDuplicate reports an entitlement that this source has already given.
var ErrDuplicate = errors.New("already granted by this source")

// Entitlement is something a player may use for a time.
type Entitlement struct {
	User UserID
	Key  string
	// Item says which cosmetic, and is empty for every other key.
	Item string
	// Source says why the player has it, for example "subscription:<id>".
	Source   string
	StartsAt time.Time
	// EndsAt is the zero time if the entitlement does not end.
	EndsAt time.Time
	// RevokedAt is the zero time unless it was taken back. Only EntitlementsOf sets it.
	RevokedAt time.Time
}

// EntitlementsOf returns all that a player was ever given, also what is over or was taken back.
func (s *Store) EntitlementsOf(ctx context.Context, user UserID) ([]Entitlement, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT user_id, key, coalesce(item_key, ''), source, starts_at, ends_at, revoked_at FROM entitlements
		WHERE user_id = $1 ORDER BY key, item_key, starts_at, id`, user)
	if err != nil {
		return nil, wrap("list entitlements", err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Entitlement, error) {
		var e Entitlement
		var ends, revoked *time.Time
		err := row.Scan(&e.User, &e.Key, &e.Item, &e.Source, &e.StartsAt, &ends, &revoked)
		e.EndsAt, e.RevokedAt = orZero(ends), orZero(revoked)
		return e, err
	})
	return list, wrap("list entitlements", err)
}

// HasEntitlement reports whether any source gives the player the key at the given time.
func (s *Store) HasEntitlement(ctx context.Context, user UserID, key string, now time.Time) (bool, error) {
	var has bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT FROM entitlements
			WHERE user_id = $1 AND key = $2 AND starts_at <= $3
				AND (ends_at IS NULL OR ends_at > $3)
				AND (revoked_at IS NULL OR revoked_at > $3))`, user, key, now).Scan(&has)
	return has, wrap("check entitlement", err)
}

// GrantEntitlement stores what an operator gives a player, and writes it to the audit trail, both or neither. What a player buys
// comes through [Store.Settle] instead. It returns ErrDuplicate if the source has already given it, and ErrNotFound if
// there is no such player.
func (s *Store) GrantEntitlement(ctx context.Context, e Entitlement) error {
	var endsAt *time.Time
	if !e.EndsAt.IsZero() {
		endsAt = &e.EndsAt
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The event has what the row has. A time of Go is more precise than one of the database.
		var details map[string]any
		if err := tx.QueryRow(ctx, `
			INSERT INTO entitlements (user_id, key, item_key, source, starts_at, ends_at)
			VALUES ($1, $2, nullif($3, ''), $4, $5, $6)
			RETURNING jsonb_build_object('key', key, 'item', item_key, 'source', source, 'starts_at', starts_at, 'ends_at', ends_at)`,
			e.User, e.Key, e.Item, e.Source, e.StartsAt, endsAt).Scan(&details); err != nil {
			return err
		}
		return writeEvent(ctx, tx, "", event{action: "entitlement.grant", account: e.User, details: details})
	})
	switch {
	case violates(err, "entitlements_user_id_key_item_key_source_key"):
		return ErrDuplicate
	case violates(err, "entitlements_user_id_fkey"):
		return ErrNotFound
	}
	return wrap("grant entitlement", err)
}

// RevokeEntitlements ends everything that a source gave a player, from the given time on.
func (s *Store) RevokeEntitlements(ctx context.Context, user UserID, source string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE entitlements SET revoked_at = $3
		WHERE user_id = $1 AND source = $2 AND revoked_at IS NULL`, user, source, at)
	return wrap("revoke entitlements", err)
}
