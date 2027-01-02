package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrLeaseLost reports a write to a match that belongs to another server by now. Nothing was written.
var ErrLeaseLost = errors.New("the match belongs to another server")

// Lease is the right to run a match. Every takeover gives it a higher token, and every write to the match
// checks the token in its own statement. A server that was held up can therefore never write after another
// has taken over, whatever it still believes.
type Lease struct {
	Match MatchID
	Token int64
}

// heldLease is the start of every write to a running match. The rest of the statement must take the match
// from lease, which has no row if the token $2 is old. The lock makes a takeover wait until the write is
// complete, so the new owner reads everything that was written before. It is all one statement, because a
// transaction could be left open by a server that is held up.
const heldLease = `
	WITH lease AS (
		SELECT match_id FROM match_leases WHERE match_id = $1 AND fencing_token = $2 FOR SHARE
	)`

// ClaimMatches takes every match that has started with the given rules and that no server owns, except the ones given. A match of
// other rules is left to a server that has them. The leases last for the given time unless they are renewed.
func (s *Store) ClaimMatches(ctx context.Context, owner string, rules Ruleset, lasts time.Duration, except []MatchID) ([]Lease, error) {
	rows, _ := s.pool.Query(ctx, `
		WITH claimed AS (
			INSERT INTO match_leases AS old (match_id, owner, fencing_token, expires_at)
			SELECT m.id, $1, 1, now() + $2::interval FROM matches m
			WHERE m.status IN ('starting', 'running') AND m.id <> ALL(coalesce($3::uuid[], '{}'))
				AND m.ruleset_version = $4 AND m.content_hash = $5
				AND NOT EXISTS (SELECT FROM match_leases l WHERE l.match_id = m.id AND l.expires_at > now())
			ORDER BY m.created_at, m.id
			ON CONFLICT (match_id) DO UPDATE SET
				owner = excluded.owner, fencing_token = old.fencing_token + 1, expires_at = excluded.expires_at
				WHERE old.expires_at <= now()
			RETURNING match_id, fencing_token
		), freed AS (
			UPDATE matches SET suspended_since = NULL FROM claimed WHERE id = match_id AND suspended_since IS NOT NULL
		)
		SELECT match_id, fencing_token FROM claimed`, owner, lasts, except, rules.Version, rules.ContentHash)
	leases, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Lease])
	return leases, wrap("claim matches", err)
}

// RenewLease makes a lease last for the given time from now, and records the tick that the match has
// reached. It works on a lease that ran out too, as long as nobody has taken the match.
func (s *Store) RenewLease(ctx context.Context, lease Lease, lasts time.Duration, tick int64) error {
	tag, err := s.pool.Exec(ctx, `
		WITH lease AS (
			UPDATE match_leases SET expires_at = now() + $3::interval
			WHERE match_id = $1 AND fencing_token = $2 RETURNING match_id
		)
		UPDATE matches SET current_tick = greatest(current_tick, $4) FROM lease WHERE id = match_id`,
		lease.Match, lease.Token, lasts, tick)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrLeaseLost
	}
	return wrap("renew lease", err)
}

// ReleaseLease lets another server take the match at once. It does nothing if one has already. The row
// stays, so that tokens keep rising.
func (s *Store) ReleaseLease(ctx context.Context, lease Lease) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE match_leases SET expires_at = now() WHERE match_id = $1 AND fencing_token = $2`, lease.Match, lease.Token)
	return wrap("release lease", err)
}
