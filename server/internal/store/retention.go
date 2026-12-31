package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// keptAfterEnd is how long the log and the chat of a match stay after its end.
	keptAfterEnd = 90 * 24 * time.Hour
	// clearSnapshots is how many snapshots one statement removes at most. They are few but large.
	clearSnapshots = 20
)

// isExpired is true for a match m that ended more than $1 ago and may still have something to remove. A match without a time
// of its end never has one, whatever its status.
const isExpired = `m.status = 'finished' AND m.cleared_at IS NULL AND m.finished_at < now() - $1::interval`

// isHeld is true for a match m whose log must stay for longer, because a report about it is open.
const isHeld = `EXISTS (SELECT FROM player_reports r WHERE r.match_id = m.id AND r.status = 'open')`

// Cleared is how much of a match was removed.
type Cleared struct{ Commands, Hashes, Snapshots, Messages, Calls, Grants int }

// ExpiredMatches returns the matches that ended so long ago that ClearMatch may remove something, the one that ended first
// at the beginning.
func (s *Store) ExpiredMatches(ctx context.Context) ([]MatchID, error) {
	rows, _ := s.pool.Query(ctx, `SELECT m.id FROM matches m WHERE `+isExpired+` ORDER BY m.finished_at, m.id`, keptAfterEnd)
	matches, err := pgx.CollectRows(rows, pgx.RowTo[MatchID])
	return matches, wrap("list expired matches", err)
}

// ClearMatch removes some of what is kept only for a time after the end of a match: its chat, what agents were allowed to do
// in it and did, and its log, which is the commands, the state hashes and the snapshots. Call it again until nothing is removed. It does
// nothing in a match that has not ended or did so more recently. Several servers may call it at once: it never waits for a lock,
// so one that comes second does nothing. The results are not touched.
//
// A grant goes only once none of its calls is left, because there can be many. The snapshots go first, the oldest of them at the beginning, and the rest of the log only once none is left. So whoever finds
// a snapshot has all commands that belong to it, and half a log never looks like one that was altered.
func (s *Store) ClearMatch(ctx context.Context, id MatchID) (Cleared, error) {
	var c Cleared
	// All parts see the database as it was before the statement. So the match is cleared only if there was nothing left then.
	// Naming the match by $2 in each part keeps the search in its rows. The messages and the grants are locked one by one because
	// the deletion of an account changes them too, in another order. ORDER BY and LIMIT look up what is left by the index. For EXISTS
	// PostgreSQL may read the whole table instead: it expects to come across a row of the match soon, but there is none.
	err := s.pool.QueryRow(ctx, `
		WITH expired AS (
			SELECT m.id, `+isHeld+` AS held FROM matches m WHERE m.id = $2 AND `+isExpired+` FOR NO KEY UPDATE SKIP LOCKED
		), messages AS (
			DELETE FROM chat_messages WHERE match_id = $2 AND id = ANY(ARRAY(
				SELECT c.id FROM chat_messages c WHERE c.match_id = (SELECT id FROM expired)
				ORDER BY c.id LIMIT $3 FOR UPDATE SKIP LOCKED)) RETURNING id
		), calls AS (
			DELETE FROM agent_calls WHERE id = ANY(ARRAY(
				SELECT c.id FROM agent_calls c JOIN agent_grants g ON g.id = c.grant_id WHERE g.match_id = (SELECT id FROM expired)
				LIMIT $3 FOR UPDATE OF c SKIP LOCKED)) RETURNING id
		), grants AS (
			DELETE FROM agent_grants WHERE match_id = $2 AND id = ANY(ARRAY(
				SELECT g.id FROM agent_grants g WHERE g.match_id = (SELECT id FROM expired)
					AND (SELECT c.id FROM agent_calls c WHERE c.grant_id = g.id ORDER BY c.last_at LIMIT 1) IS NULL
				ORDER BY g.id LIMIT $3 FOR UPDATE SKIP LOCKED)) RETURNING id
		), snapshots AS (
			DELETE FROM match_snapshots WHERE match_id = $2 AND tick = ANY(ARRAY(
				SELECT x.tick FROM match_snapshots x WHERE x.match_id = (SELECT id FROM expired WHERE NOT held)
				ORDER BY x.tick LIMIT $4)) RETURNING tick
		), rest AS (
			SELECT id FROM expired WHERE NOT held
				AND (SELECT tick FROM match_snapshots WHERE match_id = $2 ORDER BY tick LIMIT 1) IS NULL
		), commands AS (
			DELETE FROM match_commands WHERE match_id = $2 AND seq = ANY(ARRAY(
				SELECT c.seq FROM match_commands c WHERE c.match_id = (SELECT id FROM rest) ORDER BY c.seq LIMIT $3)) RETURNING seq
		), hashes AS (
			DELETE FROM match_state_hashes WHERE match_id = $2 AND tick = ANY(ARRAY(
				SELECT h.tick FROM match_state_hashes h WHERE h.match_id = (SELECT id FROM rest) ORDER BY h.tick LIMIT $3)) RETURNING tick
		), cleared AS (
			UPDATE matches SET cleared_at = now() FROM rest WHERE matches.id = rest.id
				AND (SELECT seq FROM match_commands WHERE match_id = $2 ORDER BY seq LIMIT 1) IS NULL
				AND (SELECT tick FROM match_state_hashes WHERE match_id = $2 ORDER BY tick LIMIT 1) IS NULL
				AND (SELECT id FROM chat_messages WHERE match_id = $2 ORDER BY id LIMIT 1) IS NULL
				AND (SELECT id FROM agent_grants WHERE match_id = $2 ORDER BY id LIMIT 1) IS NULL
		)
		SELECT (SELECT count(*) FROM commands), (SELECT count(*) FROM hashes), (SELECT count(*) FROM snapshots),
			(SELECT count(*) FROM messages), (SELECT count(*) FROM calls), (SELECT count(*) FROM grants)`, keptAfterEnd, id, pruneBatch, clearSnapshots).
		Scan(&c.Commands, &c.Hashes, &c.Snapshots, &c.Messages, &c.Calls, &c.Grants)
	return c, wrap("clear match", err)
}
