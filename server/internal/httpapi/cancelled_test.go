package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/telemetry"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// send is do with a context of the caller, and without what earlier requests have logged.
func (s *site) send(ctx context.Context, player, method, path, body string) *httptest.ResponseRecorder {
	s.t.Helper()
	s.log.Reset()
	r := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	r.Header.Set("Origin", testOrigin)
	r.AddCookie(&http.Cookie{Name: "session", Value: player}) //nolint:gosec // A request cookie has no flags.
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, r)
	return rec
}

// counted returns the lines of the metrics that count requests.
func (s *site) counted() string {
	s.t.Helper()
	rec := httptest.NewRecorder()
	s.metrics.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(s.t.Context(), get, "/metrics", nil))
	var lines []string
	for line := range strings.Lines(rec.Body.String()) {
		if strings.HasPrefix(line, "http_requests_total{") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "")
}

// wantCancelled checks what is left of a request that its client gave up.
func (s *site) wantCancelled(what string) {
	s.t.Helper()
	log := s.log.String()
	if strings.Contains(log, `"ERROR"`) || !strings.Contains(log, "the client cancelled the request") || !strings.Contains(log, `"status":499`) {
		s.t.Errorf("%s: log = %s, want the request as cancelled and no error", what, log)
	}
	if counted := s.counted(); strings.Contains(counted, `status="5`) || !strings.Contains(counted, `status="499"`) {
		s.t.Errorf("%s: counted %s, want status 499 and none of the server's failures", what, counted)
	}
}

func TestCancelledByTheClient(t *testing.T) {
	s := newSite(t, "france")
	s.signIn("alice")
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	for _, path := range []string{matchesPath, missingMatch, "/api/account/sanctions", "/api/agents"} {
		s.send(gone, "alice", get, path, "")
		s.wantCancelled(path)
	}
}

// The same error says something else if nobody has left.
func TestFailuresOfTheServerStayErrors(t *testing.T) {
	s := newSite(t, "france")
	s.signIn("alice")
	late, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	stopped, stop := context.WithCancelCause(t.Context())
	stop(errors.New("the server stops"))
	for name, ctx := range map[string]context.Context{"deadline": late, "shutdown": stopped} {
		rec := s.send(ctx, "alice", get, matchesPath, "")
		if log := s.log.String(); rec.Code != http.StatusInternalServerError || !strings.Contains(log, `"ERROR"`) || !strings.Contains(log, `"status":500`) {
			t.Errorf("%s: status %d, log = %s, want an error and status 500", name, rec.Code, log)
		}
	}
	if _, err := s.pool.Exec(t.Context(), "ALTER TABLE matches RENAME TO gone"); err != nil {
		t.Fatal(err)
	}
	rec := s.send(t.Context(), "alice", get, matchesPath, "")
	if log := s.log.String(); rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"internal"`) || !strings.Contains(log, `"ERROR"`) {
		t.Errorf("database: %d %s, log = %s, want an error and status 500", rec.Code, rec.Body, log)
	}
	if counted := s.counted(); strings.Contains(counted, `"499"`) {
		t.Errorf("counted %s, want nothing as cancelled", counted)
	}
}

func TestReadinessCancelledByTheClient(t *testing.T) {
	slow := pingFunc(func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	for name, tt := range map[string]struct {
		cancelled bool
		want      string
	}{"client": {true, `status="499"`}, "database too slow": {false, `status="503"`}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tt.cancelled {
				cancel()
			}
			s := &site{t: t, metrics: telemetry.NewMetrics()}
			handler := telemetry.Middleware(telemetry.NewLogger(t.Output()), s.metrics, NewHandler(slow, testOrigin))
			wait.Done(t, time.Minute, "the answer", func() {
				handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, get, "/readyz", nil))
			})
			if counted := s.counted(); !strings.Contains(counted, tt.want) {
				t.Errorf("counted %s, want %s", counted, tt.want)
			}
		})
	}
}

// A player who leaves while the server makes a match for them, or gives them a seat, has all of it or nothing, and can ask again.
func TestWritesCancelledHalfway(t *testing.T) {
	s := newSite(t, "france", "venice", "mali", "inca")
	s.signIn("alice")
	s.signIn("bob")
	const settings = `{"name":"Halfway","duration_days":7,"max_seats":4}`
	// leave sends a request that changes seats, and leaves once it waits for the lock on them.
	leave := func(player, path, body string) {
		t.Helper()
		block, err := s.pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = block.Rollback(context.WithoutCancel(t.Context())) }()
		if _, err := block.Exec(t.Context(), "LOCK TABLE match_seats IN SHARE MODE"); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		answered := make(chan struct{})
		go func() {
			defer close(answered)
			s.send(ctx, player, post, path, body)
		}()
		wait.Until(t, 30*time.Second, path+" to wait for the lock", func() bool {
			var waiting bool
			err := block.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_locks
				WHERE relation = 'match_seats'::regclass AND NOT granted
				AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&waiting)
			if err != nil {
				t.Error(err)
			}
			return waiting || err != nil
		})
		cancel()
		wait.Until(t, 30*time.Second, "the end of "+path, over(answered))
		s.wantCancelled(path)
	}
	count := func(table string, want int) {
		t.Helper()
		var got int
		if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&got); err != nil || got != want {
			t.Errorf("%d rows in %s, %v, want %d", got, table, err, want)
		}
	}

	// The match is written by then, and its first seat is not.
	leave("alice", matchesPath, settings)
	count("matches", 0)
	count("match_seats", 0)
	id, _ := s.want(http.StatusCreated, "alice", post, matchesPath, settings)["id"].(string)
	count("matches", 1)

	join := matchesPath + "/" + id + "/join"
	leave("bob", join, "{}")
	count("match_seats", 1)
	s.want(http.StatusOK, "bob", post, join, "{}")
	count("match_seats", 2)
}

// over reports whether a channel is closed.
func over(c <-chan struct{}) func() bool {
	return func() bool {
		select {
		case <-c:
			return true
		default:
			return false
		}
	}
}
