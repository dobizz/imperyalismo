package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// StateHash is the hash of the state of a match after a tick. It is secret.
type StateHash struct {
	Tick int64
	// LastSequence is the newest command that the match knew at that tick. All later ones had their turn after it.
	LastSequence   int64
	RulesetVersion string
	Hash           []byte
}

// SaveStateHashes stores hashes, all in one statement, so recovery always comes at least as far as the newest. A tick keeps
// the hash that it got first, which is that of the match as the players saw it. The ticks at which that is another one than
// now come back in differ, in order. It returns ErrLeaseLost if the lease is.
func (s *Store) SaveStateHashes(ctx context.Context, lease Lease, hashes []StateHash) (differ []int64, err error) {
	ticks, sequences := make([]int64, len(hashes)), make([]int64, len(hashes))
	versions, sums := make([]string, len(hashes)), make([][]byte, len(hashes))
	for i, h := range hashes {
		ticks[i], sequences[i], versions[i], sums[i] = h.Tick, h.LastSequence, h.RulesetVersion, h.Hash
	}
	held := false
	err = s.pool.QueryRow(ctx, heldLease+`, fresh AS (
			SELECT * FROM unnest($3::bigint[], $4::bigint[], $5::text[], $6::bytea[])
				AS f (tick, last_seq, ruleset_version, state_hash)
		), advanced AS (
			UPDATE matches SET current_tick = greatest(current_tick, (SELECT max(tick) FROM fresh))
			FROM lease WHERE id = match_id
		), saved AS (
			INSERT INTO match_state_hashes (match_id, tick, last_seq, ruleset_version, state_hash)
			SELECT match_id, tick, last_seq, ruleset_version, state_hash FROM lease, fresh
			ON CONFLICT (match_id, tick) DO NOTHING
		)
		SELECT EXISTS (SELECT FROM lease), coalesce((
			SELECT array_agg(f.tick ORDER BY f.tick) FROM fresh f JOIN match_state_hashes o ON o.match_id = $1 AND o.tick = f.tick
			WHERE o.state_hash <> f.state_hash), '{}')`,
		lease.Match, lease.Token, ticks, sequences, versions, sums).Scan(&held, &differ)
	if err == nil && !held {
		return nil, ErrLeaseLost
	}
	return differ, wrap("save state hashes", err)
}

// StateHashesAfter returns the recorded hashes of a match from after a tick, in order.
func (s *Store) StateHashesAfter(ctx context.Context, id MatchID, tick int64) ([]StateHash, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT tick, last_seq AS last_sequence, ruleset_version, state_hash AS hash
		FROM match_state_hashes WHERE match_id = $1 AND tick > $2 ORDER BY tick`, id, tick)
	hashes, err := pgx.CollectRows(rows, pgx.RowToStructByName[StateHash])
	return hashes, wrap("read state hashes", err)
}
