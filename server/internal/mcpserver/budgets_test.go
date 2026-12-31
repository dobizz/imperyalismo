package mcpserver

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// allSpent has the budgets that can stop what acts.
var allSpent = map[string]*Spent{
	"actions": {Budget: "actions", Wait: 2100 * time.Millisecond}, "chat": {Budget: "chat", Wait: time.Second},
	"dry_runs": {Budget: "dry_runs", Wait: 1}, "requests": {Budget: "requests", Wait: time.Hour},
}

// Nobody can add a tool that no budget holds back. The registry of the server is asked for every tool, so a new one is here too. What
// only reads in a match takes one read of the seat, and never gives an order. What acts gives one order or message to the way that the
// browser's take, which counts it, and nothing before that.
func TestEveryToolDrawsFromABudget(t *testing.T) {
	t.Parallel()
	w, agent := acting(t)
	w.change(func() {
		w.view, w.report, w.heard = mcptest.SmallBoard().Own, &pb.AwayReport{}, pb.ChatResultCode_CHAT_RESULT_CODE_DONE
	})
	for name, tool := range w.server.tools {
		arguments := maps.Clone(examples()[name])
		if arguments == nil {
			t.Fatalf("no call of %s", name)
		}
		ofMatch := !slices.Contains(aboutNoMatch, name)
		if ofMatch {
			arguments["match_id"] = testMatch
		}
		if !tool.Annotations.ReadOnlyHint {
			arguments["client_command_id"] = orderID
		}
		w.change(func() {
			w.calls, w.rests, w.reads, w.looked, w.ordered, w.tried, w.said = nil, nil, nil, nil, nil, nil, nil
		})
		if got := ask(t, agent, name, arguments); got.Problem != "" {
			t.Errorf("%s: %s", name, got.Problem)
		}
		acts := len(w.ordered) + len(w.tried) + len(w.said)
		switch {
		case !slices.Equal(w.calls, []string{"alice-id"}):
			t.Errorf("%s counts as the calls %v", name, w.calls)
		case !ofMatch && (!slices.Equal(w.rests, []string{"alice"}) || len(w.reads)+acts > 0):
			t.Errorf("%s, about no match, pays %v and %v, and acts %d times", name, w.rests, w.reads, acts)
		case ofMatch && tool.Annotations.ReadOnlyHint && (!slices.Equal(w.reads, []string{testMatch + " 3"}) || len(w.rests)+acts > 0):
			t.Errorf("%s, which reads, pays %v and %v, and acts %d times", name, w.rests, w.reads, acts)
		case !tool.Annotations.ReadOnlyHint && (acts != 1 || len(w.rests)+len(w.reads)+len(w.looked) > 0):
			t.Errorf("%s, which acts, does so %d times, pays %v and %v, and looks at %v", name, acts, w.rests, w.reads, w.looked)
		}
		if !ofMatch {
			w.change(func() { w.mustRest = 1500 * time.Millisecond })
		} else if tool.Annotations.ReadOnlyHint {
			w.change(func() { w.spent, w.looked = &Spent{Budget: "reads", Wait: 1500 * time.Millisecond}, nil })
		} else {
			continue
		}
		// Without a token there is no answer, and nobody looks at the match.
		got := ask(t, agent, name, arguments)
		if got.Problem != "Too many reads at once. Try again in 2 seconds, and not before." || !strings.Contains(string(got.Raw), `"imperyalismo/limit":"reads"`) ||
			!strings.Contains(string(got.Raw), `"imperyalismo/retry_after_seconds":2`) || len(got.Data) > 0 || len(w.looked) > 0 {
			t.Errorf("%s without a token: %s, looked at %v", name, got.Raw, w.looked)
		}
		w.change(func() { w.spent, w.mustRest = nil, 0 })
	}
}

// Every tool that acts says which budget is used up and when to come back, in fields that its schema has.
func TestRateLimitedOrders(t *testing.T) {
	t.Parallel()
	w, agent := acting(t)
	want := map[string]float64{"actions": 3, "chat": 1, "dry_runs": 1, "requests": 3600}
	for _, tool := range schemas(t, agent) {
		if w.server.tools[tool.Name].Annotations.ReadOnlyHint {
			continue
		}
		properties, _ := json.Marshal(tool.OutputSchema["properties"])
		for budget, spent := range allSpent {
			w.change(func() { w.refused = spent })
			answer := ask(t, agent, tool.Name, with(examples()[tool.Name], map[string]any{"client_command_id": orderID}))
			var got map[string]any
			if answer.Problem != "" || json.Unmarshal(answer.Data, &got) != nil {
				t.Fatalf("%s: %s", tool.Name, answer.Raw)
			}
			if got["result"] != "rate_limited" || got["limit"] != budget || got["retry_after_seconds"] != want[budget] || !strings.HasPrefix(got["advice"].(string), spentAdvice[budget]) {
				t.Errorf("%s: %s", tool.Name, answer.Data)
			}
			for name := range got {
				if !strings.Contains(string(properties), `"`+name+`":`) {
					t.Errorf("the schema of %s has no %s", tool.Name, name)
				}
			}
		}
	}
}

// A player whose agents call too fast is told so before anybody asks the database, and learns when to come back.
func TestTooFast(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	token := w.token(nil)
	for wait, header := range map[time.Duration]string{time.Millisecond: "1", time.Second: "1", 1001 * time.Millisecond: "2"} {
		w.change(func() { w.mustWait, w.asked, w.counted = wait, 0, nil })
		status, body, h := w.call(token, callWhoami)
		if status != http.StatusTooManyRequests || h.Get("Retry-After") != header || w.asked > 0 ||
			body != `{"error":"too_fast","error_description":"Too many calls. Wait for as many seconds as the header Retry-After says."}`+"\n" {
			t.Errorf("%v: %d %s, %v, after %d questions", wait, status, body, h, w.asked)
		}
		if !slices.Equal(w.counted, []string{"refused too_fast"}) {
			t.Errorf("counted %v", w.counted)
		}
	}
	w.change(func() { w.mustWait, w.calls = 0, nil })
	w.wantAnswered("afterwards", token)
	// Who has no good token uses up nobody's calls.
	_, _, _ = w.call("", callWhoami)
	_, _, _ = w.call(token+"x", callWhoami)
	if len(w.calls) != 1 {
		t.Errorf("counted %v", w.calls)
	}
}

// What the player gets to read of each kind of call.
func TestWhatIsWrittenDown(t *testing.T) {
	t.Parallel()
	w, agent := acting(t)
	w.change(func() { w.view = mcptest.SmallBoard().Own })
	narrow := mcptest.Agent{Endpoint: w.mux, Token: w.token(nil)}
	war := map[string]any{"match_id": testMatch, "nation": "france", "client_command_id": orderID}
	read := map[string]any{"match_id": testMatch}
	hello := map[string]any{"match_id": testMatch, "to": "everyone", "body": "hello SECRET", "client_command_id": orderID}
	for _, c := range []struct {
		what      string
		agent     mcptest.Agent
		tool      string
		arguments map[string]any
		change    func()
		outcome   string
		order     string // The arguments of an entry of its own.
	}{
		{"a read", agent, "get_grant", read, nil, "answered", ""},
		{"a read too many", agent, "get_grant", read, func() { w.spent = &Spent{Budget: "reads"} }, "limited_reads", ""},
		{"a read that breaks", agent, "list_units", read, func() { w.blind = errors.New("SECRET") }, "failed", ""},
		{"no match here", agent, "list_units", read, func() { w.blind = ErrNotRunning }, "not_running", ""},
		{"an order", agent, "declare_war", war, nil, "accepted", `{"nation":"france"}`},
		{"a dry run", agent, "declare_war", with(war, map[string]any{"dry_run": true}), nil, "accepted", `{"dry_run":true,"nation":"france"}`},
		{"an order too many", agent, "declare_war", war, func() { w.refused = allSpent["actions"] }, "limited_actions", ""},
		{"an order to confirm", agent, "declare_war", war, func() { w.refused = &Held{State: "waiting"} }, "awaits_player", `{"nation":"france"}`},
		{"an ID that is used", agent, "declare_war", war, func() { w.refused = ErrIDUsed }, "id_used", `{"nation":"france"}`},
		{"a message", agent, "send_message", hello, nil, "done", `{"to":"everyone"}`},
		{"wrong arguments", agent, "declare_war", with(war, map[string]any{"nation": 7}), nil, "wrong_arguments", ""},
		{"a scope that the login has not", narrow, "declare_war", war, nil, "missing_scope", ""},
		{"a scope that the grant has not", agent, "declare_war", war, func() {
			w.granted = map[grantKey]store.AgentSeat{{"alice", testMatch, testAgent}: {Grant: "the grant", Match: testMatch, No: 3, Scopes: []string{ScopeRead}}}
		}, "missing_scope", ""},
		{"no grant", agent, "get_grant", read, func() { w.granted = nil }, "", ""},
		{"wrong arguments without a grant", agent, "declare_war", with(war, map[string]any{"nation": 7}), func() { w.granted = nil }, "", ""},
		{"no match named", agent, "declare_war", map[string]any{"nation": "france"}, nil, "", ""},
		{"about no match", agent, "whoami", map[string]any{}, nil, "", ""},
	} {
		w.change(func() {
			w.spent, w.blind, w.refused, w.written, w.heard = nil, nil, nil, nil, pb.ChatResultCode_CHAT_RESULT_CODE_DONE
			w.granted = map[grantKey]store.AgentSeat{{"alice", testMatch, testAgent}: {Grant: "the grant", Match: testMatch, No: 3, Scopes: Scopes()}}
			if c.change != nil {
				c.change()
			}
		})
		_, _ = c.agent.Call(c.tool, c.arguments) // One is refused before the tools.
		if c.outcome == "" {
			if len(w.written) > 0 {
				t.Errorf("%s: %+v", c.what, w.written)
			}
			continue
		}
		if len(w.written) != 1 {
			t.Errorf("%s: %+v", c.what, w.written)
			continue
		}
		got, command := w.written[0], ""
		if c.order != "" && c.arguments["dry_run"] == nil {
			command = orderID
		}
		if got.Grant != "the grant" || got.Tool != c.tool || got.Outcome != c.outcome || got.Calls != 1 || got.Counted != (c.order == "") ||
			string(got.Arguments) != c.order || got.Command != command || !got.First.Equal(w.now) || !got.Last.Equal(w.now) {
			t.Errorf("%s: %+v with %s", c.what, got, got.Arguments)
		}
	}
	// If the database cannot say whose call it was, that is for our own log, and the answer stays the same.
	w.server.cfg.HasAccess = allowsAll
	w.change(func() { w.granted, w.broken, w.written = nil, errors.New("no database"), nil })
	if got := ask(t, agent, "declare_war", with(war, map[string]any{"nation": 7})); !strings.Contains(got.Problem, "do not fit") || len(w.written) > 0 || !strings.Contains(w.logs.String(), "call of an agent not noted") {
		t.Errorf("without a database: %+v, %v, %s", got, w.written, &w.logs)
	}
}
