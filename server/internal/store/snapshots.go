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

// MatchesToRun returns the matches that have started and not ended, oldest first.
func (s *Store) MatchesToRun(ctx context.Context) ([]MatchID, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT id FROM matches WHERE status IN ('starting', 'running') ORDER BY created_at, id`)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[MatchID])
	return ids, wrap("list matches to run", err)
}

// MatchToRun returns a match, or ErrNotFound.
func (s *Store) MatchToRun(ctx context.Context, id MatchID) (MatchToRun, error) {
	m := MatchToRun{}
	err := s.pool.QueryRow(ctx, `
		SELECT ruleset_version, content_hash, seed, current_tick FROM matches WHERE id = $1`, id).
		Scan(&m.RulesetVersion, &m.ContentHash, &m.Seed, &m.CurrentTick)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, ErrNotFound
	}
	if err == nil {
		m.Match, err = oneMatch(ctx, s.pool, id)
	}
	return m, wrap("get match to run", err)
}

// BeginMatch marks a starting match as running and stores its first snapshot, or returns ErrNotFound if
// the match is not starting. A running match therefore always has a snapshot.
func (s *Store) BeginMatch(ctx context.Context, id MatchID, first Snapshot) error {
	tag, err := s.pool.Exec(ctx, `
		WITH begun AS (
			UPDATE matches SET status = 'running', started_at = now()
			WHERE id = $1 AND status = 'starting' RETURNING id
		)
		INSERT INTO match_snapshots (match_id, tick, last_seq, ruleset_version, state_hash, state)
		SELECT id, $2, $3, $4, $5, $6 FROM begun`,
		id, first.Tick, first.LastSequence, first.RulesetVersion, first.Hash, first.State)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return wrap("begin match", err)
}

// SaveSnapshot stores a snapshot, in place of any from the same tick, and removes old ones that are not
// needed any more.
func (s *Store) SaveSnapshot(ctx context.Context, id MatchID, snapshot Snapshot) error {
	_, err := s.pool.Exec(ctx, `
		WITH advanced AS (
			UPDATE matches SET current_tick = greatest(current_tick, $2) WHERE id = $1 RETURNING id
		), removed AS (
			DELETE FROM match_snapshots WHERE match_id = $1 AND tick IN (
				SELECT tick FROM (
					SELECT tick, row_number() OVER (ORDER BY tick DESC) AS age,
						row_number() OVER (PARTITION BY (created_at AT TIME ZONE 'UTC')::date ORDER BY tick) AS of_day
					FROM match_snapshots WHERE match_id = $1 AND tick <> $2
				) AS others
				WHERE age >= $7 AND of_day > 1)
		)
		INSERT INTO match_snapshots (match_id, tick, last_seq, ruleset_version, state_hash, state)
		SELECT id, $2, $3, $4, $5, $6 FROM advanced
		ON CONFLICT (match_id, tick) DO UPDATE SET last_seq = excluded.last_seq,
			ruleset_version = excluded.ruleset_version, state_hash = excluded.state_hash,
			state = excluded.state, created_at = excluded.created_at`,
		id, snapshot.Tick, snapshot.LastSequence, snapshot.RulesetVersion, snapshot.Hash, snapshot.State, recentSnapshots)
	return wrap("save snapshot", err)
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
