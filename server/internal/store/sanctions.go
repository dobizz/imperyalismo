package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// MaxModerationText is the most characters of a report, of the reason of a sanction and of an appeal.
const MaxModerationText = 2000

// The kinds of sanctions. Each takes effect in this package: a suspension or a ban makes the account not active (see standing), a
// mute stops SaveChat, and Results leaves out the place of a player who is not ranked. A warning only tells the player.
const (
	SanctionWarning    = "warning"
	SanctionUnranked   = "unranked"
	SanctionChatMute   = "chat_mute"
	SanctionSuspension = "suspension"
	SanctionBan        = "ban"
)

const (
	// reportEvery is how long a player must wait before they can report the same player in the same match again.
	reportEvery = 24 * time.Hour
	// maxReportsPerDay is how many reports a player can make within 24 hours.
	maxReportsPerDay = 10
)

var (
	// ErrMuted reports a player whom a moderator has forbidden to write.
	ErrMuted = errors.New("the player may not write")
	// ErrAlreadyReported reports a second report about the same player in the same match within a day.
	ErrAlreadyReported = errors.New("the player has reported this one already")
	// ErrTooManyReports reports a player who has made as many reports within a day as one may.
	ErrTooManyReports = errors.New("too many reports")
	// ErrSeatChanged reports a seat that another player has now than the one that was meant.
	ErrSeatChanged = errors.New("somebody else has the seat")
	// ErrNotInForce reports a sanction that is over or was lifted.
	ErrNotInForce = errors.New("the sanction is not in force")
	// ErrAppealed reports a sanction against which the player has appealed already.
	ErrAppealed = errors.New("there is an appeal already")
)

// isInForce holds for a sanction x that has an effect now.
const isInForce = `(x.lifted_at IS NULL AND x.starts_at <= now() AND (x.ends_at IS NULL OR x.ends_at > now()))`

// standing is the status of an account u. A suspension or a ban in force bars it, and stops doing so by itself. So the column
// says only what an operator has set by hand.
const standing = `(CASE WHEN u.status <> 'active' THEN u.status ELSE coalesce((
	SELECT CASE x.kind WHEN 'ban' THEN 'banned' ELSE 'suspended' END FROM sanctions x
	WHERE x.user_id = u.id AND x.kind IN ('ban', 'suspension') AND ` + isInForce + ` ORDER BY x.kind LIMIT 1), 'active') END)`

// OwnSanction is what a player is told of a sanction against them.
type OwnSanction struct {
	ID       string
	Kind     string
	Reason   string
	StartsAt time.Time
	// EndsAt and LiftedAt are nil if there is no such time.
	EndsAt, LiftedAt *time.Time
	InForce          bool
	// Appeal is the status of the player's appeal: "open", "granted", "rejected", or empty without one.
	Appeal string
}

// SanctionsOf lists the sanctions against a player for that player, the newest first. Who issued them is not told.
func (s *Store) SanctionsOf(ctx context.Context, user UserID) ([]OwnSanction, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT x.id::text, x.kind, x.reason, x.starts_at, x.ends_at, x.lifted_at, `+isInForce+`, coalesce(a.status, '')
		FROM sanctions x LEFT JOIN sanction_appeals a ON a.sanction_id = x.id
		WHERE x.user_id = $1 ORDER BY x.starts_at DESC, x.id DESC`, user)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[OwnSanction])
	return list, wrap("list sanctions", err)
}

// Appeal stores what a player says against a sanction. It returns ErrNotFound unless the sanction is the player's, ErrNotInForce
// if it is over and ErrAppealed if the player has appealed before, whatever became of that.
func (s *Store) Appeal(ctx context.Context, user UserID, sanction, text string) error {
	return wrap("appeal", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var inForce, appealed bool
		// The lock waits for a moderator who is just lifting it.
		if _, err := tx.Exec(ctx, `SELECT FROM sanctions WHERE id = $1 AND user_id = $2 FOR UPDATE`, sanction, user); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			SELECT `+isInForce+`, EXISTS (SELECT FROM sanction_appeals a WHERE a.sanction_id = x.id)
			FROM sanctions x WHERE x.id = $1 AND x.user_id = $2`, sanction, user).Scan(&inForce, &appealed)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case appealed:
			return ErrAppealed
		case !inForce:
			return ErrNotInForce
		}
		_, err = tx.Exec(ctx, `INSERT INTO sanction_appeals (sanction_id, body) VALUES ($1, $2)`, sanction, text)
		return err
	}))
}

// NewReport is a report about the player in a seat of a match.
type NewReport struct {
	Reporter UserID
	Match    MatchID
	Seat     int
	// Name is that of the player who is meant, as the reporter saw it, because a seat can pass to somebody else.
	Name   string
	Reason string
	// Details may be empty.
	Details string
}

// Report stores a report. It returns ErrNotFound unless the reporter has a seat in the match and another person has the one that
// is meant, ErrSeatChanged if that is somebody with another name, ErrAlreadyReported and ErrTooManyReports. All of these follow
// from what the reporter did or can see. Nothing says what became of an earlier report.
func (s *Store) Report(ctx context.Context, r NewReport) error {
	return wrap("report", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The lock lets the reports of one player be counted one after the other.
		if _, err := lockPlayer(ctx, tx, r.Reporter); err != nil {
			return err
		}
		var reported UserID
		var name string
		err := tx.QueryRow(ctx, `
			SELECT u.id, coalesce(u.display_name, '')
			FROM match_seats own JOIN match_seats o ON o.match_id = own.match_id AND o.controller = 'human' JOIN users u ON u.id = o.user_id
			WHERE own.match_id = $1 AND own.user_id = $2 AND o.seat_no = $3 AND u.id <> $2`, r.Match, r.Reporter, r.Seat).Scan(&reported, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if name != r.Name {
			return ErrSeatChanged
		}
		var today, same int
		if err := tx.QueryRow(ctx, `
			SELECT count(*), count(*) FILTER (WHERE reported_id = $2 AND match_id = $3)
			FROM player_reports WHERE reporter_id = $1 AND created_at > now() - $4::interval`,
			r.Reporter, reported, r.Match, reportEvery).Scan(&today, &same); err != nil {
			return err
		}
		switch {
		case same > 0:
			return ErrAlreadyReported
		case today >= maxReportsPerDay:
			return ErrTooManyReports
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO player_reports (reporter_id, reported_id, match_id, reason, details) VALUES ($1, $2, $3, $4, nullif($5, ''))`,
			r.Reporter, reported, r.Match, r.Reason, r.Details)
		return err
	}))
}
