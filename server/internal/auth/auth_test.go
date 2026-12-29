package auth

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

// game is the server under test together with its issuer.
type game struct {
	t      *testing.T
	auth   *Auth
	mux    *http.ServeMux
	issuer *fakeIssuer
	pool   *pgxpool.Pool
	log    *bytes.Buffer
	clock  time.Time
}

func newGame(t *testing.T, publicURL string) *game {
	t.Helper()
	g := &game{t: t, issuer: newFakeIssuer(t), pool: storetest.New(t), mux: http.NewServeMux(), log: &bytes.Buffer{}, clock: time.Now()}
	g.auth = New(Config{Issuer: g.issuer.URL, ClientID: testClient, ClientSecret: testClientSecret, PublicURL: publicURL},
		store.New(g.pool), slog.New(slog.NewTextHandler(g.log, nil)))
	g.auth.now = func() time.Time { return g.clock }
	g.auth.Register(g.mux)
	return g
}

// browser keeps cookies by name. A standard cookie jar would refuse Secure cookies over plain HTTP.
type browser struct {
	g       *game
	cookies map[string]string
}

func (g *game) browser() *browser { return &browser{g, map[string]string{}} }

func (b *browser) do(method, target string) *http.Response {
	b.g.t.Helper()
	return b.send(method, target, "")
}

func (b *browser) send(method, target, body string) *http.Response {
	b.g.t.Helper()
	req := httptest.NewRequestWithContext(b.g.t.Context(), method, target, strings.NewReader(body))
	req.Header.Set("User-Agent", "Test browser")
	for name, value := range b.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value}) //nolint:gosec // A request cookie has no flags.
	}
	rec := httptest.NewRecorder()
	b.g.mux.ServeHTTP(rec, req)
	res := rec.Result()
	for _, c := range res.Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c.Value
		}
	}
	return res
}

// startLogin opens the login page and returns its address.
func (b *browser) startLogin(query string) *url.URL {
	b.g.t.Helper()
	res := b.do(http.MethodGet, "/api/auth/login"+query)
	loginURL, err := res.Location()
	if err != nil || !strings.HasPrefix(loginURL.String(), b.g.issuer.URL+"/auth?") {
		b.g.t.Fatalf("login answered %d to %v", res.StatusCode, loginURL)
	}
	return loginURL
}

func (b *browser) finishLogin(loginURL *url.URL, code string) *http.Response {
	b.g.t.Helper()
	return b.do(http.MethodGet, callbackPath+"?"+url.Values{"state": {loginURL.Query().Get("state")}, "code": {code}}.Encode())
}

func (b *browser) signIn() {
	b.g.t.Helper()
	loginURL := b.startLogin("")
	if res := b.finishLogin(loginURL, b.g.issuer.approve(loginURL)); res.Header.Get("Location") != "/" {
		b.g.t.Fatalf("login ended at %q: %s", res.Header.Get("Location"), b.g.log)
	}
}

func (b *browser) wantStatus(what, method, target string, want int) *http.Response {
	b.g.t.Helper()
	res := b.do(method, target)
	if res.StatusCode != want {
		b.g.t.Errorf("%s: status = %d, want %d", what, res.StatusCode, want)
	}
	return res
}

// wantBody checks the whole answer to a request.
func (b *browser) wantBody(what, method, target, want string) {
	b.g.t.Helper()
	body, err := io.ReadAll(b.wantStatus(what, method, target, http.StatusOK).Body)
	if got := strings.TrimSpace(string(body)); err != nil || got != want {
		b.g.t.Errorf("%s: answer = %s, %v, want %s", what, got, err, want)
	}
}

// wantAnswer sends a body, and checks the status and the error code, if any.
func (b *browser) wantAnswer(what, method, target, body string, status int, code string) {
	b.g.t.Helper()
	res := b.send(method, target, body)
	var answer struct{ Error string }
	_ = json.NewDecoder(res.Body).Decode(&answer) // Not every answer has a body.
	if res.StatusCode != status || answer.Error != code {
		b.g.t.Errorf("%s: answer = %d %q, want %d %q", what, res.StatusCode, answer.Error, status, code)
	}
}

func (b *browser) sessions() (list []sessionView) {
	b.g.t.Helper()
	res := b.wantStatus("list sessions", http.MethodGet, "/api/auth/sessions", http.StatusOK)
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
		b.g.t.Fatal(err)
	}
	return list
}

func TestLogin(t *testing.T) {
	t.Parallel()
	for _, site := range []struct{ publicURL, prefix string }{{"https://play.example", "__Host-"}, {"http://localhost:5173", ""}} {
		t.Run(site.publicURL, func(t *testing.T) {
			t.Parallel()
			g := newGame(t, site.publicURL)
			b := g.browser()
			loginURL := b.startLogin("?provider=google&return_to=/lobby?tab%3Dmine")
			q := loginURL.Query()
			if q.Get("kc_idp_hint") != "google" || q.Get("redirect_uri") != site.publicURL+callbackPath ||
				q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" {
				t.Errorf("login request = %v", q)
			}
			res := b.finishLogin(loginURL, g.issuer.approve(loginURL))
			if got := res.Header.Get("Location"); got != "/lobby?tab=mine" {
				t.Errorf("returned to %q: %s", got, g.log)
			}
			var session *http.Cookie
			for _, c := range res.Cookies() {
				if c.Name == site.prefix+"session" {
					session = c
				}
			}
			if session == nil {
				t.Fatal("no session cookie")
			}
			if !session.HttpOnly || session.Secure != (site.prefix != "") || session.SameSite != http.SameSiteLaxMode ||
				session.Path != "/" || session.Domain != "" || session.MaxAge != 30*24*60*60 {
				t.Errorf("session cookie = %+v", session)
			}
			if _, left := b.cookies[site.prefix+"login"]; left {
				t.Error("the login cookie was kept")
			}

			var stored []byte
			var email string
			if err := g.pool.QueryRow(t.Context(), "SELECT token_hash, email FROM sessions JOIN users ON id = user_id").Scan(&stored, &email); err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(stored, []byte(session.Value)) || !bytes.Equal(stored, hashToken(session.Value)) {
				t.Error("the session is not stored as a hash of its token")
			}
			if email != "alice@example.com" {
				t.Errorf("email = %q", email)
			}
			if strings.Contains(g.log.String(), session.Value) {
				t.Error("the session token was logged")
			}
		})
	}
}

func TestLoginRejections(t *testing.T) {
	t.Parallel()
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	g := newGame(t, "https://play.example")
	normal := func(b *browser, u *url.URL) *http.Response { return b.finishLogin(u, g.issuer.approve(u)) }
	withClaim := func(name string, value any) func(*browser, *url.URL) *http.Response {
		return func(b *browser, u *url.URL) *http.Response {
			g.issuer.claims = map[string]any{name: value}
			return normal(b, u)
		}
	}
	answer := func(query url.Values) func(*browser, *url.URL) *http.Response {
		return func(b *browser, u *url.URL) *http.Response {
			query.Set("state", u.Query().Get("state"))
			return b.do(http.MethodGet, callbackPath+"?"+query.Encode())
		}
	}
	tests := []struct {
		name   string
		finish func(*browser, *url.URL) *http.Response
		want   string
	}{
		{"wrong state", func(b *browser, u *url.URL) *http.Response {
			return b.do(http.MethodGet, callbackPath+"?state=wrong&code="+g.issuer.approve(u))
		}, "failed"},
		{"another browser", func(_ *browser, u *url.URL) *http.Response {
			return g.browser().finishLogin(u, g.issuer.approve(u))
		}, "failed"},
		{"damaged login cookie", func(b *browser, u *url.URL) *http.Response {
			b.cookies["__Host-login"] = "%%%"
			return normal(b, u)
		}, "failed"},
		{"login cookie without a state", func(b *browser, _ *url.URL) *http.Response {
			b.cookies["__Host-login"] = base64.RawURLEncoding.EncodeToString([]byte("{}"))
			return b.do(http.MethodGet, callbackPath+"?code=x")
		}, "failed"},
		{"another login's PKCE verifier", func(b *browser, u *url.URL) *http.Response {
			q := u.Query()
			q.Set("code_challenge", "other")
			return b.finishLogin(u, g.issuer.approve(&url.URL{RawQuery: q.Encode()}))
		}, "failed"},
		{"reused code", func(b *browser, u *url.URL) *http.Response {
			cookie, code := b.cookies["__Host-login"], g.issuer.approve(u)
			if res := b.finishLogin(u, code); res.Header.Get("Location") != "/" {
				t.Fatalf("first use ended at %q", res.Header.Get("Location"))
			}
			b.cookies = map[string]string{"__Host-login": cookie}
			return b.finishLogin(u, code)
		}, "failed"},
		{"wrong nonce", withClaim("nonce", "other"), "failed"},
		{"wrong audience", withClaim("aud", "other"), "failed"},
		{"wrong issuer", withClaim("iss", "https://evil.example"), "failed"},
		{"expired token", withClaim("exp", time.Now().Add(-time.Hour).Unix()), "failed"},
		{"claims of the wrong type", withClaim("email", 5), "failed"},
		{"wrong signature", func(b *browser, u *url.URL) *http.Response {
			g.issuer.signWith = otherKey
			return normal(b, u)
		}, "failed"},
		{"no ID token", func(b *browser, u *url.URL) *http.Response {
			g.issuer.noIDToken = true
			return normal(b, u)
		}, "failed"},
		{"cancelled", answer(url.Values{"error": {"access_denied"}}), "cancelled"},
		{"refused by the issuer", answer(url.Values{"error": {"server_error"}}), "failed"},
		{"database refuses", withClaim("sub", ""), "failed"},
		{"account that is gone", func(b *browser, u *url.URL) *http.Response {
			if _, err := g.pool.Exec(t.Context(), "UPDATE users SET status = 'deleted'"); err != nil {
				t.Fatal(err)
			}
			return normal(b, u)
		}, "blocked"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g.issuer.claims, g.issuer.signWith, g.issuer.noIDToken = map[string]any{}, g.issuer.key, false
			b := g.browser()
			res := tt.finish(b, b.startLogin(""))
			if got := res.Header.Get("Location"); got != "/?login="+tt.want {
				t.Errorf("ended at %q, want reason %q", got, tt.want)
			}
			if b.cookies["__Host-session"] != "" {
				t.Error("a session was created")
			}
		})
	}
	if strings.Contains(g.log.String(), testClientSecret) {
		t.Error("the client secret was logged")
	}
}

func TestUnverifiedEmailIsIgnored(t *testing.T) {
	t.Parallel()
	g := newGame(t, "https://play.example")
	g.issuer.claims = map[string]any{"email_verified": false}
	g.browser().signIn()
	var known bool
	if err := g.pool.QueryRow(t.Context(), "SELECT email IS NOT NULL FROM users").Scan(&known); err != nil || known {
		t.Errorf("unverified address stored = %v, %v", known, err)
	}
}

func TestIssuerDown(t *testing.T) {
	t.Parallel()
	g := newGame(t, "https://play.example")
	issuer := g.auth.provider.cfg.Issuer
	g.auth.provider.cfg.Issuer = "http://127.0.0.1:1"
	b := g.browser()
	if got := b.do(http.MethodGet, "/api/auth/login").Header.Get("Location"); got != "/?login=unavailable" {
		t.Errorf("ended at %q", got)
	}
	if _, _, err := g.auth.provider.exchange(t.Context(), attempt{}, "code"); err == nil {
		t.Error("exchange worked without an issuer")
	}
	if got := g.auth.provider.logoutURL(t.Context()); got != "" {
		t.Errorf("logout URL = %q", got)
	}
	g.auth.provider.cfg.Issuer = issuer
	b.signIn() // Works as soon as the issuer is back.

	g.issuer.Close()
	loginURL := b.startLogin("")
	if got := b.finishLogin(loginURL, "code").Header.Get("Location"); got != "/?login=failed" {
		t.Errorf("exchange with a stopped issuer ended at %q", got)
	}
}

func TestLoginRefusesUnknownProvider(t *testing.T) {
	t.Parallel()
	b := newGame(t, "https://play.example").browser()
	b.wantStatus("unknown provider", http.MethodGet, "/api/auth/login?provider=evil", http.StatusBadRequest)
}

func TestSessionLifecycle(t *testing.T) {
	t.Parallel()
	g := newGame(t, "https://play.example")
	laptop, phone, stranger := g.browser(), g.browser(), g.browser()
	stranger.wantStatus("no session", http.MethodGet, "/api/auth/sessions", http.StatusUnauthorized)
	laptop.signIn()
	phone.signIn()
	g.issuer.claims = map[string]any{"sub": "bob-id"}
	stranger.signIn()

	list := phone.sessions()
	if len(list) != 2 || !list[0].Current || list[1].Current || list[0].UserAgent != "Test browser" {
		t.Fatalf("sessions = %+v", list)
	}
	laptopSession := "/api/auth/sessions/" + list[1].ID
	stranger.wantStatus("revoking another player's session", http.MethodDelete, laptopSession, http.StatusNotFound)
	phone.wantStatus("damaged ID", http.MethodDelete, "/api/auth/sessions/%25", http.StatusNotFound)
	laptop.wantStatus("before revoking", http.MethodGet, "/api/auth/sessions", http.StatusOK)
	phone.wantStatus("revoking", http.MethodDelete, laptopSession, http.StatusNoContent)
	laptop.wantStatus("revoked session", http.MethodGet, "/api/auth/sessions", http.StatusUnauthorized)

	token := phone.cookies["__Host-session"]
	res := phone.wantStatus("logout", http.MethodPost, "/api/auth/logout", http.StatusOK)
	var next struct{ Redirect string }
	if err := json.NewDecoder(res.Body).Decode(&next); err != nil {
		t.Fatal(err)
	}
	if want := g.issuer.URL + "/logout?client_id=game&post_logout_redirect_uri=https%3A%2F%2Fplay.example%2F"; next.Redirect != want {
		t.Errorf("redirect = %q, want %q", next.Redirect, want)
	}
	if _, kept := phone.cookies["__Host-session"]; kept {
		t.Error("the session cookie was kept")
	}
	phone.cookies["__Host-session"] = token
	phone.wantStatus("stolen cookie after logout", http.MethodGet, "/api/auth/sessions", http.StatusUnauthorized)
	phone.wantStatus("logging out twice", http.MethodPost, "/api/auth/logout", http.StatusOK)

	g.clock = g.clock.Add(sessionTimeout + time.Second)
	stranger.wantStatus("expired session", http.MethodGet, "/api/auth/sessions", http.StatusUnauthorized)
}

func TestCurrentSession(t *testing.T) {
	t.Parallel()
	g := newGame(t, "https://play.example")
	b := g.browser()
	b.wantBody("signed out", http.MethodGet, "/api/auth/session", `{"user":null}`)
	b.signIn()
	b.wantBody("signed in", http.MethodGet, "/api/auth/session", `{"user":{"display_name":"","email":"alice@example.com","moderator":false}}`)
	b.do(http.MethodPost, "/api/auth/logout")
	b.cookies["__Host-session"] = "forged"
	b.wantBody("forged cookie", http.MethodGet, "/api/auth/session", `{"user":null}`)
}

func TestLogoutWithoutIssuerPage(t *testing.T) {
	t.Parallel()
	g := newGame(t, "https://play.example")
	g.issuer.noEndPoint = true
	res := g.browser().do(http.MethodPost, "/api/auth/logout")
	var body bytes.Buffer
	if _, err := body.ReadFrom(res.Body); err != nil || strings.TrimSpace(body.String()) != `{"redirect":"/"}` {
		t.Errorf("logout = %s, %v", &body, err)
	}
}

func TestDatabaseFailure(t *testing.T) {
	t.Parallel()
	g := newGame(t, "https://play.example")
	b := g.browser()
	b.signIn()
	id := b.sessions()[0].ID
	for table, requests := range map[string][][2]string{
		"sessions": {{http.MethodGet, "/api/auth/session"}, {http.MethodGet, "/api/auth/sessions"}, {http.MethodDelete, "/api/auth/sessions/" + id}, {http.MethodPost, "/api/auth/logout"}},
	} {
		loginURL := b.startLogin("")
		if _, err := g.pool.Exec(t.Context(), "ALTER TABLE "+table+" RENAME TO gone"); err != nil {
			t.Fatal(err)
		}
		for _, r := range requests {
			b.wantStatus(r[0]+" "+r[1], r[0], r[1], http.StatusInternalServerError)
		}
		if got := b.finishLogin(loginURL, g.issuer.approve(loginURL)).Header.Get("Location"); got != "/?login=failed" {
			t.Errorf("login ended at %q", got)
		}
	}
	// The handlers behind RequireUser must report failures of their own queries too.
	for name, handler := range map[string]UserHandler{"list": g.auth.listSessions, "revoke": g.auth.revokeSession} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		req.SetPathValue("id", id)
		handler(rec, req, store.User{ID: "00000000-0000-4000-8000-000000000000"})
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("%s: status = %d", name, rec.Code)
		}
	}
}

func TestLocalPath(t *testing.T) {
	for path, want := range map[string]string{
		"/lobby?a=b#c": "/lobby?a=b#c", "/": "/",
		"": "/", "lobby": "/", "//evil.example": "/", "/\\evil.example": "/", "https://evil.example": "/",
		"/\t/evil.example": "/", "javascript:alert(1)": "/", "/%zz": "/",
	} {
		if got := localPath(path); got != want {
			t.Errorf("localPath(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestUserAgentIsBounded(t *testing.T) {
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	r.Header.Set("User-Agent", "\xff\x00"+strings.Repeat("é", 500))
	if got := userAgent(r); got != strings.Repeat("é", 200) {
		t.Errorf("userAgent() = %q", got)
	}
}

// A player whom a sanction bars can sign in only to read why and to appeal. Everything else answers as if nobody was signed in, and
// it ends by itself.
func TestBarredPlayer(t *testing.T) {
	t.Parallel()
	g := newGame(t, "https://play.example")
	g.mux.HandleFunc("GET /standing", g.auth.RequireAccount(func(w http.ResponseWriter, _ *http.Request, user store.User) {
		_, _ = io.WriteString(w, user.Status)
	}))
	exec := func(sql string) {
		t.Helper()
		if _, err := g.pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	old := g.browser()
	old.signIn()
	old.wantBody("before", http.MethodGet, "/standing", "active")
	exec("INSERT INTO sanctions (user_id, kind, reason, ends_at) SELECT id, 'suspension', 'x', now() + interval '1 day' FROM users")

	fresh := g.browser()
	loginURL := fresh.startLogin("")
	if got := fresh.finishLogin(loginURL, g.issuer.approve(loginURL)).Header.Get("Location"); got != "/?login=blocked" {
		t.Errorf("login ended at %q", got)
	}
	for name, b := range map[string]*browser{"old": old, "fresh": fresh} {
		b.wantBody(name, http.MethodGet, "/standing", "suspended")
		b.wantBody(name, http.MethodGet, "/api/auth/session", `{"user":null,"barred":true}`)
		for _, route := range [][2]string{
			{http.MethodGet, "/api/auth/sessions"},
			{http.MethodGet, "/api/account/export"},
			{http.MethodPut, "/api/account/name"},
			{http.MethodPost, "/api/account/delete"},
		} {
			b.wantAnswer(name+" "+route[1], route[0], route[1], "{}", http.StatusUnauthorized, "not_signed_in")
		}
	}
	token := fresh.cookies["__Host-session"]
	fresh.wantStatus("signing out", http.MethodPost, "/api/auth/logout", http.StatusOK)
	fresh.cookies["__Host-session"] = token
	fresh.wantStatus("the session is over", http.MethodGet, "/standing", http.StatusUnauthorized)

	exec("INSERT INTO sanctions (user_id, kind, reason) SELECT id, 'ban', 'x' FROM users")
	old.wantBody("a ban counts for more", http.MethodGet, "/standing", "banned")
	exec("UPDATE sanctions SET lifted_at = now() WHERE kind = 'ban'")
	exec("UPDATE sanctions SET starts_at = now() - interval '2 days', ends_at = now() - interval '1 second' WHERE kind = 'suspension'")
	old.wantBody("after the end", http.MethodGet, "/standing", "active")
	old.wantStatus("after the end", http.MethodGet, "/api/auth/sessions", http.StatusOK)

	exec("UPDATE users SET status = 'deleted'")
	old.wantStatus("an account that is gone", http.MethodGet, "/standing", http.StatusUnauthorized)
	g.pool.Close()
	old.wantStatus("without the database", http.MethodGet, "/standing", http.StatusInternalServerError)
}
