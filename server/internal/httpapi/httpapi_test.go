package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type pingFunc func(context.Context) error

func (f pingFunc) Ping(ctx context.Context) error { return f(ctx) }

func TestHealthAndReadiness(t *testing.T) {
	up := pingFunc(func(ctx context.Context) error {
		if _, ok := ctx.Deadline(); !ok {
			return errors.New("the readiness check has no deadline")
		}
		return nil
	})
	down := pingFunc(func(context.Context) error { return errors.New("secret detail") })

	const okBody, unavailableBody = `{"status":"ok"}`, `{"status":"unavailable"}`
	tests := []struct {
		name     string
		db       Pinger
		path     string
		wantCode int
		wantBody string
	}{
		{"alive", up, "/healthz", http.StatusOK, okBody},
		{"alive without a database", down, "/healthz", http.StatusOK, okBody},
		{"ready", up, "/readyz", http.StatusOK, okBody},
		{"not ready without a database", down, "/readyz", http.StatusServiceUnavailable, unavailableBody},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			NewHandler(tt.db, "http://localhost").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))

			if rec.Code != tt.wantCode {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantCode)
			}
			if got := rec.Body.String(); got != tt.wantBody {
				t.Errorf("body = %q, want %q", got, tt.wantBody)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("content type = %q, want application/json", got)
			}
		})
	}
}
