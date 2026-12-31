package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	testMatch = "0197b0f0-0000-7000-8000-000000000001"
	testAgent = "imperyalismo-agent"
)

// answer is what a tool says.
type answer struct {
	IsError bool
	Content []struct{ Text string }
	Data    json.RawMessage `json:"structuredContent"`
}

// tool calls a tool of a match.
func (w *world) tool(token, name, match string) answer {
	w.t.Helper()
	status, body, _ := w.call(token, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":{"match_id":%q}}}`, name, match))
	var got struct{ Result answer }
	if err := json.Unmarshal([]byte(body), &got); err != nil || status != http.StatusOK || len(got.Result.Content) != 1 {
		w.t.Fatalf("%s: %d %s, %v", name, status, body, err)
	}
	return got.Result
}

func (w *world) allow(scopes ...string) {
	w.change(func() {
		w.granted = map[grantKey]store.AgentSeat{{"alice", testMatch, testAgent}: {Match: testMatch, No: 3, Scopes: scopes}}
	})
}

// The same token is good before the player takes the grant back, no good after that, and good again.
func TestAGrantCountsOnTheNextCall(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	token := w.token(nil)
	for range 3 {
		w.allow(ScopeRead)
		if got := w.tool(token, "get_grant", testMatch); got.IsError || string(got.Data) != `{"ends_at":null,"match_id":"`+testMatch+`","scopes":["game:read"],"seat_no":3}` {
			t.Errorf("with a grant: %+v, %s", got, got.Data)
		}
		w.change(func() { w.granted = nil })
		w.logs.Reset()
		if got := w.tool(token, "get_grant", testMatch); !got.IsError || got.Content[0].Text != string(noGrant) || len(got.Data) > 0 {
			t.Errorf("without a grant: %+v, %s", got, got.Data)
		}
		if !strings.Contains(w.logs.String(), `reason="no grant" subject=alice-id`) || strings.Contains(w.logs.String(), testMatch) {
			t.Errorf("logged %s", &w.logs)
		}
		w.wantAnswered("a tool that is not about a match", token)
	}
}

// All of these get the same answer, or an agent could find out which matches there are and who plays in them.
func TestRefusalsLookTheSame(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.users["bob-id"], w.paid["bob"] = store.User{ID: "bob", Status: store.StatusActive}, w.now.Add(time.Hour)
	w.allow(Scopes()...)
	first, _ := json.Marshal(w.tool(w.token(nil), "get_grant", "x"))
	for what, c := range map[string]struct {
		claims map[string]any
		match  string
	}{
		"no such match":           {nil, "0197b0f0-0000-7000-8000-000000000002"},
		"no match named":          {nil, ""},
		"another agent":           {map[string]any{"azp": "https://agent.example"}, testMatch},
		"an agent without a name": {map[string]any{"azp": nil}, testMatch},
		"another player":          {map[string]any{"sub": "bob-id"}, testMatch},
	} {
		if got, _ := json.Marshal(w.tool(w.token(c.claims), "get_grant", c.match)); string(got) != string(first) {
			t.Errorf("%s: %s, want %s", what, got, first)
		}
	}
}

// An agent may do what both the login and the grant allow.
func TestScopesOfAGrant(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var ran []seat
	addMatchTool(w.server, ScopeMilitary, reading("march"), func(_ context.Context, at seat, _ inMatch) (nothing, error) {
		ran = append(ran, at)
		return nothing{}, nil
	})
	both := w.token(map[string]any{"scope": ScopeChat + " " + ScopeRead + " " + ScopeMilitary})
	w.allow(ScopeRead, ScopeEconomy)
	if got := w.tool(both, "march", testMatch); !got.IsError || !strings.Contains(got.Content[0].Text, ScopeMilitary) || len(ran) > 0 {
		t.Errorf("a scope that only the login has: %+v, ran for %v", got, ran)
	}
	if !strings.Contains(w.logs.String(), `reason="scope of the grant" subject=alice-id`) {
		t.Errorf("logged %s", &w.logs)
	}
	if got := w.tool(both, "march", "x"); !got.IsError || got.Content[0].Text != string(noGrant) {
		t.Errorf("a match without a grant: %+v", got)
	}
	w.allow(ScopeRead, ScopeEconomy, ScopeMilitary)
	// The endpoint refuses a scope that only the grant has before it looks at the match.
	if status, body, _ := w.call(w.token(nil), strings.Replace(callWhoami, "whoami", "march", 1)); status != http.StatusForbidden {
		t.Errorf("a scope that only the grant has: %d %s", status, body)
	}
	if got := w.tool(both, "march", testMatch); got.IsError || len(ran) != 1 || ran[0].user != "alice" || ran[0].match != testMatch || ran[0].no != 3 ||
		!slices.Equal(ran[0].scopes, []string{ScopeRead, ScopeMilitary}) {
		t.Errorf("with both: %+v, ran for %+v", got, ran)
	}
}

// Nobody can add a tool that is about a match and forget the grant.
func TestNoToolForgetsTheGrant(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	type deep struct {
		inMatch
		Amount int `json:"amount"`
	}
	fails := func(what string, add func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s was added", what)
			}
		}()
		add()
	}
	fails("a tool that names a match", func() {
		addTool(w.server, ScopeRead, reading("a"), func(context.Context, *caller, deep) (nothing, error) { return nothing{}, nil })
	})
	fails("a tool that names a match in its own way", func() {
		type own struct {
			ID string `json:"Match_ID,omitempty"`
		}
		addTool(w.server, ScopeRead, reading("b"), func(context.Context, *caller, own) (nothing, error) { return nothing{}, nil })
	})
	fails("a tool of a match that does not name it", func() {
		addMatchTool(w.server, ScopeRead, reading("c"), func(context.Context, seat, unnamed) (nothing, error) { return nothing{}, nil })
	})
	acting := &mcp.Tool{Name: "d", Annotations: &mcp.ToolAnnotations{}}
	fails("a tool that acts, but not in a match", func() {
		addTool(w.server, ScopeRead, acting, func(context.Context, *caller, nothing) (nothing, error) { return nothing{}, nil })
	})
	fails("a tool that does not say whether it acts", func() {
		addTool(w.server, ScopeRead, &mcp.Tool{Name: "e"}, func(context.Context, *caller, nothing) (nothing, error) { return nothing{}, nil })
	})
	fails("a tool of a match that does not say whether it acts", func() {
		addMatchTool(w.server, ScopeRead, &mcp.Tool{Name: "f"}, func(context.Context, seat, inMatch) (nothing, error) { return nothing{}, nil })
	})

	// Add a tool here only if it tells nothing about any match. All others get addMatchTool, and are refused without a grant.
	// list_matches has only matches with a grant, see TestListMatches.
	free := []string{"whoami", "get_rules", "list_matches"}
	status, body, _ := w.call(w.token(nil), `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	var list struct {
		Result struct {
			Tools []struct {
				Name        string
				InputSchema struct{ Required []string }
			}
		}
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil || status != http.StatusOK || len(list.Result.Tools) != len(w.server.scopes) {
		t.Fatalf("%d %s, %v", status, body, err)
	}
	all := w.token(map[string]any{"scope": strings.Join(Scopes(), " ")})
	for _, tool := range list.Result.Tools {
		if slices.Contains(free, tool.Name) {
			continue
		}
		if !slices.Contains(tool.InputSchema.Required, matchArgument) {
			t.Errorf("%s does not need the ID of a match", tool.Name)
			continue
		}
		if slices.Contains(append(mcptest.Ordering(), "send_message"), tool.Name) {
			continue // It needs more arguments. See TestEveryToolChecksItsScopes.
		}
		if got := w.tool(all, tool.Name, testMatch); !got.IsError || got.Content[0].Text != string(noGrant) {
			t.Errorf("%s without a grant: %+v", tool.Name, got)
		}
	}
}

type unnamed struct{}

func (unnamed) match() string { return testMatch }

// What went wrong inside is for the log, not for the agent.
func TestErrorsOfTools(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	addTool(w.server, ScopeRead, reading("secret"), func(context.Context, *caller, nothing) (nothing, error) {
		return nothing{}, errors.New("a fleet is hidden at 3,4")
	})
	addTool(w.server, ScopeRead, reading("open"), func(context.Context, *caller, nothing) (nothing, error) {
		return nothing{}, problem("You have no port.")
	})
	for name, want := range map[string]string{"secret": string(failure), "open": "You have no port."} {
		if _, body, _ := w.call(w.token(nil), strings.Replace(callWhoami, "whoami", name, 1)); !strings.Contains(body, want) || strings.Contains(body, "fleet") {
			t.Errorf("%s: %s", name, body)
		}
	}
	if !strings.Contains(w.logs.String(), "a fleet is hidden") {
		t.Errorf("logged %s", &w.logs)
	}
	// The first question about the player works, the one about the grant does not.
	w.server.cfg.HasAccess = func(context.Context, store.UserID, time.Time) (bool, error) { return true, nil }
	w.change(func() { w.broken = errors.New("no database") })
	if got := w.tool(w.token(nil), "get_grant", testMatch); !got.IsError || got.Content[0].Text != string(failure) {
		t.Errorf("without a database: %+v", got)
	}
}
