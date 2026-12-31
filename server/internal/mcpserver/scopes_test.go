package mcpserver

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// designed returns the scopes of each tool in the table of the design, sorted.
func designed(t *testing.T) map[string][]string {
	t.Helper()
	design, err := os.ReadFile("../../../docs/design/mcp-server.md")
	if err != nil {
		t.Fatal(err)
	}
	tools := map[string][]string{}
	row := regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\| ((?:`game:[a-z]+`(?:, )?)+) \\| .+\\|$")
	for _, m := range row.FindAllStringSubmatch(string(design), -1) {
		if tools[m[1]] != nil {
			t.Errorf("the design has %s twice", m[1])
		}
		scopes := strings.Split(strings.ReplaceAll(m[2], "`", ""), ", ")
		slices.Sort(scopes)
		tools[m[1]] = scopes
	}
	return tools
}

// examples has a call of every tool that is allowed if the scopes are, without what all calls have. Those that act have one in the
// shared table.
func examples() map[string]map[string]any {
	calls := map[string]map[string]any{
		"whoami": {}, "get_grant": {}, "list_matches": {}, "get_nation_overview": {"part": "economy"}, "get_map_region": {"column": 1, "row": 1},
		"list_units": {}, "list_provinces": {}, "get_market": {}, "get_diplomacy": {}, "get_events_since": {}, "get_rules": {"topic": "goods"},
		"send_message": {"to": "everyone", "body": "hello"},
	}
	for _, c := range mcptest.Cases() {
		if calls[c.Tool] == nil {
			calls[c.Tool], _ = c.Order(mcptest.SmallBoard())
		}
	}
	return calls
}

// aboutNoMatch are the tools that are not about one match, so that no grant is asked for its scopes.
var aboutNoMatch = []string{"whoami", "list_matches", "get_rules"}

// Every tool needs exactly the scopes that the design says: no more and no fewer. A new tool must be in the design, and have a
// call in examples, or this fails.
func TestToolsNeedTheScopesOfTheDesign(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	want := designed(t)
	for tool, scope := range w.server.scopes {
		needs := strings.Fields(scope)
		slices.Sort(needs)
		if !slices.Equal(needs, want[tool]) {
			t.Errorf("%s needs %v, and in the design %v", tool, needs, want[tool])
		}
		for _, s := range needs {
			if !slices.Contains(Scopes(), s) {
				t.Errorf("%s needs %s, which nobody can give", tool, s)
			}
		}
	}
	for tool := range want {
		if w.server.scopes[tool] == "" {
			t.Errorf("the design has the tool %s, and the server has not", tool)
		}
	}
	if a, b := slices.Sorted(maps.Keys(w.server.scopes)), slices.Sorted(maps.Keys(examples())); !slices.Equal(a, b) {
		t.Errorf("the tools are %v, and the scopes of %v are tested", a, b)
	}
}

// Each tool is refused if any of its scopes is missing in the token, and if it is missing in the grant, and says which one. It is
// allowed with these and nothing else. Every login and grant has game:read.
func TestEveryToolChecksItsScopes(t *testing.T) {
	t.Parallel()
	for tool, example := range examples() {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()
			w, agent := acting(t)
			w.change(func() { w.view, w.heard = mcptest.SmallBoard().Own, 1 })
			needs := designed(t)[tool]
			call := maps.Clone(example)
			if !slices.Contains(aboutNoMatch, tool) {
				call["match_id"] = testMatch
			}
			if slices.Contains(append(mcptest.Ordering(), "send_message"), tool) {
				call["client_command_id"] = orderID
			}
			token := func(scopes []string) mcptest.Agent {
				return mcptest.Agent{Endpoint: agent.Endpoint, Token: w.token(map[string]any{"scope": strings.Join(scopes, " ")})}
			}
			grant := func(scopes []string) {
				w.change(func() {
					w.granted = map[grantKey]store.AgentSeat{{"alice", testMatch, testAgent}: {Grant: "the grant", Match: testMatch, No: 3, Scopes: scopes}}
				})
			}
			without := func(scope string) []string {
				return slices.DeleteFunc(Scopes(), func(s string) bool { return s == scope })
			}
			names := func(text, scope string) bool {
				return strings.Contains(text, scope) && !slices.ContainsFunc(without(scope), func(s string) bool { return strings.Contains(text, s) })
			}
			for _, scope := range needs {
				weak := token(without(scope))
				status, body, _ := w.call(weak.Token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
				if scope != ScopeRead && status != 200 {
					t.Errorf("a token without %s can do nothing: %d %s", scope, status, body)
				}
				if _, err := weak.Call(tool, call); err == nil || !strings.Contains(err.Error(), "insufficient_scope") || !names(err.Error(), scope) {
					t.Errorf("a token without %s: %v", scope, err)
				}
				if scope == ScopeRead || slices.Contains(aboutNoMatch, tool) {
					continue // Every grant has it.
				}
				grant(without(scope))
				if got := ask(t, agent, tool, call); !strings.Contains(got.Problem, "not allowed this in this match") || !names(got.Problem, scope) {
					t.Errorf("a grant without %s: %+v", scope, got)
				}
				grant(Scopes())
			}
			w.change(func() {
				if len(w.ordered)+len(w.tried)+len(w.said)+len(w.looked) > 0 {
					t.Error("something reached the match without the scopes")
				}
			})
			exactly := needs
			if !slices.Contains(needs, ScopeRead) {
				exactly = append([]string{ScopeRead}, needs...)
			}
			grant(exactly)
			if got := ask(t, token(exactly), tool, call); got.Problem != "" {
				t.Errorf("with %v: %+v", exactly, got)
			}
			w.change(func() { w.granted = nil })
			if got := ask(t, agent, tool, call); !slices.Contains(aboutNoMatch, tool) && got.Problem != string(noGrant) {
				t.Errorf("without a grant: %+v", got)
			}
		})
	}
}
