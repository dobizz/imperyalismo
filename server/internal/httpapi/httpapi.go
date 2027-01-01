// Package httpapi exposes the REST API used outside a running match.
package httpapi

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const readinessTimeout = 2 * time.Second

// Pinger reports whether a dependency can be reached.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Routes adds a feature's routes. Every pattern must name its method.
type Routes interface {
	Register(mux *http.ServeMux)
}

// NewHandler returns the root HTTP handler. Requests that change something are accepted only from
// pages at publicURL.
//
// /healthz says that the process is alive and never touches a dependency, so a
// database outage does not make a supervisor restart the server. /readyz says
// whether the server can do useful work, which needs the database.
func NewHandler(db Pinger, publicURL string, features ...Routes) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeStatus(w, http.StatusOK, "ok")
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
		defer cancel()
		// The cause stays out of the response: this endpoint is public.
		if err := db.Ping(ctx); err != nil {
			telemetry.Cancelled(r.Context(), err) // So that it does not count as an outage.
			writeStatus(w, http.StatusServiceUnavailable, "unavailable")
			return
		}
		writeStatus(w, http.StatusOK, "ok")
	})
	for _, f := range features {
		f.Register(mux)
	}
	return requireOrigin(publicURL, mux)
}

func writeStatus(w http.ResponseWriter, code int, status string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = io.WriteString(w, `{"status":"`+status+`"}`)
}
