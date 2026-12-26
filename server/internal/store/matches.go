package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrNationTaken reports a nation that another seat in the match has.
var ErrNationTaken = errors.New("nation is taken")

// MatchID identifies a match. It is a UUID.
type MatchID string

// StatusLobby is the status of a match that players can still join.
const StatusLobby = "lobby"

// Who controls a seat.
const (
	ControllerHuman = "human"
	ControllerBot   = "bot"
)

// maxOpenMatches is the longest list of open matches.
const maxOpenMatches = 100

// maxFinishedMatches is the longest list of matches that are over.
const maxFinishedMatches = 20

// Match is a match as the lobby knows it. It leaves out the seed, which no player may learn.
type Match struct {
	ID   MatchID
	Name string
	// Host is empty if the account was deleted.
	Host   UserID
	Status string
	// DurationDays is 0 for a match without an end.
	DurationDays int
	MaxSeats     int
	Private      bool
	// InviteCode is empty for a public match. It is secret: only the host may see it.
	InviteCode string
	CreatedAt  time.Time
	// WinnerSeat is 0 as long as nobody has won.
	WinnerSeat int
	// EndedBy is one of the EndedBy constants, and empty as long as the match goes on and for one from before there were
	// results.
	EndedBy string
	// Seats are the taken seats in order of their number.
	Seats []Seat `db:"-"`
}

// SeatOf returns the player's seat, and whether there is one.
func (m Match) SeatOf(user UserID) (Seat, bool) {
	for _, seat := range m.Seats {
		if seat.User == user {
			return seat, true
		}
	}
	return Seat{}, false
}

// Seat is a taken seat in a match.
type Seat struct {
	No int
	// User is empty for a bot and for a deleted account.
	User UserID
	// PlayerName is empty for a bot and for a player who has not chosen a name.
	PlayerName string
	Controller string
	// BotLevel is empty for a person.
	BotLevel string
	// Nation is empty until it is reserved or assigned.
	Nation string
	// Picked says that the player reserved the nation.
	Picked bool
	// Elimination is how the nation lost the game, and empty while it plays. EliminatedTick is when.
	Elimination    string
	EliminatedTick int64
}

// NewMatch is what a match is created with. The host takes seat 1 and the bots the seats after it.
type NewMatch struct {
	Name string
	Host UserID
	// DurationDays and EndTick are both 0 for a match without an end.
	DurationDays   int
	EndTick        int64
	MaxSeats       int
	Private        bool
	InviteCode     string
	RulesetVersion string
	ContentHash    []byte
	Seed           []byte
	BotLevels      []string
}

// CreateMatch stores a match and its first seats. It first calls allow with the number of active
// matches the host is in, and stores nothing if that returns an error. The number cannot change
// in between. It returns ErrNotFound if the host has no active account.
func (s *Store) CreateMatch(ctx context.Context, m NewMatch, allow func(active int) error) (MatchID, error) {
	var id MatchID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		active, err := lockPlayer(ctx, tx, m.Host)
		if err != nil {
			return err
		}
		if err := allow(active); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO matches (name, host_user_id, duration_days, end_tick, max_seats, is_private,
				invite_code, ruleset_version, content_hash, seed)
			VALUES ($1, $2, nullif($3::smallint, 0), nullif($4::bigint, 0), $5, $6, nullif($7, ''), $8, $9, $10)
			RETURNING id`, m.Name, m.Host, m.DurationDays, m.EndTick, m.MaxSeats, m.Private,
			m.InviteCode, m.RulesetVersion, m.ContentHash, m.Seed).Scan(&id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO match_seats (match_id, seat_no, user_id, controller, bot_level)
			SELECT $1::uuid, 1, $2::uuid, 'human', NULL
			UNION ALL
			SELECT $1, 1 + n, NULL, 'bot', level FROM unnest($3::text[]) WITH ORDINALITY AS bots (level, n)`,
			id, m.Host, m.BotLevels)
		return err
	})
	return id, wrap("create match", err)
}

// JoinMatch gives the player the free seat with the lowest number. It first calls allow with the
// match and the number of active matches the player is in, and changes nothing if that returns an
// error. Neither can change in between, so allow can safely decide about limits.
//
// Do not join a match in which the player already has a seat or which is full: allow must refuse.
// JoinMatch returns ErrNotFound if there is no such match or the player has no active account, and
// ErrEliminated, whatever allow says, if the player has lost in the match.
func (s *Store) JoinMatch(ctx context.Context, id MatchID, user UserID, allow func(m Match, active int) error) error {
	return wrap("join match", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Every transaction locks the player before the match, so two cannot wait for each other.
		active, err := lockPlayer(ctx, tx, user)
		if err != nil {
			return err
		}
		m, err := lockMatch(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := allow(m, active); err != nil {
			return err
		}
		if seat, ok := m.SeatOf(user); ok && seat.Elimination != "" {
			return ErrEliminated
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO match_seats (match_id, seat_no, user_id, controller)
			SELECT $1, min(no), $2, 'human' FROM generate_series(1, $3::integer) AS no
			WHERE no NOT IN (SELECT seat_no FROM match_seats WHERE match_id = $1)`, id, user, m.MaxSeats)
		return err
	}))
}

// Match returns a match, or ErrNotFound. It does not judge who may see it.
func (s *Store) Match(ctx context.Context, id MatchID) (Match, error) {
	m, err := oneMatch(ctx, s.pool, id)
	return m, wrap("get match", err)
}

// InvitedMatch returns the private match with the invite code, or ErrNotFound.
func (s *Store) InvitedMatch(ctx context.Context, inviteCode string) (MatchID, error) {
	var id MatchID
	err := s.pool.QueryRow(ctx, `SELECT id FROM matches WHERE invite_code = $1`, inviteCode).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, wrap("find invited match", err)
}

// OpenMatches lists the newest public matches that have a free seat and that the player is not in.
func (s *Store) OpenMatches(ctx context.Context, user UserID) ([]Match, error) {
	matches, err := readMatches(ctx, s.pool, `
		WHERE m.status = 'lobby' AND NOT m.is_private
			AND m.max_seats > (SELECT count(*) FROM match_seats s WHERE s.match_id = m.id)
			AND NOT EXISTS (SELECT FROM match_seats s WHERE s.match_id = m.id AND s.user_id = $1)
		ORDER BY m.created_at DESC, m.id DESC
		LIMIT $2`, user, maxOpenMatches)
	return matches, wrap("list open matches", err)
}

// isActive holds for a seat s in match m that counts towards the limit of active matches.
const isActive = `s.eliminated_tick IS NULL AND m.status IN ('lobby', 'starting', 'running', 'paused')`

// ActiveMatches lists the matches that count towards the player's limit, newest first.
func (s *Store) ActiveMatches(ctx context.Context, user UserID) ([]Match, error) {
	matches, err := readMatches(ctx, s.pool, `
		JOIN match_seats s ON s.match_id = m.id
		WHERE s.user_id = $1 AND `+isActive+`
		ORDER BY m.created_at DESC, m.id DESC`, user)
	return matches, wrap("list active matches", err)
}

// FinishedMatches lists the matches that are over and in which the player has a seat, the one that ended last first. An old
// one falls off the list.
func (s *Store) FinishedMatches(ctx context.Context, user UserID) ([]Match, error) {
	matches, err := readMatches(ctx, s.pool, `
		JOIN match_seats s ON s.match_id = m.id
		WHERE s.user_id = $1 AND m.status = 'finished'
		ORDER BY m.finished_at DESC NULLS LAST, m.id DESC
		LIMIT $2`, user, maxFinishedMatches)
	return matches, wrap("list finished matches", err)
}

// lockPlayer keeps other transactions from changing which matches the player is in, and returns the
// number of active ones. Counting is a statement of its own so that it sees what others did while
// this one waited for the lock.
func lockPlayer(ctx context.Context, tx pgx.Tx, user UserID) (active int, err error) {
	tag, err := tx.Exec(ctx, `SELECT FROM users WHERE id = $1 AND status = $2 FOR NO KEY UPDATE`, user, StatusActive)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, ErrNotFound
	}
	err = tx.QueryRow(ctx, `
		SELECT count(*) FROM match_seats s JOIN matches m ON m.id = s.match_id
		WHERE s.user_id = $1 AND `+isActive, user).Scan(&active)
	return active, err
}

// lockMatch keeps other transactions from changing the match or its seats, and returns it. Reading
// is a separate statement for the same reason as in lockPlayer.
func lockMatch(ctx context.Context, tx pgx.Tx, id MatchID) (Match, error) {
	if _, err := tx.Exec(ctx, `SELECT FROM matches WHERE id = $1 FOR NO KEY UPDATE`, id); err != nil {
		return Match{}, err
	}
	return oneMatch(ctx, tx, id)
}

// querier is a pool or a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func oneMatch(ctx context.Context, q querier, id MatchID) (Match, error) {
	matches, err := readMatches(ctx, q, `WHERE m.id = $1`, id)
	if err != nil {
		return Match{}, err
	}
	if len(matches) == 0 {
		return Match{}, ErrNotFound
	}
	return matches[0], nil
}

// readMatches returns the matches m that the rest of the query selects, with their seats.
func readMatches(ctx context.Context, q querier, rest string, args ...any) ([]Match, error) {
	rows, err := q.Query(ctx, `
		SELECT m.id, m.name, coalesce(m.host_user_id::text, '') AS host, m.status,
			coalesce(m.duration_days, 0) AS duration_days, m.max_seats, m.is_private AS private,
			coalesce(m.invite_code, '') AS invite_code, m.created_at,
			coalesce(m.winner_seat, 0) AS winner_seat, coalesce(m.ended_by, '') AS ended_by
		FROM matches m `+rest, args...)
	if err != nil {
		return nil, err
	}
	matches, err := pgx.CollectRows(rows, pgx.RowToStructByName[Match])
	if err != nil {
		return nil, err
	}
	ids := make([]MatchID, len(matches))
	index := make(map[MatchID]int, len(matches))
	for i, m := range matches {
		ids[i], index[m.ID] = m.ID, i
	}
	rows, err = q.Query(ctx, `
		SELECT s.match_id, s.seat_no, coalesce(s.user_id::text, ''), coalesce(u.display_name, ''),
			s.controller, coalesce(s.bot_level, ''), coalesce(s.nation_key, ''), s.picked,
			coalesce(s.elimination, ''), coalesce(s.eliminated_tick, 0)
		FROM match_seats s LEFT JOIN users u ON u.id = s.user_id
		WHERE s.match_id = ANY($1)
		ORDER BY s.match_id, s.seat_no`, ids)
	if err != nil {
		return nil, err
	}
	var id MatchID
	var seat Seat
	_, err = pgx.ForEachRow(rows, []any{
		&id, &seat.No, &seat.User, &seat.PlayerName, &seat.Controller, &seat.BotLevel, &seat.Nation, &seat.Picked,
		&seat.Elimination, &seat.EliminatedTick,
	}, func() error {
		m := &matches[index[id]]
		m.Seats = append(m.Seats, seat)
		return nil
	})
	return matches, err
}

// ReserveNation gives the player's seat a nation, in place of any it had reserved. It first calls
// allow with the match, which cannot change in between, and changes nothing if that returns an
// error. It returns ErrNationTaken if another seat has the nation, and ErrNotFound if there is no
// such match or the player has no seat in it.
func (s *Store) ReserveNation(ctx context.Context, id MatchID, user UserID, nation string, allow func(Match) error) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		m, err := lockMatch(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := allow(m); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE match_seats SET nation_key = $3, picked = true
			WHERE match_id = $1 AND user_id = $2`, id, user, nation)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
	if violates(err, "match_seats_match_id_nation_key_key") {
		return ErrNationTaken
	}
	return wrap("reserve nation", err)
}

// StartMatch moves a match from the lobby to starting, and pins it to the given rules and game data.
// It first calls assign with the match, which cannot change in between, and the secret seed. The
// result holds the nation of each seat that has not reserved one, by seat number. An error from
// assign changes nothing. StartMatch returns ErrNotFound if there is no such match.
func (s *Store) StartMatch(ctx context.Context, id MatchID, rulesetVersion string, contentHash []byte, assign func(m Match, seed []byte) (map[int]string, error)) error {
	return wrap("start match", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		m, err := lockMatch(ctx, tx, id)
		if err != nil {
			return err
		}
		var seed []byte
		if err := tx.QueryRow(ctx, `
			UPDATE matches SET status = 'starting', ruleset_version = $2, content_hash = $3
			WHERE id = $1 RETURNING seed`, id, rulesetVersion, contentHash).Scan(&seed); err != nil {
			return err
		}
		nations, err := assign(m, seed)
		if err != nil {
			return err // This also undoes the change of status.
		}
		for no, nation := range nations {
			if _, err := tx.Exec(ctx, `
				UPDATE match_seats SET nation_key = $3, picked = false
				WHERE match_id = $1 AND seat_no = $2`, id, no, nation); err != nil {
				return err
			}
		}
		return nil
	}))
}

// LeaveMatch takes the player's seat in a match away. It first calls allow with the match, which
// cannot change in between, and changes nothing if that returns an error. If allow returns true the
// match is cancelled instead, and keeps its seats as a record. LeaveMatch returns ErrNotFound if
// there is no such match, and ErrEliminated if the player has lost in it, because that seat stays.
func (s *Store) LeaveMatch(ctx context.Context, id MatchID, user UserID, allow func(Match) (cancel bool, err error)) error {
	return wrap("leave match", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		m, err := lockMatch(ctx, tx, id)
		if err != nil {
			return err
		}
		cancel, err := allow(m)
		if err != nil {
			return err
		}
		if seat, ok := m.SeatOf(user); ok && seat.Elimination != "" {
			return ErrEliminated
		}
		if cancel {
			_, err = tx.Exec(ctx, `UPDATE matches SET status = 'cancelled' WHERE id = $1`, id)
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM match_seats WHERE match_id = $1 AND user_id = $2`, id, user)
		}
		return err
	}))
}
