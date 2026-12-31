package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// MaxWaiting is how many requests of agents can wait for the player of a seat at once.
	MaxWaiting = 3
	// maxRequests is how many requests of agents a player gets for one seat within 24 hours.
	maxRequests = 10
	// requestLasts is how long the player has to answer one.
	requestLasts = 24 * time.Hour
)

// ErrAnswered reports a request that has the other answer already, or that ran out.
var ErrAnswered = errors.New("the request has another answer or ran out")

// TooManyRequests is the error for a seat with too many requests of agents that wait, or within a day.
type TooManyRequests struct {
	// Wait is how long it takes until there is room again. If too many wait, it can be sooner, because the player may answer.
	Wait time.Duration
}

func (t *TooManyRequests) Error() string { return "too many requests of agents" }

// RequestState is what became of a request of an agent.
type RequestState string

// The states of a request. It stays Waiting when the player has confirmed it and the match has not given a result yet.
const (
	RequestWaiting   RequestState = "waiting"
	RequestConfirmed RequestState = "confirmed"
	RequestDeclined  RequestState = "declined"
	RequestExpired   RequestState = "expired"
)

// AgentRequest is a command of an agent that does not run unless the player confirms it.
type AgentRequest struct {
	// ID is also the ID with which the command runs. The agent must not learn it.
	ID    string
	Match MatchID
	// Client is the agent.
	Client string
	// Payload is the command as the agent sent it, with its own ID.
	Payload []byte
	// Shown is what the player is asked, as JSON.
	Shown     json.RawMessage
	CreatedAt time.Time
	ExpiresAt time.Time
	State     RequestState
	// Confirmed says that the player has said yes. If the request is still waiting, nobody knows what became of the command.
	Confirmed bool
	// Result is what the match answered to a confirmed one, and Tick when that was, or 0.
	Result int
	Tick   int64
}

// requestColumns are those of an AgentRequest for a request r of the grant g.
const requestColumns = `r.id::text, g.match_id, g.client_id, r.payload, r.shown, r.created_at, r.expires_at,
	CASE WHEN r.result IS NOT NULL THEN 'confirmed' WHEN r.decision = 'declined' THEN 'declined'
		WHEN r.decision = 'confirmed' OR r.expires_at > now() AND ` + isGranted + ` THEN 'waiting' ELSE 'expired' END,
	coalesce(r.decision = 'confirmed', false), coalesce(r.result, 0)::int, coalesce(r.result_tick, 0)`

// requestWaits holds for a request r of a grant g that the player can answer in a match m from the seat s. A pause of the agent
// does not matter: what it asked before is still a question.
const requestWaits = `(r.result IS NULL AND r.decision IS DISTINCT FROM 'declined' AND r.expires_at > now() AND ` + isGranted + ` AND ` + isActive + `)`

const requestPlaces = `
	FROM agent_requests r JOIN agent_grants g ON g.id = r.grant_id JOIN matches m ON m.id = g.match_id
		JOIN match_seats s ON s.match_id = g.match_id AND s.user_id = g.user_id`

func oneRequest(ctx context.Context, q querier, sql string, args ...any) (AgentRequest, error) {
	rows, _ := q.Query(ctx, sql, args...)
	r, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[AgentRequest])
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentRequest{}, ErrNotFound
	}
	return r, err
}

// AgentRequest returns the request for which an agent of a player has used the ID of a command in a match, or ErrNotFound.
func (s *Store) AgentRequest(ctx context.Context, match MatchID, user UserID, id CommandID) (AgentRequest, error) {
	r, err := agentRequest(ctx, s.pool, match, user, id)
	return r, wrap("find request of an agent", err)
}

func agentRequest(ctx context.Context, q querier, match MatchID, user UserID, id CommandID) (AgentRequest, error) {
	return oneRequest(ctx, q, `
		SELECT `+requestColumns+` FROM agent_requests r JOIN agent_grants g ON g.id = r.grant_id
		WHERE g.match_id = $1 AND g.user_id = $2 AND r.client_command_id = $3`, match, user, id.String())
}

// NewAgentRequest is a command that must wait for the player.
type NewAgentRequest struct {
	Match   MatchID
	User    UserID
	Right   AgentRight
	ID      CommandID
	Payload []byte
	Shown   json.RawMessage
}

// AskPlayer keeps a command of an agent until the player answers. If an agent of the player has used the ID already, it returns
// that request and changes nothing. It returns ErrNotFound if the grant of the agent does not count any more, and
// a *TooManyRequests.
func (s *Store) AskPlayer(ctx context.Context, n NewAgentRequest) (r AgentRequest, err error) {
	return r, wrap("ask player", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The requests of one player come one after the other. Whoever changes a grant has this lock too.
		if _, err := lockPlayer(ctx, tx, n.User); err != nil {
			return err
		}
		if r, err = agentRequest(ctx, tx, n.Match, n.User, n.ID); !errors.Is(err, ErrNotFound) {
			return err
		}
		var allowed bool
		var waiting, today int
		var untilAnswered, untilTomorrow time.Duration
		// Those of grants that are revoked count too, or a new grant would start again from none.
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
					SELECT FROM agent_grants g JOIN matches m ON m.id = g.match_id
						JOIN match_seats s ON s.match_id = g.match_id AND s.user_id = g.user_id
					WHERE g.id::text = $1 AND g.user_id = $2 AND g.match_id = $3 AND g.scopes @> $4 AND `+agentMayPlay+`),
				w.count, w.wait, d.count, d.wait
			FROM (SELECT count(*), coalesce(min(r.expires_at) - now(), '0') AS wait `+requestPlaces+` WHERE g.user_id = $2 AND g.match_id = $3 AND `+requestWaits+`) w,
				(SELECT count(*), coalesce(min(r.created_at) + interval '24 hours' - now(), '0') AS wait FROM agent_requests r JOIN agent_grants g ON g.id = r.grant_id
					WHERE g.user_id = $2 AND g.match_id = $3 AND r.created_at > now() - interval '24 hours') d`,
			n.Right.Grant, n.User, n.Match, n.Right.Scopes).Scan(&allowed, &waiting, &untilAnswered, &today, &untilTomorrow); err != nil {
			return err
		}
		switch {
		case !allowed:
			return ErrNotFound
		case waiting < MaxWaiting:
			if today >= maxRequests {
				return &TooManyRequests{untilTomorrow}
			}
		case today < maxRequests:
			return &TooManyRequests{untilAnswered}
		default:
			return &TooManyRequests{max(untilAnswered, untilTomorrow)}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO agent_requests (grant_id, client_command_id, payload, shown, expires_at) VALUES ($1, $2, $3, $4, now() + $5::interval)`,
			n.Right.Grant, n.ID.String(), n.Payload, n.Shown, requestLasts); err != nil {
			return err
		}
		r, err = agentRequest(ctx, tx, n.Match, n.User, n.ID)
		return err
	}))
}

// WaitingRequests lists the requests of agents that wait for the player, the oldest first, in one match or, for an empty ID, in
// all of them.
func (s *Store) WaitingRequests(ctx context.Context, user UserID, match string) ([]AgentRequest, error) {
	if strings.ContainsRune(match, 0) {
		return nil, nil
	}
	rows, _ := s.pool.Query(ctx, `
		SELECT `+requestColumns+requestPlaces+`
		WHERE g.user_id = $1 AND ($2 = '' OR g.match_id::text = $2) AND `+requestWaits+` ORDER BY r.created_at, r.id`, user, match)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[AgentRequest])
	return list, wrap("list requests of agents", err)
}

// PlayerRequest returns a request of an agent to a player, or ErrNotFound for that of another player, one of a grant that the
// player has ended, and one in a match that is over for the player.
func (s *Store) PlayerRequest(ctx context.Context, user UserID, id string) (AgentRequest, error) {
	r, err := playerRequest(ctx, s.pool, user, id)
	return r, wrap("find request to a player", err)
}

func playerRequest(ctx context.Context, q querier, user UserID, id string) (AgentRequest, error) {
	if strings.ContainsRune(id, 0) {
		return AgentRequest{}, ErrNotFound
	}
	return oneRequest(ctx, q, `
		SELECT `+requestColumns+requestPlaces+` WHERE r.id::text = $2 AND g.user_id = $1 AND `+isGranted+` AND `+isActive, user, id)
}

// AnswerRequest keeps the answer of the player to a request of an agent, and returns the request. The same answer again changes
// nothing. The errors are those of PlayerRequest, and ErrAnswered if there is another answer, or none in time. Only the caller can
// say that it was the player: this must never be called for an agent.
func (s *Store) AnswerRequest(ctx context.Context, user UserID, id string, confirm bool) (r AgentRequest, err error) {
	return r, wrap("answer request of an agent", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := lockPlayer(ctx, tx, user); err != nil {
			return err
		}
		if r, err = playerRequest(ctx, tx, user, id); err != nil {
			return err
		}
		switch {
		case r.Confirmed && confirm, r.State == RequestDeclined && !confirm:
			return nil
		case r.State != RequestWaiting || r.Confirmed:
			return ErrAnswered
		}
		decision := "declined"
		if confirm {
			decision = "confirmed"
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_requests SET decision = $2, decided_at = now() WHERE id = $1`, r.ID, decision); err != nil {
			return err
		}
		r, err = playerRequest(ctx, tx, user, id)
		return err
	}))
}

// FinishRequest keeps what the match answered to a request that the player has confirmed. The first result stays.
func (s *Store) FinishRequest(ctx context.Context, id string, result int, tick int64) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE agent_requests SET result = $2, result_tick = $3 WHERE id = $1 AND decision = 'confirmed' AND result IS NULL`, id, result, tick)
	return wrap("finish request of an agent", err)
}
