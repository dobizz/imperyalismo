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

// Visit is what is known of the time that a player has spent in a match.
type Visit struct {
	// Last is the last tick at which the player was connected, or 0 before the first visit. For a player who took the seat
	// over and has not come yet it is Joined.
	Last int64
	// Joined is the tick from which the seat belongs to the player, or 0 if that was so from the start. What happened before
	// it is not for this player.
	Joined int64
}

// LastVisit returns when a player was connected to a match. Nobody else may learn it. It returns ErrNotFound if the player
// controls no seat in the match.
func (s *Store) LastVisit(ctx context.Context, match MatchID, user UserID) (Visit, error) {
	var v Visit
	err := s.pool.QueryRow(ctx, `
		SELECT coalesce(last_seen_tick, 0), coalesce(joined_tick, 0) FROM match_seats
		WHERE match_id = $1 AND user_id = $2 AND controller = 'human'`, match, user).Scan(&v.Last, &v.Joined)
	if errors.Is(err, pgx.ErrNoRows) {
		return Visit{}, ErrNotFound
	}
	return v, wrap("read last visit", err)
}

// LastVisits returns the last contact of each player who controls a seat of a match, by seat: when the player was connected
// last, or else the tick from which the seat is theirs, which is 0 for one who was there from the start. It decides when a
// caretaker comes. Nobody may learn it.
func (s *Store) LastVisits(ctx context.Context, match MatchID) (map[int]int64, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT seat_no, greatest(coalesce(last_seen_tick, 0), coalesce(joined_tick, 0)) FROM match_seats
		WHERE match_id = $1 AND controller = 'human' AND user_id IS NOT NULL`, match)
	if err != nil {
		return nil, wrap("read last visits", err)
	}
	visits := map[int]int64{}
	var seat int
	var tick int64
	_, err = pgx.ForEachRow(rows, []any{&seat, &tick}, func() error {
		visits[seat] = tick
		return nil
	})
	return visits, wrap("read last visits", err)
}
