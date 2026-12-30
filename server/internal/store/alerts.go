package store

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The kinds of alerts that a player can choose.
const (
	AlertWar        = "war"
	AlertSiege      = "siege"
	AlertInsolvency = "insolvency"
	AlertProposal   = "proposal"
)

// AlertSettings is what a player has chosen about alerts. The zero value is that of a player who has chosen nothing, and gets none.
type AlertSettings struct {
	// Email and Browser are the kinds of alerts for each channel.
	Email, Browser []string
	// Quiet is nil without quiet hours.
	Quiet *QuietHours
	// TimeZone is a name of the IANA database, or empty if nothing was chosen yet.
	TimeZone string
}

// QuietHours are two different times of the day, in minutes after midnight. From belongs to them, and Until does not.
type QuietHours struct{ From, Until int }

const alertColumns = `a.email_kinds, a.browser_kinds, a.quiet_from, a.quiet_until, a.time_zone`

// quietScan takes the two columns of the quiet hours.
type quietScan struct{ from, until *int }

func (q quietScan) hours() *QuietHours {
	if q.from == nil || q.until == nil {
		return nil
	}
	return &QuietHours{From: *q.from, Until: *q.until}
}

// AlertSettings returns what a player has chosen.
func (s *Store) AlertSettings(ctx context.Context, user UserID) (AlertSettings, error) {
	var a AlertSettings
	var q quietScan
	err := s.pool.QueryRow(ctx, `SELECT `+alertColumns+` FROM alert_settings a WHERE a.user_id = $1`, user).
		Scan(&a.Email, &a.Browser, &q.from, &q.until, &a.TimeZone)
	if errors.Is(err, pgx.ErrNoRows) {
		return AlertSettings{}, nil
	}
	a.Quiet = q.hours()
	return a, wrap("read alert settings", err)
}

// SaveAlertSettings stores what a player has chosen. If that adds a kind of email, only what happens from now on makes one.
func (s *Store) SaveAlertSettings(ctx context.Context, user UserID, a AlertSettings) error {
	return wrap("save alert settings", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var before []string
		err := tx.QueryRow(ctx, `SELECT email_kinds FROM alert_settings WHERE user_id = $1 FOR UPDATE`, user).Scan(&before)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var q quietScan
		if a.Quiet != nil {
			q = quietScan{&a.Quiet.From, &a.Quiet.Until}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO alert_settings (user_id, email_kinds, browser_kinds, quiet_from, quiet_until, time_zone, stop_token)
			VALUES ($1, coalesce($2::text[], '{}'), coalesce($3::text[], '{}'), $4, $5, $6, $7)
			ON CONFLICT (user_id) DO UPDATE SET email_kinds = excluded.email_kinds, browser_kinds = excluded.browser_kinds,
				quiet_from = excluded.quiet_from, quiet_until = excluded.quiet_until, time_zone = excluded.time_zone`,
			user, a.Email, a.Browser, q.from, q.until, a.TimeZone, rand.Text()); err != nil {
			return err
		}
		if !slices.ContainsFunc(a.Email, func(kind string) bool { return !slices.Contains(before, kind) }) {
			return nil
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO alert_marks AS k (user_id, match_id, tick)
			SELECT s.user_id, m.id, m.current_tick FROM match_seats s JOIN matches m ON m.id = s.match_id
			WHERE s.user_id = $1 AND m.status IN ('running', 'paused')
			ON CONFLICT (user_id, match_id) DO UPDATE SET tick = greatest(k.tick, excluded.tick)`, user)
		return err
	}))
}

// StopAlertEmails turns off all emails of the player whose token it is, and nothing else. It returns ErrNotFound if it is nobody's.
func (s *Store) StopAlertEmails(ctx context.Context, token string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE alert_settings SET email_kinds = '{}' WHERE stop_token = $1`, token)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return wrap("stop alert emails", err)
}

// AlertSeat is a seat of a player who wants emails.
type AlertSeat struct {
	Match MatchID
	Seat  int
	User  UserID
	// After is the last tick of which the player needs no email: of the last visit, of the last email, or from which the seat
	// is theirs. Nobody else may learn it.
	After    int64
	Settings AlertSettings
	// Emailed is when the player got emails in the last 24 hours or so.
	Emailed []time.Time
}

// AlertSeats returns the seats in some matches whose players want emails and can get them: the account is in good standing and has
// an address, and the nation has not lost. There are none in a tutorial.
func (s *Store) AlertSeats(ctx context.Context, matches []MatchID) ([]AlertSeat, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT s.match_id, s.seat_no, s.user_id, greatest(s.last_seen_tick, s.joined_tick, k.tick, 0), a.emailed_at, `+alertColumns+`
		FROM match_seats s
		JOIN alert_settings a ON a.user_id = s.user_id
		JOIN users u ON u.id = s.user_id
		LEFT JOIN alert_marks k ON k.user_id = s.user_id AND k.match_id = s.match_id
		WHERE s.match_id = ANY($1::uuid[]) AND s.controller = 'human' AND s.eliminated_tick IS NULL
			AND NOT EXISTS (SELECT FROM matches m WHERE m.id = s.match_id AND m.is_tutorial)
			AND a.email_kinds <> '{}' AND coalesce(u.email, '') <> '' AND `+standing+` = 'active'
		ORDER BY s.user_id, s.match_id`, matches)
	seats, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (x AlertSeat, err error) {
		var q quietScan
		err = row.Scan(&x.Match, &x.Seat, &x.User, &x.After, &x.Emailed,
			&x.Settings.Email, &x.Settings.Browser, &q.from, &q.until, &x.Settings.TimeZone)
		x.Settings.Quiet = q.hours()
		return x, err
	})
	return seats, wrap("list seats for alerts", err)
}

// AlertEmail is an email that is about to be sent.
type AlertEmail struct {
	User UserID
	At   time.Time
	// Marks has the tick up to which it tells of each match.
	Marks map[MatchID]int64
	// Since is the time from which earlier emails still count for the limits.
	Since time.Time
}

// AlertRecipient is where an email goes, and what stops the next one.
type AlertRecipient struct{ Address, StopToken string }

// ClaimAlertEmail decides whether an email may be sent, and writes down that it was, in one step. So no two servers send
// it, and a choice of the player counts at once. It asks allow with the settings and the earlier emails as they are now. It returns
// false if allow does, or if the player cannot get emails any more. After an error or a crash the email is not sent again.
func (s *Store) ClaimAlertEmail(ctx context.Context, e AlertEmail, allow func(AlertSettings, []time.Time) bool) (to AlertRecipient, ok bool, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var a AlertSettings
		var q quietScan
		var emailed []time.Time
		err := tx.QueryRow(ctx, `
			SELECT u.email, a.stop_token, a.emailed_at, `+alertColumns+` FROM alert_settings a JOIN users u ON u.id = a.user_id
			WHERE a.user_id = $1 AND coalesce(u.email, '') <> '' AND `+standing+` = 'active' FOR UPDATE OF a`, e.User).
			Scan(&to.Address, &to.StopToken, &emailed, &a.Email, &a.Browser, &q.from, &q.until, &a.TimeZone)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		a.Quiet = q.hours()
		if err != nil || !allow(a, emailed) {
			return err
		}
		emailed = slices.DeleteFunc(emailed, func(at time.Time) bool { return at.Before(e.Since) })
		if _, err := tx.Exec(ctx, `UPDATE alert_settings SET emailed_at = $2 WHERE user_id = $1`, e.User, append(emailed, e.At)); err != nil {
			return err
		}
		for match, tick := range e.Marks {
			if _, err := tx.Exec(ctx, `
				INSERT INTO alert_marks AS k (user_id, match_id, tick) VALUES ($1, $2, $3)
				ON CONFLICT (user_id, match_id) DO UPDATE SET tick = greatest(k.tick, excluded.tick)`, e.User, match, tick); err != nil {
				return err
			}
		}
		ok = true
		return nil
	})
	if err != nil || !ok {
		return AlertRecipient{}, false, wrap("claim alert email", err)
	}
	return to, true, nil
}

// TidyAlerts removes what no limit and no match needs any more: the times of emails from before since, and the marks of matches that
// are over or that the player has left.
func (s *Store) TidyAlerts(ctx context.Context, since time.Time) error {
	_, err := s.pool.Exec(ctx, `
		WITH times AS (
			UPDATE alert_settings SET emailed_at = ARRAY(SELECT t FROM unnest(emailed_at) t WHERE t >= $1 ORDER BY t)
			WHERE $1 > ANY(emailed_at)
		)
		DELETE FROM alert_marks k WHERE NOT EXISTS (
			SELECT FROM matches m JOIN match_seats s ON s.match_id = m.id AND s.user_id = k.user_id
			WHERE m.id = k.match_id AND m.status IN ('running', 'paused'))`, since)
	return wrap("tidy alerts", err)
}
