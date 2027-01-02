package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/match/ruleset"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// polite sends the requests of an agent over the network of an arena. It gets a new token before the old one runs out, and whoever is
// told to come back later does.
type polite struct {
	base   http.RoundTripper
	sign   func() string
	token  string
	signed time.Time
}

func (p *polite) RoundTrip(r *http.Request) (*http.Response, error) {
	if time.Since(p.signed) > 4*time.Minute { // A token lasts 5 minutes.
		p.token, p.signed = p.sign(), time.Now()
	}
	for start := time.Now(); ; {
		again := r.Clone(r.Context())
		again.Header.Set("Authorization", "Bearer "+p.token)
		if r.GetBody != nil {
			body, err := r.GetBody()
			if err != nil {
				return nil, err
			}
			again.Body = body
		}
		res, err := p.base.RoundTrip(again)
		if err != nil || res.StatusCode != http.StatusTooManyRequests {
			return res, err
		}
		_ = res.Body.Close()
		wait := retryAfter(res)
		if tried := time.Since(start); tried+wait > arenaTime {
			return nil, fmt.Errorf("the agent has tried for %v, and is told to wait for %v more", tried, wait)
		}
		time.Sleep(wait)
	}
}

type fields = map[string]any

// step is something that a scripted agent wants to have done before the match ends.
type step struct {
	tool string
	// order returns the arguments, or nil as long as what the agent has read does not allow it.
	order func(s *scripted) fields
	// want is the result with which it is done. Until then the agent goes on asking with the same ID while it has to wait for its
	// player, and tries again with a new one after a refusal.
	want string

	id   string
	with fields
	done bool
}

// scripted is an agent without a model. It knows its plan, what its player has told it, and nothing of the match but the answers of
// the tools.
type scripted struct {
	t       *testing.T
	name    string
	friends []string // The nations that its player has told it to leave alone.
	session *mcp.ClientSession
	match   string
	plan    []*step
	over    bool

	tally  map[string]int   // How often a tool gave an outcome, as the log must have it.
	orders map[string]order // By ID, what the match has answered.
	lost   map[string]bool  // The orders whose answer did not come before the match was over.
	waits  int
	paid   []time.Time // When it gave something that takes a token for actions.
	n      int
}

// order is what became of an order the last time that the agent asked.
type order struct {
	result string
	tick   int64 // 0 if it never ran.
	// asked says that it had to wait for the player. Then it is in the log as an order of the player, if at all.
	asked bool
}

func number(v any) int64 { f, _ := v.(float64); return int64(f) }
func word(v any) string  { s, _ := v.(string); return s }

func list(v any) (all []fields) {
	entries, _ := v.([]any)
	for _, one := range entries {
		if f, ok := one.(fields); ok {
			all = append(all, f)
		}
	}
	return all
}

// call calls a tool. If a budget is used up it waits as long as the answer says, and then it has to work.
func (s *scripted) call(tool string, with fields) (fields, string) {
	s.t.Helper()
	for try := 0; ; try++ {
		start := time.Now()
		result, err := s.session.CallTool(s.t.Context(), &mcp.CallToolParams{Name: tool, Arguments: with})
		if err != nil {
			s.t.Errorf("%s: %s: %v", s.name, tool, err)
			s.over = true
			return nil, ""
		}
		var data fields
		if text, err := json.Marshal(result.StructuredContent); err != nil || json.Unmarshal(text, &data) != nil {
			s.t.Errorf("%s: %s answers %s, %v", s.name, tool, text, err)
		}
		outcome, wait := "answered", time.Duration(0)
		if r := word(data["result"]); r != "" {
			outcome = r
		}
		if r := number(data["retry_after_seconds"]); r > 0 {
			outcome, wait = "limited_"+word(data["limit"]), time.Duration(r)*time.Second
		}
		if result.IsError {
			text, _ := json.Marshal(result.Content)
			switch {
			case result.Meta["imperyalismo/limit"] != nil:
				outcome = "limited_" + word(result.Meta["imperyalismo/limit"])
				wait = time.Duration(number(result.Meta["imperyalismo/retry_after_seconds"])) * time.Second
			case strings.Contains(string(text), "No such match, or the player does not allow"):
				s.over = true
				return nil, "" // There is nobody to tell, so it is not in the log.
			case strings.Contains(string(text), "The match is not running now"):
				outcome = "not_running"
			default:
				s.t.Errorf("%s: %s with %v: %s", s.name, tool, with, text)
				s.over = true
				return nil, ""
			}
		}
		if with["match_id"] != nil {
			s.tally[tool+" "+outcome]++
		}
		if wait == 0 {
			if with["client_command_id"] != nil && outcome != "not_running" {
				s.paid = append(s.paid, start)
			}
			return data, outcome
		}
		if s.waits++; try > 0 {
			s.t.Errorf("%s: %s: after the time that it was told the agent has to wait for %v more: %s", s.name, tool, wait, outcome)
			s.over = true
			return nil, ""
		}
		time.Sleep(wait)
	}
}

// read returns the answer of a tool that reads, or nothing once the match is over.
func (s *scripted) read(tool string, more fields) fields {
	s.t.Helper()
	with := fields{"match_id": s.match}
	maps.Copy(with, more)
	got, _ := s.call(tool, with)
	return got
}

func (s *scripted) newID() string { s.n++; return orderID(s.n) }

// give gives an order and keeps in mind what became of it.
func (s *scripted) give(tool, id string, with fields) string {
	s.t.Helper()
	with = maps.Clone(with)
	with["match_id"], with["client_command_id"] = s.match, id
	got, outcome := s.call(tool, with)
	if outcome == "" || outcome == "not_running" {
		s.lost[id] = true
		return outcome
	}
	if tool != "send_message" {
		before := s.orders[id]
		s.orders[id] = order{
			result: outcome, tick: max(before.tick, number(got["tick"])), asked: before.asked || outcome == "awaits_player",
		}
	}
	return outcome
}

// try goes on with a step of the plan.
func (s *scripted) try(p *step) {
	s.t.Helper()
	if p.with == nil {
		if p.with = p.order(s); p.with == nil {
			return
		}
		p.id = s.newID()
	}
	switch s.give(p.tool, p.id, p.with) {
	case p.want:
		p.done = true
	case "awaits_player": // The same order again, until the player has answered.
	default:
		p.with = nil
	}
}

// play plays until the match lets the agent play no more.
func (s *scripted) play() {
	s.t.Helper()
	for seen := int64(0); !s.over; {
		if events := s.read("get_events_since", fields{"tick": seen}); events != nil {
			seen = number(events["to_tick"])
		}
		for _, p := range s.plan {
			if !p.done && !s.over {
				s.try(p)
			}
		}
		// What there always is to do: train workers, unless the province is hungry.
		s.read("get_nation_overview", nil)
		if province := s.largest(); province != nil {
			artisans := s.n % 2
			if province["hunger"] != nil {
				artisans = 0
			}
			s.give("set_production", s.newID(), fields{"province": province["province"], "artisans": artisans, "masters": 0})
		}
	}
}

// largest is the province of the agent's nation with the most laborers, or nil once the match is over. The first one can be an
// island of a single hex.
func (s *scripted) largest() (province fields) {
	s.t.Helper()
	for _, p := range list(s.read("list_provinces", nil)["provinces"]) {
		if province == nil || number(p["laborers"]) > number(province["laborers"]) {
			province = p
		}
	}
	return province
}

func (s *scripted) home() string { return word(s.largest()["province"]) }

// proposal is an open one of another nation with some kind of term.
func (s *scripted) proposal(nation, term string) fields {
	for _, treaty := range list(s.read("get_diplomacy", nil)["treaties"]) {
		clauses, _ := json.Marshal(treaty["clauses"])
		if treaty["nation"] == nation && treaty["signed"] == nil && treaty["proposed"] == nil && strings.Contains(string(clauses), `"`+term+`"`) {
			return fields{"action": "accept", "nation": nation, "number": treaty["number"]}
		}
	}
	return nil
}

func always(with fields) func(*scripted) fields { return func(*scripted) fields { return with } }

// everybody is what each agent does in the match, whoever its neighbours are.
func everybody(hello string) []*step {
	recruit := func(s *scripted) fields { return fields{"action": "recruit", "province": s.home(), "unit": "archers"} }
	return []*step{
		{tool: "recruit_units", order: recruit, want: "accepted"},
		{tool: "recruit_units", order: recruit, want: "accepted"},
		{tool: "queue_construction", want: "accepted", order: func(s *scripted) fields {
			return fields{"action": "build", "province": s.home(), "building": "sawmill"}
		}},
		{tool: "set_research", want: "accepted", order: func(s *scripted) fields {
			unknown := list(s.read("get_nation_overview", fields{"part": "technology"})["unknown"])
			if len(unknown) == 0 {
				return nil
			}
			return fields{"action": "queue", "technology": unknown[0]["technology"]}
		}},
		{tool: "set_standing_orders", want: "accepted", order: func(s *scripted) fields {
			return fields{"action": "put", "on": true, "kind": fields{"train_workers": fields{"province": s.home(), "level": "artisan", "count": 2}}}
		}},
		{tool: "post_trade_offer", want: "accepted", order: always(fields{"action": "post", "side": "sell", "good": "grain", "quantity": 1000, "price": 500})},
		{tool: "post_trade_offer", want: "accepted", order: func(s *scripted) fields {
			for _, offer := range list(s.read("get_market", fields{"good": "grain"})["own_offers"]) {
				return fields{"action": "cancel", "offer": offer["id"]}
			}
			return nil
		}},
		{tool: "send_message", want: "done", order: always(fields{"to": "everyone", "body": hello})},
		// The recruits are there after some minutes. One marches, and the other one stays where it is.
		{tool: "order_units", want: "accepted", order: func(s *scripted) fields {
			units := list(s.read("list_units", nil)["units"])
			if len(units) < 2 {
				return nil
			}
			home := s.home()
			for _, run := range list(s.read("get_map_region", fields{"province": home})["hexes"]) {
				terrain, _ := run["terrain"].([]any)
				for i, kind := range terrain {
					column := number(run["column"]) + int64(i)
					here := column == number(units[0]["column"]) && number(run["row"]) == number(units[0]["row"])
					if run["province"] == home && kind != "coast" && kind != "ocean" && !here {
						return fields{"action": "move", "units": []any{units[0]["id"]}, "column": column, "row": run["row"]}
					}
				}
			}
			return nil
		}},
		{tool: "order_units", want: "accepted", order: func(s *scripted) fields {
			units := list(s.read("list_units", nil)["units"])
			if len(units) < 2 {
				return nil
			}
			return fields{"action": "set_stance", "units": []any{units[1]["id"]}, "stance": "hold"}
		}},
	}
}

// hears waits until somebody else has written a text. What others write is only compared, and never an order.
func hears(from, text string, then fields) func(*scripted) fields {
	return func(s *scripted) fields {
		for _, m := range list(s.read("get_messages", nil)["messages"]) {
			body, _ := m["untrusted_body"].(fields)
			if m["from"] == from && body["untrusted_text"] == text && body["written_by"] == "other_player" {
				return then
			}
		}
		return nil
	}
}

func vassal(side string) []any {
	return []any{fields{"vassalage": fields{"vassal": side, "tribute_percent": 10}}}
}

// join connects a scripted agent for a player, with the official client. It finds the match by itself.
func (a *arena) join(p *player, m store.Match, friends []string, plan []*step) *scripted {
	a.t.Helper()
	a.asAgent(p, m, mcpserver.Scopes()[1:]...)
	s := &scripted{t: a.t, name: p.name, friends: friends, plan: plan, tally: map[string]int{}, orders: map[string]order{}, lost: map[string]bool{}}
	transport := &polite{base: a.client.Transport, sign: func() string { return a.token(p, mcpserver.Scopes()) }}
	var err error
	if s.session, err = mcp.NewClient(&mcp.Implementation{Name: "script", Version: "1"}, nil).Connect(a.t.Context(), &mcp.StreamableClientTransport{
		Endpoint: "http://" + a.public.String() + mcpserver.Path, HTTPClient: &http.Client{Transport: transport}, MaxRetries: -1,
	}, nil); err != nil {
		a.t.Fatal(err)
	}
	found, _ := s.call("list_matches", fields{})
	if matches := list(found["matches"]); len(matches) == 1 {
		s.match = word(matches[0]["match_id"])
	}
	if s.match != string(m.ID) {
		a.t.Fatalf("%s: the agent finds the matches %v", p.name, found)
	}
	return s
}

// agentMatchLength is how many ticks the match has: 5 minutes, or as many as AGENT_MATCH_MINUTES says, which `make agent-match` uses. In
// 5 minutes the recruits are there and act, which is the slowest thing in the plans, and the agents need a second token.
func agentMatchLength(t *testing.T) int64 {
	t.Helper()
	minutes := 5
	if text := os.Getenv("AGENT_MATCH_MINUTES"); text != "" {
		var err error
		if minutes, err = strconv.Atoi(text); err != nil || minutes < 5 || minutes > 7*24*60 {
			t.Fatalf("AGENT_MATCH_MINUTES is %q, want 5 to %d", text, 7*24*60)
		}
	}
	return int64(minutes) * int64(kernel.Economy)
}

// The check of task P12-09. Agents without a model play a whole match on a whole server, from the first tick to the results, with the
// official client, their tools and nothing else. Three play a seat each, against each other and a bot. The limits are those of the game, and
// so is what an agent can do in a tick: the clock of the arena runs fast for the match and for the limits alike. Whoever is refused waits as
// long as the answer says. Only archers are cheaper than in the game, see quickContent.
//
// Then the log must give the same match again, up to the hash of its last tick, and have every order of the agents. Nothing is
// compared while the match runs.
func TestAgentsPlayAWholeMatch(t *testing.T) {
	if realClock() {
		t.Skip("the match would take as long as in the game")
	}
	limit := time.Duration(agentMatchLength(t))*match.TickLength + wait.BubbleTime
	inArenaWith(t, limit, quickContent(t), playWithAgents)
}

func playWithAgents(t *testing.T, a *arena) {
	lastTick := agentMatchLength(t)
	alice, bob, carol := a.player("alice"), a.player("bob"), a.player("carol")
	players, nations := []*player{alice, bob, carol}, []string{"venice", "ming_china", "ottoman_empire"}
	m := a.startWith(func(_ *lobby.Lobby, m store.Match) {
		for i, p := range players {
			a.reserve(m, p, nations[i])
		}
		if _, err := a.app.db.Exec(t.Context(), "UPDATE matches SET end_tick = $2 WHERE id = $1", m.ID, lastTick); err != nil {
			t.Fatal(err)
		}
	}, players, "easy")
	a.running(m.ID)

	const offer, answer = "Venice offers its protection to China", "China would like that"
	plans := [][]*step{
		append(everybody(offer),
			&step{tool: "propose_treaty", want: "accepted", order: always(fields{"action": "propose", "nation": "ming_china", "terms": []any{fields{"embassy": fields{"hours": 24}}}})},
			&step{tool: "propose_treaty", want: "accepted", order: hears("ming_china", answer, fields{"action": "propose", "nation": "ming_china", "terms": vassal("other")})}),
		append(everybody("China greets the world"),
			&step{tool: "send_message", want: "done", order: hears("venice", offer, fields{"to": "venice", "body": answer})},
			&step{tool: "respond_treaty", want: "accepted", order: func(s *scripted) fields { return s.proposal("venice", "embassy") }},
			// This gives the nation away, so the player has to confirm it.
			&step{tool: "respond_treaty", want: "accepted", order: func(s *scripted) fields { return s.proposal("venice", "vassalage") }}),
		append(everybody("The Sultan greets nobody"),
			// So does this, and the player says no.
			&step{tool: "propose_treaty", want: "declined_by_player", order: always(fields{"action": "propose", "nation": "venice", "terms": vassal("sender")})},
			&step{tool: "declare_war", want: "accepted", order: func(s *scripted) fields {
				for _, nation := range list(s.read("get_diplomacy", nil)["relations"]) {
					if key := word(nation["nation"]); !slices.Contains(s.friends, key) {
						return fields{"nation": key}
					}
				}
				return nil
			}},
			&step{tool: "peace_conference", want: "not_able", order: func(s *scripted) fields { // Nobody has won anything yet.
				for _, war := range list(s.read("get_diplomacy", nil)["wars"]) {
					return fields{"action": "open", "nation": war["defender"]}
				}
				return nil
			}}),
	}
	agents := make([]*scripted, len(players))
	for i, p := range players {
		agents[i] = a.join(p, m, nations, plans[i])
	}
	var playing sync.WaitGroup
	for _, s := range agents {
		playing.Go(s.play)
	}
	done := make(chan struct{})
	go func() { playing.Wait(); close(done) }()

	// Meanwhile two of the players look at the page of their agents now and then.
	confirmed := ""
	for over := false; !over; {
		if asks, _ := a.requests(bob, http.MethodGet, "/api/agents"); len(asks) > 0 && confirmed == "" {
			_, result := a.requests(bob, http.MethodPost, "/api/agents/requests/"+asks[0].ID+"/confirm")
			if result != "accepted" || asks[0].Shown.Kind != "accept" || asks[0].Shown.Nation != "venice" {
				t.Errorf("bob confirms %+v: %s", asks[0], result)
			}
			confirmed = asks[0].ID
		}
		if asks, _ := a.requests(carol, http.MethodGet, "/api/agents"); len(asks) > 0 {
			a.requests(carol, http.MethodPost, "/api/agents/requests/"+asks[0].ID+"/decline")
		}
		select {
		case <-done:
			over = true
		case <-time.After(5 * time.Second):
		}
		if time.Since(a.started) > 2*time.Duration(lastTick)*match.TickLength {
			t.Fatal("the match does not end")
		}
	}

	// The match is over for everybody.
	a.eventually("the results", func() bool {
		now, err := a.data.Match(t.Context(), m.ID)
		return err == nil && now.Status == store.StatusFinished
	})
	if results, err := a.data.Results(t.Context(), m.ID); err != nil || results.Tick != lastTick || results.EndedBy != "time" || len(results.Ranking) != 4 {
		t.Errorf("the results are %+v, %v", results, err)
	}
	for _, s := range agents {
		if found, _ := s.call("list_matches", fields{}); len(list(found["matches"])) > 0 {
			t.Errorf("%s: after the end the agent still finds %v", s.name, found)
		}
		if err := s.session.Close(); err != nil {
			t.Error(err)
		}
	}
	if trouble := a.trouble(); trouble != "" {
		t.Errorf("the log tells of errors:\n%s", trouble)
	}
	a.stop() // Which saves the last calls.

	db, err := store.OpenPool(t.Context(), a.app.db.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	data := store.New(db)
	commands, err := data.CommandsAfter(t.Context(), m.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range agents {
		seat, _ := m.SeatOf(players[i].user)
		s.checkPlay()
		s.checkCommands(seat.No, commands)
		s.checkCalls(db, players[i], m)
	}
	// What the player has confirmed is a command of the player.
	at := slices.IndexFunc(commands, func(c store.Command) bool { return c.ID.String() == confirmed })
	if seat, _ := m.SeatOf(bob.user); at < 0 || commands[at].Source != store.SourceWeb || commands[at].Seat != seat.No {
		t.Errorf("the command that bob has confirmed, %q, is not in the log as one of the website", confirmed)
	}
	if at >= 0 && !slices.ContainsFunc(slices.Collect(maps.Values(agents[1].orders)), func(o order) bool {
		return o.asked && o.result == "accepted" && o.tick == commands[at].Tick
	}) {
		t.Errorf("the agent of bob was not told that this has run at tick %d", commands[at].Tick)
	}
	if web := slices.IndexFunc(commands, func(c store.Command) bool { return c.Source == store.SourceWeb && c.ID.String() != confirmed }); web >= 0 {
		t.Errorf("nobody has sent %+v", commands[web])
	}

	verify := func() match.Verdict {
		t.Helper()
		verdict, err := match.Verify(t.Context(), data, ruleset.New(a.set), m.ID, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		return verdict
	}
	verdict := verify()
	if verdict.Difference != nil || !verdict.Rebuilt || verdict.Tick != kernel.Tick(lastTick) || verdict.Hashes < int(lastTick/int64(kernel.Economy)) {
		t.Errorf("the replay: %+v, difference %+v", verdict, verdict.Difference)
	}
	t.Logf("%d commands, and %d equal hashes up to tick %d", len(commands), verdict.Hashes, verdict.Tick)
	// That proves something only if the orders of the agents matter for the hashes.
	if _, err := db.Exec(t.Context(), "DELETE FROM match_commands WHERE match_id = $1 AND source = 'mcp'", m.ID); err != nil {
		t.Fatal(err)
	}
	if verdict := verify(); verdict.Difference == nil {
		t.Error("without the orders of the agents the match is the same")
	}
}

// checkPlay checks that the agent has done all of its plan, within the limits.
func (s *scripted) checkPlay() {
	s.t.Helper()
	calls := 0
	for _, n := range s.tally {
		calls += n
	}
	s.t.Logf("%s: %d calls, %d of them orders and messages that it paid for, and told to wait %d times", s.name, calls, len(s.paid), s.waits)
	for i, p := range s.plan {
		if !p.done {
			s.t.Errorf("%s: step %d, %s, was not done", s.name, i, p.tool)
		}
	}
	if s.waits == 0 {
		s.t.Errorf("%s: the agent was never told to wait", s.name)
	}
	if len(s.paid) == 0 {
		return
	}
	if most := 5 + int(s.paid[len(s.paid)-1].Sub(s.paid[0])/(3*time.Second)); len(s.paid) > most {
		s.t.Errorf("%s: %d orders in %v, want at most %d", s.name, len(s.paid), s.paid[len(s.paid)-1].Sub(s.paid[0]), most)
	}
}

// checkCommands checks that the log of the match has the orders of the agent that got as far as the match, each once and in the tick
// that the agent was told, and no other ones.
func (s *scripted) checkCommands(seat int, commands []store.Command) {
	s.t.Helper()
	logged := map[string]int64{}
	for _, c := range commands {
		if c.Seat == seat && c.Source == store.SourceMCP && !s.lost[c.ID.String()] {
			logged[c.ID.String()] = c.Tick
		}
	}
	told := map[string]int64{}
	for id, o := range s.orders {
		if !o.asked {
			told[id] = o.tick
		}
	}
	for _, id := range slices.Sorted(maps.Keys(s.orders)) {
		if logged[id] != told[id] {
			s.t.Errorf("%s: order %s is in the log for tick %d, and the agent was told %+v", s.name, id, logged[id], s.orders[id])
		}
	}
	if len(logged) != len(told) {
		s.t.Errorf("%s: the log has %d orders, and the agent gave %d", s.name, len(logged), len(told))
	}
}

// checkCalls checks that the player can read all that the agent did: each order by itself, and everything else counted.
func (s *scripted) checkCalls(db *pgxpool.Pool, p *player, m store.Match) {
	s.t.Helper()
	const of = " FROM agent_calls c JOIN agent_grants g ON g.id = c.grant_id WHERE g.match_id = $1 AND g.user_id = $2"
	got, name, calls := map[string]int{}, "", 0
	rows, _ := db.Query(s.t.Context(), "SELECT c.tool || ' ' || c.outcome, sum(c.calls)"+of+" GROUP BY 1", m.ID, p.user)
	if _, err := pgx.ForEachRow(rows, []any{&name, &calls}, func() error { got[name] = calls; return nil }); err != nil {
		s.t.Error(err)
	}
	if !maps.Equal(got, s.tally) {
		s.t.Errorf("%s: the player reads %v, and it was %v", s.name, got, s.tally)
	}
	var single, linked int
	if err := db.QueryRow(s.t.Context(), `SELECT count(*) FILTER (WHERE c.calls = 1), count(c.command_id)`+of+" AND c.counted_hour IS NULL", m.ID, p.user).Scan(&single, &linked); err != nil ||
		single != len(s.paid) || linked != len(s.paid) {
		s.t.Errorf("%s: %d entries of their own and %d with an ID for %d orders, %v", s.name, single, linked, len(s.paid), err)
	}
}
