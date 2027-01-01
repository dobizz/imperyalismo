package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The roles of an account. An operator sets them with cmd/admin.
const (
	RolePlayer    = "player"
	RoleModerator = "moderator"
	RoleAdmin     = "admin"
)

const (
	// maxCases, maxCaseItems, maxCaseEvents and maxCaseMessages are the most that a moderator gets of each at once.
	maxCases        = 100
	maxCaseItems    = 100
	maxCaseEvents   = 100
	maxCaseMessages = 200
)

var (
	// ErrOwnReport reports a moderator who would decide about a report of their own.
	ErrOwnReport = errors.New("the moderator made this report")
	// ErrOwnSanction reports a moderator who would decide about an appeal against a sanction of their own.
	ErrOwnSanction = errors.New("the moderator issued this sanction")
	// ErrDecided reports a report or an appeal that somebody has decided already.
	ErrDecided = errors.New("this is decided already")
)

// IsModerator reports whether an account may use the tools of moderators. This package checks it again in every call of them.
func (u User) IsModerator() bool { return u.Role == RoleModerator || u.Role == RoleAdmin }

// What a moderator may see is decided by the two conditions below and nowhere else. $1 is always the moderator.
//
// A moderator must not learn anything about a match that goes on and in which they have a seat, had one or have lost: no signal, no
// report, and not even that there is one. Such a match is an "own" one. It begins in the lobby, because what somebody learns there
// is still of use when the match runs. Whoever else has or had a seat in it is out of reach altogether, because even a suspension
// tells that a nation has nobody. To that moderator such an account looks like one that does not exist.
const ownMatches = `own AS (
	SELECT m.id FROM matches m JOIN (
		SELECT match_id FROM match_seats WHERE user_id = $1 UNION SELECT match_id FROM match_departures WHERE user_id = $1
	) p ON p.match_id = m.id WHERE m.status NOT IN ('finished', 'cancelled'))`

// mayReview holds for an account u whose case the moderator may see. Nobody sees their own, and only an admin that of a moderator.
const mayReview = `(u.id <> $1 AND (u.role = 'player' OR (SELECT role FROM users WHERE id = $1) = 'admin')
	AND NOT EXISTS (SELECT FROM match_seats s WHERE s.user_id = u.id AND s.match_id IN (SELECT id FROM own))
	AND NOT EXISTS (SELECT FROM match_departures d WHERE d.user_id = u.id AND d.match_id IN (SELECT id FROM own)))`

// mayShow holds for something x that belongs to a match the moderator may know of. mayReview leaves out nearly all others with the
// account. What is left is a player who was reported in the lobby and is not in the match any more.
const mayShow = `(x.match_id IS NULL OR x.match_id NOT IN (SELECT id FROM own))`

// event is what a call of a moderator or a command of an operator leaves in the audit trail.
type event struct {
	action string
	// account is whom it is about, or empty.
	account UserID
	// details never name anybody, in any way: they stay when an account is deleted.
	details map[string]any
}

func writeEvent(ctx context.Context, tx pgx.Tx, actor UserID, e event) error {
	details, err := json.Marshal(e.details)
	if err != nil {
		return err
	}
	if e.details == nil {
		details = []byte("{}")
	}
	// The database accepts an ID in capitals or braces. The cast writes it in the one form that Case and DeleteUser look for.
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_events (actor_id, action, target, details)
		VALUES (nullif($1, '')::uuid, $2, coalesce('user:' || nullif($3, '')::uuid::text, 'none'), $4)`,
		string(actor), e.action, string(e.account), details)
	return err
}

// moderate runs one call of a moderator and writes down what it was, both or neither. It returns ErrNotFound for anybody who is no
// moderator now. The lock keeps the moderator from joining a match meanwhile, see lockPlayer.
func (s *Store) moderate(ctx context.Context, moderator UserID, do func(pgx.Tx) (event, error)) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			SELECT FROM users u WHERE u.id = $1 AND u.role IN ('moderator', 'admin') AND `+standing+` = 'active' FOR NO KEY UPDATE`, moderator)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		e, err := do(tx)
		if err != nil {
			return err
		}
		return writeEvent(ctx, tx, moderator, e)
	})
}

// onCase is moderate for everything about one account, so each such call goes through this one check. It returns ErrNotFound for an
// account that the moderator may not review, as for one that does not exist. From then on the moderator can never join the matches
// of the account that go on now, because the case tells about them.
func (s *Store) onCase(ctx context.Context, moderator, account UserID, action string, do func(pgx.Tx) (details map[string]any, err error)) error {
	return s.moderate(ctx, moderator, func(tx pgx.Tx) (event, error) {
		// The lock holds back the deletion of the account.
		if _, err := tx.Exec(ctx, `SELECT FROM users WHERE id = $1 FOR KEY SHARE`, account); err != nil {
			return event{}, err
		}
		var may bool
		if err := tx.QueryRow(ctx, `
			WITH `+ownMatches+` SELECT EXISTS (SELECT FROM users u WHERE u.id = $2 AND `+mayReview+`)`, moderator, account).Scan(&may); err != nil {
			return event{}, err
		}
		if !may {
			return event{}, ErrNotFound
		}
		details, err := do(tx)
		if err != nil {
			return event{}, err
		}
		// Reports and signals also name matches of the lobby that the player has left. It comes last, so that it has every match
		// that the call showed. A match that the case hides is not among them: a refusal to come back to it would tell of it.
		_, err = tx.Exec(ctx, `
			WITH `+ownMatches+`
			INSERT INTO match_inspections (match_id, user_id)
			SELECT m.id, $1 FROM matches m JOIN (
				SELECT match_id FROM match_seats WHERE user_id = $2 UNION SELECT match_id FROM match_departures WHERE user_id = $2
				UNION SELECT match_id FROM player_reports WHERE reported_id = $2 UNION SELECT match_id FROM cheat_signals WHERE user_id = $2
			) x ON x.match_id = m.id WHERE m.status NOT IN ('finished', 'cancelled') AND `+mayShow+`
			ON CONFLICT DO NOTHING`, moderator, account)
		return event{action, account, details}, err
	})
}

// CaseSummary says that something about a player waits for a moderator. It does not say in which match.
type CaseSummary struct {
	Account UserID
	// Name is empty if the player has none.
	Name    string
	Reports int
	Signals int
	// Weight is the sum of that of the signals.
	Weight  int
	Appeals int
	// Since is when the oldest of them came.
	Since time.Time
}

// OpenCases lists the players about whom there is an open report, a signal that nobody has looked at or an open appeal: appeals
// first, then reports, then by the weight of the signals. What the moderator may not see is not counted either.
func (s *Store) OpenCases(ctx context.Context, moderator UserID) ([]CaseSummary, error) {
	var list []CaseSummary
	err := s.moderate(ctx, moderator, func(tx pgx.Tx) (event, error) {
		rows, _ := tx.Query(ctx, `
			WITH `+ownMatches+`, items AS (
				SELECT reported_id AS user_id, match_id, created_at, 1 AS report, 0 AS signal, 0 AS weight, 0 AS appeal
				FROM player_reports WHERE status = 'open'
				UNION ALL SELECT user_id, match_id, created_at, 0, 1, weight, 0 FROM cheat_signals WHERE reviewed_at IS NULL
				UNION ALL SELECT s.user_id, NULL, a.created_at, 0, 0, 0, 1
				FROM sanction_appeals a JOIN sanctions s ON s.id = a.sanction_id WHERE a.status = 'open'
			)
			SELECT u.id, coalesce(u.display_name, ''), sum(x.report), sum(x.signal), sum(x.weight), sum(x.appeal), min(x.created_at)
			FROM items x JOIN users u ON u.id = x.user_id
			WHERE `+mayShow+` AND `+mayReview+`
			GROUP BY u.id
			ORDER BY sum(x.appeal) > 0 DESC, sum(x.report) > 0 DESC, sum(x.weight) DESC, min(x.created_at), u.id
			LIMIT $2`, moderator, maxCases)
		var err error
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[CaseSummary])
		return event{action: "cases.list"}, err
	})
	return list, wrap("list cases", err)
}

// FindAccount returns the player with a name, or with one that looks like it. It returns ErrNotFound if there is none, or none that
// the moderator may review.
func (s *Store) FindAccount(ctx context.Context, moderator UserID, name string) (UserID, error) {
	var found UserID
	err := s.moderate(ctx, moderator, func(tx pgx.Tx) (event, error) {
		// As in the index users_display_name_key.
		err := tx.QueryRow(ctx, `
			WITH `+ownMatches+` SELECT u.id FROM users u
			WHERE translate(lower(u.display_name), '01i -_', 'oll') = translate(lower($2), '01i -_', 'oll') AND `+mayReview,
			moderator, name).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil // The search is written down all the same.
		}
		return event{action: "account.find", account: found}, err
	})
	if err == nil && found == "" {
		err = ErrNotFound
	}
	return found, wrap("find account", err)
}

// MatchRef names a match. All of it is empty if the match is gone.
type MatchRef struct {
	ID     MatchID
	Name   string
	Status string
}

// ReportView is a report as a moderator sees it. Its text is what a player wrote, so never trust it, and never log it.
type ReportView struct {
	ID              string
	Reason, Details string
	Status          string
	CreatedAt       time.Time
	// Reporter is a display name, or empty if the account is gone.
	Reporter string
	// Own says that the moderator made it.
	Own   bool
	Match MatchRef
}

// SignalView is a [Signal] as a moderator sees it.
type SignalView struct {
	ID        string
	Kind      string
	Weight    int
	Evidence  json.RawMessage
	CreatedAt time.Time
	Reviewed  bool
	Match     MatchRef
}

// AppealView is an appeal as a moderator sees it. ID is empty if there is none.
type AppealView struct {
	ID, Text, Status     string
	CreatedAt, DecidedAt *time.Time
}

// SanctionView is a sanction as a moderator sees it.
type SanctionView struct {
	ID           string
	Kind, Reason string
	StartsAt     time.Time
	// EndsAt and LiftedAt are nil if there is no such time.
	EndsAt, LiftedAt *time.Time
	InForce          bool
	// IssuedBy is a display name, or empty if the account is gone.
	IssuedBy string
	// Own says that the moderator issued it.
	Own    bool
	Appeal AppealView
}

// AuditEvent is something that a moderator did about an account.
type AuditEvent struct {
	Action string
	// Actor is a display name, or empty for an operator and for an account that is gone.
	Actor     string
	Details   json.RawMessage
	CreatedAt time.Time
}

// Case is what a moderator sees of an account. It has no email address.
type Case struct {
	Account   UserID
	Name      string
	Status    string
	CreatedAt time.Time
	// Reports and Signals have the open ones first, then the newest. Older ones are left out if there are very many.
	Reports   []ReportView
	Signals   []SignalView
	Sanctions []SanctionView
	History   []AuditEvent
}

// Case returns what is known about an account.
func (s *Store) Case(ctx context.Context, moderator, account UserID) (Case, error) {
	var c Case
	err := s.onCase(ctx, moderator, account, "case.open", func(tx pgx.Tx) (map[string]any, error) {
		user, err := scanUser(tx.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1`, account))
		if err != nil {
			return nil, err
		}
		c = Case{Account: user.ID, Name: user.DisplayName, Status: user.Status, CreatedAt: user.CreatedAt}
		const match = `coalesce(m.id::text, ''), coalesce(m.name, ''), coalesce(m.status, '')`
		rows, _ := tx.Query(ctx, `
			WITH `+ownMatches+`
			SELECT x.id::text, x.reason, coalesce(x.details, ''), x.status, x.created_at, coalesce(r.display_name, ''),
				x.reporter_id IS NOT DISTINCT FROM $1, `+match+`
			FROM player_reports x LEFT JOIN users r ON r.id = x.reporter_id LEFT JOIN matches m ON m.id = x.match_id
			WHERE x.reported_id = $2 AND `+mayShow+` ORDER BY x.status = 'open' DESC, x.created_at DESC, x.id LIMIT $3`,
			moderator, account, maxCaseItems)
		if c.Reports, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (r ReportView, err error) {
			err = row.Scan(&r.ID, &r.Reason, &r.Details, &r.Status, &r.CreatedAt, &r.Reporter, &r.Own, &r.Match.ID, &r.Match.Name, &r.Match.Status)
			return r, err
		}); err != nil {
			return nil, err
		}
		rows, _ = tx.Query(ctx, `
			WITH `+ownMatches+`
			SELECT x.id::text, x.kind, x.weight, x.evidence, x.created_at, x.reviewed_at IS NOT NULL, `+match+`
			FROM cheat_signals x LEFT JOIN matches m ON m.id = x.match_id
			WHERE x.user_id = $2 AND `+mayShow+` ORDER BY x.reviewed_at IS NULL DESC, x.created_at DESC, x.id LIMIT $3`,
			moderator, account, maxCaseItems)
		if c.Signals, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (x SignalView, err error) {
			err = row.Scan(&x.ID, &x.Kind, &x.Weight, &x.Evidence, &x.CreatedAt, &x.Reviewed, &x.Match.ID, &x.Match.Name, &x.Match.Status)
			return x, err
		}); err != nil {
			return nil, err
		}
		rows, _ = tx.Query(ctx, `
			SELECT x.id::text, x.kind, x.reason, x.starts_at, x.ends_at, x.lifted_at, `+isInForce+`, coalesce(i.display_name, ''),
				x.issued_by IS NOT DISTINCT FROM $1, coalesce(a.id::text, ''), coalesce(a.body, ''), coalesce(a.status, ''), a.created_at, a.decided_at
			FROM sanctions x LEFT JOIN users i ON i.id = x.issued_by LEFT JOIN sanction_appeals a ON a.sanction_id = x.id
			WHERE x.user_id = $2 ORDER BY x.starts_at DESC, x.id DESC`, moderator, account)
		if c.Sanctions, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (x SanctionView, err error) {
			err = row.Scan(&x.ID, &x.Kind, &x.Reason, &x.StartsAt, &x.EndsAt, &x.LiftedAt, &x.InForce, &x.IssuedBy, &x.Own,
				&x.Appeal.ID, &x.Appeal.Text, &x.Appeal.Status, &x.Appeal.CreatedAt, &x.Appeal.DecidedAt)
			return x, err
		}); err != nil {
			return nil, err
		}
		rows, _ = tx.Query(ctx, `
			WITH `+ownMatches+`
			SELECT e.action, coalesce(u.display_name, ''), e.details, e.created_at FROM audit_events e LEFT JOIN users u ON u.id = e.actor_id
			WHERE e.target = 'user:' || $2::text AND NOT EXISTS (SELECT FROM own WHERE own.id::text = e.details->>'match')
			ORDER BY e.created_at DESC, e.id DESC LIMIT $3`, moderator, string(account), maxCaseEvents)
		c.History, err = pgx.CollectRows(rows, pgx.RowToStructByPos[AuditEvent])
		return nil, err
	})
	return c, wrap("open case", err)
}

// CommandCount says how many commands of a player are in the log of a match, from one source. It does not say what they are.
type CommandCount struct {
	// Source is "web" for the browser, "mcp" for an agent and "bot" for a caretaker.
	Source              string
	Count               int
	FirstTick, LastTick int64
	FirstAt, LastAt     time.Time
}

// Evidence is what the database has about a player in one match, beside the signals. It holds nothing of the state of the match.
type Evidence struct {
	Match MatchRef
	Tick  int64
	// LogGone says that the log and the chat were removed long after the end.
	LogGone bool
	// Seat is 0 if the player has none any more.
	Seat   int
	Nation string
	// Hashes is how many state hashes cmd/replay can compare.
	Hashes   int
	Commands []CommandCount
	// Chat has the newest messages that the player wrote to everybody, and to those who have reported the player in this match. The
	// oldest is first.
	Chat []ChatMessage
}

// Evidence returns what is stored about a player in a match that a report or a signal about the player names. It returns ErrNotFound
// for any other match.
func (s *Store) Evidence(ctx context.Context, moderator, account UserID, id MatchID) (Evidence, error) {
	var e Evidence
	err := s.onCase(ctx, moderator, account, "evidence.open", func(tx pgx.Tx) (map[string]any, error) {
		err := tx.QueryRow(ctx, `
			WITH `+ownMatches+`, named AS (
				SELECT match_id FROM player_reports WHERE reported_id = $2 UNION SELECT match_id FROM cheat_signals WHERE user_id = $2)
			SELECT m.id, m.name, m.status, m.current_tick, m.cleared_at IS NOT NULL, coalesce(p.seat_no, 0), coalesce(p.nation_key, ''),
				(SELECT count(*) FROM match_state_hashes h WHERE h.match_id = m.id)
			FROM named x JOIN matches m ON m.id = x.match_id LEFT JOIN match_seats p ON p.match_id = m.id AND p.user_id = $2
			WHERE x.match_id = $3 AND `+mayShow, moderator, account, id).
			Scan(&e.Match.ID, &e.Match.Name, &e.Match.Status, &e.Tick, &e.LogGone, &e.Seat, &e.Nation, &e.Hashes)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		// Whoever had the seat before is somebody else.
		rows, _ := tx.Query(ctx, `
			SELECT c.source, count(*), min(c.tick), max(c.tick), min(c.received_at), max(c.received_at)
			FROM match_seats p JOIN match_commands c ON c.match_id = p.match_id AND c.seat_no = p.seat_no AND c.received_at >= p.joined_at
			WHERE p.match_id = $1 AND p.user_id = $2 GROUP BY c.source ORDER BY c.source`, id, account)
		if e.Commands, err = pgx.CollectRows(rows, pgx.RowToStructByPos[CommandCount]); err != nil {
			return nil, err
		}
		// A private message is for two accounts only. The one who reports it is one of them.
		rows, _ = tx.Query(ctx, `
			SELECT c.sender_seat, coalesce(c.sender_user_id::text, ''), coalesce(c.recipient_seat, 0), c.body, c.created_at FROM chat_messages c
			WHERE c.match_id = $1 AND c.sender_user_id = $2 AND (c.recipient_seat IS NULL OR EXISTS (
				SELECT FROM player_reports r WHERE r.match_id = c.match_id AND r.reported_id = $2 AND r.reporter_id = c.recipient_user_id))
			ORDER BY c.id DESC LIMIT $3`, id, account, maxCaseMessages)
		e.Chat, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ChatMessage])
		slices.Reverse(e.Chat)
		return map[string]any{"match": id}, err
	})
	return e, wrap("open evidence", err)
}

// NewSanction is what a moderator issues.
type NewSanction struct {
	Kind string
	// Reason is for the player to read.
	Reason string
	// Days is 0 for a sanction without an end.
	Days int
}

// IssueSanction puts a sanction on a player, which is in force at once.
func (s *Store) IssueSanction(ctx context.Context, moderator, account UserID, n NewSanction) error {
	return wrap("issue sanction", s.onCase(ctx, moderator, account, "sanction.issue", func(tx pgx.Tx) (map[string]any, error) {
		var id string
		err := tx.QueryRow(ctx, `
			INSERT INTO sanctions (user_id, kind, reason, issued_by, ends_at)
			VALUES ($1, $2, $3, $4, now() + nullif($5::integer, 0) * interval '1 day') RETURNING id::text`,
			account, n.Kind, n.Reason, moderator, n.Days).Scan(&id)
		return map[string]any{"sanction": id, "kind": n.Kind, "days": n.Days}, err
	}))
}

// LiftSanction ends a sanction that is in force. An open appeal against it is granted with that.
func (s *Store) LiftSanction(ctx context.Context, moderator, account UserID, sanction string) error {
	return wrap("lift sanction", s.onCase(ctx, moderator, account, "sanction.lift", func(tx pgx.Tx) (map[string]any, error) {
		var kind string
		var inForce bool
		err := tx.QueryRow(ctx, `
			SELECT x.kind, `+isInForce+` FROM sanctions x WHERE x.id = $1 AND x.user_id = $2 FOR UPDATE`, sanction, account).Scan(&kind, &inForce)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil, ErrNotFound
		case err != nil:
			return nil, err
		case !inForce:
			return nil, ErrNotInForce
		}
		if _, err := tx.Exec(ctx, `UPDATE sanctions SET lifted_at = now() WHERE id = $1`, sanction); err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `
			UPDATE sanction_appeals SET status = 'granted', decided_at = now(), decided_by = $2 WHERE sanction_id = $1 AND status = 'open'`,
			sanction, moderator)
		return map[string]any{"sanction": sanction, "kind": kind}, err
	}))
}

// DecideReport closes a report: something was done about it, or not. A moderator cannot decide about a report of their own.
func (s *Store) DecideReport(ctx context.Context, moderator, account UserID, report string, actioned bool) error {
	return wrap("decide report", s.onCase(ctx, moderator, account, "report.decide", func(tx pgx.Tx) (map[string]any, error) {
		var match *string
		var status string
		var own bool
		err := tx.QueryRow(ctx, `
			WITH `+ownMatches+` SELECT x.match_id::text, x.status, x.reporter_id IS NOT DISTINCT FROM $1
			FROM player_reports x WHERE x.id = $2 AND x.reported_id = $3 AND `+mayShow+` FOR UPDATE OF x`, moderator, report, account).
			Scan(&match, &status, &own)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil, ErrNotFound
		case err != nil:
			return nil, err
		case own:
			return nil, ErrOwnReport
		case status != "open":
			return nil, ErrDecided
		}
		status = "dismissed"
		if actioned {
			status = "actioned"
		}
		_, err = tx.Exec(ctx, `UPDATE player_reports SET status = $2 WHERE id = $1`, report, status)
		return map[string]any{"report": report, "status": status, "match": match}, err
	}))
}

// ReviewSignals notes that the moderator has looked at these signals of the account, so they do not wait any more. It passes over
// others, and over those that were looked at before.
func (s *Store) ReviewSignals(ctx context.Context, moderator, account UserID, signals []string) error {
	return wrap("review signals", s.onCase(ctx, moderator, account, "signals.review", func(tx pgx.Tx) (map[string]any, error) {
		tag, err := tx.Exec(ctx, `
			WITH `+ownMatches+` UPDATE cheat_signals x SET reviewed_at = now()
			WHERE x.user_id = $2 AND x.id = ANY($3::uuid[]) AND x.reviewed_at IS NULL AND `+mayShow, moderator, account, signals)
		return map[string]any{"signals": tag.RowsAffected()}, err
	}))
}

// DecideAppeal grants or rejects an appeal. One that is granted lifts the sanction. The moderator who issued the sanction cannot
// decide about it.
func (s *Store) DecideAppeal(ctx context.Context, moderator, account UserID, appeal string, granted bool) error {
	return wrap("decide appeal", s.onCase(ctx, moderator, account, "appeal.decide", func(tx pgx.Tx) (map[string]any, error) {
		var sanction, status string
		var own bool
		// The sanction is locked first, as in LiftSanction and Appeal.
		if _, err := tx.Exec(ctx, `
			SELECT FROM sanctions x WHERE x.user_id = $2 AND x.id = (SELECT sanction_id FROM sanction_appeals WHERE id = $1) FOR UPDATE`,
			appeal, account); err != nil {
			return nil, err
		}
		err := tx.QueryRow(ctx, `
			SELECT x.id::text, a.status, x.issued_by IS NOT DISTINCT FROM $3
			FROM sanction_appeals a JOIN sanctions x ON x.id = a.sanction_id WHERE a.id = $1 AND x.user_id = $2`, appeal, account, moderator).
			Scan(&sanction, &status, &own)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil, ErrNotFound
		case err != nil:
			return nil, err
		case own:
			return nil, ErrOwnSanction
		case status != "open":
			return nil, ErrDecided
		}
		status = "rejected"
		if granted {
			status = "granted"
			if _, err := tx.Exec(ctx, `UPDATE sanctions SET lifted_at = now() WHERE id = $1 AND lifted_at IS NULL`, sanction); err != nil {
				return nil, err
			}
		}
		_, err = tx.Exec(ctx, `
			UPDATE sanction_appeals SET status = $2, decided_at = now(), decided_by = $3 WHERE id = $1`, appeal, status, moderator)
		return map[string]any{"appeal": appeal, "sanction": sanction, "status": status}, err
	}))
}

// SetRole changes what an account may do, or returns ErrNotFound. Only an operator can do this, with cmd/admin.
func (s *Store) SetRole(ctx context.Context, user UserID, role string) error {
	return wrap("set role", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE users SET role = $2 WHERE id = $1`, user, role)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return writeEvent(ctx, tx, "", event{action: "role.set", account: user, details: map[string]any{"role": role}})
	}))
}
