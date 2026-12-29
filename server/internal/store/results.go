package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Why a match ended.
const (
	// EndedByTime is for a match that ran for its full length.
	EndedByTime = "time"
	// EndedByLastNation is for a match in which all nations but the winner have lost.
	EndedByLastNation = "last_nation"
	// EndedByNobody is for a match in which nobody is left.
	EndedByNobody = "nobody"
)

// What happened in a match that everybody in it knew at once.
const (
	EventAnnexation   = "annexation"
	EventEmbargo      = "embargo"
	EventClaim        = "claim"
	EventCondemnation = "condemnation"
)

// Rank is how a seat did in a match.
type Rank struct {
	Seat int
	// Rank is 1 for the best. Seats can share one. It is 0 for a player whom a sanction had taken out of the ranking when the match
	// ended; the others keep their places.
	Rank                         int
	Economy, Diplomacy, Military int
}

// Event is one entry of the timeline of a match.
type Event struct {
	Tick int64
	// Kind is one of the Event constants.
	Kind string
	// Seat is the one that was annexed, by Other, or that brought a resolution against Other.
	Seat, Other int
	// Province is the key of the one that is claimed, and otherwise empty.
	Province string
}

// DayScore is the total score of a seat at the end of a day.
type DayScore struct {
	Tick        int64
	Seat, Total int
}

// Results is how a match ended.
type Results struct {
	Tick int64
	// EndedBy is one of the EndedBy constants.
	EndedBy string
	// Winner is a seat, or 0 if nobody won.
	Winner int
	// Losers are all seats that have lost.
	Losers []Elimination
	// Ranking has every seat, the best first.
	Ranking []Rank
	// Events and Days are in the order of their ticks.
	Events []Event
	Days   []DayScore
}

// FinishMatch ends a running match and writes down its results, all in one statement, so there are either all of them or
// none. Nothing changes if it has ended already, so it can be repeated.
func (s *Store) FinishMatch(ctx context.Context, lease Lease, r Results) error {
	seats, ticks, routes := losses(r.Losers)
	var ranked, ranks, economy, diplomacy, military []int
	for _, x := range r.Ranking {
		ranked, ranks = append(ranked, x.Seat), append(ranks, x.Rank)
		economy, diplomacy, military = append(economy, x.Economy), append(diplomacy, x.Diplomacy), append(military, x.Military)
	}
	var eventTicks, dayTicks []int64
	var kinds, provinces []string
	var by, to, scored, totals []int
	for _, x := range r.Events {
		eventTicks, kinds, provinces = append(eventTicks, x.Tick), append(kinds, x.Kind), append(provinces, x.Province)
		by, to = append(by, x.Seat), append(to, x.Other)
	}
	for _, x := range r.Days {
		dayTicks, scored, totals = append(dayTicks, x.Tick), append(scored, x.Seat), append(totals, x.Total)
	}
	// Everything takes the match from finished, which has no row if the match was over before.
	return wrap("finish match", s.whileHeld(ctx, `, finished AS (
			UPDATE matches m SET status = 'finished', finished_at = now(), winner_seat = nullif($4::integer, 0),
				finished_tick = $3, ended_by = $5, current_tick = greatest(m.current_tick, $3)
			FROM lease WHERE m.id = lease.match_id AND m.status = 'running' RETURNING m.id
		), lost AS (
			UPDATE match_seats s SET eliminated_tick = e.tick, elimination = e.route
			FROM finished, unnest($6::integer[], $7::bigint[], $8::text[]) AS e (seat, tick, route)
			WHERE s.match_id = finished.id AND s.seat_no = e.seat AND s.eliminated_tick IS NULL
		), ranked AS (
			INSERT INTO match_results (match_id, seat_no, rank, economy_score, diplomacy_score, military_score)
			SELECT finished.id, r.* FROM finished,
				unnest($9::integer[], $10::integer[], $11::integer[], $12::integer[], $13::integer[]) AS r
		), happened AS (
			INSERT INTO match_events (match_id, event_no, tick, kind, seat_no, other_seat, province_key)
			SELECT finished.id, e.no, e.tick, e.kind, e.seat, e.other, nullif(e.province, '') FROM finished,
				unnest($14::bigint[], $15::text[], $16::integer[], $17::integer[], $18::text[])
				WITH ORDINALITY AS e (tick, kind, seat, other, province, no)
		), scored AS (
			INSERT INTO match_daily_scores (match_id, tick, seat_no, total_score)
			SELECT finished.id, d.* FROM finished, unnest($19::bigint[], $20::integer[], $21::integer[]) AS d
		)`, lease.Match, lease.Token, r.Tick, r.Winner, r.EndedBy, seats, ticks, routes,
		ranked, ranks, economy, diplomacy, military, eventTicks, kinds, by, to, provinces, dayTicks, scored, totals))
}

// Results returns how a match ended, or ErrNotFound for one that goes on, that does not exist, or that ended before there
// were results. It does not judge who may see them.
func (s *Store) Results(ctx context.Context, id MatchID) (Results, error) {
	var r Results
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `
			SELECT finished_tick, ended_by, coalesce(winner_seat, 0) FROM matches
			WHERE id = $1 AND status = 'finished' AND ended_by IS NOT NULL`, id)
		var found bool
		if _, err := pgx.ForEachRow(rows, []any{&r.Tick, &r.EndedBy, &r.Winner}, func() error { found = true; return nil }); err != nil {
			return err
		}
		if !found {
			return ErrNotFound
		}
		var err error
		rows, _ = tx.Query(ctx, `
			SELECT seat_no, eliminated_tick, elimination FROM match_seats
			WHERE match_id = $1 AND eliminated_tick IS NOT NULL ORDER BY eliminated_tick, seat_no`, id)
		if r.Losers, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Elimination]); err != nil {
			return err
		}
		rows, _ = tx.Query(ctx, `
			SELECT seat_no, CASE WHEN out THEN 0 ELSE rank END, economy_score, diplomacy_score, military_score
			FROM (SELECT r.*, EXISTS (
				SELECT FROM matches m JOIN match_seats p ON p.match_id = m.id AND p.seat_no = r.seat_no JOIN sanctions x ON x.user_id = p.user_id
				WHERE m.id = r.match_id AND x.kind = 'unranked' AND x.lifted_at IS NULL
					AND x.starts_at <= m.finished_at AND (x.ends_at IS NULL OR x.ends_at > m.finished_at)) AS out
				FROM match_results r WHERE r.match_id = $1) ranked
			ORDER BY out, rank, seat_no`, id)
		if r.Ranking, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Rank]); err != nil {
			return err
		}
		rows, _ = tx.Query(ctx, `
			SELECT tick, kind, seat_no, other_seat, coalesce(province_key, '') FROM match_events
			WHERE match_id = $1 ORDER BY event_no`, id)
		if r.Events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Event]); err != nil {
			return err
		}
		rows, _ = tx.Query(ctx, `
			SELECT tick, seat_no, total_score FROM match_daily_scores WHERE match_id = $1 ORDER BY tick, seat_no`, id)
		r.Days, err = pgx.CollectRows(rows, pgx.RowToStructByPos[DayScore])
		return err
	})
	return r, wrap("get results", err)
}
