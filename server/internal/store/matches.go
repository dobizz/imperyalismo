package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	// ErrNationTaken reports a nation that another seat in the match has.
	ErrNationTaken = errors.New("nation is taken")
	// ErrLeft reports a player who has left the match after its start. Such a player can never join it again.
	ErrLeft = errors.New("the player has left this match")
	// ErrInspected reports a moderator who has opened the case of somebody in the match. They can never join it.
	ErrInspected = errors.New("the player has looked into this match as a moderator")
	// ErrNoBotSeat reports a running match in which no bot has a seat that a player could take over.
	ErrNoBotSeat = errors.New("no bot has a seat to take over")
)

// MatchID identifies a match. It is a UUID.
type MatchID string

// StatusLobby is the status of a match that players can still join.
const StatusLobby = "lobby"

// Who controls a seat.
const (
	ControllerHuman = "human"
	ControllerBot   = "bot"
)

// levelAfterLeaving is the level of the bot that takes over the seat of a player who left or deleted the account.
const levelAfterLeaving = "medium"

// handoverTicks is how much later than the last tick that the database knows a seat counts as taken over: 20 seconds. The
// server that runs the match records its tick every few seconds, and stops if it cannot do so for the length of a lease.
// So the match has not reached that tick yet, and nothing after it can be from before the player came.
const handoverTicks = 100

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
	// Tutorial says that the match teaches one player the game. It counts for nothing, and nobody can join it.
	Tutorial  bool
	CreatedAt time.Time
	// FinishedAt is nil as long as the match is not over.
	FinishedAt *time.Time
	// WinnerSeat is 0 as long as nobody has won.
	WinnerSeat int
	// EndedBy is one of the EndedBy constants, and empty as long as the match goes on and for one from before there were
	// results.
	EndedBy string
	// Young says that the match runs and has not yet lasted so long that nobody can join it any more.
	Young bool
	// Suspended says that the match stands still until a server with its rules runs it. The game was updated since it began.
	Suspended bool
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

// TakesLateJoins reports whether the match runs, is young enough to be joined, and has a seat that a player could take over.
func (m Match) TakesLateJoins() bool {
	return m.Young && slices.ContainsFunc(m.Seats, func(s Seat) bool {
		return s.Controller == ControllerBot && s.Elimination == ""
	})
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
		id, err = insertMatch(ctx, tx, m)
		return err
	})
	return id, wrap("create match", err)
}

// insertMatch stores a match in the lobby, with the host in seat 1 and the bots after it.
func insertMatch(ctx context.Context, tx pgx.Tx, m NewMatch) (id MatchID, err error) {
	if err := tx.QueryRow(ctx, `
		INSERT INTO matches (name, host_user_id, duration_days, end_tick, max_seats, is_private,
			invite_code, ruleset_version, content_hash, seed)
		VALUES ($1, $2, nullif($3::smallint, 0), nullif($4::bigint, 0), $5, $6, nullif($7, ''), $8, $9, $10)
		RETURNING id`, m.Name, m.Host, m.DurationDays, m.EndTick, m.MaxSeats, m.Private,
		m.InviteCode, m.RulesetVersion, m.ContentHash, m.Seed).Scan(&id); err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO match_seats (match_id, seat_no, user_id, controller, bot_level)
		SELECT $1::uuid, 1, $2::uuid, 'human', NULL
		UNION ALL
		SELECT $1, 1 + n, NULL, 'bot', level FROM unnest($3::text[]) WITH ORDINALITY AS bots (level, n)`,
		id, m.Host, m.BotLevels)
	return id, err
}

// Joiner is what decides about a player who wants to join a match, besides the match itself.
type Joiner struct {
	// Active is the number of active matches the player is in.
	Active int
	// Left says that the player has left this match after its start.
	Left bool
}

// JoinMatch gives the player a seat. Before the match starts this is the free one with the lowest number, and in a running
// match that of a bot whose nation is still in the game, drawn at random. It first calls allow with the match and what is
// known of the player, and changes nothing if that returns an error. Neither can change in between, so allow can safely
// decide about limits.
//
// Do not join a match in which the player already has a seat, which is full, or which is neither in the lobby nor young:
// allow must refuse. JoinMatch returns ErrNotFound if there is no such match or the player has no active account,
// ErrNoBotSeat if the last bot has just lost its nation, and, whatever allow says, ErrEliminated if the player has lost in
// the match, ErrLeft if the player has left it and ErrInspected if the player has looked into it as a moderator.
func (s *Store) JoinMatch(ctx context.Context, id MatchID, user UserID, allow func(m Match, player Joiner) error) error {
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
		left, err := hasLeft(ctx, tx, id, user)
		if err != nil {
			return err
		}
		if err := allow(m, Joiner{active, left}); err != nil {
			return err
		}
		if seat, ok := m.SeatOf(user); ok && seat.Elimination != "" {
			return ErrEliminated
		}
		if left {
			return ErrLeft
		}
		if err := notInspected(ctx, tx, id, user); err != nil {
			return err
		}
		if m.Status != StatusLobby {
			return takeOver(ctx, tx, id, user)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO match_seats (match_id, seat_no, user_id, controller)
			SELECT $1, min(no), $2, 'human' FROM generate_series(1, $3::integer) AS no
			WHERE no NOT IN (SELECT seat_no FROM match_seats WHERE match_id = $1)`, id, user, m.MaxSeats)
		return err
	}))
}

// notInspected returns ErrInspected if the player has looked into the match as a moderator. The player must be locked.
func notInspected(ctx context.Context, tx pgx.Tx, id MatchID, user UserID) error {
	var inspected bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM match_inspections WHERE match_id = $1 AND user_id = $2)`, id, user).Scan(&inspected)
	if err == nil && inspected {
		return ErrInspected
	}
	return err
}

// takeOver gives the player the seat of a bot. A bot that loses its nation while this
// waits for its row is passed over.
func takeOver(ctx context.Context, tx pgx.Tx, id MatchID, user UserID) error {
	tag, err := tx.Exec(ctx, `
		UPDATE match_seats s SET user_id = $2, controller = 'human', bot_level = NULL, picked = false, joined_at = now(),
			joined_tick = m.current_tick + $3, last_seen_tick = m.current_tick + $3
		FROM matches m
		WHERE m.id = $1 AND s.match_id = m.id AND s.seat_no = (
			SELECT seat_no FROM match_seats
			WHERE match_id = $1 AND controller = 'bot' AND eliminated_tick IS NULL
			ORDER BY random() LIMIT 1 FOR UPDATE)`, id, user, handoverTicks)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNoBotSeat
	}
	return err
}

// HasLeft reports whether a player has left a match after its start.
func (s *Store) HasLeft(ctx context.Context, id MatchID, user UserID) (bool, error) {
	left, err := hasLeft(ctx, s.pool, id, user)
	return left, wrap("read departure", err)
}

func hasLeft(ctx context.Context, q querier, id MatchID, user UserID) (bool, error) {
	rows, _ := q.Query(ctx, `
		SELECT EXISTS (SELECT FROM match_departures WHERE match_id = $1 AND user_id = $2)`, id, user)
	return pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool])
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

// isYoung holds for a match m that runs, is not suspended and has not lasted for a tenth of its length. A match without an end counts as one of
// 30 days, whose pace it has.
const isYoung = `(m.status = 'running' AND NOT ` + isSuspended + ` AND m.current_tick * 10 < coalesce(m.end_tick, 30 * 24 * 60 * 60 * 5))`

// OpenMatches lists the newest public matches that the player can join: those in the lobby with a free seat, and the young
// ones in which a bot has a nation. Those that the player is in, has left or has looked into as a moderator are not among them,
// and neither is a match that no server runs now.
func (s *Store) OpenMatches(ctx context.Context, user UserID) ([]Match, error) {
	matches, err := readMatches(ctx, s.pool, `
		WHERE NOT m.is_private
			AND (m.status = 'lobby' AND m.max_seats > (SELECT count(*) FROM match_seats s WHERE s.match_id = m.id)
				OR `+isYoung+`
					AND EXISTS (SELECT FROM match_leases l WHERE l.match_id = m.id AND l.expires_at > now())
					AND EXISTS (SELECT FROM match_seats s
						WHERE s.match_id = m.id AND s.controller = 'bot' AND s.eliminated_tick IS NULL)
					AND NOT EXISTS (SELECT FROM match_departures d WHERE d.match_id = m.id AND d.user_id = $1))
			AND NOT EXISTS (SELECT FROM match_seats s WHERE s.match_id = m.id AND s.user_id = $1)
			AND NOT EXISTS (SELECT FROM match_inspections i WHERE i.match_id = m.id AND i.user_id = $1)
		ORDER BY m.created_at DESC, m.id DESC
		LIMIT $2`, user, maxOpenMatches)
	return matches, wrap("list open matches", err)
}

// isActive holds for a seat s in match m that the player still plays or is about to play.
const isActive = `s.eliminated_tick IS NULL AND m.status IN ('lobby', 'starting', 'running', 'paused')`

// ActiveMatches lists the matches that count towards the player's limit, and the tutorial, which does not, newest first.
func (s *Store) ActiveMatches(ctx context.Context, user UserID) ([]Match, error) {
	matches, err := readMatches(ctx, s.pool, `
		JOIN match_seats s ON s.match_id = m.id
		WHERE s.user_id = $1 AND `+isActive+`
		ORDER BY m.created_at DESC, m.id DESC`, user)
	return matches, wrap("list active matches", err)
}

// FinishedMatches lists the matches that are over and in which the player has a seat, the one that ended last first. An old
// one falls off the list. It leaves out tutorials, and those that ended at since or before, unless since is the zero time.
func (s *Store) FinishedMatches(ctx context.Context, user UserID, since time.Time) ([]Match, error) {
	matches, err := readMatches(ctx, s.pool, `
		JOIN match_seats s ON s.match_id = m.id
		WHERE s.user_id = $1 AND m.status = 'finished' AND NOT m.is_tutorial AND ($3::timestamptz IS NULL OR m.finished_at IS NULL OR m.finished_at > $3)
		ORDER BY m.finished_at DESC NULLS LAST, m.id DESC
		LIMIT $2`, user, maxFinishedMatches, optional(since))
	return matches, wrap("list finished matches", err)
}

// lockPlayer keeps other transactions from changing which matches the player is in, and returns the
// number of active ones, without the tutorial. Counting is a statement of its own so that it sees what others did while
// this one waited for the lock.
func lockPlayer(ctx context.Context, tx pgx.Tx, user UserID) (active int, err error) {
	tag, err := tx.Exec(ctx, `SELECT FROM users u WHERE u.id = $1 AND `+standing+` = $2 FOR NO KEY UPDATE`, user, StatusActive)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, ErrNotFound
	}
	err = tx.QueryRow(ctx, `
		SELECT count(*) FROM match_seats s JOIN matches m ON m.id = s.match_id
		WHERE s.user_id = $1 AND NOT m.is_tutorial AND `+isActive, user).Scan(&active)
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
			coalesce(m.invite_code, '') AS invite_code, m.is_tutorial AS tutorial, m.created_at, m.finished_at,
			coalesce(m.winner_seat, 0) AS winner_seat, coalesce(m.ended_by, '') AS ended_by, `+isYoung+` AS young, `+isSuspended+` AS suspended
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

// LeaveMatch takes the player's seat in a match away. It first calls allow with the match, which cannot change in between,
// and changes nothing if that returns an error. If allow returns true the match is cancelled instead, and keeps its seats as
// a record.
//
// In the lobby the seat is free afterwards. In a match that has started a bot takes it over, and the player can never come
// back: the departure is kept, and everything that belonged to the player in this match and not to the nation is removed,
// also the role of the host. What agents were allowed to do ends, and stays on record. A tutorial that has started is over instead, without results. Allow must refuse any other match. LeaveMatch returns ErrNotFound if there is no such match or
// the player has no active account, and ErrEliminated if the player has lost in it, because that seat stays.
func (s *Store) LeaveMatch(ctx context.Context, id MatchID, user UserID, allow func(Match) (cancel bool, err error)) error {
	return wrap("leave match", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The departure refers to the player, so the order of the locks matters here too. See JoinMatch.
		if _, err := lockPlayer(ctx, tx, user); err != nil {
			return err
		}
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
		switch {
		case cancel:
			// No agent has done anything in a match that never started, so nothing about them is worth keeping.
			_, err = tx.Exec(ctx, `
				WITH agents AS (DELETE FROM agent_grants WHERE match_id = $1) UPDATE matches SET status = 'cancelled' WHERE id = $1`, id)
		case m.Status == StatusLobby:
			_, err = tx.Exec(ctx, `
				WITH agents AS (DELETE FROM agent_grants WHERE match_id = $1 AND user_id = $2)
				DELETE FROM match_seats WHERE match_id = $1 AND user_id = $2`, id, user)
		case m.Tutorial:
			_, err = tx.Exec(ctx, `UPDATE matches SET status = 'finished', finished_at = now() WHERE id = $1`, id)
		default:
			err = handToBot(ctx, tx, id, user)
		}
		return err
	}))
}

// handToBot is what is left to do when a player leaves a match that has started.
func handToBot(ctx context.Context, tx pgx.Tx, id MatchID, user UserID) error {
	tag, err := tx.Exec(ctx, `
		UPDATE match_seats SET user_id = NULL, controller = 'bot', bot_level = $3, last_seen_tick = NULL, joined_tick = NULL
		WHERE match_id = $1 AND user_id = $2 AND eliminated_tick IS NULL`, id, user, levelAfterLeaving)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 { // It lost while this waited for the row.
		return ErrEliminated
	}
	for _, sql := range []string{
		`INSERT INTO match_departures (match_id, user_id, left_tick) SELECT id, $2, current_tick FROM matches WHERE id = $1`,
		`UPDATE matches SET host_user_id = NULL WHERE id = $1 AND host_user_id = $2`,
		`DELETE FROM chat_mutes WHERE match_id = $1 AND user_id = $2`,
		revokeOnLeaving,
		`DELETE FROM socket_tickets t USING sessions s
			WHERE t.match_id = $1 AND s.token_hash = t.session_hash AND s.user_id = $2`,
	} {
		if _, err := tx.Exec(ctx, sql, id, user); err != nil {
			return err
		}
	}
	return nil
}
