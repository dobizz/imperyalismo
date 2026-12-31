package state

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// The agent of a player reads the same view as the player, through the tools of internal/mcpserver. So the tests of what is
// hidden ask every tool as well, through the real endpoint, and compare the bytes that the agent gets.

const agentMatch = "0197b0f0-0000-7000-8000-000000000001"

// agentWorld has what each player sees now, by the name of the player.
type agentWorld struct {
	mcptest.Everyone
	handler http.Handler
	issuer  *mcptest.Issuer
	mu      sync.Mutex
	seen    map[store.UserID]sight
}

type sight struct {
	view    *pb.ViewSnapshot
	journal []vision.Entry
	// try is what the gateway makes of Match.Try and Match.Cedes for the seat. It may be nil.
	try func(payload []byte) (kernel.Result, error)
}

func (w *agentWorld) of(at mcpserver.Seat) (sight, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, ok := w.seen[at.User]
	if !ok {
		return sight{}, mcpserver.ErrNotRunning
	}
	return s, nil
}

func (w *agentWorld) View(_ context.Context, at mcpserver.Seat) (*pb.ViewSnapshot, error) {
	s, err := w.of(at)
	return s.view, err
}

func (w *agentWorld) Report(_ context.Context, at mcpserver.Seat, after uint32) (*pb.AwayReport, error) {
	s, err := w.of(at)
	if err != nil {
		return nil, err
	}
	return summary(s, after), nil
}

// Order is never called here: an order would change the match.
func (w *agentWorld) Order(context.Context, mcpserver.Acting, *pb.Command) (*pb.CommandResult, error) {
	return nil, mcpserver.ErrNotRunning
}

// Say is never called here either: the chat is no part of a match.
func (w *agentWorld) Say(context.Context, mcpserver.Acting, string, *pb.SendChat) (pb.ChatResultCode, error) {
	return 0, mcpserver.ErrNotRunning
}

// Talk is never called here, for the same reason. TestTheAgentReadsTheChatOfTheBrowser in cmd/gameserver compares what it says.
func (w *agentWorld) Talk(context.Context, mcpserver.Seat) (mcpserver.Talk, error) {
	return mcpserver.Talk{}, mcpserver.ErrNotRunning
}

func (w *agentWorld) Try(_ context.Context, at mcpserver.Acting, command *pb.Command) (*pb.CommandResult, error) {
	s, err := w.of(at.Seat)
	if err != nil {
		return nil, err
	}
	payload, err := proto.Marshal(command)
	if err != nil {
		return nil, err
	}
	result, err := s.try(payload)
	return &pb.CommandResult{Code: pb.CommandResultCode(result)}, err
}

// summary is what match.ReportSince makes of a journal.
func summary(s sight, after uint32) *pb.AwayReport {
	now := kernel.Tick(s.view.GetTick())
	return match.Summarize(s.journal, min(kernel.Tick(after), now), now)
}

var orderScopes = []string{mcpserver.ScopeEconomy, mcpserver.ScopeMilitary, mcpserver.ScopeDiplomacy}

// agentsAt is the time at which all agents call.
var agentsAt = time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)

// agents is one server for all tests here.
var agents = sync.OnceValue(func() *agentWorld {
	w := &agentWorld{Everyone: mcptest.Everyone{Match: agentMatch, Seat: 1, More: orderScopes}, issuer: mcptest.NewIssuer(), seen: map[store.UserID]sight{}}
	server, err := mcpserver.New(mcpserver.Config{
		URL: "http://localhost:8080/mcp", Issuer: w.issuer.URL, PublicURL: "http://localhost:5173", Players: w, Grants: w, Views: w, Orders: w, Chats: w,
		Budgets: mcptest.Unlimited{}, Log: mcptest.Unlimited{}, Metrics: mcptest.Unlimited{},
		Catalogue: mcptest.Catalogue(), HasAccess: w.HasAccess, Logger: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return agentsAt },
	})
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	server.Register(mux)
	w.handler = mux
	return w
})

// player returns an agent, and what shows it a view. Two matches that are compared need the same name, because a cursor is bound
// to it, and so must not use it at the same time.
func (w *agentWorld) player(name string) (mcptest.Agent, func(sight)) {
	claims := w.issuer.Claims(name, "http://localhost:8080/mcp", mcpserver.ScopeRead+" "+strings.Join(orderScopes, " "), agentsAt)
	return mcptest.Agent{Endpoint: w.handler, Token: w.issuer.Sign(claims)}, func(s sight) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.seen[store.UserID(name)] = s
	}
}

// question is a call of a tool.
type question struct {
	tool string
	with map[string]any
}

// questions has at least one for every tool that reads a match, and some that are refused. With the whole map it has a region for
// every hex.
func questions(view *pb.ViewSnapshot, wholeMap bool) []question {
	asked := []question{
		{"list_units", map[string]any{"limit": 2}},
		{"list_provinces", map[string]any{}},
		{"get_market", map[string]any{"limit": 7}},
		{"get_market", map[string]any{"good": "grain"}},
		{"get_diplomacy", map[string]any{"limit": 20}},
		{"get_events_since", map[string]any{}},
		{"get_events_since", map[string]any{"tick": max(view.GetTick(), 150) - 150}},
		{"get_map_region", map[string]any{"province": "no_such_province"}},
		{"get_map_region", map[string]any{"province": "venetia"}},
		{"get_map_region", map[string]any{"province": "north_china_plain"}},
	}
	for _, part := range []string{"economy", "technology", "recruitment", "espionage", "standing_orders", "history"} {
		asked = append(asked, question{"get_nation_overview", map[string]any{"part": part}})
	}
	for _, region := range mcptest.Regions(view) {
		asked = append(asked, question{"get_map_region", region})
	}
	const wide, high = 40, 30
	for row := 0; wholeMap && row < world.Height; row += high {
		for column := 0; column < world.Width; column += wide {
			asked = append(asked, question{"get_map_region", map[string]any{"column": column, "row": row, "width": wide, "height": high}})
		}
	}
	return asked
}

// read returns every byte that an agent gets if it asks these questions and turns all pages.
func read(t *testing.T, agent mcptest.Agent, view *pb.ViewSnapshot, asked []question) (got []delivery) {
	t.Helper()
	for _, q := range asked {
		q.with["match_id"] = agentMatch
		var all bytes.Buffer
		for {
			answer, err := agent.Call(q.tool, q.with)
			if err != nil {
				t.Fatal(err)
			}
			all.Write(answer.Raw)
			next := answer.Next()
			if next == "" {
				break
			}
			q.with["cursor"] = next
		}
		got = append(got, delivery{"mcp " + q.tool, kernel.Tick(view.GetTick()), all.Bytes()})
	}
	return got
}

// Every tool that reads a match is asked, so a new one cannot be left out of the tests of non-interference.
func TestAgentsAreAskedEverything(t *testing.T) {
	t.Parallel()
	asked := map[string]bool{}
	for _, q := range questions(&pb.ViewSnapshot{}, false) {
		asked[q.tool] = true
	}
	if got := slices.Sorted(maps.Keys(asked)); !slices.Equal(got, mcptest.Checked()) {
		t.Errorf("asked %v, want %v", got, mcptest.Checked())
	}
	clear(asked)
	for _, q := range tried(&pb.ViewSnapshot{}) {
		asked[q.tool] = true
	}
	if got := slices.Sorted(maps.Keys(asked)); !slices.Equal(got, mcptest.Ordering()) {
		t.Errorf("tried %v, want %v", got, mcptest.Ordering())
	}
}

// leaksToAgent says whether an agent can tell the two matches of a pair apart by a leak that is in the views, and whether the
// leak is in them at all.
func (p *pair) leaksToAgent(name string) (inView, toAgent bool) {
	agent, show := agents().player(fmt.Sprintf("leak-%p", p))
	views := func(batch []delivery) (all []delivery) {
		return slices.DeleteFunc(slices.Clone(batch), func(d delivery) bool { return d.what != "view" })
	}
	a, b := views(p.plain.leaked[name]), views(p.other.leaked[name])
	for i := range min(len(a), len(b)) {
		if bytes.Equal(a[i].data, b[i].data) {
			continue
		}
		var got [2][]delivery
		for side, data := range [][]byte{a[i].data, b[i].data} {
			view := &pb.ViewSnapshot{}
			if proto.Unmarshal(data, view) != nil {
				return false, false // The leak is only in how many bytes there are, and agents do not get those.
			}
			show(sight{view: view})
			got[side] = read(p.t, agent, view, questions(view, true))
		}
		if inView = true; firstDifference(got[0], got[1]) != "" {
			return true, true
		}
	}
	return inView, false
}

// minAgentLeaks is how many of the planted leaks agents must notice at least, so that the comparison does not break silently.
const minAgentLeaks = 25

// readAsAgent returns what the agent of the player gets now. In some pairs it also compares that with the view.
func (p *pair) readAsAgent(now sight) []delivery {
	p.t.Helper()
	agent, show := agents().player(fmt.Sprintf("pair-%p", p))
	show(now)
	some := p.seat%4 == 0
	if some {
		const after = 150
		seen := mcptest.Seen{Match: agentMatch, View: now.view, Report: summary(now, after), After: after}
		if err := mcptest.Check(agent, seen); err != nil {
			p.t.Error(err)
		}
	}
	return read(p.t, agent, now.view, questions(now.view, some))
}
