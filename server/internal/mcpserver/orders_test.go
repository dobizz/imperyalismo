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
	"time"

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

func (w *world) Say(_ context.Context, at Acting, id string, say *pb.SendChat) (pb.ChatResultCode, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.said = append(w.said, message{at, id, say.GetRecipient(), say.GetBody()})
	return w.heard, w.refused
}

// message is what an agent has written.
type message struct {
	at           Acting
	id, to, body string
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
	for _, c := range mcptest.Cases() {
		at := Acting{Seat{testMatch, "alice", 3}, store.AgentRight{Grant: "the grant", Scopes: strings.Fields(w.server.scopes[c.Tool])}}
		arguments, want := c.Order(mcptest.SmallBoard())
		w.change(func() { w.ordered, w.tried = nil, nil })
		dry := ask(t, agent, c.Tool, with(arguments, map[string]any{"dry_run": true, "client_command_id": orderID}))
		if c.NoDryRun {
			if dry.Problem != string(notTried) || len(w.ordered)+len(w.tried) > 0 {
				t.Errorf("%s: a dry run says %+v", c.Name, dry)
			}
			w.tried = []givenOrder{{at, want}}
		} else if got := dry; string(got.Data) != `{"dry_run":true,"result":"accepted","tick":12}` {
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

// cannotBe has the results that a tool, or one of its actions, does not give in the shared table, and why.
var cannotBe = map[string]map[pb.CommandResultCode]string{
	"set_research queue": {pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET: "a technology is in the rules, or it is no technology"},
	"set_production":     {pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE: "training waits for what it costs, so nothing stands in its way"},
	"respond_treaty":     {pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE: "a proposal that cannot be signed is gone with the next tick"},
	"answer_call":        {pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE: "only a nation that is bankrupt cannot"},
	"disband_unit":       {pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE: "a unit can always go"},
	"peace_conference": {
		pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED: "a war must have lasted for 12 hours; sim/state TestCedingAtAConference has one",
	},
	"peace_conference open":   {pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED: "the same"},
	"peace_conference demand": {pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED: "the same"},
	"peace_conference refuse": {
		pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED: "the same", pb.CommandResultCode_COMMAND_RESULT_CODE_MALFORMED: "it has no arguments",
	},
	"peace_conference accept": {
		pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED:       "it waits for the player, see TestAnAgentCannotCede in cmd/gameserver",
		pb.CommandResultCode_COMMAND_RESULT_CODE_MALFORMED:      "any number may be a revision",
		pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET: "the gateway refuses it without the match, see TestCedingThatIsNotConfirmed there",
	},
}

// ends are the tools that can end something for good, so that a client asks the person first.
var ends = []string{"answer_call", "declare_war", "disband_unit", "peace_conference"}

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
			if scope := w.server.scopes[tool.Name]; scope != ScopeRead && tool.Name != "get_messages" {
				t.Errorf("%s only reads, and needs %s", tool.Name, w.server.scopes[tool.Name])
			}
			continue
		}
		if tool.Name != "send_message" { // It is no order, and has TestSendMessage.
			acts = append(acts, tool.Name)
		}
		if a := tool.Annotations; !a.IdempotentHint || a.DestructiveHint == nil || *a.DestructiveHint != slices.Contains(ends, tool.Name) {
			t.Errorf("%s has the annotations %+v", tool.Name, a)
		}
		if slices.Contains(strings.Fields(w.server.scopes[tool.Name]), ScopeRead) {
			t.Errorf("%s acts with the scope for reading", tool.Name)
		}
		if tool.Name == "send_message" {
			continue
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
			key := tool.Name + " " + action
			got, never := has[key], cannotBe[key]
			for _, code := range []pb.CommandResultCode{
				pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED, pb.CommandResultCode_COMMAND_RESULT_CODE_MALFORMED, pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET,
			} {
				if got[code] == (never[code] != "") {
					t.Errorf("%s: a case with the result %s: %t, and reason why there is none: %q", key, resultName(code), got[code], never[code])
				}
			}
		}
	}
	if slices.Sort(acts); !slices.Equal(acts, mcptest.Ordering()) {
		t.Errorf("the tools that act are %v, and the cases have %v", acts, mcptest.Ordering())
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
		ErrTooManyRequests: tooMuchToConfirm, &Held{State: "a new one"}: "",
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

		"a strange unit":            {"order_units", "must be those of list_units", map[string]any{"action": "stop", "units": []string{"archers"}}},
		"a strange target":          {"order_units", "must be those of list_units", map[string]any{"action": "attack", "units": []string{"1"}, "target": "x"}},
		"a strange ward":            {"order_units", "must be those of list_units", map[string]any{"action": "guard", "units": []string{"1"}, "ward": "x"}},
		"a strange ship":            {"order_units", "must be those of list_units", map[string]any{"action": "embark", "units": []string{"1"}, "ship": "-1"}},
		"half a hex":                {"order_units", "both column and row", map[string]any{"action": "move", "units": []string{"1"}, "column": 3}},
		"no hex to guard":           {"order_units", "both column and row", map[string]any{"action": "guard", "units": []string{"1"}}},
		"no hex to land":            {"order_units", "both column and row", map[string]any{"action": "disembark", "units": []string{"1"}, "row": 3}},
		"a ship to move":            {"order_units", "does not take ship.", map[string]any{"action": "move", "units": []string{"1"}, "column": 3, "row": 3, "ship": "4"}},
		"a hex to attack":           {"order_units", "does not take column.", map[string]any{"action": "attack", "units": []string{"1"}, "target": "4", "column": 3}},
		"a stance to guard":         {"order_units", "does not take stance.", map[string]any{"action": "guard", "units": []string{"1"}, "column": 3, "row": 3, "stance": "hold"}},
		"a target to board":         {"order_units", "does not take target.", map[string]any{"action": "embark", "units": []string{"1"}, "ship": "3", "target": "4"}},
		"a target to land":          {"order_units", "does not take target.", map[string]any{"action": "disembark", "units": []string{"1"}, "column": 3, "row": 3, "target": "4"}},
		"a strange unit to end":     {"disband_unit", "must be those of list_units", map[string]any{"unit": "archers"}},
		"a rule neither on nor off": {"set_standing_orders", "needs on", map[string]any{"action": "put", "kind": map[string]any{"fall_back": map[string]any{}}}},
		"two rules in one":          {"set_standing_orders", "only one of", map[string]any{"action": "put", "on": true, "kind": map[string]any{"fall_back": map[string]any{}, "stance": map[string]any{}}}},
		"a rule to remove":          {"set_standing_orders", "does not take on.", map[string]any{"action": "remove", "rule": 1, "on": true}},
		"a place to put":            {"set_standing_orders", "does not take position.", map[string]any{"action": "put", "on": true, "position": 1}},
		"two terms in one":          {"propose_treaty", "only one of", map[string]any{"action": "propose", "nation": "x", "terms": []any{map[string]any{"peace": map[string]any{}, "embassy": map[string]any{"hours": 5}}}}},
		"a number to propose":       {"propose_treaty", "does not take number.", map[string]any{"action": "propose", "nation": "x", "number": 3, "terms": []any{}}},
		"a term of another world":   {"propose_treaty", "", map[string]any{"action": "propose", "nation": "x", "terms": []any{map[string]any{"marriage": map[string]any{}}}}},
		"hours without end":         {"propose_treaty", "in range", map[string]any{"action": "propose", "nation": "x", "terms": []any{map[string]any{"embassy": map[string]any{"hours": 1 << 40}}}}},
		"money to refuse":           {"peace_conference", "does not take money.", map[string]any{"action": "refuse", "money": 5}},
	} {
		for _, how := range []map[string]any{{"dry_run": true}, {"client_command_id": orderID}} {
			if got := ask(t, agent, c.tool, with(c.with, how)); got.Problem == "" || !strings.Contains(got.Problem, c.want) {
				t.Errorf("%s: %+v", name, got)
			}
		}
	}
	for _, command := range []func() (*pb.Command, error){
		constructionCall{}.command, offerCall{}.command, researchCall{}.command, unitsCall{}.command, recruitCall{}.command, standingCall{}.command,
		proposalCall{}.command, answerCall{}.command, conferenceCall{}.command,
	} {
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
	addOrderTool(newWorld(t).server, ScopeEconomy+" "+ScopeRead, &mcp.Tool{Name: "act"}, map[string]any{}, nil, productionCall.command)
}

func TestOrdersAreRequired(t *testing.T) {
	t.Parallel()
	cfg := newWorld(t).server.cfg
	cfg.Orders = nil
	if _, err := New(cfg); err == nil {
		t.Error("a server without orders")
	}
}

// An order that the player has to confirm is an answer and no error, and says what to do.
func TestHeldOrders(t *testing.T) {
	t.Parallel()
	w, agent := acting(t)
	until := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	accept := map[string]any{"action": "accept", "nation": "ming_china", "number": 4}
	for state, want := range map[string]string{
		"waiting":  `"client_command_id":"` + orderID + `","dry_run":false,"expires_at":"2027-01-02T03:04:05Z","result":"awaits_player"}`,
		"declined": `"client_command_id":"` + orderID + `","dry_run":false,"result":"declined_by_player"}`,
		"expired":  `"client_command_id":"` + orderID + `","dry_run":false,"result":"expired"}`,
	} {
		w.change(func() { w.refused = &Held{State: state, Until: until} })
		got := ask(t, agent, "respond_treaty", with(accept, map[string]any{"client_command_id": orderID}))
		if got.Problem != "" || !strings.HasSuffix(string(got.Data), want) || !strings.Contains(string(got.Data), "advice") {
			t.Errorf("%s: %s%s", state, got.Data, got.Problem)
		}
	}
	w.change(func() { w.refused = &Held{State: "waiting"} })
	got := ask(t, agent, "peace_conference", with(map[string]any{"action": "accept", "revision": 7}, map[string]any{"dry_run": true}))
	if !strings.HasSuffix(string(got.Data), `"dry_run":true,"result":"awaits_player"}`) || strings.Contains(string(got.Data), "expires_at") {
		t.Errorf("tried: %s%s", got.Data, got.Problem)
	}
	if c := w.tried[0].command.GetAnswerConference(); !c.GetAccept() || c.GetRevision() != 7 {
		t.Errorf("tried %v", c)
	}
}

func TestSendMessage(t *testing.T) {
	t.Parallel()
	w, agent := acting(t)
	at := Acting{Seat{testMatch, "alice", 3}, store.AgentRight{Grant: "the grant", Scopes: []string{ScopeChat}}}
	send := func(to string) mcptest.Answer {
		return ask(t, agent, "send_message", map[string]any{"match_id": testMatch, "client_command_id": orderID, "to": to, "body": "hello"})
	}
	for code := range pb.ChatResultCode_name {
		code := pb.ChatResultCode(code)
		if code == 0 {
			continue
		}
		w.change(func() { w.heard, w.said = code, nil })
		got := send("ming_china")
		if done := code == pb.ChatResultCode_CHAT_RESULT_CODE_DONE; got.Problem != "" || strings.Contains(string(got.Data), "advice") == done || !strings.Contains(string(got.Data), chatResultName(code)) {
			t.Errorf("%v: %s%s", code, got.Data, got.Problem)
		}
		if want := (message{at, orderID, "ming_china", "hello"}); len(w.said) != 1 || !reflect.DeepEqual(w.said[0], want) {
			t.Errorf("said %+v", w.said)
		}
	}
	w.change(func() { w.said = nil })
	if send("everyone"); len(w.said) != 1 || w.said[0].to != "" {
		t.Errorf("to everyone: %+v", w.said)
	}
	if got := send(""); got.Problem == "" || len(w.said) != 1 {
		t.Errorf("to nobody: %+v", got)
	}
	w.change(func() { w.refused = ErrIDUsed })
	if got := send("everyone"); got.Problem != string(usedCommandID) {
		t.Errorf("an ID that is used: %+v", got)
	}
}
