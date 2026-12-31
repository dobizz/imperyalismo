package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const testOrigin = "http://game.example"

// testConfig uses free ports and a database address where nothing listens.
func testConfig() config.Config {
	return config.Config{ //nolint:gosec // Made-up password.
		HTTPAddr:    "127.0.0.1:0",
		MetricsAddr: "127.0.0.1:0",
		DatabaseURL: "postgres://someone:hunter2@127.0.0.1:1/game?sslmode=disable",
		ContentDir:  "../../../content",
		PublicURL:   testOrigin,
	}
}

func get(t *testing.T, addr net.Addr, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr.String()+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(body)
}

func waitFor(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(15 * time.Second):
		t.Fatal("the server did not stop")
		return nil
	}
}

// start serves an app until the returned function is called or the test ends.
func start(t *testing.T, logger *slog.Logger) (a *app, stop context.CancelFunc, done <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	a, err := newApp(ctx, testConfig(), logger)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- a.serve(ctx) }()
	return a, cancel, result
}

func assertClosed(t *testing.T, addr net.Addr) {
	t.Helper()
	conn, err := new(net.Dialer).DialContext(t.Context(), "tcp", addr.String())
	if err == nil {
		_ = conn.Close()
		t.Errorf("%s still accepts connections", addr)
	}
}

func TestServesWithoutDatabaseAndShutsDown(t *testing.T) {
	var logs bytes.Buffer // Read only after the server has stopped.
	a, stop, done := start(t, telemetry.NewLogger(&logs))
	public, private := a.public.listener.Addr(), a.metrics.listener.Addr()

	tests := []struct {
		name string
		addr net.Addr
		path string
		want int
	}{
		{"alive while the database is down", public, "/healthz?token=hunter2", http.StatusOK},
		{"lobby needs a session", public, "/api/matches", http.StatusUnauthorized},
		{"tools of moderators need a session", public, "/api/admin/cases", http.StatusUnauthorized},
		{"sanctions of a player need a session", public, "/api/account/sanctions", http.StatusUnauthorized},
		{"alerts of a player need a session", public, "/api/account/alerts", http.StatusUnauthorized},
		{"no socket without the origin", public, "/ws/matches/1", http.StatusForbidden},
		{"not ready while the database is down", public, "/readyz", http.StatusServiceUnavailable},
		{"no agents while they are off", public, "/mcp", http.StatusNotFound},
		{"no description for agents while they are off", public, "/.well-known/oauth-protected-resource/mcp", http.StatusNotFound},
		{"no metrics on the public port", public, "/metrics", http.StatusNotFound},
		{"no profiles on the public port", public, "/debug/pprof/", http.StatusNotFound},
		{"no variables on the public port", public, "/debug/vars", http.StatusNotFound},
		{"no logs on the public port", public, "/logs", http.StatusNotFound},
		{"metrics on the private port", private, "/metrics", http.StatusOK},
		{"no API on the private port", private, "/healthz", http.StatusNotFound},
	}
	for _, tt := range tests {
		code, body := get(t, tt.addr, tt.path)
		if code != tt.want {
			t.Errorf("%s: status = %d, want %d", tt.name, code, tt.want)
		}
		if got, want := strings.Contains(body, "http_requests_total"), tt.name == "metrics on the private port"; got != want {
			t.Errorf("%s: body contains metrics = %v, want %v", tt.name, got, want)
		}
	}

	stop()
	if err := waitFor(t, done); err != nil {
		t.Errorf("serve() = %v, want nil after a requested stop", err)
	}
	assertClosed(t, public)
	assertClosed(t, private)
	if !strings.Contains(logs.String(), `"route":"/healthz"`) || strings.Contains(logs.String(), "hunter2") {
		t.Errorf("want an access log without secrets, got:\n%s", logs.String())
	}
}

func TestOneEndpointFailingStopsBoth(t *testing.T) {
	a, _, done := start(t, slog.New(slog.DiscardHandler))
	get(t, a.metrics.listener.Addr(), "/metrics") // Wait until it serves.
	_ = a.metrics.listener.Close()

	if err := waitFor(t, done); err == nil || !strings.Contains(err.Error(), "serve metrics") {
		t.Errorf("serve() = %v, want the metrics failure", err)
	}
	assertClosed(t, a.public.listener.Addr())
}

func TestRunStopsWhenAsked(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, testConfig(), slog.New(slog.DiscardHandler)) }()
	time.AfterFunc(100*time.Millisecond, cancel)
	if err := waitFor(t, done); err != nil {
		t.Errorf("run() = %v, want nil", err)
	}
}

func TestLobbyConfig(t *testing.T) {
	set, err := loadContent(filepath.Join("..", "..", "..", "content"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := lobbyConfig(set)
	minor := slices.IndexFunc(cfg.Minor, func(n lobby.Nation) bool { return n.Key == "scotland" && n.Name != "" })
	if len(cfg.Nations)+len(cfg.Minor) != set.Nations.Len() || minor < 0 || slices.Contains(cfg.Nations, "scotland") ||
		!bytes.Equal(cfg.ContentHash, set.Hash[:]) || cfg.RulesetVersion == "" || cfg.NationNames["ming_china"] == "" {
		t.Errorf("lobbyConfig() = %+v", cfg)
	}
}

func TestStartupErrors(t *testing.T) {
	busy, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = busy.Close() }()

	tests := []struct {
		name    string
		change  func(*config.Config)
		wantErr string
	}{
		{"public address in use", func(c *config.Config) { c.HTTPAddr = busy.Addr().String() }, "HTTP_ADDR"},
		{"metrics address in use", func(c *config.Config) { c.MetricsAddr = busy.Addr().String() }, "METRICS_ADDR"},
		{"invalid database URL", func(c *config.Config) { c.DatabaseURL = "postgres://a:hunter2@h:x/" }, "database URL"},
		{"mail server without a port", func(c *config.Config) { c.SMTPAddr, c.SMTPPassword = "smtp.example", "hunter2" }, "SMTP_ADDR"},
		{"no sender", func(c *config.Config) { c.SMTPAddr, c.SMTPPassword = "smtp.example:587", "hunter2" }, "MAIL_FROM"},
		{"address for agents without a path", func(c *config.Config) { c.MCPURL, c.OIDCIssuer = "https://play.example", "https://id.example" }, "MCP_URL"},
		{"agents without a login service", func(c *config.Config) { c.MCPURL = "https://play.example/mcp" }, "OIDC_ISSUER"},
		{"agents with the login service of local development", func(c *config.Config) {
			c.MCPURL, c.OIDCIssuer = "https://play.example/mcp", "http://localhost:8081/realms/imperyalismo"
		}, "OIDC_ISSUER"},
		{"no game data", func(c *config.Config) { c.ContentDir = "missing" }, "CONTENT_DIR"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := testConfig()
			tt.change(&cfg)
			err := run(t.Context(), cfg, slog.New(slog.DiscardHandler))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("run() = %v, want an error about %q", err, tt.wantErr)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Fatalf("error contains the password: %v", err)
			}
		})
	}
}
