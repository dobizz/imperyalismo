package gateway

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

// A browser that leaves during the handshake is no failure, and a database that is too slow is one.
func TestHandshakeCancelled(t *testing.T) {
	t.Parallel()
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	for name, tt := range map[string]struct {
		ctx    context.Context //nolint:containedctx // Of the request.
		err    error
		status string
		failed bool
	}{
		"client left":       {gone, context.Canceled, `"status":499`, false},
		"database too slow": {t.Context(), context.DeadlineExceeded, `"status":500`, true},
	} {
		var logs bytes.Buffer
		logger := telemetry.NewLogger(&logs)
		tickets := &fakeStore{tickets: map[string]store.SocketTicket{}, err: fmt.Errorf("redeem ticket: %w", tt.err)}
		mux := http.NewServeMux()
		New(Config{PublicURL: origin, Store: tickets, Gate: openGate{}, Logger: logger}).Register(mux)
		r := httptest.NewRequestWithContext(tt.ctx, http.MethodGet, "/ws/matches/"+string(matchID), nil)
		r.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		telemetry.Middleware(logger, telemetry.NewMetrics(), mux).ServeHTTP(rec, r)
		if log := logs.String(); rec.Code != http.StatusInternalServerError || strings.Contains(log, `"ERROR"`) != tt.failed || !strings.Contains(log, tt.status) {
			t.Errorf("%s: sent %d, log = %s, want %s", name, rec.Code, log, tt.status)
		}
	}
}
