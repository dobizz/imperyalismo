package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// The statuses of a match that a server has to run.
const (
	StatusStarting = "starting"
	StatusRunning  = "running"
	// StatusPaused is for a match that has started and stands still. Nobody has to run it.
	StatusPaused = "paused"
	// StatusFinished is for a match that is over. It has its results since they are written together with this.
	StatusFinished = "finished"
)

// recentSnapshots is how many of the newest snapshots are kept. Of the older ones only the first of each
// day is.
const recentSnapshots = 12

// MatchToRun is a match with what a server needs to run it. The seed is secret.
type MatchToRun struct {
	Match
	RulesetVersion string
	ContentHash    []byte
	Seed           []byte
	// CurrentTick is a tick that the match has reached. It may be further by now.
	CurrentTick int64
	// EndTick is the last tick of the match, or 0 for one without an end. It never changes.
	EndTick int64
}

// Snapshot is a saved state of a match. It is secret.
type Snapshot struct {
	Tick int64
	// LastSequence is the newest command that the state includes.
	LastSequence   int64
	RulesetVersion string
	Hash           []byte
	State          []byte
}

// MatchToRun returns a match, or ErrNotFound.
func (s *Store) MatchToRun(ctx context.Context, id MatchID) (MatchToRun, error) {
	m := MatchToRun{}
	err := s.pool.QueryRow(ctx, `
		SELECT ruleset_version, content_hash, seed, current_tick, coalesce(end_tick, 0) FROM matches WHERE id = $1`, id).
		Scan(&m.RulesetVersion, &m.ContentHash, &m.Seed, &m.CurrentTick, &m.EndTick)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, ErrNotFound
	}
	if err == nil {
		m.Match, err = oneMatch(ctx, s.pool, id)
	}
	return m, wrap("get match to run", err)
}

// BeginMatch marks a starting match as running and stores its first snapshot, so a running match always
// has one. It returns ErrLeaseLost if the lease is, or if the match is not starting any more.
func (s *Store) BeginMatch(ctx context.Context, lease Lease, first Snapshot) error {
	return s.writeSnapshot(ctx, "begin match", lease, first, heldLease+`, begun AS (
			UPDATE matches SET status = 'running', started_at = now() FROM lease
			WHERE id = match_id AND status = 'starting' RETURNING id
		)
		INSERT INTO match_snapshots (match_id, tick, last_seq, ruleset_version, state_hash, state)
		SELECT id, $3, $4, $5, $6, $7 FROM begun`)
}

// SaveSnapshot stores a snapshot, in place of any from the same tick, and removes old ones that are not
// needed any more. It returns ErrLeaseLost if the lease is.
func (s *Store) SaveSnapshot(ctx context.Context, lease Lease, snapshot Snapshot) error {
	return s.writeSnapshot(ctx, "save snapshot", lease, snapshot, heldLease+`, advanced AS (
			UPDATE matches SET current_tick = greatest(current_tick, $3) FROM lease WHERE id = match_id RETURNING id
		), removed AS (
			DELETE FROM match_snapshots s USING lease WHERE s.match_id = lease.match_id AND s.tick IN (
				SELECT tick FROM (
					SELECT tick, row_number() OVER (ORDER BY tick DESC) AS age,
						row_number() OVER (PARTITION BY (created_at AT TIME ZONE 'UTC')::date ORDER BY tick) AS of_day
					FROM match_snapshots WHERE match_id = $1 AND tick <> $3
				) AS others
				WHERE age >= $8 AND of_day > 1)
		)
		INSERT INTO match_snapshots (match_id, tick, last_seq, ruleset_version, state_hash, state)
		SELECT id, $3, $4, $5, $6, $7 FROM advanced
		ON CONFLICT (match_id, tick) DO UPDATE SET last_seq = excluded.last_seq,
			ruleset_version = excluded.ruleset_version, state_hash = excluded.state_hash,
			state = excluded.state, created_at = excluded.created_at`, recentSnapshots)
}

func (s *Store) writeSnapshot(ctx context.Context, doing string, lease Lease, x Snapshot, sql string, more ...any) error {
	args := []any{lease.Match, lease.Token, x.Tick, x.LastSequence, x.RulesetVersion, x.Hash, x.State}
	tag, err := s.pool.Exec(ctx, sql, append(args, more...)...)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrLeaseLost
	}
	return wrap(doing, err)
}

// SnapshotBefore returns the newest snapshot from before a tick, or ErrNotFound.
func (s *Store) SnapshotBefore(ctx context.Context, id MatchID, tick int64) (Snapshot, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT tick, last_seq AS last_sequence, ruleset_version, state_hash AS hash, state
		FROM match_snapshots WHERE match_id = $1 AND tick < $2 ORDER BY tick DESC LIMIT 1`, id, tick)
	snapshot, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Snapshot])
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, ErrNotFound
	}
	return snapshot, wrap("get snapshot", err)
}

// CommandsAfter returns the commands in the log of a match that came after one, in order.
func (s *Store) CommandsAfter(ctx context.Context, id MatchID, sequence int64) ([]Command, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT seq AS sequence, tick, seat_no AS seat, source, client_command_id AS id, payload
		FROM match_commands WHERE match_id = $1 AND seq > $2 ORDER BY seq`, id, sequence)
	commands, err := pgx.CollectRows(rows, pgx.RowToStructByName[Command])
	return commands, wrap("read commands", err)
}
