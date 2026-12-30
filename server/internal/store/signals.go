package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// signalEvery is the shortest time between two signals of the same kind about a player in a match. What goes on for days is one
// line a day for whoever reviews it.
const signalEvery = 24 * time.Hour

// Signal is a sign that a player may be cheating. It is for moderators only, see [Store.Case]: no player, bot or agent may learn of it.
type Signal struct {
	User  UserID
	Match MatchID
	Kind  string
	// Weight says how much it means, from 1 to 100.
	Weight int
	// Evidence is a JSON object. It names seats and ticks and never an account, because the deletion of an account leaves the
	// signals about others as they are.
	Evidence json.RawMessage
}

// SaveSignals stores signals, all or none. It leaves out those of players whose account is gone, those from a tutorial, and those that say the same as
// one from less than a day ago: about the same player, match, kind and, if the evidence has one, partner_seat. So it can be repeated.
func (s *Store) SaveSignals(ctx context.Context, signals []Signal) error {
	users, matches, kinds := make([]string, len(signals)), make([]string, len(signals)), make([]string, len(signals))
	weights, evidence := make([]int, len(signals)), make([]string, len(signals))
	for i, x := range signals {
		users[i], matches[i], kinds[i], weights[i], evidence[i] = string(x.User), string(x.Match), x.Kind, x.Weight, string(x.Evidence)
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO cheat_signals (user_id, match_id, kind, weight, evidence)
		SELECT DISTINCT ON (n.user_id, n.match_id, n.kind, n.evidence->'partner_seat') n.user_id, n.match_id, n.kind, n.weight, n.evidence
		FROM unnest($1::uuid[], $2::uuid[], $3::text[], $4::smallint[], $5::jsonb[]) WITH ORDINALITY
			AS n (user_id, match_id, kind, weight, evidence, place)
		JOIN users u ON u.id = n.user_id
		WHERE NOT EXISTS (SELECT FROM matches m WHERE m.id = n.match_id AND m.is_tutorial) AND NOT EXISTS (
			SELECT FROM cheat_signals o
			WHERE o.user_id = n.user_id AND o.created_at > now() - $6::interval AND o.match_id = n.match_id AND o.kind = n.kind
				AND o.evidence->'partner_seat' IS NOT DISTINCT FROM n.evidence->'partner_seat')
		ORDER BY n.user_id, n.match_id, n.kind, n.evidence->'partner_seat', n.place`,
		users, matches, kinds, weights, evidence, signalEvery)
	return wrap("save signals", err)
}

// RhythmQuery says which commands [Store.Rhythms] looks at.
type RhythmQuery struct {
	// Window is how far back it looks, and Ticks how many ticks a match runs in that time at most.
	Window time.Duration
	Ticks  int64
	// Only pauses between two commands from LeastPause to MostPause count for the pace, and only the newest Pauses of them.
	LeastPause, MostPause time.Duration
	Pauses                int
	// Tolerance is how many percent a steady pause may differ from the median.
	Tolerance int
}

// Rhythm is when a player sent commands from the browser.
type Rhythm struct {
	User     UserID
	Seat     int
	Commands int
	// Rest is the longest time without a command in the window, also at its beginning and end.
	Rest time.Duration
	// Pauses is how many pauses count for the pace, Median the middle one, and Steady how many are about as long.
	Pauses, Steady int
	Median         time.Duration
}

// Rhythms returns when the players of a match have sent commands lately, by seat. Commands of agents, bots and caretakers do not
// count, nor do those that somebody else sent who had the seat before.
//
// It reads the part of the log that is in the window, which takes a while in a busy match.
func (s *Store) Rhythms(ctx context.Context, id MatchID, q RhythmQuery) ([]Rhythm, error) {
	// The log has no index by time. The recorded hashes say which command was the newest at a tick from before the window.
	rows, _ := s.pool.Query(ctx, `
		WITH played AS (
			SELECT c.seat_no, p.user_id, c.received_at, c.received_at - lag(c.received_at) OVER (PARTITION BY c.seat_no ORDER BY c.seq) AS pause
			FROM match_commands c JOIN match_seats p ON p.match_id = c.match_id AND p.seat_no = c.seat_no
			WHERE c.match_id = $1 AND c.seq > coalesce((
					SELECT h.last_seq FROM match_state_hashes h JOIN matches m ON m.id = h.match_id
					WHERE h.match_id = $1 AND h.tick <= m.current_tick - $3 ORDER BY h.tick DESC LIMIT 1), 0)
				AND c.source = 'web' AND c.received_at > now() - $2::interval AND c.received_at >= p.joined_at
				AND p.controller = 'human' AND p.user_id IS NOT NULL
		), rests AS (
			SELECT seat_no, user_id, count(*) AS commands,
				greatest(max(pause), now() - max(received_at), min(received_at) - (now() - $2::interval)) AS rest
			FROM played GROUP BY seat_no, user_id
		), recent AS (
			SELECT seat_no, pause, row_number() OVER (PARTITION BY seat_no ORDER BY received_at DESC) AS place
			FROM played WHERE pause BETWEEN $4::interval AND $5::interval
		), middles AS (
			SELECT seat_no, percentile_cont(0.5) WITHIN GROUP (ORDER BY pause) AS median FROM recent WHERE place <= $6 GROUP BY seat_no
		), paces AS (
			SELECT r.seat_no, m.median, count(*) AS pauses,
				count(*) FILTER (WHERE r.pause BETWEEN m.median * (100 - $7::integer) / 100 AND m.median * (100 + $7::integer) / 100) AS steady
			FROM recent r JOIN middles m USING (seat_no) WHERE r.place <= $6 GROUP BY r.seat_no, m.median
		)
		SELECT user_id AS "user", seat_no AS seat, commands, rest, coalesce(pauses, 0) AS pauses, coalesce(steady, 0) AS steady,
			coalesce(median, '0') AS median
		FROM rests LEFT JOIN paces USING (seat_no) ORDER BY seat_no`,
		id, q.Window, q.Ticks, q.LeastPause, q.MostPause, q.Pauses, q.Tolerance)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByName[Rhythm])
	return list, wrap("read rhythms", err)
}
