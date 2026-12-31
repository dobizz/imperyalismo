package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// newProtocol returns the part of the server that speaks the protocol, with all tools.
func (s *Server) newProtocol() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "imperyalismo", Title: "Imperyalismo", Version: "1"}, &mcp.ServerOptions{
		Instructions: untrustedHelp,
		// The tools stay the same as long as the server runs, so nobody needs to be told of changes.
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
		// The SDK says "public", which lets a proxy give one player's answer to another.
		SetCacheable: func(_ context.Context, _ mcp.Request, c *mcp.Cacheable) { c.CacheScope = "private" },
	})
	server.AddReceivingMiddleware(s.guard)
	s.mcp = server
	addTool(s, ScopeRead, &mcp.Tool{
		Name:        "whoami",
		Description: "Says which player this agent plays for, and which scopes the player has given it.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}, OutputSchema: selfSchema(),
	}, whoami)
	addMatchTool(s, ScopeRead, &mcp.Tool{
		Name:        "get_grant",
		Description: "Says what the player allows this agent to do in a match, and until when.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, getGrant)
	addReadTools(s)
	addEconomyTools(s)
	addMilitaryTools(s)
	addDiplomacyTools(s)
	return server
}

// problem is an error that the agent gets to read. Of any other error it learns only that something went wrong.
type problem string

func (p problem) Error() string { return string(p) }

const (
	// noGrant is the same for a match that does not exist, one of others, and every reason for which a grant has no effect.
	noGrant = problem("No such match, or the player does not allow this agent to play in it. The player can change that in the game, on the page AI agents.")
	// grantLacks is the beginning of the answer if a grant has not all scopes that a tool needs.
	grantLacks = "The player has not allowed this in this match. It needs "
	failure    = problem("Something went wrong. Try again later.")
)

// matchArgument is the name of the argument that says which match a tool is about.
const matchArgument = "match_id"

// inMatch is part of the arguments of every tool that is about a match.
type inMatch struct {
	MatchID string `json:"match_id" jsonschema:"the ID of the match"`
}

func (m inMatch) match() string { return m.MatchID }

// seat is the player's place in a match, for which the agent may act during one call.
type seat struct {
	user  store.UserID
	match store.MatchID
	no    int
	// grant is the ID of the grant.
	grant string
	// scopes are those that both the login and the grant allow.
	scopes []string
	endsAt *time.Time
}

// addTool adds a tool that is not about a match. It panics if an argument names a match, because only addMatchTool checks that
// the player allows the agent to play there.
func addTool[In, Out any](s *Server, scope string, tool *mcp.Tool, call func(context.Context, *caller, In) (Out, error)) {
	if namesMatch(reflect.TypeFor[In]()) {
		panic("the tool " + tool.Name + " is about a match, but would not ask for a grant")
	}
	if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
		panic("the tool " + tool.Name + " acts, but is about no match, so that no seat would pay for it")
	}
	register(s, scope, tool, func(ctx context.Context, from *caller, in In) (Out, error) {
		if wait := s.cfg.Budgets.AgentRead(from.user.ID); wait > 0 {
			var none Out
			return none, &Spent{Budget: "reads", Wait: wait}
		}
		return call(ctx, from, in)
	})
}

// addMatchTool adds a tool that is about one match. The tool gets a seat only if the player allows this agent to play in that
// match now, and with this scope, or with all of several. It does not run otherwise. That is asked on every call, so a change of the player takes effect
// on the next one. The seat must not be kept for later.
func addMatchTool[In interface{ match() string }, Out any](s *Server, scope string, tool *mcp.Tool, call func(context.Context, seat, In) (Out, error)) {
	if !namesMatch(reflect.TypeFor[In]()) {
		panic("the tool " + tool.Name + " does not say which match it is about")
	}
	if tool.Annotations == nil {
		panic("the tool " + tool.Name + " does not say whether it acts")
	}
	register(s, scope, tool, func(ctx context.Context, from *caller, in In) (Out, error) {
		var none Out
		at, err := s.seatOf(ctx, from, in.match(), tool.Name, scope)
		if err != nil {
			return none, err
		}
		// What acts pays for itself where the commands of the browser do, see Orders.
		if tool.Annotations.ReadOnlyHint {
			err = s.cfg.Budgets.Read(at.match, at.no)
		}
		var out Out
		if err == nil {
			out, err = call(ctx, at, in)
		}
		s.note(from, at.grant, tool, outcomeOf(from, any(out), err))
		return out, err
	})
}

// namesMatch reports whether one of the arguments of a tool is the ID of a match.
func namesMatch(arguments reflect.Type) bool {
	if arguments.Kind() != reflect.Struct {
		return false
	}
	return slices.ContainsFunc(reflect.VisibleFields(arguments), func(f reflect.StructField) bool {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		return strings.EqualFold(name, matchArgument)
	})
}

// seatOf returns the seat for which the caller may act in a match, or a problem.
func (s *Server) seatOf(ctx context.Context, from *caller, match, tool, scope string) (seat, error) {
	granted, err := s.cfg.Grants.AgentSeat(ctx, from.user.ID, match, from.client)
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.cfg.Logger.InfoContext(ctx, "agent refused", "reason", "no grant", "subject", from.subject)
		return seat{}, noGrant
	case err != nil:
		return seat{}, err
	}
	if missing := lacks(granted.Scopes, scope); len(missing) > 0 {
		s.cfg.Logger.InfoContext(ctx, "agent refused", "reason", "scope of the grant", "subject", from.subject)
		s.note(from, granted.Grant, s.tools[tool], outcomeNoScope)
		return seat{}, problem(grantLacks + strings.Join(missing, " and ") + ".")
	}
	return seat{user: from.user.ID, match: granted.Match, no: granted.No, grant: granted.Grant, scopes: common(from.scopes, granted.Scopes), endsAt: granted.EndsAt}, nil
}

// lacks returns which of the needed scopes, with spaces between them, the list has not.
func lacks(has []string, needed string) []string {
	return slices.DeleteFunc(strings.Fields(needed), func(scope string) bool { return slices.Contains(has, scope) })
}

// common returns the scopes that are in both lists.
func common(a, b []string) []string {
	return slices.DeleteFunc(Scopes(), func(scope string) bool { return !slices.Contains(a, scope) || !slices.Contains(b, scope) })
}

// register adds a tool together with the scope that it needs, so that none can be without one. The tool must stop when its
// context ends, because the SDK waits for it even when nobody wants the answer any more. Use addTool or addMatchTool.
func register[In, Out any](s *Server, scope string, tool *mcp.Tool, call func(context.Context, *caller, In) (Out, error)) {
	s.scopes[tool.Name], s.tools[tool.Name] = scope, tool
	mcp.AddTool(s.mcp, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		from := ctx.Value(callerKey{}).(*caller)
		from.ran.Store(true)
		ctx, cancel := context.WithCancel(ctx) // For old revisions of the protocol the SDK does not end it with the call.
		defer cancel()
		defer context.AfterFunc(from.call, cancel)()
		out, err := call(ctx, from, in)
		s.cfg.Metrics.Called(tool.Name, outcomeOf(from, any(out), err))
		if spent, ok := errors.AsType[*Spent](err); ok {
			return spent.answer(), out, nil
		}
		if _, ok := errors.AsType[problem](err); err != nil && !ok {
			if ctx.Err() == nil {
				s.cfg.Logger.ErrorContext(ctx, "agent not answered", "tool", tool.Name, "error", err)
			}
			err = failure
		}
		return nil, out, err
	})
}

// guard sees each message after the SDK has read it, so there is no second opinion about which tool is meant.
func (s *Server) guard(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (result mcp.Result, err error) {
		// The SDK runs this in a goroutine of its own, where a panic would end the whole server.
		defer func() {
			if fault := recover(); fault != nil {
				s.cfg.Logger.ErrorContext(ctx, "agent caused a panic", "method", method, "panic", fmt.Sprint(fault), "stack", string(debug.Stack()))
				result, err = nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: "internal error"}
			}
		}()
		switch params := req.GetParams().(type) {
		case *mcp.CallToolParamsRaw:
			from := ctx.Value(callerKey{}).(*caller)
			scope, ok := s.scopes[params.Name]
			if !ok { // The SDK would repeat the name.
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "unknown tool"}
			}
			from.arguments = params.Arguments
			if missing := lacks(from.scopes, scope); len(missing) > 0 {
				from.missing.Store(&missing)
				s.noteUnread(ctx, from, params.Name, outcomeNoScope)
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidRequest, Message: "insufficient scope"}
			}
			result, err := next(ctx, method, req)
			if answer, ok := result.(*mcp.CallToolResult); ok && answer.IsError && !from.ran.Load() {
				s.noteUnread(ctx, from, params.Name, outcomeWrongArguments)
				return wrongArguments(answer), err
			}
			return result, err
		case *mcp.SubscriptionsListenParams:
			// It would stay open, and what is checked at its start could end meanwhile.
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: "this server sends no notifications"}
		}
		return next(ctx, method, req)
	}
}

// misfit is the beginning of what the SDK says of arguments that do not fit the schema: where in the schema, and which rule. The
// value that did not fit comes after it.
var misfit = regexp.MustCompile(`^validating "arguments": (?:validating (?:root|/[\w/$]+): )*validating (root|/[\w/$]+): (\w+)`)

// wrongArguments returns an error for arguments that do not fit the schema of a tool. The SDK repeats the value, and an agent may
// have that from another player. So only what is in the schema stays.
func wrongArguments(answer *mcp.CallToolResult) *mcp.CallToolResult {
	what := "The arguments do not fit the schema of the tool"
	if len(answer.Content) == 1 {
		if said, ok := answer.Content[0].(*mcp.TextContent); ok {
			if m := misfit.FindStringSubmatch(said.Text); m != nil && m[2] != "unexpected" {
				what += " at " + m[1] + ", for the rule " + m[2]
			} else if m != nil {
				what += ": there is one that it does not take"
			}
		}
	}
	refused := &mcp.CallToolResult{}
	refused.SetError(problem(what + ". Nothing was done."))
	return refused
}

type nothing struct{}

type self struct {
	Name     *untrusted `json:"untrusted_display_name,omitempty"`
	Scopes   []string   `json:"scopes"`
	ClientID string     `json:"client_id"`
}

func selfSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"scopes", "client_id"}, "$defs": untrustedSchema(), "properties": map[string]any{
		"untrusted_display_name": marked("the name of your player in the game; not there if none is chosen yet"),
		"scopes":                 map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "what the login allows this agent to do; a match may allow less"},
		"client_id":              text("the name of this agent at the login service, which the player needs to let it play in a match"),
	}}
}

// whoami says nothing of any match. It lets an agent and its player see that the connection works.
func whoami(_ context.Context, from *caller, _ nothing) (self, error) {
	granted := slices.DeleteFunc(Scopes(), func(scope string) bool { return !slices.Contains(from.scopes, scope) })
	return self{Name: mark(from.user.DisplayName, byPlayer, mostName), Scopes: granted, ClientID: clientID(from.client)}, nil
}

// clientID returns the name of an agent at the login service as it is, because the player has to enter it. Whoever runs the agent
// has chosen it, so it is returned only if it can be an ID: the page for agents takes no other.
func clientID(id string) string {
	if len(id) > mostClientID || strings.ContainsFunc(id, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return ""
	}
	return id
}

const mostClientID = 500

type grant struct {
	MatchID string     `json:"match_id"`
	SeatNo  int        `json:"seat_no" jsonschema:"the number of the player's seat"`
	Scopes  []string   `json:"scopes" jsonschema:"what this agent may do in this match"`
	EndsAt  *time.Time `json:"ends_at" jsonschema:"when that ends, null if it lasts as long as the match"`
}

// getGrant says nothing of what happens in the match, only what the player knows from the page Agents.
func getGrant(_ context.Context, at seat, _ inMatch) (grant, error) {
	return grant{MatchID: string(at.match), SeatNo: at.no, Scopes: at.scopes, EndsAt: at.endsAt}, nil
}
