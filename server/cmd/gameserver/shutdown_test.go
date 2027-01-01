package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/telemetry"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// A request that the server ends because it cannot wait any longer looks to net/http like one whose client left.
func TestShutdownIsNoCancelledRequest(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer // Read only after the handler has ended.
	logger := telemetry.NewLogger(&logs)
	started, ended := make(chan struct{}), make(chan struct{})
	handler := telemetry.Middleware(logger, telemetry.NewMetrics(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		telemetry.LogFailure(r.Context(), logger, "request failed", r.Context().Err())
		w.WriteHeader(http.StatusInternalServerError)
	}))
	starting, signal := context.WithCancel(t.Context())
	e, err := listen(starting, "public", "127.0.0.1:0", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(ended)
		handler.ServeHTTP(w, r)
	}), logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.server.Close() })
	go func() { _ = e.server.Serve(e.listener) }()
	go func() {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+e.listener.Addr().String(), nil)
		if err != nil {
			t.Error(err)
			return
		}
		if res, err := http.DefaultClient.Do(r); err == nil {
			_ = res.Body.Close()
		}
	}()
	wait.Until(t, 30*time.Second, "the request", over(started))
	signal() // The signal to stop ends no request by itself.
	select {
	case <-ended:
		t.Fatal("the request ended with the signal to stop")
	case <-time.After(50 * time.Millisecond):
	}
	late, cancel := context.WithDeadline(t.Context(), time.Now())
	defer cancel()
	if err := e.stop(late); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("stop() = %v, want that the request took too long", err)
	}
	wait.Until(t, 30*time.Second, "the end of the request", over(ended))
	if log := logs.String(); !strings.Contains(log, `"ERROR"`) || !strings.Contains(log, errCut.Error()) || !strings.Contains(log, `"status":500`) {
		t.Errorf("log = %s, want an error with the cause and status 500", log)
	}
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
