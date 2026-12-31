package mcpserver

import (
	"context"
	"fmt"
	"runtime/debug"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// newProtocol returns the part of the server that speaks the protocol, with all tools.
func (s *Server) newProtocol() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "imperyalismo", Title: "Imperyalismo", Version: "1"}, &mcp.ServerOptions{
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
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, whoami)
	return server
}

// addTool adds a tool together with the scope that it needs, so that none can be without one. The tool must stop when its context
// ends, because the SDK waits for it even when nobody wants the answer any more.
func addTool[In, Out any](s *Server, scope string, tool *mcp.Tool, call func(context.Context, *caller, In) (Out, error)) {
	s.scopes[tool.Name] = scope
	mcp.AddTool(s.mcp, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		from := ctx.Value(callerKey{}).(*caller)
		ctx, cancel := context.WithCancel(ctx) // For old revisions of the protocol the SDK does not end it with the call.
		defer cancel()
		defer context.AfterFunc(from.call, cancel)()
		out, err := call(ctx, from, in)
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
			if scope, ok := s.scopes[params.Name]; ok && !slices.Contains(from.scopes, scope) {
				from.missing.Store(&scope)
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidRequest, Message: "insufficient scope"}
			}
		case *mcp.SubscriptionsListenParams:
			// It would stay open, and what is checked at its start could end meanwhile.
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: "this server sends no notifications"}
		}
		return next(ctx, method, req)
	}
}

type nothing struct{}

type self struct {
	DisplayName string   `json:"display_name" jsonschema:"the name of the player in the game, empty if none is chosen yet"`
	Scopes      []string `json:"scopes" jsonschema:"what the player allows this agent to do"`
}

// whoami says nothing of any match. It lets an agent and its player see that the connection works.
func whoami(_ context.Context, from *caller, _ nothing) (self, error) {
	granted := slices.DeleteFunc(Scopes(), func(scope string) bool { return !slices.Contains(from.scopes, scope) })
	return self{DisplayName: from.user.DisplayName, Scopes: granted}, nil
}
