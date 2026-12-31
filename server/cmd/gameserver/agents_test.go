package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/hostile"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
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

	// whoami connects as an agent and calls the only tool.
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
		if len(tools.Tools) != 1 { // Those of a match come with P12-04.
			t.Errorf("%d tools", len(tools.Tools))
		}
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "whoami"})
		if err != nil {
			return "", err
		}
		text, err := json.Marshal(result.StructuredContent)
		return string(text), err
	}
	const answer = `{"display_name":"Alice","scopes":["game:read"]}`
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

// agentEndpoint attacks the address for agents, with and without a token that is good.
func agentEndpoint(t *testing.T, a *arena, f *hostile.Forger) {
	if err := billing.NewEntitlements(a.data).Grant(t.Context(), a.mallory.user, billing.MCPAccess, "test", time.Now().Add(-time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	good := a.issuer.Sign(a.issuer.Claims("mallory", arenaAgents, mcpserver.ScopeRead, time.Now()))
	const whoami = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"whoami"}}`
	call := func(token string, body io.Reader) (int, string) {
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
			return 0, err.Error() // The server may hang up on somebody who still sends.
		}
		defer func() { _ = res.Body.Close() }()
		text, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(text)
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
	for _, size := range []int{64<<10 + 1, 16 << 20} {
		if status, text := call(good, bytes.NewReader(make([]byte, size))); status != http.StatusRequestEntityTooLarge && (status != 0 || size < 1<<20) {
			t.Errorf("%d bytes: %d %s", size, status, text)
		}
	}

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
				go func() {
					_, err := fmt.Fprintf(conn, "POST /mcp HTTP/1.1\r\nHost: localhost:8080\r\nAuthorization: Bearer %s\r\nContent-Length: 1000\r\n\r\n", token)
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
		slow.Wait()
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
