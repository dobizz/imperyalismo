package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

type givenOrder struct {
	at      Acting
	command *pb.Command
}

func (w *world) Order(_ context.Context, at Acting, command *pb.Command) (*pb.CommandResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ordered = append(w.ordered, givenOrder{at, command})
	return w.result, w.refused
}

func (w *world) Try(_ context.Context, at Acting, command *pb.Command) (*pb.CommandResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tried = append(w.tried, givenOrder{at, command})
	return w.result, w.refused
}

const orderID = "1f0c4a52-9d3e-4b7a-8c61-2e5f7a90b3d4"

// acting returns a world in which the agent of alice may use all tools, and the agent.
func acting(t *testing.T) (*world, mcptest.Agent) {
	t.Helper()
	w := newWorld(t)
	w.change(func() {
		w.granted = map[grantKey]store.AgentSeat{{"alice", testMatch, testAgent}: {Grant: "the grant", Match: testMatch, No: 3, Scopes: Scopes()}}
		w.result = &pb.CommandResult{ClientCommandId: orderID, Code: pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED, Tick: 12}
	})
	return w, mcptest.Agent{Endpoint: w.mux, Token: w.token(map[string]any{"scope": strings.Join(Scopes(), " ")})}
}

func with(arguments map[string]any, more map[string]any) map[string]any {
	all := maps.Clone(arguments)
	maps.Copy(all, map[string]any{"match_id": testMatch})
	maps.Copy(all, more)
	return all
}

// The tools send the very command that the browser would send, for each of the cases that both go through in a real match. See
// TestAnAgentOrdersLikeTheBrowser in cmd/gameserver.
func TestToolsSendWhatTheBrowserSends(t *testing.T) {
	t.Parallel()
	w, agent := acting(t)
	at := Acting{Seat{testMatch, "alice", 3}, store.AgentRight{Grant: "the grant", Scopes: []string{ScopeEconomy}}}
	for _, c := range mcptest.Cases() {
		arguments, want := c.Order(mcptest.SmallBoard())
		w.change(func() { w.ordered, w.tried = nil, nil })
		if got := ask(t, agent, c.Tool, with(arguments, map[string]any{"dry_run": true, "client_command_id": orderID})); string(got.Data) != `{"dry_run":true,"result":"accepted","tick":12}` {
			t.Errorf("%s: a dry run says %s%s", c.Name, got.Data, got.Problem)
		}
		if len(w.ordered) > 0 || len(w.tried) != 1 || !proto.Equal(w.tried[0].command, want) || !reflect.DeepEqual(w.tried[0].at, at) {
			t.Fatalf("%s: a dry run tried %v and ordered %v, want %v", c.Name, w.tried, w.ordered, want)
		}
		want.ClientCommandId = orderID
		got := ask(t, agent, c.Tool, with(arguments, map[string]any{"client_command_id": orderID}))
		if string(got.Data) != `{"client_command_id":"`+orderID+`","dry_run":false,"result":"accepted","tick":12}` {
			t.Errorf("%s: %s%s", c.Name, got.Data, got.Problem)
		}
		if len(w.ordered) != 1 || len(w.tried) != 1 || !proto.Equal(w.ordered[0].command, want) || !reflect.DeepEqual(w.ordered[0].at, at) {
			t.Fatalf("%s: ordered %v, want %v", c.Name, w.ordered, want)
		}
	}
}

// cannotBe has the results that a tool can never give, and why.
var cannotBe = map[string]map[pb.CommandResultCode]string{
	"set_production": {pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE: "training waits for what it costs, so nothing stands in its way"},
}

// Every tool that acts, and each of its actions, has cases in the shared table: one that is accepted and one of every way to be
// refused. A tool that is not only for reading is one that acts.
func TestEveryOrderHasCases(t *testing.T) {
	t.Parallel()
	w, agent := acting(t)
	_, raw, err := agent.Tools()
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Result struct {
			Tools []struct {
				Name        string
				Annotations struct {
					ReadOnlyHint, IdempotentHint bool
					DestructiveHint              *bool
				}
				InputSchema struct {
					Required   []string
					Properties map[string]struct{ Enum []string }
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	has := map[string]map[pb.CommandResultCode]bool{} // By tool and action.
	names := map[string]bool{}
	for _, c := range mcptest.Cases() {
		arguments, _ := c.Order(mcptest.SmallBoard())
		action, _ := arguments["action"].(string)
		for _, key := range []string{c.Tool, c.Tool + " " + action} {
			if has[key] == nil {
				has[key] = map[pb.CommandResultCode]bool{}
			}
			has[key][c.Want] = true
		}
		if names[c.Name] {
			t.Errorf("two cases are called %s", c.Name)
		}
		names[c.Name] = true
	}
	var acts []string
	for _, tool := range list.Result.Tools {
		if tool.Annotations.ReadOnlyHint {
			if w.server.scopes[tool.Name] != ScopeRead {
				t.Errorf("%s only reads, and needs %s", tool.Name, w.server.scopes[tool.Name])
			}
			continue
		}
		acts = append(acts, tool.Name)
		if a := tool.Annotations; !a.IdempotentHint || a.DestructiveHint == nil || *a.DestructiveHint {
			t.Errorf("%s has the annotations %+v", tool.Name, a)
		}
		if w.server.scopes[tool.Name] == ScopeRead {
			t.Errorf("%s acts with the scope for reading", tool.Name)
		}
		for _, code := range []pb.CommandResultCode{
			pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED, pb.CommandResultCode_COMMAND_RESULT_CODE_MALFORMED,
			pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET, pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE,
		} {
			if !has[tool.Name][code] && cannotBe[tool.Name][code] == "" {
				t.Errorf("%s has no case with the result %s", tool.Name, resultName(code))
			}
		}
		for _, action := range tool.InputSchema.Properties["action"].Enum {
			got := has[tool.Name+" "+action]
			if !got[pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED] || !got[pb.CommandResultCode_COMMAND_RESULT_CODE_MALFORMED] || len(got) < 3 {
				t.Errorf("%s has too few cases for %s: %v", tool.Name, action, got)
			}
		}
	}
	if slices.Sort(acts); !slices.Equal(acts, mcptest.Ordering()) {
		t.Errorf("the tools that act are %v, and the cases have %v", acts, mcptest.Ordering())
	}
}

// Without game:economy in the token or in the grant, no tool gives or tries an order.
func TestOrdersNeedTheScope(t *testing.T) {
	t.Parallel()
	w, agent := acting(t)
	others := strings.ReplaceAll(strings.Join(Scopes(), " "), ScopeEconomy+" ", "")
	weak := agent
	weak.Token = w.token(map[string]any{"scope": others})
	for _, c := range mcptest.Cases() {
		arguments, _ := c.Order(mcptest.SmallBoard())
		for _, how := range []map[string]any{{"dry_run": true}, {"client_command_id": orderID}} {
			if _, err := weak.Call(c.Tool, with(arguments, how)); err == nil {
				t.Errorf("%s with a token without the scope", c.Tool)
			}
			w.allow(strings.Fields(others)...)
			if got := ask(t, agent, c.Tool, with(arguments, how)); !strings.Contains(got.Problem, ScopeEconomy) {
				t.Errorf("%s with a grant without the scope: %+v", c.Tool, got)
			}
			w.change(func() { w.granted = nil })
			if got := ask(t, agent, c.Tool, with(arguments, how)); got.Problem != string(noGrant) {
				t.Errorf("%s without a grant: %+v", c.Tool, got)
			}
		}
	}
	if len(w.ordered)+len(w.tried) > 0 {
		t.Errorf("ordered %v and tried %v", w.ordered, w.tried)
	}
}

func TestResultsOfOrders(t *testing.T) {
	t.Parallel()
	w, agent := acting(t)
	train := with(map[string]any{"province": "venetia", "artisans": 1, "masters": 0, "client_command_id": orderID}, nil)
	for code := range pb.CommandResultCode_name {
		code := pb.CommandResultCode(code)
		if code == pb.CommandResultCode_COMMAND_RESULT_CODE_UNSPECIFIED {
			continue
		}
		w.change(func() { w.result = &pb.CommandResult{ClientCommandId: orderID, Code: code} })
		var got struct {
			Result, Advice string
			Tick           *uint32
		}
		if answer := ask(t, agent, "set_production", train); answer.Problem != "" || json.Unmarshal(answer.Data, &got) != nil {
			t.Errorf("%v: %+v", code, answer)
		}
		if good := code == pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED; !slices.Contains(results(), got.Result) || (got.Advice == "") != good || got.Tick != nil {
			t.Errorf("%v: %+v", code, got)
		}
	}
	for err, want := range map[error]problem{
		ErrNotRunning: lostOrder, ErrNoSeat: noGrant, ErrCommandID: wrongCommandID, ErrIDUsed: usedCommandID, ErrForgotten: forgotten,
		errors.New("SECRET"): "",
	} {
		w.change(func() { w.refused = err })
		got := ask(t, agent, "set_production", train)
		if got.Problem == "" || want != "" && got.Problem != string(want) || strings.Contains(got.Problem, "SECRET") {
			t.Errorf("%v: %+v", err, got)
		}
	}
}

// Arguments that no command could carry are refused by the tool, and nothing is ordered.
func TestArgumentsThatCountForNothing(t *testing.T) {
	t.Parallel()
	w, agent := acting(t)
	for name, c := range map[string]struct {
		tool, want string
		with       map[string]any
	}{
		"a needless one":    {"queue_construction", "does not take good and position.", map[string]any{"action": "survey", "province": "x", "good": "iron", "position": 0}},
		"for cancelling":    {"queue_construction", "does not take building.", map[string]any{"action": "cancel", "province": "x", "construction": 1, "building": "mine"}},
		"an offer to post":  {"post_trade_offer", "does not take offer.", map[string]any{"action": "post", "side": "buy", "good": "x", "quantity": 1000, "price": 1, "offer": "1"}},
		"a price to cancel": {"post_trade_offer", "does not take price.", map[string]any{"action": "cancel", "offer": "1", "price": 1}},
		"no offer":          {"post_trade_offer", "must be an ID", map[string]any{"action": "cancel"}},
		"a strange offer":   {"post_trade_offer", "must be an ID", map[string]any{"action": "cancel", "offer": "-1"}},
		"a place to cancel": {"set_research", "does not take position.", map[string]any{"action": "cancel", "technology": "x", "position": 1}},
		"another action":    {"set_research", "", map[string]any{"action": "steal", "technology": "x"}},
		"an unknown one":    {"set_research", "", map[string]any{"action": "queue", "technology": "x", "seat_no": 2}},
		"too large":         {"set_production", "", map[string]any{"province": "x", "artisans": 1 << 40, "masters": 0}},
		"no text":           {"set_production", "", map[string]any{"province": 7, "artisans": 1, "masters": 0}},
		"no province":       {"set_production", "", map[string]any{"artisans": 1, "masters": 0}},
	} {
		for _, how := range []map[string]any{{"dry_run": true}, {"client_command_id": orderID}} {
			if got := ask(t, agent, c.tool, with(c.with, how)); got.Problem == "" || !strings.Contains(got.Problem, c.want) {
				t.Errorf("%s: %+v", name, got)
			}
		}
	}
	for _, command := range []func() (*pb.Command, error){constructionCall{}.command, offerCall{}.command, researchCall{}.command} {
		if _, err := command(); !errors.Is(err, noSuchAction) {
			t.Errorf("no action: %v", err)
		}
	}
	if len(w.ordered)+len(w.tried) > 0 {
		t.Errorf("ordered %v and tried %v", w.ordered, w.tried)
	}
	// A call without an ID goes on as it is, and is refused where a browser is.
	w.change(func() { w.refused = ErrCommandID })
	if got := ask(t, agent, "set_production", map[string]any{"match_id": testMatch, "province": "x", "artisans": 1, "masters": 0}); got.Problem != string(wrongCommandID) {
		t.Errorf("without an ID: %+v", got)
	}
}

func TestNoOrderWithTheScopeForReading(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("a tool that acts was added for reading")
		}
	}()
	addOrderTool(newWorld(t).server, ScopeRead, &mcp.Tool{Name: "act"}, map[string]any{}, nil, productionCall.command)
}

func TestOrdersAreRequired(t *testing.T) {
	t.Parallel()
	cfg := newWorld(t).server.cfg
	cfg.Orders = nil
	if _, err := New(cfg); err == nil {
		t.Error("a server without orders")
	}
}
