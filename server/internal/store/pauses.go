package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrNotPaused reports a match that cannot be resumed, because it is not paused or does not exist.
var ErrNotPaused = errors.New("the match is not paused")

// Pause says why the server paused a match. It is secret, because it comes from the whole state.
type Pause struct {
	// Match and At are set by the store.
	Match MatchID
	At    time.Time
	// Tick is the one that went wrong. Players have seen only those before it.
	Tick int64
	// Details is a JSON object for whoever looks into it.
	Details json.RawMessage
}

// PauseMatch pauses a running match and writes down why, both or neither. Nobody claims the match any more until
// [Store.ResumeMatch]. Nothing changes if it does not run, so it can be repeated. It returns ErrLeaseLost if the lease is.
func (s *Store) PauseMatch(ctx context.Context, lease Lease, p Pause) error {
	return wrap("pause match", s.whileHeld(ctx, `, paused AS (
			UPDATE matches SET status = 'paused', current_tick = greatest(current_tick, $3 - 1)
			FROM lease WHERE id = match_id AND status = 'running' RETURNING id
		), noted AS (
			INSERT INTO match_pauses (match_id, tick, details) SELECT id, $3, $4 FROM paused
		)`, lease.Match, lease.Token, p.Tick, p.Details))
}

// OpenPauses returns why matches are paused, the oldest pause first.
func (s *Store) OpenPauses(ctx context.Context) ([]Pause, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT match_id AS match, paused_at AS at, tick, details FROM match_pauses WHERE resumed_at IS NULL ORDER BY paused_at, id`)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByName[Pause])
	return list, wrap("read pauses", err)
}

// ResumeMatch lets a paused match run again, and writes that to the audit trail, both or neither. A server takes the match within a
// second or so, and plays the ticks since its last snapshot again. It returns ErrNotPaused if there is nothing to resume. Only an
// operator can do this, with cmd/admin.
func (s *Store) ResumeMatch(ctx context.Context, id MatchID) error {
	return wrap("resume match", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var match string // As the database writes the ID. The operator can have typed it in another way.
		err := tx.QueryRow(ctx, `
			UPDATE matches SET status = 'running' WHERE id = $1 AND status = 'paused' RETURNING id::text`, id).Scan(&match)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotPaused
		}
		if err != nil {
			return err
		}
		// The details of the pause are secret and stay where they are. The tick is enough to find them.
		var tick *int64
		if err := tx.QueryRow(ctx, `
			WITH noted AS (UPDATE match_pauses SET resumed_at = now() WHERE match_id = $1 AND resumed_at IS NULL RETURNING tick)
			SELECT max(tick) FROM noted`, id).Scan(&tick); err != nil {
			return err
		}
		return writeEvent(ctx, tx, "", event{action: "match.resume", details: map[string]any{"match": match, "tick": tick}})
	}))
}
