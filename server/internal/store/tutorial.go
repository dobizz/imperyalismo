package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Tutorial returns the tutorial that the host still plays. If there is none it makes the given match one, with a nation for each
// seat in order, ready to run. Two calls at once give the same match. It returns ErrNotFound if the host has no active account.
func (s *Store) Tutorial(ctx context.Context, m NewMatch, nations []string) (MatchID, error) {
	var id MatchID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := lockPlayer(ctx, tx, m.Host); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			SELECT m.id FROM matches m JOIN match_seats s ON s.match_id = m.id
			WHERE s.user_id = $1 AND m.is_tutorial AND `+isActive+`
			ORDER BY m.created_at DESC LIMIT 1`, m.Host).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if id, err = insertMatch(ctx, tx, m); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE matches SET is_tutorial = true, status = 'starting' WHERE id = $1`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE match_seats s SET nation_key = n.key FROM unnest($2::text[]) WITH ORDINALITY AS n (key, no)
			WHERE s.match_id = $1 AND s.seat_no = n.no`, id, nations)
		return err
	})
	return id, wrap("begin tutorial", err)
}
