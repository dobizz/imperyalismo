package main

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	callback = "http://127.0.0.1:9/callback"
	password = "made-up-password"
)

var (
	formAction = regexp.MustCompile(`<form[^>]*\saction="([^"]+)"`)
	hidden     = regexp.MustCompile(`<input type="hidden" name="session_code" value="([^"]+)"`)
)

// person signs in at the pages of Keycloak and allows whatever is asked there.
type person struct {
	t *testing.T
	// consented counts the pages that asked for consent.
	consented int
}

func (p *person) follow(ctx context.Context, address string) (url.Values, error) {
	p.t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: insecure{jar}, CheckRedirect: func(next *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(next.URL.String(), callback) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	method, form := http.MethodGet, url.Values{}
	for range 4 {
		req, err := http.NewRequestWithContext(ctx, method, address, strings.NewReader(form.Encode())) //nolint:gosec // Local Keycloak.
		if err != nil {
			return nil, err
		}
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		res, err := client.Do(req) //nolint:gosec // Local Keycloak.
		if err != nil {
			return nil, err
		}
		page, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil {
			return nil, err
		}
		if back, err := res.Location(); err == nil {
			return back.Query(), nil
		}
		action := formAction.FindSubmatch(page)
		if action == nil {
			return nil, errors.New("Keycloak shows a page without a form: " + res.Status)
		}
		next, err := res.Request.URL.Parse(html.UnescapeString(string(action[1])))
		if err != nil {
			return nil, err
		}
		method, address, form = http.MethodPost, next.String(), url.Values{"username": {"alice"}, "password": {password}}
		if code := hidden.FindSubmatch(page); code != nil {
			p.consented++
			form = url.Values{"session_code": {string(code[1])}, "accept": {"Yes"}}
		}
	}
	return nil, errors.New("the login does not end")
}

// insecure keeps the cookies of Keycloak, which are only for HTTPS, on plain HTTP. Browsers do that for this computer.
type insecure struct{ http.CookieJar }

func (j insecure) SetCookies(u *url.URL, cookies []*http.Cookie) {
	for _, c := range cookies {
		c.Secure = false
	}
	j.CookieJar.SetCookies(u, cookies)
}

type alice struct{ subject string }

// AgentSeat knows no match. Those are for the tests of cmd/gameserver.
func (a alice) AgentSeat(context.Context, store.UserID, string, string) (store.AgentSeat, error) {
	return store.AgentSeat{}, store.ErrNotFound
}

func (a alice) AgentPlaces(context.Context, store.UserID, string) ([]store.AgentPlace, error) {
	return nil, nil
}

// noViews is for a server without matches.
type noViews struct{ mcpserver.Views }

type noOrders struct{ mcpserver.Orders }

type noChats struct{ mcpserver.Chats }

func (a alice) UserOf(_ context.Context, identity store.Identity) (store.User, error) {
	if identity.Subject != a.subject {
		return store.User{}, store.ErrNotFound
	}
	return store.User{ID: "alice", DisplayName: "Alice", Status: store.StatusActive}, nil
}

// TestAgentsSignIn prepares a realm of its own in the local Keycloak, without experimental features, signs a real MCP client in
// there and lets it call a tool of the real endpoint.
func TestAgentsSignIn(t *testing.T) {
	t.Parallel()
	base, _, _ := strings.Cut(cmp.Or(os.Getenv("TEST_OIDC_ISSUER"), "http://localhost:8081/realms/imperyalismo"), "/realms/")
	k, realm := newRealm(t, base)
	issuer := base + "/realms/" + realm
	// Alice has a name and an address, which no agent may learn.
	if _, err := k.call(t.Context(), http.MethodPost, "/users", object{
		"username": "alice", "enabled": true, "email": "alice@example.com", "emailVerified": true, "firstName": "Alice", "lastName": "Dev",
		"credentials": []any{object{"type": "password", "value": password, "temporary": false}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	users, err := k.byName(t.Context(), "/users", "username")
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	game := httptest.NewServer(mux)
	defer game.Close()
	resource := game.URL + mcpserver.Path
	paid := true
	server, err := mcpserver.New(mcpserver.Config{
		URL: resource, Issuer: issuer, PublicURL: "http://localhost:5173", Players: alice{users["alice"]}, Grants: alice{}, Views: noViews{}, Orders: noOrders{}, Chats: noChats{}, Catalogue: mcptest.Catalogue(),
		Budgets: mcptest.Unlimited{}, Log: mcptest.Unlimited{}, Metrics: mcptest.Unlimited{},
		Logger:    slog.New(slog.DiscardHandler),
		HasAccess: func(context.Context, store.UserID, time.Time) (bool, error) { return paid, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	server.Register(mux)

	// The first address is wrong, and the second run must correct it and otherwise change nothing.
	for _, address := range []string{"http://localhost:1/mcp", resource} {
		var out strings.Builder
		if err := run(t.Context(), &out, issuer, env(map[string]string{"MCP_URL": address})); err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(out.String(), "agents: on for "+address+"\n") {
			t.Errorf("printed %q", &out)
		}
	}

	me := &person{t: t}
	login, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		PreregisteredClient: &oauthex.ClientCredentials{ClientID: agentClient}, RedirectURL: callback, RequestRefreshToken: true,
		AuthorizationCodeFetcher: func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			back, err := me.follow(ctx, args.URL)
			if err != nil {
				return nil, err
			}
			return &auth.AuthorizationResult{Code: back.Get("code"), State: back.Get("state"), Iss: back.Get("iss")}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: resource, OAuthHandler: login}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "whoami"})
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := json.Marshal(result.StructuredContent); string(text) != `{"client_id":"imperyalismo-agent","scopes":["game:read"],"untrusted_display_name":{"untrusted_text":"Alice","written_by":"your_player"}}` {
		t.Errorf("whoami = %s", text)
	}
	if me.consented != 1 {
		t.Errorf("asked for consent %d times", me.consented)
	}
	paid = false
	if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "whoami"}); err == nil {
		t.Error("the same token still works after the access has ended")
	}
	paid = true

	source, err := login.TokenSource(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	token, err := source.Token()
	if err != nil {
		t.Fatal(err)
	}
	claims := claimsOf(t, token.AccessToken)
	// Keycloak reads the clock once for each of the two, so a second can begin in between.
	lasts := claims["exp"].(float64) - claims["iat"].(float64)
	if claims["aud"] != resource || claims["typ"] != "Bearer" || claims["azp"] != agentClient || lasts != 300 && lasts != 301 {
		t.Errorf("the access token says %v", claims)
	}
	for _, personal := range []string{"email", "name", "given_name", "family_name", "preferred_username", "realm_access", "resource_access"} {
		if claims[personal] != nil {
			t.Errorf("the access token tells the agent the %s", personal)
		}
	}

	// call returns the status that the endpoint gives a token.
	call := func(raw string) int {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, resource, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header = http.Header{"Authorization": {"Bearer " + raw}, "Content-Type": {"application/json"}, "Accept": {"application/json, text/event-stream"}}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	config := oauth2.Config{ClientID: agentClient, RedirectURL: callback, Endpoint: oauth2.Endpoint{
		AuthURL: issuer + "/protocol/openid-connect/auth", TokenURL: issuer + "/protocol/openid-connect/token", AuthStyle: oauth2.AuthStyleInParams,
	}}
	signIn := func(scopes ...string) *oauth2.Token {
		t.Helper()
		config.Scopes = scopes
		verifier := oauth2.GenerateVerifier()
		back, err := me.follow(t.Context(), config.AuthCodeURL("x", oauth2.S256ChallengeOption(verifier)))
		if err != nil {
			t.Fatal(err)
		}
		token, err := config.Exchange(t.Context(), back.Get("code"), oauth2.VerifierOption(verifier))
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	good := signIn("openid", mcpserver.ScopeRead)
	id, _ := good.Extra("id_token").(string)
	for what, c := range map[string]struct {
		token string
		want  int
	}{
		"access token":              {good.AccessToken, http.StatusOK},
		"ID token":                  {id, http.StatusUnauthorized},
		"refresh token":             {good.RefreshToken, http.StatusUnauthorized},
		"login without game scopes": {signIn("openid").AccessToken, http.StatusUnauthorized}, // So without the audience.
		"another game scope":        {signIn(mcpserver.ScopeChat).AccessToken, http.StatusForbidden},
	} {
		if got := call(c.token); got != c.want || c.token == "" {
			t.Errorf("%s: status = %d, want %d", what, got, c.want)
		}
	}

	refresh := &oauth2.Token{RefreshToken: good.RefreshToken}
	if again, err := config.TokenSource(t.Context(), refresh).Token(); err != nil || call(again.AccessToken) != http.StatusOK {
		t.Errorf("after a refresh: %v", err)
	}
	if _, err := config.TokenSource(t.Context(), refresh).Token(); err == nil {
		t.Error("a refresh token works twice")
	}
	if back, err := me.follow(t.Context(), config.AuthCodeURL("x")); err != nil || back.Get("error") != "invalid_request" {
		t.Errorf("a login without PKCE: %v, %v", back, err)
	}
}

func claimsOf(t *testing.T, raw string) map[string]any {
	t.Helper()
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("a token with %d parts", len(parts))
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatal(err)
	}
	return claims
}

// The local realm must have what this command would set up for the address in .env.example.
func TestLocalRealmIsReadyForAgents(t *testing.T) {
	t.Parallel()
	const resource = "http://localhost:8080/mcp"
	text, err := os.ReadFile("../../../.env.example")
	if err != nil || !strings.Contains(string(text), "\n#MCP_URL="+resource+"\n") {
		t.Errorf(".env.example has another address, %v", err)
	}
	text, err = os.ReadFile("../../../deploy/keycloak/realm-imperyalismo.json")
	if err != nil {
		t.Fatal(err)
	}
	var realm map[string]any
	if err := json.Unmarshal(text, &realm); err != nil {
		t.Fatal(err)
	}
	want := realmForAgents()
	want["clientProfiles"] = object{"profiles": []any{pkceProfile()}}
	want["clientPolicies"] = object{"policies": []any{pkceForPublicClients()}}
	for key, value := range want {
		if !same(realm[key], value) {
			t.Errorf("%s = %v, want %v", key, realm[key], value)
		}
	}
	find := func(list, name, value string) any {
		all, _ := realm[list].([]any)
		i := slices.IndexFunc(all, func(thing any) bool { return thing.(object)[name] == value })
		if i < 0 {
			t.Fatalf("no %s %s", list, value)
		}
		return all[i]
	}
	if got := find("clients", "clientId", agentClient); !same(got, clientForAgents()) {
		t.Errorf("client = %v, want %v", got, clientForAgents())
	}
	for _, name := range mcpserver.Scopes() {
		if got := find("clientScopes", "name", name); !same(got, scopeForAgents(name, resource)) || consent[name] == "" {
			t.Errorf("scope = %v, want %v", got, scopeForAgents(name, resource))
		}
	}
	// A file with scopes replaces those that Keycloak has by itself. Without this one no token has a subject.
	for _, name := range []string{"basic", "email", "offline_access"} {
		find("clientScopes", "name", name)
	}
	// Nor does it give this one its role, and without that nobody may stay signed in, which all known clients ask for.
	if want := []any{object{"clientScope": "offline_access", "roles": []any{"offline_access"}}}; !same(realm["scopeMappings"], want) {
		t.Errorf("scopeMappings = %v, want %v", realm["scopeMappings"], want)
	}
}

func same(a, b any) bool {
	plain := func(v any) (p any) {
		text, _ := json.Marshal(v)
		_ = json.Unmarshal(text, &p)
		return p
	}
	return reflect.DeepEqual(plain(a), plain(b))
}

// Whatever Keycloak refuses, the command says so and stops.
func TestAgentsErrors(t *testing.T) {
	t.Parallel()
	existing := map[string]string{
		"GET /client-scopes":                            `[{"id":"s1","name":"game:read"},{"id":"s2","name":"profile"}]`,
		"GET /client-scopes/s1/protocol-mappers/models": `[]`,
		"GET /default-optional-client-scopes":           `[{"id":"s1","name":"game:read"}]`,
		"GET /clients":                                  `[{"id":"c1","clientId":"imperyalismo-agent"}]`,
		"GET /client-policies/profiles":                 `{"profiles":[{"name":"by hand"}]}`,
		"GET /client-policies/policies":                 `{"policies":[{"name":"public-clients-use-pkce"}]}`,
	}
	try := func(refuse string) (seen map[string]string, err error) {
		seen = map[string]string{}
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			what := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/admin/realms/game")
			switch {
			case strings.HasSuffix(r.URL.Path, "/token"):
				_, _ = io.WriteString(w, `{"access_token":"t"}`)
			case strings.Contains(what, "/identity-provider/"):
				w.WriteHeader(http.StatusNotFound)
			default:
				seen[what] = string(body)
				if what == refuse {
					w.WriteHeader(http.StatusBadRequest)
				}
				_, _ = io.WriteString(w, existing[what])
			}
		}))
		defer s.Close()
		err = run(t.Context(), io.Discard, s.URL+"/realms/game", env(map[string]string{"MCP_URL": "http://localhost:8080/mcp"}))
		return seen, err
	}
	seen, err := try("")
	if err != nil {
		t.Fatal(err)
	}
	if got := seen["PUT /client-policies/profiles"]; !strings.Contains(got, "by hand") || !strings.Contains(got, "pkce-enforcer") {
		t.Errorf("profiles = %s, want the one that was there too", got)
	}
	if got := seen["PUT /client-policies/policies"]; strings.Count(got, `"name"`) != 1 {
		t.Errorf("policies = %s, want one", got)
	}
	if got := seen["PUT /clients/c1"]; strings.Contains(got, "redirectUris") || !strings.Contains(got, "S256") {
		t.Errorf("client = %s", got)
	}
	for _, request := range slices.Sorted(maps.Keys(seen)) {
		if _, err := try(request); err == nil || !strings.Contains(err.Error(), "set up agents") {
			t.Errorf("Keycloak refuses %s: %v", request, err)
		}
	}
	if err := run(t.Context(), io.Discard, "http://localhost:1/realms/x", env(map[string]string{"MCP_URL": "play.example"})); err == nil || !strings.Contains(err.Error(), "MCP_URL") {
		t.Errorf("a wrong address: %v", err)
	}
}
