package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// MaxAgents is how many agents can have a grant for one seat.
	MaxAgents = 2
	// maxAgentChanges is how often a player can allow something to an agent within 24 hours. Pausing and revoking always work.
	maxAgentChanges = 100
	// maxAgentEvents is how many of the newest changes a player gets to see.
	maxAgentEvents = 200
)

var (
	// ErrTooManyAgents reports a seat that has as many agents as it can.
	ErrTooManyAgents = errors.New("the seat has too many agents")
	// ErrTooManyChanges reports a player who has allowed things to agents too often within a day.
	ErrTooManyChanges = errors.New("too many changes of agents")
)

// What can happen to a grant.
const (
	agentGranted = "granted"
	agentChanged = "changed"
	agentPaused  = "paused"
	agentResumed = "resumed"
	agentRevoked = "revoked"
)

// isGranted holds for a grant g that the player has neither revoked nor let run out. It may be paused.
const isGranted = `(g.revoked_at IS NULL AND (g.ends_at IS NULL OR g.ends_at > now()))`

// AgentSeat is what an agent of a player may do in a match now.
type AgentSeat struct {
	// Grant is the ID of the grant.
	Grant string
	Match MatchID
	// No is the number of the player's seat.
	No     int
	Scopes []string
	// EndsAt is nil if the grant lasts as long as the match.
	EndsAt *time.Time
}

// agentMayPlay holds for a grant g that counts now, with the match m and the seat s of its player.
const agentMayPlay = isGranted + ` AND g.paused_at IS NULL AND ` + isActive

// agentPlays selects the grants g of the player $1 to the agent $2 that count now, with the match m and the seat s.
const agentPlays = `
	FROM agent_grants g JOIN matches m ON m.id = g.match_id JOIN match_seats s ON s.match_id = g.match_id AND s.user_id = g.user_id
	WHERE g.user_id = $1 AND g.client_id = $2 AND ` + agentMayPlay

// AgentSeat returns the seat for which an agent may act, or ErrNotFound. Whoever acts for an agent must ask on every call: a
// grant that was paused, revoked or ran out, a seat that was left or has lost and a match that is over are all not found, and
// so is a match that does not exist, whatever text names it.
func (s *Store) AgentSeat(ctx context.Context, user UserID, match, client string) (AgentSeat, error) {
	if strings.ContainsRune(match, 0) { // The database takes no such text at all.
		return AgentSeat{}, ErrNotFound
	}
	rows, _ := s.pool.Query(ctx, `
		SELECT g.id::text, g.match_id, s.seat_no, g.scopes, g.ends_at `+agentPlays+` AND g.match_id::text = $3`, user, client, match)
	seat, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[AgentSeat])
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentSeat{}, ErrNotFound
	}
	return seat, wrap("find grant of an agent", err)
}

// AgentPlace is a match in which an agent may act now, with what its player sees of it in the lobby.
type AgentPlace struct {
	AgentSeat
	// Name is what the host has written.
	Name     string
	Status   string
	Tutorial bool
	// Suspended is as in Match.
	Suspended bool
	// Nation is the key of the nation of the seat, or empty as long as it has none.
	Nation string
}

// AgentPlaces lists all matches for which AgentSeat finds a seat, by their IDs.
func (s *Store) AgentPlaces(ctx context.Context, user UserID, client string) ([]AgentPlace, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT g.id::text, g.match_id, s.seat_no, g.scopes, g.ends_at, m.name, m.status, m.is_tutorial, `+isSuspended+`, coalesce(s.nation_key, '') `+agentPlays+`
		ORDER BY g.match_id::text`, user, client)
	places, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p AgentPlace, err error) {
		err = row.Scan(&p.Grant, &p.Match, &p.No, &p.Scopes, &p.EndsAt, &p.Name, &p.Status, &p.Tutorial, &p.Suspended, &p.Nation)
		return p, err
	})
	return places, wrap("list matches of an agent", err)
}

// SeatsWithAgents returns the numbers of the seats that others must see labelled: those whose player has granted an agent to
// play, also while that is paused. Nothing tells whether an agent has ever come. It is not part of a Match, because neither the
// server that runs the match nor the bots in it may know.
func (s *Store) SeatsWithAgents(ctx context.Context, match MatchID) ([]int, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT DISTINCT s.seat_no
		FROM agent_grants g JOIN matches m ON m.id = g.match_id JOIN match_seats s ON s.match_id = g.match_id AND s.user_id = g.user_id
		WHERE g.match_id = $1 AND `+isGranted+` AND `+isActive+` ORDER BY s.seat_no`, match)
	seats, err := pgx.CollectRows(rows, pgx.RowTo[int])
	return seats, wrap("list seats with agents", err)
}

// NewAgentGrant is what a player allows an agent in a match.
type NewAgentGrant struct {
	User   UserID
	Match  MatchID
	Client string
	Scopes []string
	// Lasts is 0 for a grant that lasts as long as the match.
	Lasts time.Duration
}

// GrantAgent lets an agent act for the player in a match, or changes what it may do there. A grant that is paused stays so. The
// same grant again changes nothing. It returns ErrNotFound unless the player has a seat in the match and both go on,
// ErrTooManyAgents and ErrTooManyChanges.
func (s *Store) GrantAgent(ctx context.Context, n NewAgentGrant) error {
	return wrap("grant agent", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The lock keeps the player in the match, and lets the grants of one player be counted one after the other.
		if _, err := lockPlayer(ctx, tx, n.User); err != nil {
			return err
		}
		// And this keeps the match from being cancelled, which removes the grants.
		if _, err := tx.Exec(ctx, `SELECT FROM matches WHERE id = $1 FOR NO KEY UPDATE`, n.Match); err != nil {
			return err
		}
		var seated bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT FROM match_seats s JOIN matches m ON m.id = s.match_id WHERE m.id = $1 AND s.user_id = $2 AND `+isActive+`)`,
			n.Match, n.User).Scan(&seated); err != nil {
			return err
		}
		if !seated {
			return ErrNotFound
		}
		var id string
		var scopes []string
		var sameEnd bool
		err := tx.QueryRow(ctx, `
			SELECT g.id::text, g.scopes, CASE WHEN $4::interval = interval '0' THEN g.ends_at IS NULL
				ELSE coalesce(g.ends_at BETWEEN now() + $4 - interval '1 minute' AND now() + $4, false) END
			FROM agent_grants g WHERE g.user_id = $1 AND g.match_id = $2 AND g.client_id = $3 AND g.revoked_at IS NULL`,
			n.User, n.Match, n.Client, n.Lasts).Scan(&id, &scopes, &sameEnd)
		isNew := errors.Is(err, pgx.ErrNoRows)
		if err != nil && !isNew {
			return err
		}
		if !isNew && sameEnd && slices.Equal(scopes, n.Scopes) {
			return nil
		}
		if err := mayAllowMore(ctx, tx, n.User); err != nil {
			return err
		}
		if !isNew {
			if _, err := tx.Exec(ctx, `
				UPDATE agent_grants SET scopes = $2, ends_at = now() + nullif($3::interval, interval '0') WHERE id = $1`, id, n.Scopes, n.Lasts); err != nil {
				return err
			}
			return noteGrant(ctx, tx, id, agentChanged)
		}
		var others int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM agent_grants WHERE user_id = $1 AND match_id = $2 AND revoked_at IS NULL`, n.User, n.Match).Scan(&others); err != nil {
			return err
		}
		if others >= MaxAgents {
			return ErrTooManyAgents
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO agent_grants (user_id, match_id, client_id, scopes, ends_at)
			VALUES ($1, $2, $3, $4, now() + nullif($5::interval, interval '0')) RETURNING id::text`,
			n.User, n.Match, n.Client, n.Scopes, n.Lasts).Scan(&id); err != nil {
			return err
		}
		return noteGrant(ctx, tx, id, agentGranted)
	}))
}

// mayAllowMore returns ErrTooManyChanges if the player has allowed things to agents too often. The player must be locked.
func mayAllowMore(ctx context.Context, tx pgx.Tx, user UserID) error {
	var today int
	err := tx.QueryRow(ctx, `
		SELECT count(*) FROM agent_grant_events e JOIN agent_grants g ON g.id = e.grant_id
		WHERE g.user_id = $1 AND e.action IN ('granted', 'changed', 'resumed') AND e.created_at > now() - interval '24 hours'`, user).Scan(&today)
	if err == nil && today >= maxAgentChanges {
		return ErrTooManyChanges
	}
	return err
}

// noteGrant writes down what has just happened to a grant.
func noteGrant(ctx context.Context, tx pgx.Tx, id, action string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO agent_grant_events (grant_id, action, scopes, ends_at) SELECT id, $2, scopes, ends_at FROM agent_grants WHERE id = $1`, id, action)
	return err
}

// PauseAgent stops an agent until ResumeAgent. It returns ErrNotFound unless the player has given the grant and not revoked it.
func (s *Store) PauseAgent(ctx context.Context, user UserID, grant string) error {
	return wrap("pause agent", s.changeGrant(ctx, user, grant, agentPaused))
}

// ResumeAgent ends the pause of an agent. Its errors are those of PauseAgent, and ErrTooManyChanges.
func (s *Store) ResumeAgent(ctx context.Context, user UserID, grant string) error {
	return wrap("resume agent", s.changeGrant(ctx, user, grant, agentResumed))
}

// RevokeAgent ends a grant for good. Doing it again changes nothing. It returns ErrNotFound unless the player has given the grant.
func (s *Store) RevokeAgent(ctx context.Context, user UserID, grant string) error {
	return wrap("revoke agent", s.changeGrant(ctx, user, grant, agentRevoked))
}

func (s *Store) changeGrant(ctx context.Context, user UserID, grant, action string) error {
	if strings.ContainsRune(grant, 0) {
		return ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// First the player, like everywhere else, so that two transactions cannot wait for each other.
		if _, err := lockPlayer(ctx, tx, user); err != nil {
			return err
		}
		var id string
		var paused, revoked bool
		err := tx.QueryRow(ctx, `
			SELECT id::text, paused_at IS NOT NULL, revoked_at IS NOT NULL FROM agent_grants
			WHERE id::text = $1 AND user_id = $2 FOR UPDATE`, grant, user).Scan(&id, &paused, &revoked)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && revoked && action != agentRevoked {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		set := ""
		switch {
		case action == agentRevoked && !revoked:
			set = "revoked_at = now()"
		case action == agentPaused && !paused:
			set = "paused_at = now()"
		case action == agentResumed && paused:
			if err := mayAllowMore(ctx, tx, user); err != nil {
				return err
			}
			set = "paused_at = NULL"
		default:
			return nil // It is so already.
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_grants SET `+set+` WHERE id = $1`, id); err != nil {
			return err
		}
		return noteGrant(ctx, tx, id, action)
	})
}

// AgentGrant is a grant that the player has not revoked.
type AgentGrant struct {
	ID        string
	Match     MatchID
	Client    string
	Scopes    []string
	CreatedAt time.Time
	// EndsAt is nil if the grant lasts as long as the match.
	EndsAt *time.Time
	Paused bool
	// Over says that EndsAt has passed.
	Over bool
}

// AgentEvent is something that the player did with a grant.
type AgentEvent struct {
	Match  MatchID
	Client string
	// Action is "granted", "changed", "paused", "resumed" or "revoked".
	Action string
	// Scopes and EndsAt are what the grant had from then on.
	Scopes []string
	EndsAt *time.Time
	At     time.Time
}

// AgentMatch is a match of a player with what agents may do in it.
type AgentMatch struct {
	ID       MatchID
	Name     string
	Status   string
	Tutorial bool
	// Open says that the player has a seat in the match and both go on. Without that no grant has any effect.
	Open bool
	// Grants are those that are not revoked, the oldest first. Events are the newest first.
	Grants []AgentGrant `db:"-"`
	Events []AgentEvent `db:"-"`
}

// AgentMatches lists the matches in which the player can let agents play, and those in which one was allowed to. The newest come
// first, and those that are over for the player at the end.
func (s *Store) AgentMatches(ctx context.Context, user UserID) ([]AgentMatch, error) {
	var matches []AgentMatch
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `
			SELECT * FROM (
				SELECT m.id, m.name, m.status, m.is_tutorial AS tutorial,
					EXISTS (SELECT FROM match_seats s WHERE s.match_id = m.id AND s.user_id = $1 AND `+isActive+`) AS open
				FROM matches m
				WHERE m.id IN (SELECT match_id FROM match_seats WHERE user_id = $1 UNION SELECT match_id FROM agent_grants WHERE user_id = $1)
			) x
			WHERE open OR EXISTS (SELECT FROM agent_grants g WHERE g.match_id = x.id AND g.user_id = $1)
			ORDER BY open DESC, id DESC`, user)
		var err error
		if matches, err = pgx.CollectRows(rows, pgx.RowToStructByName[AgentMatch]); err != nil {
			return err
		}
		index := make(map[MatchID]*AgentMatch, len(matches))
		for i := range matches {
			index[matches[i].ID] = &matches[i]
		}
		rows, _ = tx.Query(ctx, `
			SELECT id::text, match_id, client_id, scopes, created_at, ends_at, paused_at IS NOT NULL, coalesce(ends_at <= now(), false)
			FROM agent_grants WHERE user_id = $1 AND revoked_at IS NULL ORDER BY created_at, id`, user)
		grants, err := pgx.CollectRows(rows, pgx.RowToStructByPos[AgentGrant])
		if err != nil {
			return err
		}
		for _, g := range grants {
			index[g.Match].Grants = append(index[g.Match].Grants, g)
		}
		rows, _ = tx.Query(ctx, `
			SELECT g.match_id, g.client_id, e.action, e.scopes, e.ends_at, e.created_at
			FROM agent_grant_events e JOIN agent_grants g ON g.id = e.grant_id
			WHERE g.user_id = $1 ORDER BY e.created_at DESC, e.id DESC LIMIT $2`, user, maxAgentEvents)
		events, err := pgx.CollectRows(rows, pgx.RowToStructByPos[AgentEvent])
		for _, e := range events {
			index[e.Match].Events = append(index[e.Match].Events, e)
		}
		return err
	})
	return matches, wrap("list agents", err)
}

// revokeOnLeaving ends the grants of the player $2 in the match $1, which has started.
const revokeOnLeaving = `
	WITH gone AS (
		UPDATE agent_grants SET revoked_at = now() WHERE match_id = $1 AND user_id = $2 AND revoked_at IS NULL RETURNING id, scopes, ends_at
	) INSERT INTO agent_grant_events (grant_id, action, scopes, ends_at) SELECT id, 'revoked', scopes, ends_at FROM gone`
