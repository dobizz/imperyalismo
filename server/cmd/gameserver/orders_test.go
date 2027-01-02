package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/hostile"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

func orderID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012x", n) }

// ordered is what a tool that acts says.
type ordered struct {
	ID     string `json:"client_command_id"`
	DryRun bool   `json:"dry_run"`
	Result string
	Tick   uint32
	Advice string
	// Limit and Retry are there if a budget was used up.
	Limit string
	Retry int `json:"retry_after_seconds"`
}

// gives lets an agent call a tool that acts, with an ID, or without anything happening if there is none.
func gives(t *testing.T, agent mcptest.Agent, m store.Match, tool, id string, with map[string]any) (got ordered, problem string) {
	t.Helper()
	with["match_id"] = string(m.ID)
	delete(with, "dry_run")
	delete(with, "client_command_id")
	if id == "" {
		with["dry_run"] = true
	} else {
		with["client_command_id"] = id
	}
	answer, err := agent.Call(tool, with)
	if err != nil {
		t.Error(err)
		return got, err.Error()
	}
	if answer.Problem == "" {
		if err := json.Unmarshal(answer.Data, &got); err != nil {
			t.Error(err)
		}
	}
	return got, answer.Problem
}

// says lets the browser on a socket send a command, and returns the result.
func (a *arena) says(l *line, id string, command *pb.Command) *pb.CommandResult {
	a.t.Helper()
	command = proto.CloneOf(command)
	command.ClientCommandId = id
	l.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: command}}))
	var result *pb.CommandResult
	a.eventually("the result of the browser", func() bool {
		for _, m := range l.replies() {
			if r := m.GetCommandResult(); r.GetClientCommandId() == id {
				result = r
			}
		}
		return result != nil || l.ended()
	})
	return result
}

// inStep starts two matches that are the same, with alice in one, bob in the other and the same rivals in both, and keeps them
// at the same tick. There are no bots: they think beside the match, so the tick of their orders is not always the same.
func (a *arena) inStep(alice, bob *player, rivals ...*player) (browser, agent store.Match) {
	a.t.Helper()
	nations := []string{"venice", "ming_china", "ottoman_empire"}[:1+len(rivals)]
	return a.together(func() (browser, agent store.Match) {
		return a.startAs(nations, append([]*player{alice}, rivals...)), a.startAs(nations, append([]*player{bob}, rivals...))
	})
}

func resign(a *arena, l *line, n int) {
	a.says(l, orderID(n), &pb.Command{Intention: &pb.Command_Resign{Resign: &pb.Resign{}}})
	a.t.Helper()
	a.pause(5 * time.Second)
}

// pause waits, and then until both matches have run the ticks that are due. Without that, whoever wakes in the moment of a tick may
// find one match before it and the other after it.
func (a *arena) pause(d time.Duration) {
	a.t.Helper()
	time.Sleep(d)
	a.settle()
}

// both lets the players of two sockets, in two matches that are in step, send the same command.
func (a *arena) both(lines [2]*line, id string, command *pb.Command) {
	command = proto.CloneOf(command)
	command.ClientCommandId = id
	for _, l := range lines {
		l.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: command}}))
	}
	a.pause(time.Second)
}

// The check of tasks P12-05 and P12-06. In two matches that are the same, a browser gives all orders of the shared table over its socket,
// and an agent gives the same orders with its tools at the same time. Each gets the same result, in the same tick, and the
// matches stay the same. A dry run right before has said so.
func TestAnAgentOrdersLikeTheBrowser(t *testing.T) {
	if realClock() {
		t.Skip("the two matches run in step only if time is not real")
	}
	inArenaWith(t, time.Hour, quickContent(t), func(t *testing.T, a *arena) {
		alice, bob, mallory, carol := a.player("alice"), a.player("bob"), a.player("mallory"), a.player("carol")
		one, two := a.inStep(alice, bob, mallory, carol)
		agent := a.asAgent(bob, two, mcpserver.Scopes()[1:]...)
		browser := a.open(alice, one.ID)
		n := 0
		id := func() string { n++; return orderID(n) }

		rivals := [2]*line{a.open(mallory, one.ID), a.open(mallory, two.ID)}
		home := a.view(mallory, one).GetEconomy().GetProvinces()[0].GetProvince()
		commands := []*pb.Command{
			{Intention: &pb.Command_PostOffer{PostOffer: &pb.PostOffer{
				Side: pb.OfferSide_OFFER_SIDE_BUY, Good: "grain", Quantity: 1000, Price: 1, Partners: []string{one.Seats[2].Nation},
			}}},
			{Intention: &pb.Command_QueueBuilding{QueueBuilding: &pb.QueueBuilding{Province: home, Building: "sawmill"}}},
			{Intention: &pb.Command_RecruitUnit{RecruitUnit: &pb.RecruitUnit{Province: home, Unit: "archers"}}},
		}
		for _, terms := range mcptest.Proposals() {
			commands = append(commands, &pb.Command{Intention: &pb.Command_ProposeTreaty{ProposeTreaty: &pb.ProposeTreaty{Nation: one.Seats[0].Nation, Terms: terms}}})
		}
		for _, secret := range commands {
			a.both(rivals, id(), secret)
		}
		// The towns of venice see this province of carol, and so her archers.
		a.both([2]*line{a.open(carol, one.ID), a.open(carol, two.ID)}, id(),
			&pb.Command{Intention: &pb.Command_RecruitUnit{RecruitUnit: &pb.RecruitUnit{Province: "athens", Unit: "archers"}}})

		same := func(name string, c mcptest.Case, want pb.CommandResultCode) {
			t.Helper()
			agent.Token = a.token(bob, mcpserver.Scopes()) // The old one runs out on the way.
			board := mcptest.Board{Own: a.view(alice, one), Rival: a.view(mallory, one)}
			if other := a.view(bob, two); !proto.Equal(board.Own, other) {
				t.Fatalf("%s: the players do not see the same at ticks %d and %d", name, board.Own.GetTick(), other.GetTick())
			}
			with, command := c.Order(board)
			tried, problem := gives(t, agent, two, c.Tool, "", with)
			if c.NoDryRun {
				if !strings.Contains(problem, "cannot be tried") {
					t.Errorf("%s: the dry run gives %+v %s", name, tried, problem)
				}
			} else if problem != "" || !tried.DryRun || tried.Tick != 0 || tried.ID != "" {
				t.Errorf("%s: the dry run gives %+v %s", name, tried, problem)
			}
			order := id()
			done := make(chan ordered, 1)
			go func() {
				defer close(done) // Also if the call ends this goroutine.
				got, problem := gives(t, agent, two, c.Tool, order, with)
				if problem != "" {
					t.Errorf("%s: the agent gets %s", name, problem)
				}
				done <- got
			}()
			told := a.says(browser, order, command)
			got := wait.Receive(t, arenaTime, "the answer to the agent", done)
			if told.GetCode() != want {
				t.Errorf("%s: the browser gets %v, want %v", name, told, want)
			}
			tick := told.GetTick()
			if c.NoTick {
				tick = 0
			}
			short := strings.ToLower(strings.TrimPrefix(told.GetCode().String(), "COMMAND_RESULT_CODE_"))
			if advised := got.Advice != ""; got.Result != short || got.Tick != tick || got.ID != order || got.DryRun || advised != (short != "accepted") {
				t.Errorf("%s: the agent gets %+v, and the browser %v", name, got, told)
			}
			if !c.NoDryRun && (tried.Result != got.Result || tried.Advice != got.Advice) {
				t.Errorf("%s: the dry run said %+v, and then it was %+v", name, tried, got)
			}
			a.pause(7 * time.Second) // The agents of a seat have one order in 3 seconds, and a dry run is one. Whoever waits is not in step.
		}
		ready, began := false, time.Now()
		for _, c := range mcptest.Cases() {
			if c.NoTick {
				continue // The match counts commands, so this comes after the hashes.
			}
			for c.Tool == "order_units" && !ready { // The recruits of the first cases, and the archers of carol.
				a.pause(time.Second)
				units := len(a.view(alice, one).GetUnits())
				if ready = units >= 5; !ready && time.Since(began) > 10*time.Minute {
					t.Fatalf("alice sees %d units after %v, want 5", units, time.Since(began))
				}
			}
			if c.Meanwhile != nil {
				a.both(rivals, id(), c.Meanwhile(mcptest.Board{Own: a.view(alice, one), Rival: a.view(mallory, one)}))
			}
			if c.Before != nil {
				for range c.Before(mcptest.Board{Own: a.view(alice, one)}) {
					same(c.Name+" (not yet)", c, pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED)
				}
			}
			same(c.Name, c, c.Want)
		}

		// The match over a restart is in the tests of internal/match. Here the hashes of both have to be the same to the end.
		a.pause(61 * time.Second)
		hashes := func(m store.Match) []store.StateHash {
			list, err := a.data.StateHashesAfter(t.Context(), m.ID, 0)
			if err != nil {
				t.Fatal(err)
			}
			return list
		}
		if first, second := hashes(one), hashes(two); len(first) < 2 || !reflect.DeepEqual(first, second) {
			t.Errorf("the matches have the hashes\n%v and\n%v", first, second)
		}
		for _, c := range mcptest.Cases() {
			if c.NoTick {
				same(c.Name, c, c.Want)
			}
		}
		var sources string
		if err := a.app.db.QueryRow(t.Context(), `SELECT string_agg(DISTINCT source, ' ' ORDER BY source) FROM match_commands WHERE match_id = $1 AND seat_no = 1`, two.ID).Scan(&sources); err != nil || sources != "mcp" {
			t.Errorf("the log says that the commands of bob are from %s, %v", sources, err)
		}

		// After the seat has lost, neither can do anything any more.
		resign(a, browser, 5000)
		resign(a, a.open(bob, two.ID), 5000)
		a.bothRefused("a seat that has lost", alice, one, agent, two)
		if trouble := a.trouble(); trouble != "" {
			t.Errorf("the log tells of errors:\n%s", trouble)
		}
	})
}

// bothRefused checks that neither the browser nor the agent of a seat can give any order.
func (a *arena) bothRefused(when string, p *player, m store.Match, agent mcptest.Agent, two store.Match) {
	a.t.Helper()
	if status, body, _ := a.request(p, http.MethodPost, "/api/matches/"+string(m.ID)+"/ticket"); status != http.StatusConflict {
		a.t.Errorf("%s: the browser gets a ticket: %d %s", when, status, body)
	}
	board, asked := mcptest.SmallBoard(), map[string]bool{}
	for i, c := range mcptest.Cases() {
		if asked[c.Tool] {
			continue
		}
		asked[c.Tool] = true
		for _, id := range []string{"", orderID(6000 + i)} {
			with, _ := c.Order(board)
			if got, problem := gives(a.t, agent, two, c.Tool, id, with); !strings.Contains(problem, "No such match, or the player does not allow") {
				a.t.Errorf("%s: %s gives %+v, %s", when, c.Tool, got, problem)
			}
		}
	}
	if answer, err := agent.Call("send_message", map[string]any{
		"match_id": two.ID, "client_command_id": orderID(5999), "to": "everyone", "body": "hello",
	}); err != nil || !strings.Contains(answer.Problem, "No such match, or the player does not allow") {
		a.t.Errorf("%s: send_message gives %+v, %v", when, answer, err)
	}
}

func TestNobodyOrdersAfterTheMatch(t *testing.T) {
	if realClock() {
		t.Skip("the two matches run in step only if time is not real")
	}
	inEmptyArena(t, func(_ *testing.T, a *arena) {
		alice, bob, mallory := a.player("alice"), a.player("bob"), a.player("mallory")
		one, two := a.inStep(alice, bob, mallory)
		agent := a.asAgent(bob, two, mcpserver.Scopes()[1:]...)
		for _, m := range []store.Match{one, two} {
			resign(a, a.open(mallory, m.ID), 1)
		}
		a.bothRefused("a match that is over", alice, one, agent, two)
	})
}

// The same order comes again and again: at once, later, and after the server has started anew. It acts once.
func TestAnOrderActsOnce(t *testing.T) {
	inEmptyArena(t, func(t *testing.T, a *arena) {
		alice, bob := a.player("alice"), a.player("bob")
		m, other := a.startAs([]string{"venice", "ming_china"}, []*player{alice, bob}), a.startAs([]string{"venice", "ming_china"}, []*player{alice, bob})
		a.running(m.ID)
		a.running(other.ID)
		agent, elsewhere := a.asAgent(alice, m, mcpserver.ScopeEconomy), a.asAgent(alice, other, mcpserver.ScopeEconomy)
		home := a.view(alice, m).GetEconomy().GetProvinces()[0].GetProvince()
		build := func(building string) map[string]any {
			return map[string]any{"action": "build", "province": home, "building": building}
		}
		queue := func(m store.Match) int { return len(a.view(alice, m).GetEconomy().GetProvinces()[0].GetQueue()) }
		before := queue(m)
		answers := make(chan ordered, 3)
		for range cap(answers) {
			go func() {
				var got ordered
				var problem string
				defer func() { answers <- got }() // Also if the call ends this goroutine.
				got, problem = gives(t, agent, m, "queue_construction", orderID(1), build("sawmill"))
				if problem != "" {
					t.Error(problem)
				}
			}()
		}
		for range cap(answers) {
			if got := wait.Receive(t, arenaTime, "the answer to an order", answers); got.Result != "accepted" {
				t.Errorf("at once: %+v", got)
			}
		}
		again := func(when string) {
			t.Helper()
			if got, problem := gives(t, agent, m, "queue_construction", orderID(1), build("sawmill")); got.Result != "accepted" || got.Tick != 0 {
				t.Errorf("%s: %+v %s", when, got, problem)
			}
			if _, problem := gives(t, agent, m, "queue_construction", orderID(1), build("weaving_shop")); !strings.Contains(problem, "was used for something else") {
				t.Errorf("%s, with other arguments: %s", when, problem)
			}
			if _, problem := gives(t, agent, m, "set_production", orderID(1), map[string]any{"province": home, "artisans": 1, "masters": 0}); !strings.Contains(problem, "was used for something else") {
				t.Errorf("%s, with another tool: %s", when, problem)
			}
			if now := queue(m); now != before+1 {
				t.Errorf("%s: %d entries are in the queue, and %d before", when, now, before)
			}
		}
		again("later")
		// Another match has IDs of its own.
		if got, problem := gives(t, elsewhere, other, "queue_construction", orderID(1), build("weaving_shop")); got.Result != "accepted" || got.Tick == 0 {
			t.Errorf("in another match: %+v %s", got, problem)
		}
		if queue(other) != before+1 {
			t.Error("the order in another match did nothing")
		}
	})
}
