package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// An agent that leaves while a tool works, or before it, is neither refused nor told of an outage.
func TestAgentLeaves(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	metrics := telemetry.NewMetrics()
	handler := telemetry.Middleware(w.server.cfg.Logger, metrics, w.mux)
	var leave context.CancelFunc
	addTool(w.server, ScopeRead, reading("wait"), func(ctx context.Context, _ *caller, _ nothing) (nothing, error) {
		leave()
		<-ctx.Done()
		return nothing{}, ctx.Err()
	})
	send := func(tool string) {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		leave = cancel
		r := w.post(strings.NewReader(strings.Replace(callWhoami, "whoami", tool, 1))).WithContext(ctx)
		r.Header.Set("Authorization", "Bearer "+w.token(nil))
		wait.Done(t, time.Minute, "the end of the call", func() { handler.ServeHTTP(httptest.NewRecorder(), r) })
	}
	send("wait")
	w.server.cfg.HasAccess = func(ctx context.Context, _ store.UserID, _ time.Time) (bool, error) {
		leave()
		return false, ctx.Err()
	}
	send("whoami")

	if slices.ContainsFunc(w.counted, func(what string) bool { return strings.HasPrefix(what, "refused") }) {
		t.Errorf("counted %q, want nothing refused", w.counted)
	}
	if logs := w.logs.String(); strings.Contains(logs, "level=ERROR") || strings.Count(logs, "status=499") != 2 {
		t.Errorf("log = %s, want status 499 twice and no error", logs)
	}
	rec := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	if !strings.Contains(rec.Body.String(), `http_requests_total{method="POST",route="/mcp",status="499"} 2`) {
		t.Errorf("the metrics do not have both calls as cancelled")
	}
}

// The time for the body must not end a request without one: net/http would tell of a client that left.
func TestNoTimeForABodyThatIsNotThere(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.server.bodyTime = 50 * time.Millisecond
	w.server.cfg.HasAccess = func(ctx context.Context, _ store.UserID, _ time.Time) (bool, error) {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(4 * w.server.bodyTime): // A slow database.
			return true, nil
		}
	}
	server := httptest.NewServer(w.mux)
	defer server.Close()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+w.token(nil))
	res, err := server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want the same as with a fast database", res.StatusCode)
	}
}
