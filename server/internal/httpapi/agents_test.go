package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	put, del, agentsPath = http.MethodPut, http.MethodDelete, "/api/agents"
	readOnly             = `{"client_id":"imperyalismo-agent","scopes":["game:read"],"days":null}`
)

// pay gives a player agent access.
func (s *site) pay(user store.UserID) {
	s.t.Helper()
	if err := billing.NewEntitlements(s.store).Grant(s.t.Context(), user, billing.MCPAccess, "test", time.Now().Add(-time.Hour), 0); err != nil {
		s.t.Fatal(err)
	}
}

// userOf returns the ID of a player who has signed in.
func (s *site) userOf(name string) store.UserID {
	s.t.Helper()
	var id store.UserID
	if err := s.pool.QueryRow(s.t.Context(), "SELECT id FROM users WHERE display_name = $1", name).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// overviewOf decodes what the page gets.
func overviewOf(t *testing.T, answer map[string]any) agentsView {
	t.Helper()
	text, err := json.Marshal(answer)
	var view agentsView
	if err == nil {
		err = json.Unmarshal(text, &view)
	}
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func (s *site) labels(player, path string) string {
	s.t.Helper()
	m := s.want(http.StatusOK, player, get, path, "")
	var all []any
	for _, seat := range m["seats"].([]any) {
		all = append(all, seat.(map[string]any)["agent"])
	}
	return fmt.Sprint(all)
}

func TestAgents(t *testing.T) {
	t.Parallel()
	s := newSite(t, "england", "france", "mali")
	path := s.running()
	s.pay(s.userOf("alice"))
	id := strings.TrimPrefix(path, matchesPath+"/")
	grantPath := agentsPath + "/matches/" + id
	s.equal("before", s.want(http.StatusOK, "alice", get, agentsPath, ""), `{"access":true,"address":"https://play.example/mcp","client":"imperyalismo-agent",`+
		`"matches":[{"agents":[],"history":[],"id":"`+id+`","name":"Test match","open":true,"requests":[],"status":"running","tutorial":false}],"max_agents":2}`)

	granted := overviewOf(t, s.want(http.StatusOK, "alice", put, grantPath, `{"client_id":"imperyalismo-agent","scopes":["game:chat","game:read","game:chat"],"days":7}`)).Matches[0]
	if len(granted.Agents) != 1 || len(granted.History) != 1 {
		t.Fatalf("%+v", granted)
	}
	one := granted.Agents[0]
	if one.State != "active" || fmt.Sprint(one.Scopes) != "[game:read game:chat]" || one.EndsAt == nil || time.Until(*one.EndsAt) < 6*24*time.Hour {
		t.Errorf("%+v", one)
	}
	if e := granted.History[0]; e.Action != "granted" || e.ClientID != "imperyalismo-agent" || !e.EndsAt.Equal(*one.EndsAt) || len(e.Scopes) != 2 {
		t.Errorf("%+v", e)
	}
	for _, player := range []string{"alice", "bob"} {
		if got := s.labels(player, path); got != "[true false false]" {
			t.Errorf("%s sees the labels %s", player, got)
		}
	}

	of := agentsPath + "/" + one.ID
	for _, c := range []struct{ method, path, body, state, last string }{
		{post, of + "/pause", "", "paused", "paused"},
		{post, of + "/pause", "", "paused", "paused"},
		{put, grantPath, readOnly, "paused", "changed"},
		{post, of + "/resume", "", "active", "resumed"},
		{put, grantPath, readOnly, "active", "resumed"},
		{del, of, "", "", "revoked"},
		{del, of, "", "", "revoked"},
	} {
		got := overviewOf(t, s.want(http.StatusOK, "alice", c.method, c.path, c.body)).Matches[0]
		state := ""
		if len(got.Agents) > 0 {
			state = got.Agents[0].State
		}
		if state != c.state || got.History[0].Action != c.last {
			t.Errorf("%s %s: state %q after %q, want %q after %q", c.method, c.path, state, got.History[0].Action, c.state, c.last)
		}
		want := "[true false false]" // Also during a pause, or others could tell when the player takes over.
		if c.last == "revoked" {
			want = "[false false false]"
		}
		if labels := s.labels("bob", path); labels != want {
			t.Errorf("%s %s: bob sees the labels %s, want %s", c.method, c.path, labels, want)
		}
	}
	s.refuse(http.StatusNotFound, "not_found", "alice", post, of+"/resume", "")

	s.want(http.StatusOK, "alice", put, grantPath, strings.Replace(readOnly, "null", "1", 1))
	s.exec("UPDATE agent_grants SET ends_at = now() - interval '1 second' WHERE revoked_at IS NULL")
	if got := overviewOf(t, s.want(http.StatusOK, "alice", get, agentsPath, "")).Matches[0]; got.Agents[0].State != "over" {
		t.Errorf("after its end: %+v", got.Agents)
	}
	if log := s.log.String(); strings.Contains(log, "imperyalismo-agent") {
		t.Errorf("the log says\n%s", log)
	}
}

func TestAgentRefusals(t *testing.T) {
	t.Parallel()
	s := newSite(t, "england", "france", "mali")
	path := s.running()
	s.pay(s.userOf("alice"))
	s.pay(s.signIn("carol"))
	grantPath := agentsPath + "/matches/" + strings.TrimPrefix(path, matchesPath+"/")
	one := overviewOf(t, s.want(http.StatusOK, "alice", put, grantPath, readOnly)).Matches[0].Agents[0].ID
	const bad = http.StatusBadRequest
	body := func(old, now string) string { return strings.Replace(readOnly, old, now, 1) }
	for _, c := range []struct {
		status             int
		code, player, path string
		body               string
	}{
		{bad, "bad_request", "alice", grantPath, ""},
		{bad, "bad_request", "alice", grantPath, `{"seat_no":2}`},
		{bad, "invalid_client", "alice", grantPath, body("imperyalismo-agent", "")},
		{bad, "invalid_client", "alice", grantPath, body("imperyalismo-agent", "two words")},
		{bad, "invalid_client", "alice", grantPath, body("imperyalismo-agent", "agént")},
		{bad, "invalid_client", "alice", grantPath, body("imperyalismo-agent", strings.Repeat("a", maxClientID+1))},
		{bad, "invalid_scopes", "alice", grantPath, body(`"game:read"`, "")},
		{bad, "invalid_scopes", "alice", grantPath, body(`"game:read"`, `"game:chat"`)},
		{bad, "invalid_scopes", "alice", grantPath, body(`"game:read"`, `"game:read","game:all"`)},
		{bad, "invalid_end", "alice", grantPath, body("null", "0")},
		{bad, "invalid_end", "alice", grantPath, body("null", "2")},
		{http.StatusNotFound, "not_found", "alice", agentsPath + "/matches/x", readOnly},
		{http.StatusNotFound, "not_found", "alice", agentsPath + "/matches/" + missingUUID, readOnly},
		{http.StatusNotFound, "not_found", "carol", grantPath, readOnly}, // Not in the match.
		{http.StatusForbidden, "agent_access_required", "bob", grantPath, readOnly},
	} {
		s.refuse(c.status, c.code, c.player, put, c.path, c.body)
	}
	s.want(http.StatusOK, "alice", put, grantPath, body("imperyalismo-agent", "https://agent.example/client.json"))
	s.refuse(http.StatusConflict, "too_many_agents", "alice", put, grantPath, body("imperyalismo-agent", "third"))

	// The grant of somebody else and one that does not exist look the same.
	for _, id := range []string{one, missingUUID, "x", "%00"} {
		s.refuse(http.StatusNotFound, "not_found", "carol", post, agentsPath+"/"+id+"/pause", "")
		s.refuse(http.StatusNotFound, "not_found", "carol", post, agentsPath+"/"+id+"/resume", "")
		s.refuse(http.StatusNotFound, "not_found", "carol", del, agentsPath+"/"+id, "")
	}

	s.exec("INSERT INTO agent_grant_events (grant_id, action, scopes) SELECT $1, 'changed', '{game:read}' FROM generate_series(1, 100)", one)
	s.refuse(http.StatusTooManyRequests, "too_many_changes", "alice", put, grantPath, body("null", "7"))

	// Whoever pays no more can still stop an agent, but not start one. The same while agent access is off.
	s.exec("DELETE FROM agent_grant_events")
	for what, change := range map[string]func(){
		"agent_access_required": func() { s.exec("DELETE FROM entitlements") },
		"agents_off":            func() { s.agents.cfg.Address = "" },
	} {
		s.agents.cfg.Address = "https://play.example/mcp"
		change()
		status := map[string]int{"agents_off": http.StatusServiceUnavailable}[what]
		if status == 0 {
			status = http.StatusForbidden
		}
		s.refuse(status, what, "alice", put, grantPath, readOnly)
		s.refuse(status, what, "alice", post, agentsPath+"/"+one+"/resume", "")
		if got := s.want(http.StatusOK, "alice", post, agentsPath+"/"+one+"/pause", ""); (got["address"] == nil) != (what == "agents_off") {
			t.Errorf("%s: the address is %v", what, got["address"])
		}
	}
	if got := s.want(http.StatusOK, "alice", del, agentsPath+"/"+one, ""); got["access"] != false {
		t.Errorf("%v", got)
	}

	s.exec("DROP TABLE agent_grants CASCADE")
	s.refuse(http.StatusInternalServerError, "internal", "alice", get, agentsPath, "")
	s.refuse(http.StatusInternalServerError, "internal", "alice", get, path, "")
	s.exec("DROP TABLE entitlements CASCADE")
	s.agents.cfg.Address = "https://play.example/mcp"
	s.refuse(http.StatusInternalServerError, "internal", "alice", get, agentsPath, "")
	s.refuse(http.StatusInternalServerError, "internal", "alice", put, grantPath, readOnly)
}

func TestAgentsNeedASessionAndTheOrigin(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.signIn("alice")
	for _, route := range [][2]string{
		{get, agentsPath},
		{put, agentsPath + "/matches/" + missingUUID},
		{post, agentsPath + "/" + missingUUID + "/pause"},
		{post, agentsPath + "/" + missingUUID + "/resume"},
		{del, agentsPath + "/" + missingUUID},
		{get, agentsPath + "/matches/" + missingUUID + "/requests"},
		{get, agentsPath + "/matches/" + missingUUID + "/calls"},
		{post, agentsPath + "/requests/" + missingUUID + "/confirm"},
		{post, agentsPath + "/requests/" + missingUUID + "/decline"},
	} {
		s.refuse(http.StatusUnauthorized, "not_signed_in", "", route[0], route[1], "{}")
		if route[0] == get {
			continue
		}
		r := httptest.NewRequestWithContext(t.Context(), route[0], route[1], strings.NewReader("{}"))
		r.AddCookie(&http.Cookie{Name: "session", Value: "alice"}) //nolint:gosec // A request cookie has no flags.
		rec := httptest.NewRecorder()
		s.handler.ServeHTTP(rec, r)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%v without an origin: status = %d", route, rec.Code)
		}
	}
}

// An agent has asked for something that gives land away. The player sees it with the match and answers, and nobody else can.
func TestRequestsOfAgents(t *testing.T) {
	t.Parallel()
	s := newSite(t, "england", "france", "mali")
	path := s.running()
	id := strings.TrimPrefix(path, matchesPath+"/")
	alice := s.userOf("alice")
	if err := s.store.GrantAgent(t.Context(), store.NewAgentGrant{User: alice, Match: store.MatchID(id), Client: "a", Scopes: []string{"game:read"}}); err != nil {
		t.Fatal(err)
	}
	matches, err := s.store.AgentMatches(t.Context(), alice)
	if err != nil {
		t.Fatal(err)
	}
	const shown = `{"kind": "accept", "nation": "france"}`
	asks := func(n byte) string {
		t.Helper()
		r, err := s.store.AskPlayer(t.Context(), store.NewAgentRequest{
			Match: store.MatchID(id), User: alice, Right: store.AgentRight{Grant: matches[0].Grants[0].ID, Scopes: []string{"game:read"}},
			ID: store.CommandID{n}, Payload: []byte{n}, Shown: json.RawMessage(shown),
		})
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	first, second := asks(1), asks(2)
	waiting := func(player string, want int) {
		t.Helper()
		s.equal(player, s.want(http.StatusOK, player, get, agentsPath+"/matches/"+id+"/requests", ""), fmt.Sprintf(`{"waiting":%d}`, want))
	}
	waiting("alice", 2)
	waiting("bob", 0)
	s.refuse(http.StatusNotFound, "not_found", "alice", get, agentsPath+"/matches/x/requests", "")
	list := overviewOf(t, s.want(http.StatusOK, "alice", get, agentsPath, "")).Matches[0].Requests
	if len(list) != 2 || list[0].ID != first || list[0].ClientID != "a" || list[0].Confirmed || !strings.Contains(string(list[0].Shown), `"accept"`) ||
		time.Until(list[0].ExpiresAt) < 23*time.Hour || list[0].CreatedAt.IsZero() {
		t.Errorf("%+v", list)
	}
	of := func(id, answer string) string { return agentsPath + "/requests/" + id + "/" + answer }
	for _, answer := range []string{"confirm", "decline"} {
		s.refuse(http.StatusNotFound, "not_found", "bob", post, of(first, answer), "")
		s.refuse(http.StatusNotFound, "not_found", "alice", post, of("x", answer), "")
	}
	waiting("alice", 2)
	// Alice has not paid any more, and still can answer.
	if got := overviewOf(t, s.want(http.StatusOK, "alice", post, of(first, "confirm"), "")); got.Result != "accepted" || len(got.Matches[0].Requests) != 1 {
		t.Errorf("confirmed: %+v", got)
	}
	s.refuse(http.StatusConflict, "request_answered", "alice", post, of(first, "decline"), "")
	if got := overviewOf(t, s.want(http.StatusOK, "alice", post, of(second, "decline"), "")); got.Result != "" || len(got.Matches[0].Requests) != 0 {
		t.Errorf("declined: %+v", got)
	}
	s.refuse(http.StatusConflict, "request_answered", "alice", post, of(second, "confirm"), "")
	waiting("alice", 0)
	s.agents.cfg.Confirm = func(context.Context, store.UserID, string) (string, error) { return "", ErrNotRunning }
	s.refuse(http.StatusConflict, "match_not_running", "alice", post, of(second, "confirm"), "")
}

// Somebody who may join a match that runs does not see its seats, and so not who has an agent.
func TestTheLabelIsForThoseWhoSeeTheSeats(t *testing.T) {
	t.Parallel()
	s := newSite(t, "england", "france", "mali")
	path := s.running()
	s.pay(s.userOf("alice"))
	s.signIn("carol")
	before := s.asked("carol", path)
	s.want(http.StatusOK, "alice", put, agentsPath+"/matches/"+strings.TrimPrefix(path, matchesPath+"/"), readOnly)
	if now := s.asked("carol", path); now != before {
		t.Errorf("carol gets\n%s\nand before it\n%s", now, before)
	}
}

// A player reads what the agents did, page by page, and nobody else can.
func TestCallsOfAgents(t *testing.T) {
	t.Parallel()
	s := newSite(t, "england", "france", "mali")
	path := s.running()
	id := strings.TrimPrefix(path, matchesPath+"/")
	alice := s.userOf("alice")
	for _, client := range []string{"a", "b"} {
		if err := s.store.GrantAgent(t.Context(), store.NewAgentGrant{User: alice, Match: store.MatchID(id), Client: client, Scopes: []string{"game:read"}}); err != nil {
			t.Fatal(err)
		}
	}
	matches, err := s.store.AgentMatches(t.Context(), alice)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	var all []store.AgentCall
	for _, g := range matches[0].Grants {
		all = append(all, store.AgentCall{Grant: g.ID, Tool: "list_units", Outcome: "limited_reads", Calls: 9, Counted: true, First: at, Last: at.Add(time.Minute)})
	}
	for range 60 {
		all = append(all, store.AgentCall{Grant: matches[0].Grants[0].ID, Tool: "declare_war", Outcome: "accepted", Arguments: json.RawMessage(`{"nation":"mali"}`), Calls: 1, First: at, Last: at})
	}
	if err := s.store.SaveAgentCalls(t.Context(), all); err != nil {
		t.Fatal(err)
	}
	calls := agentsPath + "/matches/" + id + "/calls"
	page := func(player, query string) agentCallsView {
		t.Helper()
		var view agentCallsView
		text, _ := json.Marshal(s.want(http.StatusOK, player, get, calls+query, ""))
		if err := json.Unmarshal(text, &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	first := page("alice", "")
	if len(first.Calls) != 50 || first.Next == nil || first.Budgets != nil {
		t.Fatalf("%d calls, then %v, budgets %v", len(first.Calls), first.Next, first.Budgets)
	}
	if rest := page("alice", "?before="+*first.Next); len(rest.Calls) != 12 || rest.Next != nil {
		t.Errorf("%d calls on the second page, then %v", len(rest.Calls), rest.Next)
	}
	refused := page("alice", "?only=refused")
	if len(refused.Calls) != 2 {
		t.Fatalf("refused: %+v", refused)
	}
	if c := refused.Calls[0]; c.Tool != "list_units" || c.Outcome != "limited_reads" || c.Calls != 9 || !c.FirstAt.Equal(at) || !c.LastAt.Equal(at.Add(time.Minute)) {
		t.Errorf("%+v", c)
	}
	if got := page("alice", "?only=refused&agent=b"); len(got.Calls) != 1 || got.Calls[0].ClientID != "b" {
		t.Errorf("one agent: %+v", got)
	}
	s.exec("UPDATE matches SET status = 'finished', finished_at = now()") // It stays there when the match is over.
	if got := page("alice", ""); len(got.Calls) != 50 {
		t.Errorf("after the match: %d calls", len(got.Calls))
	}

	// A match that is not theirs looks like one without agents, and like one that is not there.
	const none = `{"budgets":null,"calls":[],"next":null}`
	s.equal("bob", s.want(http.StatusOK, "bob", get, calls, ""), none)
	s.equal("bob, with an ID", s.want(http.StatusOK, "bob", get, calls+"?before="+*first.Next, ""), none)
	s.equal("no match", s.want(http.StatusOK, "bob", get, agentsPath+"/matches/"+missingUUID+"/calls", ""), none)

	s.refuse(http.StatusNotFound, "not_found", "alice", get, agentsPath+"/matches/x/calls", "")
	for _, query := range []string{"?only=reads", "?before=x", "?agent=" + strings.Repeat("a", maxClientID+1)} {
		s.refuse(http.StatusBadRequest, "bad_request", "alice", get, calls+query, "")
	}

	var asked []string
	s.agents.cfg.Budgets = func(match store.MatchID, user store.UserID) []AgentBudget {
		asked = append(asked, string(match)+" "+string(user))
		return []AgentBudget{{Budget: "reads", Left: 3, Most: 20, Full: 17}}
	}
	s.equal("budgets", s.want(http.StatusOK, "alice", get, calls+"?agent=c", ""), `{"budgets":[{"budget":"reads","full_in_seconds":17,"left":3,"most":20}],"calls":[],"next":null}`)
	if len(asked) != 1 || asked[0] != id+" "+string(alice) {
		t.Errorf("asked for the budgets of %v", asked)
	}
	s.agents.cfg.MayReadLog = func(user store.UserID) time.Duration {
		if user != alice {
			t.Errorf("the reader is %s", user)
		}
		return 1200 * time.Millisecond
	}
	s.refuse(http.StatusTooManyRequests, "rate_limited", "alice", get, calls, "")
	s.agents.cfg.MayReadLog = func(store.UserID) time.Duration { return 0 }
	s.exec("DROP TABLE agent_calls")
	s.refuse(http.StatusInternalServerError, "internal", "alice", get, calls, "")
}
