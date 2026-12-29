package notify

import (
	"crypto/sha256"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/httpapi"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

func TestRoutes(t *testing.T) {
	t.Parallel()
	const origin = "http://play.example"
	p := newPost(t)
	hash := sha256.Sum256([]byte("alice"))
	if err := p.store.CreateSession(t.Context(), p.alice, hash[:], "", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	routes := NewRoutes(p.store, auth.New(auth.Config{PublicURL: origin}, p.store, logger), true, logger)
	routes.now = func() time.Time { return noon.Add(500 * time.Millisecond) }
	handler := httpapi.NewHandler(p.pool, origin, routes)
	want := func(status int, cookie, method, path, body, answer string) {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "session", Value: cookie}) //nolint:gosec // A request cookie has no flags.
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if got := strings.TrimSpace(w.Body.String()); w.Code != status || got != answer {
			t.Errorf("%s %s %s: %d %s, want %d %s", method, path, body, w.Code, got, status, answer)
		}
	}
	const path, stop = "/api/account/alerts", "/api/alerts/stop"
	const nothing = `{"email":[],"browser":[],"quiet":null,"time_zone":"","quiet_seconds":0,"sends_email":true}`
	want(401, "", http.MethodGet, path, "", `{"error":"not_signed_in"}`)
	want(401, "", http.MethodPut, path, "{}", `{"error":"not_signed_in"}`)
	want(200, "alice", http.MethodGet, path, "", nothing) // Nobody gets anything without asking.
	want(204, "alice", http.MethodPut, path, `{"email":["siege","war"],"browser":["proposal"],"quiet":{"from":"11:30","until":"12:01"},"time_zone":"UTC"}`, "")
	const chosen = `{"email":["war","siege"],"browser":["proposal"],"quiet":{"from":"11:30","until":"12:01"},"time_zone":"UTC","quiet_seconds":60,"sends_email":true}`
	want(200, "alice", http.MethodGet, path, "", chosen)
	want(400, "alice", http.MethodPut, path, `[`, `{"error":"invalid_request"}`)
	want(400, "alice", http.MethodPut, path, `{"time_zone":"`+strings.Repeat("x", maxBody)+`"}`, `{"error":"invalid_request"}`)
	for _, bad := range []string{
		`{}`, `{"email":["spy"],"time_zone":"UTC"}`, `{"time_zone":"UTC","quiet":{"from":"24:00","until":"01:00"}}`,
		`{"time_zone":"UTC","quiet":{"from":"01:00","until":"1:30"}}`, `{"time_zone":"UTC","quiet":{"from":"01:00","until":"01:00"}}`,
	} {
		want(422, "alice", http.MethodPut, path, bad, `{"error":"invalid_settings"}`)
	}
	want(200, "alice", http.MethodGet, path, "", chosen)

	// The link in an email works without signing in, only for emails, and for nobody else.
	p.choose(p.bob, store.AlertSettings{Email: []string{store.AlertWar}})
	p.happen("one", 1, 1)
	p.look()
	p.clock.now = p.clock.now.Add(Window)
	p.look()
	p.wantSent("the first event", 1)
	_, token, _ := strings.Cut(p.mail.sent[0].StopURL, "#")
	want(404, "", http.MethodPost, stop, `{"token":"x"}`, `{"error":"not_found"}`)
	want(404, "alice", http.MethodPost, stop, `{}`, `{"error":"not_found"}`)
	want(400, "", http.MethodPost, stop, `x`, `{"error":"invalid_request"}`)
	for range 2 { // Whoever clicks twice has the same.
		want(204, "", http.MethodPost, stop, `{"token":"`+token+`"}`, "")
	}
	want(200, "alice", http.MethodGet, path, "", strings.Replace(chosen, `"war","siege"`, "", 1))
	if a, err := p.store.AlertSettings(t.Context(), p.bob); err != nil || len(a.Email) != 1 {
		t.Errorf("Bob has %+v, %v", a, err)
	}

	p.exec("ALTER TABLE alert_settings RENAME TO gone")
	want(500, "alice", http.MethodGet, path, "", `{"error":"internal"}`)
	want(500, "alice", http.MethodPut, path, `{"time_zone":"UTC"}`, `{"error":"internal"}`)
	want(500, "", http.MethodPost, stop, `{"token":"x"}`, `{"error":"internal"}`)
}
