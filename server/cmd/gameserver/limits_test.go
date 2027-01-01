package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// loggedCalls is what the page of the player gets of the log.
type loggedCalls struct {
	Calls []struct {
		Client    string `json:"client_id"`
		Tool      string
		Outcome   string
		Arguments json.RawMessage
		Calls     int
	}
	Budgets []struct {
		Budget     string
		Left, Most int
		Full       int `json:"full_in_seconds"`
	}
}

func (a *arena) loggedCalls(p *player, m store.Match, query string) (log loggedCalls, raw string) {
	a.t.Helper()
	status, raw, _ := a.request(p, http.MethodGet, "/api/agents/matches/"+string(m.ID)+"/calls"+query)
	if err := json.Unmarshal([]byte(raw), &log); err != nil || status != http.StatusOK {
		a.t.Fatalf("the log: %d %s", status, raw)
	}
	return log, raw
}

// The check of task P12-08 on the whole server. Two agents of a seat have one budget together, and what they leave is for the browser of
// the player. Whoever is refused waits exactly as long as the answer says, and then it works. The player reads all of it, and nobody
// else does.
func TestAgentsAndTheBrowserShareTheSeat(t *testing.T) {
	if realClock() {
		t.Skip("counts what comes back in a second")
	}
	inEmptyArena(t, func(t *testing.T, a *arena) {
		alice, bob := a.player("alice"), a.player("bob")
		m := a.startAs([]string{"venice", "ming_china"}, []*player{alice, bob})
		a.running(m.ID)
		a.asAgent(alice, m, mcpserver.Scopes()[1:]...)
		if err := a.data.GrantAgent(t.Context(), store.NewAgentGrant{User: alice.user, Match: m.ID, Client: "second", Scopes: mcpserver.Scopes()}); err != nil {
			t.Fatal(err)
		}
		claims := a.issuer.Claims("alice", arenaAgents, strings.Join(mcpserver.Scopes(), " "), time.Now())
		tokens := []string{a.issuer.Sign(claims), ""}
		claims["azp"] = "second"
		tokens[1] = a.issuer.Sign(claims)
		home := a.view(alice, m).GetEconomy().GetProvinces()[0].GetProvince()
		browser := a.open(alice, m.ID)

		// call lets one of the agents call a tool, once, and keeps in mind what became of it.
		tally := map[string]int{}
		clients := []string{mcpserver.DefaultClient, "second"}
		call := func(agent int, tool string, arguments map[string]any) (string, time.Duration) {
			t.Helper()
			arguments["match_id"] = string(m.ID)
			body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": arguments}})
			status, text, h := a.agentOnce(tokens[agent], string(body))
			if status != http.StatusOK {
				t.Fatalf("%s: %d %s", tool, status, text)
			}
			pause, outcome := toldToWait(status, text, h), "answered"
			switch {
			case strings.Contains(text, `"result":"rate_limited"`) && strings.Contains(text, `"limit":"actions"`):
				outcome = "limited_actions"
			case strings.Contains(text, `"isError":true`) && strings.Contains(text, `"imperyalismo/limit":"reads"`):
				outcome = "limited_reads"
			case strings.Contains(text, `"result":"accepted"`):
				outcome = "accepted"
			}
			if (pause > 0) != strings.HasPrefix(outcome, "limited_") {
				t.Fatalf("%s: %v, %s", tool, pause, text)
			}
			tally[clients[agent]+" "+tool+" "+outcome]++
			return text, pause
		}
		// An order is answered with the tick after it, so time passes.
		n := 0
		train := func(agent int) time.Duration {
			n++
			_, pause := call(agent, "set_production", map[string]any{"province": home, "artisans": n % 2, "masters": 0, "client_command_id": orderID(n)})
			return pause
		}
		start, next, pause := time.Now(), 0, time.Duration(0)
		given := wait.UseUp(t, "the budget of both agents for orders", func() bool {
			pause = train(next % 2)
			next++
			return pause == 0
		})
		if most := 5 + int(time.Since(start)/(3*time.Second)); given != most {
			t.Errorf("both agents together gave %d orders in %v, want %d", given, time.Since(start), most)
		}
		if train((given+1)%2) == 0 {
			t.Error("the other agent has a budget of its own")
		}
		if pause > time.Second {
			time.Sleep(pause - time.Second)
			if train(0) == 0 {
				t.Error("the agent was told to wait for too long")
			}
			pause = time.Second
		}
		time.Sleep(pause)
		if again := train(1); again > 0 {
			t.Errorf("after the time that it was told it has to wait for %v more", again)
		}
		// What is wrong with an order does not matter once the budget is used up, or an agent could fill the log for nothing.
		wait.UseUp(t, "the budget of an agent for orders", func() bool { return train(0) == 0 })
		for _, more := range []map[string]any{{"client_command_id": "no ID"}, {}, {"dry_run": true}} {
			more["province"], more["artisans"], more["masters"] = home, 0, 0
			if text, wait := call(0, "set_production", more); wait == 0 {
				t.Errorf("without a token: %s", text)
			}
		}
		// The person at the browser goes on as if there were no agents, however hard these try.
		for i := range 10 {
			_, _ = train(0), train(1)
			command := &pb.Command{Intention: &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{Province: home, Artisans: uint32(i % 2)}}} //nolint:gosec // Small.
			if got := a.says(browser, orderID(1000+i), command); got.GetCode() != pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED {
				t.Errorf("the browser's order %d: %v", i, got)
			}
		}
		if tally[clients[0]+" set_production limited_actions"] == 0 || tally[clients[1]+" set_production limited_actions"] == 0 {
			t.Errorf("the agents were never refused: %v", tally)
		}

		for i := range 20 {
			if text, wait := call(i%2, "get_grant", map[string]any{}); wait > 0 {
				t.Fatalf("read %d: %s", i, text)
			}
		}
		text, wait := call(0, "list_units", map[string]any{})
		if wait != time.Second || !strings.Contains(text, "Too many reads at once. Try again in 1 second, and not before.") {
			t.Errorf("read 21: %v, %s", wait, text)
		}
		time.Sleep(wait)
		if text, wait := call(0, "list_units", map[string]any{}); wait > 0 {
			t.Errorf("a second later: %s", text)
		}

		time.Sleep(3 * time.Second) // Until it is all saved.
		log, raw := a.loggedCalls(alice, m, "")
		got, orders := map[string]int{}, 0
		for _, c := range log.Calls {
			got[c.Client+" "+c.Tool+" "+c.Outcome] += c.Calls
			if c.Outcome == "accepted" {
				orders++
				if text := string(c.Arguments); c.Calls != 1 || !strings.Contains(text, `"province":"`+home+`"`) || !strings.Contains(text, `"artisans":`) || strings.Contains(text, "_id") {
					t.Errorf("an order is in the log as %+v with %s", c, text)
				}
			}
		}
		if !maps.Equal(got, tally) {
			t.Errorf("the player reads %v, and it was %v", got, tally)
		}
		if len(log.Budgets) != 3 || log.Budgets[1].Budget != "actions" || log.Budgets[1].Most != 5 || log.Budgets[1].Left > 5 || log.Budgets[0].Most != 20 {
			t.Errorf("the budgets are %+v", log.Budgets)
		}
		for _, token := range tokens {
			if strings.Contains(raw, token[len(token)-20:]) {
				t.Error("the log has a token")
			}
		}
		refused, _ := a.loggedCalls(alice, m, "?only=refused&agent=second")
		if len(refused.Calls) != 1 || refused.Calls[0].Calls != tally["second set_production limited_actions"] {
			t.Errorf("refused: %+v", refused.Calls)
		}
		if other, raw := a.loggedCalls(bob, m, ""); len(other.Calls) > 0 {
			t.Errorf("bob reads %s", raw)
		}
		// Each order leads to its command, and neither has more than the page shows.
		var linked int
		if err := a.app.db.QueryRow(t.Context(), `SELECT count(*) FROM agent_calls c JOIN match_commands m ON m.match_id = $1 AND m.client_command_id = c.command_id AND m.source = 'mcp'`, m.ID).Scan(&linked); err != nil || linked != orders {
			t.Errorf("%d of %d orders lead to their command, %v", linked, orders, err)
		}

		// A flood of calls is refused before the tools, with the time to wait in the header.
		const whoami = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"whoami","arguments":{}}}`
		time.Sleep(11 * time.Second)
		for i := range 20 { // This tool draws from the budget for reading too.
			if status, text, _ := a.agentOnce(tokens[i%2], whoami); status != http.StatusOK || toldToWait(status, text, nil) > 0 {
				t.Fatalf("call %d: %d %s", i, status, text)
			}
		}
		for range 20 {
			if status, text, _ := a.agentOnce(tokens[0], whoami); toldToWait(status, text, nil) != time.Second {
				t.Fatalf("a read too many about no match: %d %s", status, text)
			}
		}
		status, text, h := a.agentOnce(tokens[0], whoami)
		if status != http.StatusTooManyRequests || !strings.Contains(text, `"too_fast"`) || h.Get("Retry-After") != "1" {
			t.Errorf("call 41: %d %s, %v", status, text, h)
		}
		time.Sleep(time.Second)
		if status, text, _ := a.agentOnce(tokens[0], whoami); status != http.StatusOK {
			t.Errorf("a second later: %d %s", status, text)
		}

		// What was not saved yet is when the server stops.
		if wait := train(0); wait > 0 {
			t.Errorf("the last order has to wait for %v", wait)
		}
		if trouble := a.trouble(); trouble != "" {
			t.Errorf("the log tells of errors:\n%s", trouble)
		}
		a.stop()
		db, err := store.OpenPool(t.Context(), a.app.db.Config().ConnString())
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if err := db.QueryRow(t.Context(), "SELECT count(*) FROM agent_calls WHERE command_id = $1", orderID(n)).Scan(&linked); err != nil || linked != 1 {
			t.Errorf("the last order is in the log %d times, %v", linked, err)
		}
	})
}
