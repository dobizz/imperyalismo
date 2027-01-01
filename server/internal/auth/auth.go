package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const (
	callbackPath = "/api/auth/callback"
	// loginTimeout is how long a player may take on the login page.
	loginTimeout = 15 * time.Minute
	// sessionTimeout is how long a browser stays signed in.
	sessionTimeout = 30 * 24 * time.Hour
)

// Config describes the OIDC client.
type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	// PublicURL is the address of the game in the browser, such as "https://play.example", without
	// a slash at the end.
	PublicURL string
}

// Auth signs players in and knows who sent a request.
type Auth struct {
	store    *store.Store
	provider *provider
	logger   *slog.Logger
	secure   bool
	now      func() time.Time
}

// New returns an Auth. It does not contact the issuer yet.
func New(cfg Config, s *store.Store, logger *slog.Logger) *Auth {
	return &Auth{
		store:    s,
		provider: newProvider(cfg),
		logger:   logger,
		secure:   strings.HasPrefix(cfg.PublicURL, "https://"),
		now:      time.Now,
	}
}

// Register adds the routes for signing in, managing sessions and managing the account.
func (a *Auth) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/login", a.login)
	mux.HandleFunc("GET "+callbackPath, a.callback)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	mux.HandleFunc("GET /api/auth/session", a.currentSession)
	mux.HandleFunc("GET /api/auth/sessions", a.RequireUser(a.listSessions))
	mux.HandleFunc("DELETE /api/auth/sessions/{id}", a.RequireUser(a.revokeSession))
	mux.HandleFunc("PUT /api/account/name", a.RequireUser(a.setName))
	mux.HandleFunc("GET /api/account/export", a.RequireUser(a.exportAccount))
	mux.HandleFunc("POST /api/account/delete", a.RequireUser(a.deleteAccount))
}

// attempt is one login in progress. The browser keeps it in a cookie, which ties the answer from
// the issuer to the browser that asked.
type attempt struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	ReturnTo string `json:"r"`
}

var providerHints = map[string]bool{"": true, "google": true, "microsoft": true, "apple": true}

// login sends the browser to the login page.
func (a *Auth) login(w http.ResponseWriter, r *http.Request) {
	hint := r.URL.Query().Get("provider")
	if !providerHints[hint] {
		writeError(w, http.StatusBadRequest, "unknown_provider")
		return
	}
	try := attempt{
		State:    rand.Text(),
		Nonce:    rand.Text(),
		Verifier: oauth2.GenerateVerifier(),
		ReturnTo: localPath(r.URL.Query().Get("return_to")),
	}
	target, err := a.provider.loginURL(r.Context(), try, hint)
	if err != nil {
		a.fail(w, r, "unavailable", err)
		return
	}
	encoded, err := json.Marshal(try)
	if err != nil {
		a.fail(w, r, "failed", err)
		return
	}
	a.setCookie(w, a.loginCookie(), base64.RawURLEncoding.EncodeToString(encoded), loginTimeout)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// callback receives the browser back from the login page and signs the player in.
func (a *Auth) callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	try, ok := a.readAttempt(r)
	a.clearCookie(w, a.loginCookie()) // An attempt is good for one answer.
	query := r.URL.Query()
	if !ok || subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(try.State)) != 1 {
		a.fail(w, r, "failed", errors.New("the answer does not belong to a login from this browser"))
		return
	}
	if code := query.Get("error"); code != "" {
		reason := "failed"
		if code == "access_denied" {
			reason = "cancelled"
		}
		a.fail(w, r, reason, errors.New("the issuer refused the login"))
		return
	}
	identity, email, err := a.provider.exchange(r.Context(), try, query.Get("code"))
	if err != nil {
		a.fail(w, r, "failed", err)
		return
	}
	user, err := a.store.SignIn(r.Context(), identity, email)
	if err != nil {
		a.fail(w, r, "failed", err)
		return
	}
	if user.Status != store.StatusActive && !isBarred(user) {
		a.fail(w, r, "blocked", errors.New("the account is "+user.Status))
		return
	}
	// Always a new token, so one planted in the browser beforehand gains nothing.
	token := rand.Text() + rand.Text()
	if err := a.store.CreateSession(r.Context(), user.ID, hashToken(token), userAgent(r), a.now().Add(sessionTimeout)); err != nil {
		a.fail(w, r, "failed", err)
		return
	}
	a.setCookie(w, a.sessionCookie(), token, sessionTimeout)
	if isBarred(user) { // The session is good for reading why and for an appeal, see RequireAccount.
		a.fail(w, r, "blocked", errors.New("the account is "+user.Status))
		return
	}
	http.Redirect(w, r, try.ReturnTo, http.StatusSeeOther)
}

// fail returns the browser to the game, which explains the reason. The cause goes only to the log.
func (a *Auth) fail(w http.ResponseWriter, r *http.Request, reason string, cause error) {
	if !telemetry.Cancelled(r.Context(), cause) {
		a.logger.WarnContext(r.Context(), "login failed", "reason", reason, "error", cause)
	}
	http.Redirect(w, r, "/?login="+reason, http.StatusSeeOther)
}

func (a *Auth) readAttempt(r *http.Request) (attempt, bool) {
	var try attempt
	cookie, err := r.Cookie(a.loginCookie())
	if err != nil {
		return try, false
	}
	data, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || json.Unmarshal(data, &try) != nil || try.State == "" || try.Nonce == "" {
		return attempt{}, false
	}
	try.ReturnTo = localPath(try.ReturnTo)
	return try, true
}

// localPath returns path if it is a page of the game, else "/". Anything that a browser could read
// as another site is refused, so a login link cannot send a player to a fake page.
func localPath(path string) string {
	u, err := url.Parse(path)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(path, "/") ||
		strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\t\r\n") {
		return "/"
	}
	return path
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func userAgent(r *http.Request) string {
	agent := strings.ToValidUTF8(strings.ReplaceAll(r.UserAgent(), "\x00", ""), "")
	runes := []rune(agent)
	return string(runes[:min(len(runes), 200)])
}

func (a *Auth) sessionCookie() string { return a.cookieName("session") }
func (a *Auth) loginCookie() string   { return a.cookieName("login") }

// cookieName adds the prefix that makes browsers refuse the cookie from a subdomain or over plain
// HTTP. Local development has no HTTPS, and Safari then drops such cookies.
func (a *Auth) cookieName(name string) string {
	if a.secure {
		return "__Host-" + name
	}
	return name
}

func (a *Auth) setCookie(w http.ResponseWriter, name, value string, lasting time.Duration) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure is off only for local http.
		Name: name, Value: value, Path: "/", MaxAge: int(lasting.Seconds()),
		HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode,
	})
}

func (a *Auth) clearCookie(w http.ResponseWriter, name string) {
	a.setCookie(w, name, "", -time.Second)
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}
