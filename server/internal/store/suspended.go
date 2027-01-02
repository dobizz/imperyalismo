package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrNotSuspended reports a match that an operator cannot end, because a server runs it or could, or because it does not exist.
var ErrNotSuspended = errors.New("the match is not suspended")

// Ruleset identifies the rules and the game data that a server has, or that a match began with. Only a server with the same can
// run a match.
type Ruleset struct {
	Version     string
	ContentHash []byte
}

// isSuspended holds for a match m that waits for a server with its rules. The mark alone is not enough. A server of the old release
// that is restarted takes its matches up again within seconds, so nobody is told before that. And a server can have taken the
// match in the moment in which another marked it, or be too old to know of the mark.
const isSuspended = `(m.status IN ('starting', 'running') AND coalesce(m.suspended_since <= now() - interval '15 seconds', false)
	AND NOT EXISTS (SELECT FROM match_leases h WHERE h.match_id = m.id AND h.expires_at > now()))`

// SuspendedMatch is a match that waits for a server with its rules.
type SuspendedMatch struct {
	ID     MatchID
	Status string
	Since  time.Time
	// Tick is the last one that the match is known to have reached.
	Tick int64
	// Needs is what it began with.
	Needs Ruleset `db:"-"`
}

// MarkUnfit marks the matches that no server runs and that one with these rules cannot run either. They count as suspended a few
// seconds later, unless a server with their rules takes them. That also removes the mark, and nothing here keeps it from doing so.
func (s *Store) MarkUnfit(ctx context.Context, rules Ruleset) error {
	// Rows that somebody else is changing can wait for the next time, so that this never waits for them.
	_, err := s.pool.Exec(ctx, `
		UPDATE matches SET suspended_since = now() WHERE id IN (
			SELECT m.id FROM matches m
			WHERE m.status IN ('starting', 'running') AND m.suspended_since IS NULL AND (m.ruleset_version <> $1 OR m.content_hash <> $2)
				AND NOT EXISTS (SELECT FROM match_leases l WHERE l.match_id = m.id AND l.expires_at > now())
			FOR NO KEY UPDATE SKIP LOCKED)`, rules.Version, rules.ContentHash)
	return wrap("mark matches of other rules", err)
}

// SuspendedMatches lists the matches that are suspended, the longest first.
func (s *Store) SuspendedMatches(ctx context.Context) ([]SuspendedMatch, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT m.id, m.status, m.suspended_since, m.current_tick, m.ruleset_version, m.content_hash
		FROM matches m WHERE m.suspended_since IS NOT NULL AND `+isSuspended+` ORDER BY m.suspended_since, m.id`)
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (h SuspendedMatch, err error) {
		err = row.Scan(&h.ID, &h.Status, &h.Since, &h.Tick, &h.Needs.Version, &h.Needs.ContentHash)
		return h, err
	})
	return list, wrap("list suspended matches", err)
}

// EndSuspendedMatch ends a match that is suspended, for good and without results, and writes that to the audit trail, both or
// neither. It returns ErrNotSuspended for any other. Only an operator can do this, with cmd/admin.
func (s *Store) EndSuspendedMatch(ctx context.Context, id MatchID) error {
	return wrap("end suspended match", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The lease comes first, as for a server, so either a server takes the match or this ends it. It lasts for a moment after
		// that, because a server that waited for it still believes that the match runs.
		tag, err := tx.Exec(ctx, `
			INSERT INTO match_leases AS old (match_id, owner, fencing_token, expires_at)
			SELECT m.id, 'cmd/admin', 1, now() + interval '1 minute' FROM matches m WHERE m.id = $1 AND `+isSuspended+`
			ON CONFLICT (match_id) DO UPDATE SET
				owner = excluded.owner, fencing_token = old.fencing_token + 1, expires_at = excluded.expires_at
				WHERE old.expires_at <= now()`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotSuspended
		}
		var match string // As the database writes the ID. The operator can have typed it in another way.
		var tick int64
		err = tx.QueryRow(ctx, `
			UPDATE matches SET status = 'finished', finished_at = now(), suspended_since = NULL
			WHERE id = $1 AND status IN ('starting', 'running') RETURNING id::text, current_tick`, id).Scan(&match, &tick)
		if errors.Is(err, pgx.ErrNoRows) { // Its player has just ended the tutorial.
			return ErrNotSuspended
		}
		if err != nil {
			return err
		}
		return writeEvent(ctx, tx, "", event{action: "match.end", details: map[string]any{"match": match, "tick": tick}})
	}))
}
