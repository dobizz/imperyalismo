package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

// A browser that leaves while it signs in or out is no failed login and no failure of the server.
func TestBrowserLeaves(t *testing.T) {
	t.Parallel()
	g := newGame(t, "https://play.example")
	b := g.browser()
	b.signIn()
	loginURL := b.startLogin("")
	callback := callbackPath + "?" + url.Values{"state": {loginURL.Query().Get("state")}, "code": {g.issuer.approve(loginURL)}}.Encode()
	handler := telemetry.Middleware(g.auth.logger, telemetry.NewMetrics(), g.mux)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	for _, c := range []struct{ method, target string }{{http.MethodGet, "/api/auth/session"}, {http.MethodPost, "/api/auth/logout"}, {http.MethodGet, callback}} {
		g.log.Reset()
		r := httptest.NewRequestWithContext(gone, c.method, c.target, nil)
		for name, value := range b.cookies {
			r.AddCookie(&http.Cookie{Name: name, Value: value}) //nolint:gosec // A request cookie has no flags.
		}
		handler.ServeHTTP(httptest.NewRecorder(), r)
		if log := g.log.String(); strings.Contains(log, "level=ERROR") || strings.Contains(log, "level=WARN") || !strings.Contains(log, "status=499") {
			t.Errorf("%s: log = %s, want status 499 and nothing worse", c.target, log)
		}
	}
	if got := len(b.sessions()); got != 1 { // Neither a second one, nor is the first one gone.
		t.Errorf("%d sessions, want 1", got)
	}
}
