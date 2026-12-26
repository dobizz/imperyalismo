package store

import (
	"context"
	"errors"
)

// ErrEliminated reports a player who has lost in a match. Such a player can never join it again.
var ErrEliminated = errors.New("the player has lost in this match")

// How a nation lost the game.
const (
	EliminationMilitary   = "military"
	EliminationEconomic   = "economic"
	EliminationDiplomatic = "diplomatic"
	EliminationResigned   = "resigned"
)

// Elimination is how and when the nation of a seat lost.
type Elimination struct {
	Seat int
	Tick int64
	// Route is one of the Elimination constants.
	Route string
}

// SaveEliminations records who has lost in a running match. What is recorded already stays, so it can be repeated.
func (s *Store) SaveEliminations(ctx context.Context, lease Lease, list []Elimination) error {
	seats, ticks, routes := make([]int, len(list)), make([]int64, len(list)), make([]string, len(list))
	for i, e := range list {
		seats[i], ticks[i], routes[i] = e.Seat, e.Tick, e.Route
	}
	return wrap("save eliminations", s.whileHeld(ctx, `, lost AS (
			UPDATE match_seats s SET eliminated_tick = e.tick, elimination = e.route
			FROM lease, unnest($3::integer[], $4::bigint[], $5::text[]) AS e (seat, tick, route)
			WHERE s.match_id = lease.match_id AND s.seat_no = e.seat AND s.eliminated_tick IS NULL
		)`, lease.Match, lease.Token, seats, ticks, routes))
}

// FinishMatch ends a running match that a seat has won, or nobody if it is 0. Nothing changes if it has ended already.
func (s *Store) FinishMatch(ctx context.Context, lease Lease, tick int64, winner int) error {
	return wrap("finish match", s.whileHeld(ctx, `, finished AS (
			UPDATE matches m SET status = 'finished', finished_at = now(), winner_seat = nullif($4::integer, 0),
				current_tick = greatest(m.current_tick, $3)
			FROM lease WHERE m.id = lease.match_id AND m.status = 'running'
		)`, lease.Match, lease.Token, tick, winner))
}

// whileHeld runs a write that starts with [heldLease], and returns ErrLeaseLost if the lease has gone to somebody else.
func (s *Store) whileHeld(ctx context.Context, write string, args ...any) error {
	var held bool
	if err := s.pool.QueryRow(ctx, heldLease+write+` SELECT EXISTS (SELECT FROM lease)`, args...).Scan(&held); err != nil {
		return err
	}
	if !held {
		return ErrLeaseLost
	}
	return nil
}
