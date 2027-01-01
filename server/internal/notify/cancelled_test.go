package notify

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

// leftStore answers what the database does when the request ends.
type leftStore struct{ settingsStore }

func (leftStore) AlertSettings(ctx context.Context, _ store.UserID) (store.AlertSettings, error) {
	return store.AlertSettings{}, ctx.Err()
}

func TestPlayerLeaves(t *testing.T) {
	t.Parallel()
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	var logs bytes.Buffer
	logger := telemetry.NewLogger(&logs)
	routes := NewRoutes(leftStore{}, nil, true, logger)
	handler := telemetry.Middleware(logger, telemetry.NewMetrics(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes.read(w, r, store.User{})
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(gone, http.MethodGet, "/", nil))
	if log := logs.String(); strings.Contains(log, `"ERROR"`) || !strings.Contains(log, `"status":499`) {
		t.Errorf("log = %s, want status 499 and no error", log)
	}
}
