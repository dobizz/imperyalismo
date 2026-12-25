package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// SaveVisit notes that a player was connected to a match at a tick, unless a later one is known. It does nothing if the
// player controls no seat in the match.
func (s *Store) SaveVisit(ctx context.Context, match MatchID, user UserID, tick int64) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE match_seats SET last_seen_tick = greatest(last_seen_tick, $3)
		WHERE match_id = $1 AND user_id = $2 AND controller = 'human'`, match, user, tick)
	return wrap("save visit", err)
}

// LastVisit returns the last tick at which a player was connected to a match, which is 0 before the first visit. Nobody
// else may learn it. It returns ErrNotFound if the player controls no seat in the match.
func (s *Store) LastVisit(ctx context.Context, match MatchID, user UserID) (tick int64, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT coalesce(last_seen_tick, 0) FROM match_seats
		WHERE match_id = $1 AND user_id = $2 AND controller = 'human'`, match, user).Scan(&tick)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return tick, wrap("read last visit", err)
}
