package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// callsPage is how many entries of the call log a player gets at once.
const callsPage = 50

// exportedCalls is how many of the newest entries of each grant are in the export of an account. An agent that does nothing but call
// for months could otherwise make a document that is too large for the database.
const exportedCalls = 10_000

// AgentCall is something that an agent of a player did in a match, or several calls that were the same.
type AgentCall struct {
	// Grant is the ID of the grant that let it.
	Grant string
	Tool  string
	// Outcome is what became of it, by a fixed name.
	Outcome string
	// Arguments is a JSON object with keys, numbers and IDs, or nil. It must never have text that a person wrote.
	Arguments json.RawMessage
	// Command is the ID that the agent chose for an order or a message, or empty.
	Command string
	// Calls is how many calls this is. If Counted, the store adds them to those of the same grant, tool, outcome and hour.
	Calls   int
	Counted bool
	// First and Last are when the first and the last of them were answered.
	First, Last time.Time
}

// SaveAgentCalls adds to the log of what agents did, all or none. It leaves out those whose grant is gone.
func (s *Store) SaveAgentCalls(ctx context.Context, calls []AgentCall) error {
	type column = []string
	var grants, tools, outcomes, arguments column
	var commands []*string
	counts, counted, first, last := make([]int, len(calls)), make([]bool, len(calls)), make([]time.Time, len(calls)), make([]time.Time, len(calls))
	for i, c := range calls {
		if c.Arguments == nil {
			c.Arguments = json.RawMessage("{}")
		}
		var command *string
		if c.Command != "" {
			command = &c.Command
		}
		grants, tools, outcomes, arguments, commands = append(grants, c.Grant), append(tools, c.Tool), append(outcomes, c.Outcome), append(arguments, string(c.Arguments)), append(commands, command)
		counts[i], counted[i], first[i], last[i] = c.Calls, c.Counted, c.First, c.Last
	}
	// The order keeps two servers from waiting for each other.
	_, err := s.pool.Exec(ctx, `
		INSERT INTO agent_calls (grant_id, tool, outcome, arguments, command_id, calls, counted_hour, created_at, last_at)
		SELECT g.id, n.tool, n.outcome, n.arguments, n.command_id, n.calls, CASE WHEN n.counted THEN date_trunc('hour', n.first_at, 'UTC') END, n.first_at, n.last_at
		FROM unnest($1::uuid[], $2::text[], $3::text[], $4::jsonb[], $5::uuid[], $6::integer[], $7::boolean[], $8::timestamptz[], $9::timestamptz[]) WITH ORDINALITY
			AS n (grant_id, tool, outcome, arguments, command_id, calls, counted, first_at, last_at, place)
		JOIN agent_grants g ON g.id = n.grant_id
		ORDER BY n.counted DESC, CASE WHEN n.counted THEN (g.id, n.first_at, n.tool, n.outcome) END, n.place
		ON CONFLICT (grant_id, counted_hour, tool, outcome) WHERE counted_hour IS NOT NULL DO UPDATE
			SET calls = agent_calls.calls + excluded.calls, last_at = greatest(agent_calls.last_at, excluded.last_at)`,
		grants, tools, outcomes, arguments, commands, counts, counted, first, last)
	return wrap("save calls of agents", err)
}

// goodOutcomes are the outcomes of a call that did what the agent wanted, or that waits for the player.
var goodOutcomes = []string{"answered", "accepted", "done", "awaits_player"}

// CallFilter says which entries of the call log a player wants.
type CallFilter struct {
	// Client is the agent, or empty for all.
	Client string
	// Only is "refused" for calls that did not do what the agent wanted, "orders" for those that are no reading, or empty for all.
	Only string
	// Before is the ID of the last entry of the page before, or empty for the newest.
	Before string
}

// LoggedCall is an entry of the call log as its player gets it.
type LoggedCall struct {
	ID        string
	Client    string
	Tool      string
	Outcome   string
	Arguments json.RawMessage
	Calls     int
	First     time.Time
	Last      time.Time
}

// AgentCalls returns a page of what the agents of a player did in a match, the newest first, and whether there is more. It has the
// calls of agents that are paused or revoked too, and nothing for a match in which the player has allowed none.
func (s *Store) AgentCalls(ctx context.Context, user UserID, match string, f CallFilter) (page []LoggedCall, more bool, err error) {
	if strings.ContainsRune(match+f.Client+f.Before, 0) {
		return nil, false, nil
	}
	// Each grant by itself, so that the index gives the newest without a look at all others.
	rows, _ := s.pool.Query(ctx, `
		WITH mine AS (
			SELECT id, client_id FROM agent_grants WHERE user_id = $1 AND match_id::text = $2 AND ($3 = '' OR client_id = $3)
		), last AS (
			SELECT c.last_at, c.id FROM agent_calls c JOIN mine ON mine.id = c.grant_id WHERE c.id::text = $5
		)
		SELECT c.id::text, mine.client_id, c.tool, c.outcome, c.arguments, c.calls, c.created_at, c.last_at
		FROM mine CROSS JOIN LATERAL (
			SELECT * FROM agent_calls c
			WHERE c.grant_id = mine.id AND ($5 = '' OR (c.last_at, c.id) < (SELECT last_at, id FROM last))
				AND ($4 <> 'refused' OR c.outcome <> ALL($6)) AND ($4 <> 'orders' OR c.counted_hour IS NULL)
			ORDER BY c.last_at DESC, c.id DESC LIMIT $7
		) c
		ORDER BY c.last_at DESC, c.id DESC LIMIT $7`, user, match, f.Client, f.Only, f.Before, goodOutcomes, callsPage+1)
	page, err = pgx.CollectRows(rows, pgx.RowToStructByPos[LoggedCall])
	if len(page) > callsPage {
		page, more = page[:callsPage], true
	}
	return page, more, wrap("read calls of agents", err)
}

// PruneAgentCalls removes some of the entries of the call log that are older than 90 days, whatever the match, and returns how many.
// A match without an end would keep them for ever. Call it again until nothing is removed.
func (s *Store) PruneAgentCalls(ctx context.Context) (int, error) {
	// The IDs have the time in them, so this follows the primary key from its beginning.
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM agent_calls WHERE id = ANY(ARRAY(
			SELECT id FROM agent_calls WHERE id < uuidv7(-$1::interval) ORDER BY id LIMIT $2 FOR UPDATE SKIP LOCKED))`, keptAfterEnd, pruneBatch)
	return int(tag.RowsAffected()), wrap("prune calls of agents", err)
}
