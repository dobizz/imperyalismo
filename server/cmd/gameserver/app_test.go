package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/config"
)

// testConfig uses free ports and a database address where nothing listens.
func testConfig() config.Config {
	return config.Config{ //nolint:gosec // Made-up password.
		HTTPAddr:    "127.0.0.1:0",
		DatabaseURL: "postgres://someone:hunter2@127.0.0.1:1/game?sslmode=disable",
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

func TestServesWithoutDatabaseAndShutsDown(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a, err := newApp(ctx, testConfig(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- a.serve(ctx) }()

	if code, _ := get(t, a.listener.Addr(), "/healthz"); code != http.StatusOK {
		t.Errorf("/healthz = %d, want 200 while the database is down", code)
	}
	if code, _ := get(t, a.listener.Addr(), "/readyz"); code != http.StatusServiceUnavailable {
		t.Errorf("/readyz = %d, want 503 while the database is down", code)
	}

	cancel()
	if err := waitFor(t, done); err != nil {
		t.Errorf("serve() = %v, want nil after a requested stop", err)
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
		{"invalid database URL", func(c *config.Config) { c.DatabaseURL = "postgres://a:hunter2@h:x/" }, "database URL"},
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
