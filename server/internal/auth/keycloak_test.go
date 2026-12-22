package auth

import (
	"bytes"
	"cmp"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

var formAction = regexp.MustCompile(`<form[^>]*\saction="([^"]+)"`)

// TestKeycloakLogin signs in as alice at the real login page of the local Keycloak.
func TestKeycloakLogin(t *testing.T) {
	t.Parallel()
	issuer := cmp.Or(os.Getenv("TEST_OIDC_ISSUER"), "http://localhost:8081/realms/imperyalismo")
	client := &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	request := func(method, target string, form url.Values, cookies []*http.Cookie) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, target, strings.NewReader(form.Encode())) //nolint:gosec // Local Keycloak.
		if err != nil {
			t.Fatal(err)
		}
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		res, err := client.Do(req) //nolint:gosec // Local Keycloak.
		if err != nil {
			if os.Getenv("CI") == "" {
				t.Skipf("Keycloak is not reachable; run `make up`: %v", err)
			}
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		return res
	}
	if res := request(http.MethodGet, issuer, nil, nil); res.StatusCode != http.StatusOK {
		t.Fatalf("issuer answered %d", res.StatusCode)
	}

	// The realm accepts only this address, matching deploy/keycloak/realm-imperyalismo.json.
	g := &game{t: t, pool: storetest.New(t), mux: http.NewServeMux(), log: &bytes.Buffer{}}
	g.issuer = &fakeIssuer{}
	g.auth = New(Config{Issuer: issuer, ClientID: "imperyalismo-server", ClientSecret: "local-dev-only", PublicURL: "http://localhost:5173"}, //nolint:gosec // Local container password.
		store.New(g.pool), slog.New(slog.NewTextHandler(g.log, nil)))
	g.auth.Register(g.mux)
	b := g.browser()

	loginURL, err := b.do(http.MethodGet, "/api/auth/login?return_to=/lobby").Location()
	if err != nil {
		t.Fatal(err)
	}
	page := request(http.MethodGet, loginURL.String(), nil, nil)
	body, err := io.ReadAll(page.Body)
	if err != nil {
		t.Fatal(err)
	}
	action := formAction.FindSubmatch(body)
	if action == nil {
		t.Fatalf("no login form in the page, status %d: %s", page.StatusCode, g.log)
	}
	credentials := url.Values{"username": {"alice"}, "password": {"password"}}
	callback, err := request(http.MethodPost, html.UnescapeString(string(action[1])), credentials, page.Cookies()).Location()
	if err != nil {
		t.Fatalf("Keycloak did not return to the game: %v", err)
	}
	answer := callbackPath + "?" + callback.RawQuery
	attemptCookie := b.cookies["login"]
	if got := b.do(http.MethodGet, answer).Header.Get("Location"); got != "/lobby" {
		t.Fatalf("login ended at %q: %s", got, g.log)
	}
	user, err := g.auth.store.SessionUser(t.Context(), hashToken(b.cookies["session"]), time.Now())
	if err != nil || user.Email != "alice@example.com" {
		t.Errorf("signed in as %+v, %v", user, err)
	}

	again := g.browser()
	again.cookies["login"] = attemptCookie
	if got := again.do(http.MethodGet, answer).Header.Get("Location"); got != "/?login=failed" {
		t.Errorf("Keycloak accepted a code twice, login ended at %q", got)
	}
}
