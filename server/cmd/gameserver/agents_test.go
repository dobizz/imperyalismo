package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/hostile"
	"github.com/dobizz/imperyalismo/server/internal/httpapi"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// bearer adds a token to every request, as an agent does.
type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// A real client talks to the whole server, with the accounts, sanctions and entitlements of the database.
func TestAnAgentConnects(t *testing.T) {
	issuer := mcptest.NewIssuer()
	defer issuer.Close()
	pool := storetest.New(t)
	cfg := testConfig()
	cfg.MCPURL, cfg.OIDCIssuer = arenaAgents, issuer.URL
	var logs lockedBuffer
	a, stop := serving(t, cfg, pool, slog.New(slog.NewTextHandler(&logs, nil)))
	defer stop()
	data := store.New(pool)
	alice, err := data.SignIn(t.Context(), store.Identity{Issuer: issuer.URL, Subject: "alice"}, "")
	if err == nil {
		err = data.SetDisplayName(t.Context(), alice.ID, "Alice")
	}
	if err != nil {
		t.Fatal(err)
	}
	address := "http://" + a.public.listener.Addr().String() + mcpserver.Path
	token := issuer.Sign(issuer.Claims("alice", arenaAgents, mcpserver.ScopeRead, time.Now()))

	// whoami connects as an agent and calls the tool that needs no match.
	whoami := func(token, revision string) (string, error) {
		client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
		session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
			Endpoint: address, HTTPClient: &http.Client{Transport: bearer(token)}, MaxRetries: -1,
		}, &mcp.ClientSessionOptions{ProtocolVersion: revision})
		if err != nil {
			return "", err
		}
		defer func() { _ = session.Close() }()
		tools, err := session.ListTools(t.Context(), nil)
		if err != nil {
			return "", err
		}
		if len(tools.Tools) != 26 {
			t.Errorf("%d tools", len(tools.Tools))
		}
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "whoami"})
		if err != nil {
			return "", err
		}
		text, err := json.Marshal(result.StructuredContent)
		return string(text), err
	}
	const answer = `{"client_id":"imperyalismo-agent","scopes":["game:read"],"untrusted_display_name":{"untrusted_text":"Alice","written_by":"your_player"}}`
	refused := func(what string) {
		t.Helper()
		if got, err := whoami(token, ""); err == nil {
			t.Errorf("%s: %s", what, got)
		}
	}

	refused("an agent of a player who has not paid")
	entitlements := billing.NewEntitlements(data)
	if err := entitlements.Grant(t.Context(), alice.ID, billing.InfiniteMatch, "premium", time.Now().Add(-time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	refused("an agent of a player with premium but without agent access")
	if err := entitlements.Grant(t.Context(), alice.ID, billing.MCPAccess, "sale", time.Now().Add(-time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	for _, revision := range []string{"", "2026-07-28", "2025-11-25", "2025-06-18"} {
		if got, err := whoami(token, revision); err != nil || got != answer {
			t.Errorf("revision %q: %s, %v", revision, got, err)
		}
	}

	if _, err := pool.Exec(t.Context(), `INSERT INTO sanctions (user_id, kind, reason, starts_at) VALUES ($1, 'ban', 'test', now() - interval '1 hour')`, alice.ID); err != nil {
		t.Fatal(err)
	}
	refused("an agent of a banned player")
	if _, err := pool.Exec(t.Context(), `UPDATE sanctions SET lifted_at = now()`); err != nil {
		t.Fatal(err)
	}
	if got, err := whoami(token, ""); err != nil || got != answer {
		t.Errorf("after the ban: %s, %v", got, err)
	}
	if err := data.RevokeEntitlements(t.Context(), alice.ID, "sale", time.Now()); err != nil {
		t.Fatal(err)
	}
	refused("an agent after a refund")

	if text := logs.String(); strings.Contains(text, token[:20]) || !strings.Contains(text, `reason="no agent access" subject=alice`) {
		t.Errorf("the log says\n%s", text)
	}
}

// inEveryMatchType lists the ways to get a seat, with everything about a match that a host can choose. The first player has the
// agent. ends is what stops the agent, and works says that it can play again when back has run.
var inEveryMatchType = []struct {
	name, settings string
	// guest says that the player with the agent joins the match of somebody else, and late that it runs already.
	guest, late bool
	ends        func(x *seated)
	back        func(x *seated)
}{
	{
		name: "public", settings: `{"name":"Match","max_seats":2,"duration_days":7}`,
		ends: func(x *seated) {
			x.exec("UPDATE match_seats SET eliminated_tick = 9, elimination = 'resigned' WHERE user_id = $1", x.user)
		},
	},
	{
		name: "private, as a guest", settings: `{"name":"Match","max_seats":2,"duration_days":14,"private":true}`, guest: true,
		ends: func(x *seated) { x.must(http.MethodDelete, "/api/matches/"+x.match+"/seat", "", http.StatusNoContent) },
	},
	{
		name: "without an end", settings: `{"name":"Match","max_seats":2,"duration_days":null}`,
		ends: func(x *seated) {
			x.exec("UPDATE entitlements SET revoked_at = now() WHERE key = 'mcp_access' AND user_id = $1", x.user)
		},
		back: func(x *seated) { x.exec("UPDATE entitlements SET revoked_at = NULL WHERE user_id = $1", x.user) },
	},
	{
		name: "with bots", settings: `{"name":"Match","max_seats":4,"duration_days":30,"bots":["easy","hard"]}`,
		ends: func(x *seated) {
			x.exec("INSERT INTO sanctions (user_id, kind, reason, starts_at) VALUES ($1, 'suspension', 'test', now() - interval '1 hour')", x.user)
		},
		back: func(x *seated) { x.exec("UPDATE sanctions SET lifted_at = now() WHERE user_id = $1", x.user) },
	},
	{
		name: "joined late", settings: `{"name":"Match","max_seats":3,"duration_days":7,"bots":["easy"]}`, guest: true, late: true,
		ends: func(x *seated) {
			x.exec("UPDATE matches SET status = 'finished', finished_at = now() WHERE id = $1", x.match)
		},
	},
	{
		name: "tutorial",
		ends: func(x *seated) { x.must(http.MethodDelete, "/api/matches/"+x.match+"/seat", "", http.StatusNoContent) },
	},
}

// seated is a player in a match with an agent. All calls of the agent have the same token and the same session.
type seated struct {
	*browser
	match string
	pool  *pgxpool.Pool
	agent *mcp.ClientSession
}

func (x *seated) exec(sql string, args ...any) {
	x.t.Helper()
	if _, err := x.pool.Exec(x.t.Context(), sql, args...); err != nil {
		x.t.Fatal(err)
	}
}

func (b *browser) must(method, path, body string, status int) []byte {
	b.t.Helper()
	got, answer := b.askFor(method, path, body)
	if got != status {
		b.t.Fatalf("%s %s: %d %s", method, path, got, answer)
	}
	return answer
}

// plays checks whether the next call of the agent is answered.
func (x *seated) plays(when string, want bool) {
	x.t.Helper()
	result, err := x.agent.CallTool(x.t.Context(), &mcp.CallToolParams{Name: "get_grant", Arguments: map[string]any{"match_id": x.match}})
	text, _ := json.Marshal(result)
	if got := err == nil && !result.IsError; got != want || want && !strings.Contains(string(text), x.match) {
		x.t.Errorf("%s: %s, %v", when, text, err)
	}
}

// A grant works in every type of match, and whatever the player does with it counts on the next call.
func TestAgentsInEveryMatchType(t *testing.T) {
	t.Parallel()
	issuer := mcptest.NewIssuer()
	defer issuer.Close()
	pool := storetest.New(t)
	cfg := testConfig()
	cfg.MCPURL, cfg.OIDCIssuer = arenaAgents, issuer.URL
	a, stop := serving(t, cfg, pool, slog.New(slog.DiscardHandler))
	defer stop()
	data, addr := store.New(pool), a.public.listener.Addr().String()
	for n, kind := range inEveryMatchType {
		t.Run(kind.name, func(t *testing.T) {
			name := fmt.Sprint("player", n)
			x := &seated{browser: newBrowserOf(t, data, issuer.URL, addr, name), pool: pool}
			other := newBrowserOf(t, data, issuer.URL, addr, name+"-other")
			for _, key := range []billing.Key{billing.MCPAccess, billing.InfiniteMatch} {
				if err := billing.NewEntitlements(data).Grant(t.Context(), x.user, key, "test", time.Now().Add(-time.Hour), 0); err != nil {
					t.Fatal(err)
				}
			}
			client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
			token := issuer.Sign(issuer.Claims(name, arenaAgents, mcpserver.ScopeRead, time.Now()))
			var err error
			if x.agent, err = client.Connect(t.Context(), &mcp.StreamableClientTransport{
				Endpoint: "http://" + addr + mcpserver.Path, HTTPClient: &http.Client{Transport: bearer(token)}, MaxRetries: -1,
			}, nil); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = x.agent.Close() }()

			host, guest := x.browser, other
			if kind.guest {
				host, guest = other, x.browser
			}
			var m struct {
				ID   store.MatchID
				Code string `json:"invite_code"`
			}
			join := func(b *browser) {
				t.Helper()
				b.must(http.MethodPost, "/api/matches/"+string(m.ID)+"/join", `{"invite_code":"`+m.Code+`"}`, http.StatusOK)
			}
			runs := func() { eventually(t, "the match to run", func() bool { _, ok := a.matches.Match(m.ID); return ok }) }
			tutorial := kind.settings == ""
			answer := []byte(nil)
			if tutorial {
				answer = host.must(http.MethodPost, "/api/matches/tutorial", "", http.StatusOK)
			} else {
				answer = host.must(http.MethodPost, "/api/matches", kind.settings, http.StatusCreated)
			}
			if err := json.Unmarshal(answer, &m); err != nil {
				t.Fatal(err)
			}
			x.match = string(m.ID)
			begin := func() {
				t.Helper()
				host.must(http.MethodPost, "/api/matches/"+x.match+"/start", "", http.StatusOK)
				runs()
			}
			switch {
			case tutorial:
				runs()
			case kind.late:
				third := newBrowserOf(t, data, issuer.URL, addr, name+"-third")
				join(third)
				begin()
				third.must(http.MethodDelete, "/api/matches/"+x.match+"/seat", "", http.StatusNoContent)
				join(guest)
			default:
				join(guest)
			}

			x.plays("without a grant", false)
			grant := func() (id string) {
				t.Helper()
				var page struct {
					Matches []struct {
						ID     string
						Agents []struct{ ID string }
					}
				}
				body := x.must(http.MethodPut, "/api/agents/matches/"+x.match, `{"client_id":"imperyalismo-agent","scopes":["game:read"],"days":null}`, http.StatusOK)
				if err := json.Unmarshal(body, &page); err != nil || len(page.Matches) != 1 || len(page.Matches[0].Agents) != 1 {
					t.Fatalf("%s, %v", body, err)
				}
				return page.Matches[0].Agents[0].ID
			}
			id := grant()
			x.plays("granted", true)
			if !tutorial && !kind.late {
				begin()
				x.plays("after the start", true)
			}
			x.must(http.MethodPost, "/api/agents/"+id+"/pause", "", http.StatusOK)
			x.plays("paused", false)
			x.must(http.MethodPost, "/api/agents/"+id+"/resume", "", http.StatusOK)
			x.plays("resumed", true)
			x.must(http.MethodDelete, "/api/agents/"+id, "", http.StatusOK)
			x.plays("revoked", false)
			grant()
			x.plays("granted anew", true)
			kind.ends(x)
			x.plays("after the end", false)
			if kind.back != nil {
				kind.back(x)
				x.plays("back again", true)
			}
		})
	}
}

// agentOnce sends a call of an agent and returns the status, the answer and its header.
func (a *arena) agentOnce(token, body string) (int, string, http.Header) {
	a.t.Helper()
	ctx, cancel := context.WithTimeout(a.t.Context(), arenaTime)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+a.public.String()+mcpserver.Path, strings.NewReader(body))
	if err != nil {
		a.t.Fatal(err)
	}
	r.Header = http.Header{"Authorization": {"Bearer " + token}, "Content-Type": {"application/json"}, "Accept": {"application/json, text/event-stream"}}
	res, err := a.client.Do(r)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	text, err := io.ReadAll(res.Body)
	if err != nil {
		a.t.Fatal(err)
	}
	return res.StatusCode, string(text), res.Header
}

var retryField = regexp.MustCompile(`"(?:imperyalismo/)?retry_after_seconds":(\d+)`)

// toldToWait returns how long an answer says that the agent has to wait, or 0. That the player has too much to confirm does not
// count: nobody waits for that here.
func toldToWait(status int, text string, h http.Header) time.Duration {
	wait := ""
	if status == http.StatusTooManyRequests {
		wait = h.Get("Retry-After")
	} else if m := retryField.FindStringSubmatch(text); m != nil && !strings.Contains(text, `"limit":"requests"`) {
		wait = m[1]
	}
	n, _ := strconv.Atoi(wait)
	return time.Duration(n) * time.Second
}

// agentCall is agentOnce for an agent that does what it is told: if it was too fast, it waits as long as the answer says, and
// tries again.
func (a *arena) agentCall(token, body string) (int, string) {
	a.t.Helper()
	for start := time.Now(); ; {
		status, text, h := a.agentOnce(token, body)
		wait := toldToWait(status, text, h)
		if wait == 0 || !a.comeBack("an agent", start, wait) {
			return status, text
		}
	}
}

// Two matches are the same, and a rival with a grant sits in each. The agent of one never comes. That of the other connects,
// calls, is refused, is paused and goes away. Mallory sits in both, and no byte that the server sends tells which is which.
func TestNobodyLearnsWhetherAnAgentPlays(t *testing.T) {
	if realClock() {
		t.Skip("the two matches run in step only if time is not real")
	}
	inEmptyArena(t, func(t *testing.T, a *arena) {
		alice, bob, mallory := a.player("alice"), a.player("bob"), a.player("mallory")
		nations := []string{"ming_china", "venice"}
		quiet, busy := a.together(func() (quiet, busy store.Match) {
			return a.startAs(nations, []*player{alice, mallory}, "easy"), a.startAs(nations, []*player{bob, mallory}, "easy")
		})
		if err := billing.NewEntitlements(a.data).Grant(t.Context(), bob.user, billing.MCPAccess, "test", time.Now().Add(-time.Hour), 0); err != nil {
			t.Fatal(err)
		}
		// seen returns all that mallory can ask about a match, without what is another in each match, however it is played.
		seen := func(m store.Match) string {
			t.Helper()
			var all strings.Builder
			for _, path := range []string{"", "/results"} {
				status, body, _ := a.request(mallory, http.MethodGet, "/api/matches/"+string(m.ID)+path)
				fmt.Fprintln(&all, status, body)
			}
			text := strings.ReplaceAll(all.String(), string(m.ID), "ID")
			return regexp.MustCompile(`"created_at":"[^"]*"`).ReplaceAllString(text, "")
		}
		lines := [2]*line{a.open(mallory, quiet.ID), a.open(mallory, busy.ID)}
		before := seen(busy)
		for user, m := range map[store.UserID]store.Match{alice.user: quiet, bob.user: busy} {
			if err := a.data.GrantAgent(t.Context(), store.NewAgentGrant{User: user, Match: m.ID, Client: mcpserver.DefaultClient, Scopes: []string{mcpserver.ScopeRead}}); err != nil {
				t.Fatal(err)
			}
		}
		labelled := seen(busy)
		if labelled == before || !strings.Contains(labelled, `"agent":true`) {
			t.Errorf("the grant shows no label: %s", labelled)
		}
		same := func(when string) {
			t.Helper()
			for _, m := range []store.Match{quiet, busy} {
				if now := seen(m); now != labelled {
					t.Errorf("%s: mallory gets\n%s\nand before it\n%s", when, now, labelled)
				}
			}
		}
		same("nobody has come")

		matches, err := a.data.AgentMatches(t.Context(), bob.user)
		if err != nil || len(matches) != 1 || len(matches[0].Grants) != 1 {
			t.Fatalf("%+v, %v", matches, err)
		}
		grant := matches[0].Grants[0].ID
		token := a.issuer.Sign(a.issuer.Claims("bob", arenaAgents, mcpserver.ScopeRead, time.Now()))
		get := func(match store.MatchID) string {
			return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_grant","arguments":{"match_id":"` + string(match) + `"}}}`
		}
		ask := func(body, want string) {
			t.Helper()
			if status, text := a.agentCall(token, body); status != http.StatusOK || !strings.Contains(text, want) {
				t.Errorf("the agent gets %d %s, want %s", status, text, want)
			}
		}
		ask(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`, "serverInfo")
		ask(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`, "get_grant")
		same("the agent has connected")
		watch := []string{"list_matches", "get_rules"}
		watch = append(watch, mcptest.Checked()...)
		reads := func(tool string) string {
			more := map[string]string{"get_map_region": `,"column":0,"row":0`}[tool]
			arguments := map[string]string{"list_matches": "{}", "get_rules": `{"topic":"units"}`}[tool]
			if arguments == "" {
				arguments = `{"match_id":"` + string(busy.ID) + `"` + more + `}`
			}
			return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + arguments + `}}`
		}
		for i := range 100 {
			if i < 40 { // It reads all there is, again and again.
				ask(reads(watch[i%len(watch)]), `"structuredContent"`)
				ask(reads(mcptest.Checked()[i%len(mcptest.Checked())]), `"structuredContent"`)
			}
			switch i {
			case 40:
				if err := a.data.PauseAgent(t.Context(), bob.user, grant); err != nil {
					t.Fatal(err)
				}
				same("paused")
			case 60:
				if err := a.data.ResumeAgent(t.Context(), bob.user, grant); err != nil {
					t.Fatal(err)
				}
			}
			if i >= 40 && i < 60 {
				ask(get(busy.ID), `"isError":true`)
			} else {
				ask(get(busy.ID), `"seat_no":1`)
			}
			ask(get(quiet.ID), `"isError":true`)
			if i%10 == 0 {
				same("the agent calls")
			}
			if i == 70 { // It goes far beyond what it may.
				refused := 0
				for range 100 {
					if status, _, _ := a.agentOnce(token, get(busy.ID)); status == http.StatusTooManyRequests {
						refused++
					}
				}
				if refused < 50 {
					t.Errorf("only %d of 100 calls at once were refused", refused)
				}
				same("the agent calls too fast")
			}
			time.Sleep(200 * time.Millisecond)
		}
		time.Sleep(10 * time.Second)
		a.settle()
		same("the agent is gone")
		for i, l := range lines {
			if l.ended() {
				t.Fatalf("mallory was cut off in match %d: %v", i, l.end)
			}
			l.hangUp()
		}
		if difference := differs(lines[0], lines[1]); difference != "" || len(lines[0].views) < 100 {
			t.Errorf("mallory can tell the matches apart after %d views: %s", len(lines[0].views), difference)
		}
		if trouble := a.trouble(); trouble != "" {
			t.Errorf("the log tells of errors:\n%s", trouble)
		}
	})
}

// token returns a new token of a player for an agent.
func (a *arena) token(p *player, scopes []string) string {
	return a.issuer.Sign(a.issuer.Claims(p.name, arenaAgents, strings.Join(scopes, " "), time.Now()))
}

// asAgent returns an agent of a player in this arena, who has paid and allowed it to read a match, and more if there are scopes.
func (a *arena) asAgent(p *player, m store.Match, more ...string) mcptest.Agent {
	a.t.Helper()
	if err := billing.NewEntitlements(a.data).Grant(a.t.Context(), p.user, billing.MCPAccess, "for "+string(m.ID), time.Now().Add(-time.Hour), 0); err != nil {
		a.t.Fatal(err)
	}
	scopes := append([]string{mcpserver.ScopeRead}, more...)
	grant := store.NewAgentGrant{User: p.user, Match: m.ID, Client: mcpserver.DefaultClient, Scopes: scopes}
	if err := a.data.GrantAgent(a.t.Context(), grant); err != nil {
		a.t.Fatal(err)
	}
	return mcptest.Agent{
		Token: a.token(p, scopes),
		Endpoint: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				a.t.Error(err)
			}
			status, text := a.agentCall(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), string(body))
			w.WriteHeader(status)
			_, _ = io.WriteString(w, text) //nolint:gosec // No browser reads it.
		}),
	}
}

// eager returns an agent for the same token that no budget holds back, so that it can ask everything within one tick. All else is as
// on the server.
func (a *arena) eager(agent mcptest.Agent) mcptest.Agent {
	a.t.Helper()
	endpoint, err := mcpserver.New(mcpserver.Config{
		URL: arenaAgents, Issuer: a.issuer.URL, PublicURL: testOrigin, Players: a.data, Grants: a.data, HasAccess: mcptest.Everyone{}.HasAccess,
		Views: agentViews{running: a.app.matches.Match, visits: a.data}, Orders: agentOrders{a.app.sockets}, Chats: agentOrders{a.app.sockets},
		Budgets: mcptest.Unlimited{}, Log: mcptest.Unlimited{}, Metrics: mcptest.Unlimited{},
		Catalogue: httpapi.NewCatalogue(a.set, nil).JSON(), Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		a.t.Fatal(err)
	}
	mux := http.NewServeMux()
	endpoint.Register(mux)
	return mcptest.Agent{Token: agent.Token, Endpoint: mux}
}

// The check of task P12-04 on the whole server: with every tool the agent reads exactly what the browser of the same player gets
// over its socket at that moment. It learns nothing before the browser does, and nothing at all of another match.
func TestAgentSeesWhatTheBrowserSees(t *testing.T) {
	if realClock() {
		t.Skip("the agent and the browser look at the same tick only if time is not real")
	}
	inEmptyArena(t, func(t *testing.T, a *arena) {
		alice, bob := a.player("alice"), a.player("bob")
		m := a.startAs([]string{"venice", "ming_china"}, []*player{alice, bob}, "hard", "hard")
		running := a.running(m.ID)
		agents := map[*player]mcptest.Agent{alice: a.eager(a.asAgent(alice, m)), bob: a.eager(a.asAgent(bob, m))}
		for _, tick := range []kernel.Tick{1, 302, 1203} {
			a.reach(running, tick)
			for _, p := range []*player{alice, bob} {
				seat, _ := m.SeatOf(p.user)
				l := a.open(p, m.ID)
				view := l.snapshot()
				report, err := running.ReportSince(t.Context(), kernel.Seat(seat.No), 0, 100) //nolint:gosec // A seat of a match.
				if err != nil {
					t.Fatal(err)
				}
				if err := mcptest.Check(agents[p], mcptest.Seen{Match: string(m.ID), View: view, Report: report, After: 100}); err != nil {
					t.Errorf("%s at tick %d: %v", p.name, tick, err)
				}
				if now := running.Tick(); uint32(now) != view.GetTick() { //nolint:gosec // Small.
					t.Fatalf("the match went on from tick %d to %d, so this compares nothing", view.GetTick(), now)
				}
				l.hangUp()
			}
		}

		// Whoever leaves has nothing more to see, whatever the database still says of the grant.
		lost := agentViews{running: a.app.matches.Match, visits: a.data}
		for what, at := range map[string]mcpserver.Seat{
			"seat 2": {Match: m.ID, User: alice.user, No: 2}, "seat 4": {Match: m.ID, User: alice.user, No: 4}, "nobody": {Match: m.ID, No: 2},
		} {
			_, err := lost.View(t.Context(), at)
			_, err2 := lost.Report(t.Context(), at, 0)
			if !errors.Is(err, mcpserver.ErrNoSeat) || !errors.Is(err2, mcpserver.ErrNoSeat) {
				t.Errorf("%s: %v, %v", what, err, err2)
			}
		}
		for err, want := range map[error]error{
			match.ErrGameOver: mcpserver.ErrNoSeat, match.ErrNoView: mcpserver.ErrNotRunning, match.ErrStopped: mcpserver.ErrNotRunning, io.EOF: io.EOF, nil: nil,
		} {
			if got := viewError(err); !errors.Is(got, want) {
				t.Errorf("%v becomes %v", err, got)
			}
		}
		resting := a.asAgentOfALobby(alice)
		if got, err := agents[alice].Call("list_units", map[string]any{"match_id": resting}); err != nil || !strings.Contains(got.Problem, "not running now") {
			t.Errorf("a match in the lobby: %+v, %v", got, err)
		}
		if got, err := agents[alice].Call("get_events_since", map[string]any{"match_id": resting}); err != nil || !strings.Contains(got.Problem, "not running now") {
			t.Errorf("the events of a match in the lobby: %+v, %v", got, err)
		}
		if trouble := a.trouble(); trouble != "" {
			t.Errorf("the log tells of errors:\n%s", trouble)
		}
	})
}

// asAgentOfALobby lets the agent of a player read a match that has not begun, and returns its ID.
func (a *arena) asAgentOfALobby(p *player) string {
	a.t.Helper()
	rooms := lobby.New(a.data, billing.NewEntitlements(a.data), lobbyConfig(a.set))
	m, err := rooms.Create(a.t.Context(), p.user, lobby.Settings{Name: "Waiting", DurationDays: 7, Seats: 2})
	if err != nil {
		a.t.Fatal(err)
	}
	a.asAgent(p, m)
	return string(m.ID)
}

// agentEndpoint attacks the address for agents, with and without a token that is good.
func agentEndpoint(t *testing.T, a *arena, f *hostile.Forger) {
	if err := billing.NewEntitlements(a.data).Grant(t.Context(), a.mallory.user, billing.MCPAccess, "test", time.Now().Add(-time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	good := a.issuer.Sign(a.issuer.Claims("mallory", arenaAgents, mcpserver.ScopeRead, time.Now()))
	const whoami = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"whoami"}}`
	once := func(token string, body io.Reader) (int, string, http.Header) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), arenaTime)
		defer cancel()
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+a.public.String()+mcpserver.Path, body)
		if err != nil {
			t.Fatal(err)
		}
		r.Header = http.Header{"Authorization": {"Bearer " + token}, "Content-Type": {"application/json"}, "Accept": {"application/json, text/event-stream"}}
		res, err := a.client.Do(r)
		if err != nil {
			return 0, err.Error(), nil // The server may hang up on somebody who still sends.
		}
		defer func() { _ = res.Body.Close() }()
		text, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(text), res.Header
	}
	// call waits as long as the server says if it was too fast. On a real clock that would take too long for the budgets of the seat,
	// so there it is content with being refused by them.
	call := func(token string, body io.ReadSeeker) (int, string) {
		t.Helper()
		for start := time.Now(); ; {
			status, text, h := once(token, body)
			wait := toldToWait(status, text, h)
			if wait == 0 || status == http.StatusOK && !a.fakeTime || !a.comeBack("an agent", start, wait) {
				return status, text
			}
			if _, err := body.Seek(0, io.SeekStart); err != nil {
				t.Fatal(err)
			}
		}
	}
	works := func(when string) {
		t.Helper()
		if status, body := call(good, strings.NewReader(whoami)); status != http.StatusOK || !strings.Contains(body, "game:read") {
			t.Errorf("%s: %d %s", when, status, body)
		}
	}
	works("before")

	// Tokens that anybody can make up. Those with an unknown key must not become requests to the login service.
	start := time.Now()
	_, before := a.issuer.Asked()
	stranger := a.issuer.Key()
	a.issuer.Rotate("other")
	stranger.KeyID = "invented"
	for n := range 300 {
		token := mcptest.Sign("RS256", stranger, a.issuer.Claims("alice", arenaAgents, mcpserver.ScopeRead, time.Now()))
		if n%3 == 0 {
			what, garbage := f.Garbage(hostile.Kinds())
			token = strings.Map(func(r rune) rune { return 'a' + r%26 }, what+string(garbage[:min(len(garbage), 2000)]))
		}
		if status, body := call(token, strings.NewReader(whoami)); status != http.StatusUnauthorized {
			t.Fatalf("token %d: %d %s", n, status, body)
		}
	}
	if _, after := a.issuer.Asked(); after-before > 1+int(time.Since(start)/(10*time.Second)) {
		t.Errorf("300 invented tokens made %d requests to the login service", after-before)
	}
	good = a.issuer.Sign(a.issuer.Claims("mallory", arenaAgents, mcpserver.ScopeRead, time.Now()))
	time.Sleep(11 * time.Second) // Until the new key may be fetched.
	works("after invented tokens")

	// Calls that are no calls.
	for n := range 100 {
		_, body := f.Garbage(hostile.Kinds())
		if n%2 == 0 {
			body = []byte(strings.Replace(whoami, `"whoami"`, fmt.Sprintf("%q", body[:min(len(body), 500)]), 1))
		}
		if status, text := call(good, bytes.NewReader(body)); status >= 500 || status == 0 {
			t.Errorf("%.80q: %d %s", body, status, text)
		}
	}

	// Calls of the tools with a grant for one match and nonsense in every argument. No answer is of the other match.
	reader := a.asAgent(a.mallory, a.attacked, mcpserver.Scopes()[1:]...)
	strong := a.token(a.mallory, mcpserver.Scopes())
	reader.Token = strong
	first, err := reader.Call("list_provinces", map[string]any{"match_id": string(a.attacked.ID), "limit": 1})
	if err != nil || first.Problem != "" {
		t.Fatalf("%+v, %v", first, err)
	}
	for n := range 400 {
		_, garbage := f.Garbage(hostile.Kinds())
		text := string(garbage[:min(len(garbage), 300)])
		values := []any{text, n * 1000003, -n, nil, []any{text}, map[string]any{"match_id": a.other.ID}, true, 1e300, first.Next() + "A", base64.RawURLEncoding.EncodeToString(garbage[:min(len(garbage), 300)])}
		tools := slices.Concat(mcptest.Checked(), []string{"get_rules", "list_matches", "send_message", "get_messages"}, mcptest.Ordering())
		arguments := map[string]any{"match_id": string(a.attacked.ID)}
		for i, name := range []string{"cursor", "limit", "part", "province", "column", "row", "good", "tick", "topic"} {
			if (n>>(i%6))&1 == 0 {
				arguments[name] = values[(n+i)%len(values)]
			}
		}
		if n%4 == 0 {
			arguments["match_id"] = string(a.other.ID)
		}
		tool := tools[n%len(tools)]
		if slices.Contains(mcptest.Ordering(), tool) { // Mostly right, or it would never get past the schema.
			board := mcptest.Board{Own: a.view(a.mallory, a.attacked), Rival: a.view(a.alice, a.attacked)}
			cases := slices.DeleteFunc(mcptest.Cases(), func(c mcptest.Case) bool { return c.Tool != tool })
			with, _ := cases[n%len(cases)].Order(board)
			for i, name := range slices.Sorted(maps.Keys(with)) {
				if (n>>i)&3 == 3 {
					with[name] = values[(n+i)%len(values)]
				}
			}
			with["match_id"], with["dry_run"], with["client_command_id"] = arguments["match_id"], n%3 == 0, orderID(n)
			if n%7 == 0 {
				with["client_command_id"] = text
			}
			arguments = with
		}
		if tool == "send_message" {
			arguments = map[string]any{"match_id": arguments["match_id"], "client_command_id": orderID(n), "to": "everyone", "body": text}
			if n%8 < 4 {
				arguments["to"] = values[n%len(values)]
			}
		}
		body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": arguments}})
		if err != nil {
			t.Fatal(err)
		}
		status, answer := call(strong, bytes.NewReader(body))
		if status != http.StatusOK || strings.Contains(answer, "internal error") || strings.Contains(answer, "Something went wrong") ||
			n%4 == 0 && strings.Contains(answer, `"structuredContent"`) {
			t.Errorf("%s with %v: %d %s", tool, arguments, status, answer)
		}
	}
	works("after nonsense in arguments")

	for _, size := range []int{64<<10 + 1, 16 << 20} {
		if status, text := call(good, bytes.NewReader(make([]byte, size))); status != http.StatusRequestEntityTooLarge && (status != 0 || size < 1<<20) {
			t.Errorf("%d bytes: %d %s", size, status, text)
		}
	}

	// A flood of calls, with every way to be refused. All but a few cost the server no question to the database, and each says when to
	// come back. The agent of another player does not notice.
	paid := a.asAgent(a.alice, a.attacked)
	refused, flood := 0, []string{whoami, "{", strings.Replace(whoami, "whoami", "x", 1), strings.Replace(whoami, `"whoami"`, `"get_grant","arguments":{}`, 1)}
	start = time.Now()
	for n := range 1000 {
		status, text, h := once(good, strings.NewReader(flood[n%len(flood)]))
		if status == http.StatusTooManyRequests {
			refused++
			if !strings.Contains(text, `"too_fast"`) || h.Get("Retry-After") != "1" {
				t.Fatalf("a call too many: %d %s, %v", status, text, h)
			}
		} else if status >= 500 || status == 0 {
			t.Errorf("in a flood: %d %s", status, text)
		}
		if n%250 == 0 {
			if got, err := paid.Call("get_grant", map[string]any{"match_id": string(a.attacked.ID)}); err != nil || got.Problem != "" {
				t.Errorf("another player during a flood: %+v, %v", got, err)
			}
		}
	}
	if most := 1000 - 40 - 4*int(time.Since(start)/time.Second+1); refused < most {
		t.Errorf("%d of 1000 calls were refused, want at least %d", refused, most)
	}
	works("after a flood")
	time.Sleep(11 * time.Second) // All calls are back.

	// Bodies that never end. With a token they take up all calls that mallory may have at once, and nobody else's.
	for _, token := range []string{"invented", good} {
		var slow sync.WaitGroup
		statuses := make(chan int, 20)
		start := time.Now()
		for range cap(statuses) {
			slow.Go(func() {
				conn, err := a.connect(t.Context())
				if err != nil {
					t.Error(err)
					return
				}
				defer func() { _ = conn.Close() }()
				if err := conn.SetDeadline(time.Now().Add(arenaTime)); err != nil {
					t.Error(err)
				}
				go func() {
					_, err := fmt.Fprintf(conn, "POST /mcp HTTP/1.1\r\nHost: localhost:8080\r\nAuthorization: Bearer %s\r\nContent-Length: 1000\r\n\r\n", token)
					// Ends without a limit: the connection has a deadline.
					for err == nil {
						time.Sleep(time.Second)
						_, err = conn.Write([]byte(" "))
					}
				}()
				res, err := http.ReadResponse(bufio.NewReader(conn), nil)
				if err != nil {
					statuses <- 0
					return
				}
				_ = res.Body.Close()
				statuses <- res.StatusCode
			})
		}
		wait.Done(t, 2*arenaTime, "the server to end the bodies", slow.Wait) // Twice, because the connections have a limit themselves.
		close(statuses)
		counted := map[int]int{}
		for status := range statuses {
			counted[status]++
		}
		t.Logf("20 bodies that never end, after %v: %v", time.Since(start), counted)
		if took := time.Since(start); took > 15*time.Second {
			t.Errorf("a body that never ends was read for %v", took)
		}
		if token == good && (counted[http.StatusRequestTimeout] != 4 || counted[http.StatusTooManyRequests] != 16) {
			t.Errorf("answers to slow calls of one player: %v", counted)
		}
		if token != good && counted[http.StatusUnauthorized] != 20 {
			t.Errorf("answers to slow calls without a token: %v", counted)
		}
	}
	works("afterwards")
}
