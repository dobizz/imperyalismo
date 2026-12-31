package mcpserver

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// Everything that an agent does in a match is written down for its player: each order by itself, and everything else counted by the
// hour. See "Call log" in docs/design/mcp-server.md.

// Log takes what agents do. Add may wait for nothing. *CallLog is one.
type Log interface{ Add(call store.AgentCall) }

// Metrics counts calls. *telemetry.Agents is one.
type Metrics interface {
	// Called counts a call of a tool, by names of which there are few.
	Called(tool, outcome string)
	// Refused counts a call that reached no tool, by the code of the answer.
	Refused(code string)
}

// The outcomes that are no results of the match or of the chat.
const (
	outcomeAnswered       = "answered"
	outcomeWrongArguments = "wrong_arguments"
	outcomeNoScope        = "missing_scope"
	outcomeNoTry          = "cannot_be_tried"
	outcomeNoGrant        = "no_grant"
	outcomeNotRunning     = "not_running"
	outcomeWrongID        = "wrong_id"
	outcomeUsedID         = "id_used"
	outcomeForgotten      = "forgotten"
	outcomeFailed         = "failed"
	outcomeNoAnswer       = "no_answer"
	// limitedBy is in front of the name of a budget that is used up.
	limitedBy = "limited_"
)

// outcomes has those of the problems. Any other problem is about the arguments.
var outcomes = map[problem]string{
	noGrant: outcomeNoGrant, notRunning: outcomeNotRunning, lostOrder: outcomeNotRunning, notTried: outcomeNoTry,
	wrongCommandID: outcomeWrongID, usedCommandID: outcomeUsedID, forgotten: outcomeForgotten,
}

// free are the outcomes of a tool that acts for which no seat has paid, so that only the limit for all calls holds them back. They are
// counted like reads. Whoever adds a way to refuse an order before Orders takes a token must add it here, or the log has no bound.
var free = []string{outcomeWrongArguments, outcomeNoScope, outcomeNoTry, outcomeNoGrant, outcomeNotRunning}

// outcomeOf returns the fixed name of what became of a call.
func outcomeOf(from *caller, answer any, err error) string {
	if spent, ok := errors.AsType[*Spent](err); ok {
		return limitedBy + spent.Budget
	}
	if p, ok := errors.AsType[problem](err); ok {
		if strings.HasPrefix(string(p), grantLacks) {
			return outcomeNoScope
		}
		return cmp.Or(outcomes[p], outcomeWrongArguments)
	}
	switch {
	case err != nil && from.call.Err() != nil:
		return outcomeNoAnswer
	case err != nil:
		return outcomeFailed
	}
	fields, _ := answer.(map[string]any)
	switch result, _ := fields["result"].(string); result {
	case "":
		return outcomeAnswered
	case rateLimited:
		budget, _ := fields["limit"].(string)
		return limitedBy + cmp.Or(budget, "actions")
	default:
		return result
	}
}

// note writes down for the player what a call of a tool did in a match.
func (s *Server) note(from *caller, grant string, tool *mcp.Tool, outcome string) {
	now := s.cfg.Now()
	call := store.AgentCall{Grant: grant, Tool: tool.Name, Outcome: outcome, Calls: 1, Counted: true, First: now, Last: now}
	if !tool.Annotations.ReadOnlyHint && !slices.Contains(free, outcome) && !strings.HasPrefix(outcome, limitedBy) {
		call.Counted = false
		call.Arguments, call.Command = summary(from.arguments)
	}
	s.cfg.Log.Add(call)
}

// noteUnread is note for a call that did not get as far as its tool. If the player does not let the agent play in the match, there is
// nobody to tell.
func (s *Server) noteUnread(ctx context.Context, from *caller, tool, outcome string) {
	s.cfg.Metrics.Called(tool, outcome)
	var in struct {
		MatchID string `json:"match_id"`
	}
	if json.Unmarshal(from.arguments, &in) != nil || in.MatchID == "" {
		return
	}
	at, err := s.cfg.Grants.AgentSeat(ctx, from.user.ID, in.MatchID, from.client)
	switch {
	case err == nil:
		s.note(from, at.Grant, s.tools[tool], outcome)
	case !errors.Is(err, store.ErrNotFound) && ctx.Err() == nil:
		s.cfg.Logger.ErrorContext(ctx, "call of an agent not noted", "tool", tool, "error", err)
	}
}

const (
	// mostArguments is how many bytes the arguments of an order may have in the log.
	mostArguments = 1000
	// notShown stands for a text that is no key, no number and no ID, so that somebody may have written it.
	notShown = "?"
)

var (
	isKey  = regexp.MustCompile(`^[a-z0-9_]{0,64}$`)
	isUUID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	// isNumber leaves out those that no order has and that the database might not take.
	isNumber = regexp.MustCompile(`^-?[0-9]{1,20}$`)
)

// summary returns what the log keeps of the arguments of an order, and the ID of the command if there is one. Only what cannot be
// text that a person wrote stays.
func summary(arguments json.RawMessage) (_ json.RawMessage, command string) {
	var all map[string]any
	in := json.NewDecoder(bytes.NewReader(arguments))
	in.UseNumber()
	if in.Decode(&all) != nil {
		return nil, ""
	}
	if id, _ := all["client_command_id"].(string); isUUID.MatchString(id) && all["dry_run"] != true {
		command = id
	}
	for _, name := range []string{matchArgument, "client_command_id", "body"} { // The message is in the chat.
		delete(all, name)
	}
	short, _ := json.Marshal(harmless(all)) // It came from JSON.
	if len(short) > mostArguments {
		for name, value := range all {
			switch value.(type) {
			case []any, map[string]any:
				delete(all, name)
			}
		}
		all["shortened"] = true
		short, _ = json.Marshal(harmless(all))
	}
	return short, command
}

func harmless(value any) any {
	switch v := value.(type) {
	case string:
		if !isKey.MatchString(v) {
			return notShown
		}
	case json.Number:
		if !isNumber.MatchString(v.String()) {
			return notShown
		}
	case []any:
		for i := range v {
			v[i] = harmless(v[i])
		}
	case map[string]any:
		for name := range v {
			if v[name] = harmless(v[name]); !isKey.MatchString(name) {
				delete(v, name)
			}
		}
	}
	return value
}

const (
	// saveEvery is the time between two writes of the log, and saveTimeout the longest that one may take.
	saveEvery   = 2 * time.Second
	saveTimeout = 5 * time.Second
	// mostPending is how many entries wait for the database at most. More are dropped.
	mostPending = 5000
)

// CallStore keeps the log. *store.Store is one.
type CallStore interface {
	SaveAgentCalls(ctx context.Context, calls []store.AgentCall) error
}

// CallLog brings what agents do to the database. Nobody waits for it: Add only writes to memory, and Run stores what is there every
// two seconds. What waits is lost if the server crashes, and what is more than mostPending while the database is away.
type CallLog struct {
	store   CallStore
	logger  *slog.Logger
	dropped func(int)

	mu      sync.Mutex
	pending []store.AgentCall
	// counted has the place in pending of each entry that counts calls.
	counted map[countedCall]int
	lost    int
}

type countedCall struct {
	grant, tool, outcome string
	hour                 time.Time
}

// NewCallLog returns a CallLog. dropped is told how many entries were lost.
func NewCallLog(to CallStore, logger *slog.Logger, dropped func(int)) *CallLog {
	return &CallLog{store: to, logger: logger, dropped: dropped, counted: map[countedCall]int{}}
}

// Add implements Log.
func (l *CallLog) Add(call store.AgentCall) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.add(call)
}

// add puts a call into the line. The caller holds the lock.
func (l *CallLog) add(call store.AgentCall) {
	key := countedCall{call.Grant, call.Tool, call.Outcome, call.First.UTC().Truncate(time.Hour)}
	if call.Counted {
		if i, ok := l.counted[key]; ok {
			same := &l.pending[i]
			same.Calls += call.Calls
			if call.Last.After(same.Last) {
				same.Last = call.Last
			}
			if call.First.Before(same.First) {
				same.First = call.First
			}
			return
		}
	}
	if len(l.pending) >= mostPending {
		l.lost += call.Calls
		return
	}
	if call.Counted {
		l.counted[key] = len(l.pending)
	}
	l.pending = append(l.pending, call)
}

// Run stores the log until ctx ends, and then what is left.
func (l *CallLog) Run(ctx context.Context) {
	every := time.NewTicker(saveEvery)
	defer every.Stop()
	for {
		select {
		case <-ctx.Done():
			l.save(context.WithoutCancel(ctx))
			return
		case <-every.C:
			l.save(ctx)
		}
	}
}

// save stores what waits. If that fails, it waits for the next time.
func (l *CallLog) save(ctx context.Context) {
	l.mu.Lock()
	batch, lost := l.pending, l.lost
	l.pending, l.counted, l.lost = nil, map[countedCall]int{}, 0
	l.mu.Unlock()
	if lost > 0 {
		l.logger.Warn("calls of agents not logged", "calls", lost)
		l.dropped(lost)
	}
	if len(batch) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, saveTimeout)
	defer cancel()
	err := l.store.SaveAgentCalls(ctx, batch)
	if err == nil {
		return
	}
	l.logger.Warn("log of the calls of agents not saved", "entries", len(batch), "error", err)
	l.mu.Lock()
	defer l.mu.Unlock()
	newer := l.pending
	l.pending, l.counted = nil, map[countedCall]int{}
	for _, call := range slices.Concat(batch, newer) {
		l.add(call)
	}
}
