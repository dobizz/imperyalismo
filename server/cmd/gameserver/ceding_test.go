package main

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/hostile"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// asked is a request of an agent as the page of the player gets it.
type asked struct {
	ID    string
	Shown struct{ Kind, Nation string }
}

// requests returns what the agents of a player wait for, and the result of the request before.
func (a *arena) requests(p *player, method, path string) (list []asked, result string) {
	a.t.Helper()
	status, body, _ := a.request(p, method, path)
	var page struct {
		Result  string
		Matches []struct{ Requests []asked }
	}
	if err := json.Unmarshal([]byte(body), &page); err != nil || status != http.StatusOK {
		a.t.Fatalf("%s %s: %d %s", method, path, status, body)
	}
	for _, m := range page.Matches {
		list = append(list, m.Requests...)
	}
	return list, page.Result
}

// sameHistory checks that two matches in step have the same hashes at every checkpoint so far, and that no command that is only in
// one of them is behind that.
func (a *arena) sameHistory(when string, one, two store.Match) {
	a.t.Helper()
	time.Sleep(61 * time.Second)
	a.settle()
	var lists [2][]store.StateHash
	for i, m := range []store.Match{one, two} {
		var err error
		if lists[i], err = a.data.StateHashesAfter(a.t.Context(), m.ID, 0); err != nil {
			a.t.Fatal(err)
		}
	}
	if len(lists[0]) < 1 || !reflect.DeepEqual(lists[0], lists[1]) {
		a.t.Errorf("%s: the matches have the hashes\n%v and\n%v", when, lists[0], lists[1])
	}
}

// The check of task P12-06: what gives land away does nothing until the player confirms it with the session of a browser. The
// agent has all scopes, tries every such command again and again, and also tries to confirm. The match stays the same as one in
// which there is no agent at all, and nobody else sees a difference. Once the player confirms, it is what the browser would do.
func TestAnAgentCannotCede(t *testing.T) {
	if realClock() {
		t.Skip("the two matches run in step only if time is not real")
	}
	inEmptyArena(t, func(t *testing.T, a *arena) {
		alice, bob, mallory, carol := a.player("alice"), a.player("bob"), a.player("mallory"), a.player("carol")
		one, two := a.inStep(alice, bob, mallory, carol)
		agent := a.asAgent(bob, two, mcpserver.Scopes()[1:]...)
		agent.Token = a.token(bob, mcpserver.Scopes())
		rivals := [2]*line{a.open(mallory, one.ID), a.open(mallory, two.ID)}
		others := [2]*line{a.open(carol, one.ID), a.open(carol, two.ID)}
		vassal := func(side pb.TreatySide) []*pb.TreatyTerm {
			return []*pb.TreatyTerm{{Term: &pb.TreatyTerm_Vassalage{Vassalage: &pb.TreatyVassalage{Vassal: side, TributePercent: 10}}}}
		}
		a.both(rivals, orderID(1), &pb.Command{Intention: &pb.Command_ProposeTreaty{ProposeTreaty: &pb.ProposeTreaty{
			Nation: "venice", Terms: vassal(pb.TreatySide_TREATY_SIDE_OTHER),
		}}})
		a.asAgent(alice, one) // The label is there in both matches. This agent never comes.

		giving := []any{map[string]any{"vassalage": map[string]any{"vassal": "sender", "tribute_percent": 10}}}
		commands := []struct {
			tool string
			with map[string]any
		}{
			{"respond_treaty", map[string]any{"action": "accept", "nation": "ming_china", "number": 1}},
			{"propose_treaty", map[string]any{"action": "propose", "nation": "ming_china", "terms": giving}},
			{"propose_treaty", map[string]any{"action": "counter", "nation": "ming_china", "number": 1, "terms": giving}},
			{"propose_treaty", map[string]any{"action": "propose", "nation": "ottoman_empire", "terms": giving}},
		}
		for range 3 {
			for i, c := range commands {
				if got, problem := gives(t, agent, two, c.tool, "", c.with); got.Result != "awaits_player" {
					t.Errorf("trying %d: %+v %s", i, got, problem)
				}
				time.Sleep(time.Second)
				got, problem := gives(t, agent, two, c.tool, orderID(100+i), c.with)
				if i == len(commands)-1 {
					if got.Result != "rate_limited" || got.Limit != "requests" || got.Retry < 86000 || got.Retry > 86400 || problem != "" {
						t.Errorf("one too many: %+v %s", got, problem)
					}
				} else if got.Result != "awaits_player" || got.Tick != 0 {
					t.Errorf("%d: %+v %s", i, got, problem)
				}
				time.Sleep(time.Second)
			}
		}
		list, _ := a.requests(bob, http.MethodGet, "/api/agents")
		if len(list) != 3 || list[0].Shown.Kind != "accept" || list[1].Shown.Kind != "propose" || list[2].Shown.Kind != "counter" || list[0].Shown.Nation != "ming_china" {
			t.Fatalf("the player is asked %+v", list)
		}

		// The agent is not told the ID of the request. It would not help: what it has opens no route of the website, with or without a
		// cookie, and /mcp has no tool for it.
		answer, err := agent.Call("respond_treaty", map[string]any{
			"match_id": two.ID, "client_command_id": orderID(100), "action": "accept", "nation": "ming_china", "number": 1,
		})
		if err != nil || strings.Contains(string(answer.Raw), list[0].ID) {
			t.Errorf("the agent is told the request: %s, %v", answer.Raw, err)
		}
		for _, cookie := range []string{"", agent.Token} {
			for _, what := range []string{"confirm", "decline"} {
				r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+a.public.String()+"/api/agents/requests/"+list[0].ID+"/"+what, nil)
				if err != nil {
					t.Fatal(err)
				}
				r.Header = http.Header{"Authorization": {"Bearer " + agent.Token}, "Origin": {testOrigin}}
				if cookie != "" {
					r.AddCookie(&http.Cookie{Name: "session", Value: cookie}) //nolint:gosec // A request cookie has no flags.
				}
				res, err := a.client.Do(r)
				if err != nil {
					t.Fatal(err)
				}
				if _ = res.Body.Close(); res.StatusCode != http.StatusUnauthorized {
					t.Errorf("%s with the token of the agent: %d", what, res.StatusCode)
				}
			}
		}
		if names, _, err := agent.Tools(); err != nil || strings.Contains(strings.Join(names, " "), "confirm") {
			t.Errorf("the tools are %v, %v", names, err)
		}
		if status, _, _ := a.request(mallory, http.MethodPost, "/api/agents/requests/"+list[0].ID+"/confirm"); status != http.StatusNotFound {
			t.Errorf("another player confirms: %d", status)
		}

		// One is declined, one runs out, and one still waits.
		if left, _ := a.requests(bob, http.MethodPost, "/api/agents/requests/"+list[1].ID+"/decline"); len(left) != 2 {
			t.Errorf("after one was declined: %+v", left)
		}
		if _, err := a.app.db.Exec(t.Context(), "UPDATE agent_requests SET expires_at = now() WHERE id = $1", list[2].ID); err != nil {
			t.Fatal(err)
		}
		for i, want := range []string{"awaits_player", "declined_by_player", "expired"} {
			if got, problem := gives(t, agent, two, commands[i].tool, orderID(100+i), commands[i].with); got.Result != want {
				t.Errorf("%d: %+v %s, want %s", i, got, problem, want)
			}
		}
		for _, id := range []string{list[1].ID, list[2].ID} {
			if status, _, _ := a.request(bob, http.MethodPost, "/api/agents/requests/"+id+"/confirm"); status != http.StatusConflict {
				t.Errorf("confirming what is answered or too late: %d", status)
			}
		}
		same := func(when string) {
			t.Helper()
			a.sameHistory(when, one, two)
			if first, second := a.view(alice, one), a.view(bob, two); !proto.Equal(first, second) {
				t.Errorf("%s: the players see %v and %v", when, first.GetVassalages(), second.GetVassalages())
			}
			for _, lines := range [][2]*line{rivals, others} {
				if difference := differs(lines[0], lines[1]); difference != "" || lines[0].ended() {
					t.Errorf("%s: another player can tell the matches apart: %s", when, difference)
				}
			}
			var commands int
			if err := a.app.db.QueryRow(t.Context(), "SELECT count(*) FROM match_commands WHERE match_id = $1 AND source = 'mcp'", two.ID).Scan(&commands); err != nil || commands != 0 {
				t.Errorf("%s: the match has %d commands of the agent, %v", when, commands, err)
			}
		}
		same("nobody has confirmed")

		// The player confirms, and the other player does the same without an agent, with the same ID.
		confirmed := make(chan string, 1)
		go func() {
			defer close(confirmed) // Also if the request ends this goroutine.
			_, result := a.requests(bob, http.MethodPost, "/api/agents/requests/"+list[0].ID+"/confirm")
			confirmed <- result
		}()
		told := a.says(a.open(alice, one.ID), list[0].ID, &pb.Command{Intention: &pb.Command_AcceptTreaty{AcceptTreaty: &pb.AcceptTreaty{Nation: "ming_china", Number: 1}}})
		if result := wait.Receive(t, arenaTime, "the answer to the page", confirmed); result != "accepted" || told.GetCode() != pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED {
			t.Errorf("the page says %s, and the browser gets %v", result, told)
		}
		same("the player has confirmed")
		if v := a.view(bob, two).GetVassalages().GetVassals(); len(v) != 1 || v[0].GetNation() != "venice" {
			t.Errorf("the vassals are %v", v)
		}
		agent.Token = a.token(bob, mcpserver.Scopes())
		if got, problem := gives(t, agent, two, commands[0].tool, orderID(100), commands[0].with); got.Result != "accepted" || got.Tick != told.GetTick() {
			t.Errorf("the agent asks again: %+v %s", got, problem)
		}
		if left, _ := a.requests(bob, http.MethodGet, "/api/agents"); len(left) != 0 {
			t.Errorf("there still wait %+v", left)
		}
		if trouble := a.trouble(); trouble != "" {
			t.Errorf("the log tells of errors:\n%s", trouble)
		}
	})
}

// What an agent writes goes the way of what the browser writes. Whoever reads it cannot tell which it was.
func TestAnAgentWritesLikeTheBrowser(t *testing.T) {
	if realClock() {
		t.Skip("the two matches run in step only if time is not real")
	}
	inEmptyArena(t, func(t *testing.T, a *arena) {
		alice, bob, mallory := a.player("alice"), a.player("bob"), a.player("mallory")
		one, two := a.inStep(alice, bob, mallory)
		agent := a.asAgent(bob, two, mcpserver.ScopeChat)
		browser, lines := a.open(alice, one.ID), [2]*line{a.open(mallory, one.ID), a.open(mallory, two.ID)}
		for i, to := range []string{"", "ming_china"} {
			browser.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_SendChat{SendChat: &pb.SendChat{Recipient: to, Body: "We come in peace"}}}))
			if to == "" {
				to = "everyone"
			}
			for range 3 { // The same ID, so that it is one message.
				answer, err := agent.Call("send_message", map[string]any{"match_id": two.ID, "client_command_id": orderID(i), "to": to, "body": "We come in peace"})
				if err != nil || !strings.Contains(string(answer.Data), `"result":"done"`) {
					t.Errorf("to %s: %s, %v", to, answer.Raw, err)
				}
				time.Sleep(10 * time.Second) // The seat may not write without end.
			}
		}
		a.settle()
		heard := 0
		for _, m := range lines[1].replies() {
			if strings.Contains(m.String(), "We come in peace") {
				heard++
			}
		}
		if difference := differs(lines[0], lines[1]); difference != "" || heard != 2 {
			t.Errorf("mallory hears %d messages, and can tell the matches apart: %s", heard, difference)
		}
	})
}
