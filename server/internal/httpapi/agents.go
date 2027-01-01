package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

// maxClientID is the longest name of an agent at the login service. It can be an address.
const maxClientID = 500

// AgentsConfig is what the routes of agents need. All fields but Address must be set.
type AgentsConfig struct {
	Store *store.Store
	Gate  Gate
	// Address is where agents connect. It is empty while agent access is off.
	Address string
	// Client is the name at the login service of the agent that every player can use.
	Client string
	// Scopes are those that a player can allow. The first is part of every grant.
	Scopes []string
	// HasAccess reports whether the player has paid for agent access at the given time.
	HasAccess func(ctx context.Context, user store.UserID, now time.Time) (bool, error)
	// Confirm runs a command that an agent of the player has asked for, and returns the name of the result. Decline refuses it.
	// The errors are store.ErrNotFound, store.ErrAnswered and ErrNotRunning.
	Confirm func(ctx context.Context, user store.UserID, request string) (result string, err error)
	Decline func(ctx context.Context, user store.UserID, request string) error
	// MayReadLog takes a token of the player for a page of the log of agents. It returns how long to wait if there is none, or 0.
	MayReadLog func(user store.UserID) time.Duration
	// Budgets returns what the agents of the player may still do now in a match, or nil if this server does not run it.
	Budgets func(match store.MatchID, user store.UserID) []AgentBudget
	Logger  *slog.Logger
}

// ErrNotRunning reports a match that does not run on this server now, so that nothing can happen in it.
var ErrNotRunning = errors.New("the match is not running")

// Agents serves the page where a player says which agents may play in which match. See "Grants" in docs/design/mcp-server.md.
// What it changes counts from the next call of the agent on, because internal/mcpserver asks the same tables every time.
type Agents struct{ cfg AgentsConfig }

// NewAgents returns the routes. They are there even while agent access is off, so that a player can still take a grant back.
func NewAgents(cfg AgentsConfig) *Agents { return &Agents{cfg: cfg} }

// Register implements Routes.
func (h *Agents) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/agents", h.cfg.Gate.RequireUser(h.overview))
	mux.HandleFunc("PUT /api/agents/matches/{id}", h.cfg.Gate.RequireUser(h.grant))
	mux.HandleFunc("POST /api/agents/{grant}/pause", h.cfg.Gate.RequireUser(h.pause))
	mux.HandleFunc("POST /api/agents/{grant}/resume", h.cfg.Gate.RequireUser(h.resume))
	mux.HandleFunc("DELETE /api/agents/{grant}", h.cfg.Gate.RequireUser(h.revoke))
	mux.HandleFunc("GET /api/agents/matches/{id}/requests", h.cfg.Gate.RequireUser(h.waiting))
	mux.HandleFunc("GET /api/agents/matches/{id}/calls", h.cfg.Gate.RequireUser(h.calls))
	mux.HandleFunc("POST /api/agents/requests/{request}/confirm", h.cfg.Gate.RequireUser(h.confirm))
	mux.HandleFunc("POST /api/agents/requests/{request}/decline", h.cfg.Gate.RequireUser(h.decline))
}

// agentRefusal is why a grant is not given.
type agentRefusal string

func (r agentRefusal) Error() string { return string(r) }

const (
	errAgentsOff     agentRefusal = "agents_off"
	errNoAgentAccess agentRefusal = "agent_access_required"
	errInvalidClient agentRefusal = "invalid_client"
	errInvalidScopes agentRefusal = "invalid_scopes"
	errInvalidEnd    agentRefusal = "invalid_end"
)

type agentsView struct {
	// Address is null while agent access is off.
	Address *string `json:"address"`
	Client  string  `json:"client"`
	// Access says that the player has paid for agent access.
	Access    bool             `json:"access"`
	MaxAgents int              `json:"max_agents"`
	Matches   []agentMatchView `json:"matches"`
	// Result is what the match answered, if the player has just confirmed a request.
	Result string `json:"result,omitempty"`
}

type agentMatchView struct {
	ID       store.MatchID `json:"id"`
	Name     string        `json:"name"`
	Status   string        `json:"status"`
	Tutorial bool          `json:"tutorial"`
	// Open says that the player still plays in the match. Without that no grant has any effect.
	Open    bool             `json:"open"`
	Agents  []agentView      `json:"agents"`
	History []agentEventView `json:"history"`
	// Requests are the commands of agents that wait for the player, the oldest first.
	Requests []agentRequestView `json:"requests"`
}

// agentRequestView is a command that gives land away, see "Ceding land" in docs/design/mcp-server.md.
type agentRequestView struct {
	ID       string `json:"id"`
	ClientID string `json:"client_id"`
	// Shown says what the command does, as gateway.Question.
	Shown     json.RawMessage `json:"shown"`
	CreatedAt time.Time       `json:"created_at"`
	ExpiresAt time.Time       `json:"expires_at"`
	// Confirmed says that the player has confirmed it and the match has not answered. It can only be confirmed again.
	Confirmed bool `json:"confirmed"`
}

type agentView struct {
	ID       string   `json:"id"`
	ClientID string   `json:"client_id"`
	Scopes   []string `json:"scopes"`
	// State is "active", "paused" or "over".
	State     string    `json:"state"`
	GrantedAt time.Time `json:"granted_at"`
	// EndsAt is null for a grant that lasts as long as the match.
	EndsAt *time.Time `json:"ends_at"`
}

type agentEventView struct {
	Action   string     `json:"action"`
	ClientID string     `json:"client_id"`
	Scopes   []string   `json:"scopes"`
	EndsAt   *time.Time `json:"ends_at"`
	At       time.Time  `json:"at"`
}

func (h *Agents) overview(w http.ResponseWriter, r *http.Request, user store.User) {
	h.show(w, r, user, "")
}

func (h *Agents) show(w http.ResponseWriter, r *http.Request, user store.User, result string) {
	access, err := h.cfg.HasAccess(r.Context(), user.ID, time.Now())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	matches, err := h.cfg.Store.AgentMatches(r.Context(), user.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	requests, err := h.cfg.Store.WaitingRequests(r.Context(), user.ID, "")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	view := agentsView{
		Result:  result,
		Address: orNull(h.cfg.Address), Client: h.cfg.Client, Access: access, MaxAgents: store.MaxAgents, Matches: make([]agentMatchView, 0, len(matches)),
	}
	for _, m := range matches {
		one := agentMatchView{
			ID: m.ID, Name: m.Name, Status: m.Status, Tutorial: m.Tutorial, Open: m.Open,
			Agents: make([]agentView, 0, len(m.Grants)), History: make([]agentEventView, 0, len(m.Events)),
			Requests: []agentRequestView{},
		}
		for _, q := range requests {
			if q.Match == m.ID {
				one.Requests = append(one.Requests, agentRequestView{
					ID: q.ID, ClientID: q.Client, Shown: q.Shown, CreatedAt: q.CreatedAt, ExpiresAt: q.ExpiresAt, Confirmed: q.Confirmed,
				})
			}
		}
		for _, g := range m.Grants {
			state := "active"
			switch {
			case g.Over:
				state = "over"
			case g.Paused:
				state = "paused"
			}
			one.Agents = append(one.Agents, agentView{ID: g.ID, ClientID: g.Client, Scopes: g.Scopes, State: state, GrantedAt: g.CreatedAt, EndsAt: g.EndsAt})
		}
		for _, e := range m.Events {
			one.History = append(one.History, agentEventView{Action: e.Action, ClientID: e.Client, Scopes: e.Scopes, EndsAt: e.EndsAt, At: e.At})
		}
		view.Matches = append(view.Matches, one)
	}
	sendJSON(w, http.StatusOK, view)
}

// grant lets an agent play for the player in a match, or changes what it may do there. The same again changes nothing.
func (h *Agents) grant(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct {
		ClientID string   `json:"client_id"`
		Scopes   []string `json:"scopes"`
		// Days is null for a grant that lasts as long as the match.
		Days *int `json:"days"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	var days int
	if body.Days != nil {
		days = *body.Days
	}
	scopes := slices.DeleteFunc(slices.Clone(h.cfg.Scopes), func(scope string) bool { return !slices.Contains(body.Scopes, scope) })
	unknown := slices.ContainsFunc(body.Scopes, func(scope string) bool { return !slices.Contains(h.cfg.Scopes, scope) })
	err := h.mayAllow(r.Context(), user.ID)
	switch {
	case err != nil:
	case !lobby.ValidID(id):
		err = store.ErrNotFound
	case !validClientID(body.ClientID):
		err = errInvalidClient
	case unknown || !slices.Contains(scopes, h.cfg.Scopes[0]):
		err = errInvalidScopes
	case body.Days != nil && days != 1 && days != 7:
		err = errInvalidEnd
	default:
		err = h.cfg.Store.GrantAgent(r.Context(), store.NewAgentGrant{
			User: user.ID, Match: store.MatchID(id), Client: body.ClientID, Scopes: scopes, Lasts: time.Duration(days) * 24 * time.Hour,
		})
	}
	h.done(w, r, user, err)
}

func validClientID(id string) bool {
	return id != "" && len(id) <= maxClientID && !strings.ContainsFunc(id, func(r rune) bool { return r <= ' ' || r > '~' })
}

// mayAllow returns why the player cannot allow anything to an agent now. Stopping one is always possible.
func (h *Agents) mayAllow(ctx context.Context, user store.UserID) error {
	if h.cfg.Address == "" {
		return errAgentsOff
	}
	access, err := h.cfg.HasAccess(ctx, user, time.Now())
	if err == nil && !access {
		return errNoAgentAccess
	}
	return err
}

// pause needs no body and ignores one, like resume and revoke.
func (h *Agents) pause(w http.ResponseWriter, r *http.Request, user store.User) {
	h.done(w, r, user, h.cfg.Store.PauseAgent(r.Context(), user.ID, r.PathValue("grant")))
}

func (h *Agents) resume(w http.ResponseWriter, r *http.Request, user store.User) {
	err := h.mayAllow(r.Context(), user.ID)
	if err == nil {
		err = h.cfg.Store.ResumeAgent(r.Context(), user.ID, r.PathValue("grant"))
	}
	h.done(w, r, user, err)
}

func (h *Agents) revoke(w http.ResponseWriter, r *http.Request, user store.User) {
	h.done(w, r, user, h.cfg.Store.RevokeAgent(r.Context(), user.ID, r.PathValue("grant")))
}

// waiting is for the screen of the match, which only says that there is something to answer.
func (h *Agents) waiting(w http.ResponseWriter, r *http.Request, user store.User) {
	id := r.PathValue("id")
	if !lobby.ValidID(id) {
		h.fail(w, r, store.ErrNotFound)
		return
	}
	requests, err := h.cfg.Store.WaitingRequests(r.Context(), user.ID, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	sendJSON(w, http.StatusOK, map[string]int{"waiting": len(requests)})
}

// AgentBudget is how much the agents of a seat may still do now.
type AgentBudget struct {
	// Budget is "reads", "actions" or "chat".
	Budget string `json:"budget"`
	Left   int    `json:"left"`
	Most   int    `json:"most"`
	// Full is in how many seconds all of it is back.
	Full int `json:"full_in_seconds"`
}

type agentCallView struct {
	ID       string `json:"id"`
	ClientID string `json:"client_id"`
	// Tool and Outcome are names of fixed lists.
	Tool    string `json:"tool"`
	Outcome string `json:"outcome"`
	// Arguments has only keys, numbers and IDs.
	Arguments json.RawMessage `json:"arguments"`
	// Calls is how many calls the entry counts.
	Calls   int       `json:"calls"`
	FirstAt time.Time `json:"first_at"`
	LastAt  time.Time `json:"last_at"`
}

type agentCallsView struct {
	// Calls are the newest first.
	Calls []agentCallView `json:"calls"`
	// Next is what to give as before for the next page, or null at the end.
	Next *string `json:"next"`
	// Budgets is null if the match does not run on this server now.
	Budgets []AgentBudget `json:"budgets"`
}

// calls returns a page of what the agents of the player did in a match. A match of others is as empty as one without agents. No
// agent gets here, because its token opens no route of this API, and no other player, because only the grants of the player count.
func (h *Agents) calls(w http.ResponseWriter, r *http.Request, user store.User) {
	id, query := r.PathValue("id"), r.URL.Query()
	filter := store.CallFilter{Client: query.Get("agent"), Only: query.Get("only"), Before: query.Get("before")}
	switch {
	case !lobby.ValidID(id):
		h.fail(w, r, store.ErrNotFound)
		return
	case !slices.Contains([]string{"", "refused", "orders"}, filter.Only), len(filter.Client) > maxClientID, filter.Before != "" && !lobby.ValidID(filter.Before):
		sendError(w, http.StatusBadRequest, "bad_request")
		return
	}
	if wait := h.cfg.MayReadLog(user.ID); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int((wait+time.Second-1)/time.Second))))
		sendError(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	calls, more, err := h.cfg.Store.AgentCalls(r.Context(), user.ID, id, filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	view := agentCallsView{Calls: make([]agentCallView, len(calls)), Budgets: h.cfg.Budgets(store.MatchID(id), user.ID)}
	for i, c := range calls {
		view.Calls[i] = agentCallView{ID: c.ID, ClientID: c.Client, Tool: c.Tool, Outcome: c.Outcome, Arguments: c.Arguments, Calls: c.Calls, FirstAt: c.First, LastAt: c.Last}
	}
	if more {
		view.Next = &calls[len(calls)-1].ID
	}
	sendJSON(w, http.StatusOK, view)
}

// confirm runs what an agent has asked for. Only the session of a browser gets here: a token of an agent opens no route of this
// API. The player may have no agent access any more, because the request is from when they had.
func (h *Agents) confirm(w http.ResponseWriter, r *http.Request, user store.User) {
	result, err := h.cfg.Confirm(r.Context(), user.ID, r.PathValue("request"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.show(w, r, user, result)
}

func (h *Agents) decline(w http.ResponseWriter, r *http.Request, user store.User) {
	h.done(w, r, user, h.cfg.Decline(r.Context(), user.ID, r.PathValue("request")))
}

// done answers a change with everything that the page shows then.
func (h *Agents) done(w http.ResponseWriter, r *http.Request, user store.User, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.overview(w, r, user)
}

func (h *Agents) fail(w http.ResponseWriter, r *http.Request, err error) {
	refusal, refused := errors.AsType[agentRefusal](err)
	switch {
	case refused:
		status := http.StatusBadRequest
		switch refusal {
		case errAgentsOff:
			status = http.StatusServiceUnavailable
		case errNoAgentAccess:
			status = http.StatusForbidden
		}
		sendError(w, status, string(refusal))
	case errors.Is(err, store.ErrNotFound):
		sendError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, store.ErrAnswered):
		sendError(w, http.StatusConflict, "request_answered")
	case errors.Is(err, ErrNotRunning):
		sendError(w, http.StatusConflict, "match_not_running")
	case errors.Is(err, store.ErrTooManyAgents):
		sendError(w, http.StatusConflict, "too_many_agents")
	case errors.Is(err, store.ErrTooManyChanges):
		sendError(w, http.StatusTooManyRequests, "too_many_changes")
	default:
		telemetry.LogFailure(r.Context(), h.cfg.Logger, "request failed", err)
		sendError(w, http.StatusInternalServerError, "internal")
	}
}
