package telemetry

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// RequestIDHeader carries the request ID in every response.
const RequestIDHeader = "X-Request-ID"

// RequestID returns the ID of the request that ctx belongs to, or "".
func RequestID(ctx context.Context) string {
	if r := requestOf(ctx); r != nil {
		return r.id
	}
	return ""
}

// Middleware gives each request an ID, writes one access log line for it and
// records its metrics. An ID sent by the client is ignored, so a client cannot
// make its requests look like someone else's.
//
// Wrap the http.ServeMux directly: the route label comes from the pattern that
// the mux stores in the request it receives.
func Middleware(logger *slog.Logger, metrics *Metrics, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		req := &request{id: rand.Text(), ctx: r.Context()}
		w.Header().Set(RequestIDHeader, req.id)
		r = r.WithContext(context.WithValue(r.Context(), requestKey{}, req))
		rec := &responseRecorder{ResponseWriter: w, request: req}
		path := r.URL.Path // Never log the query: it can hold login codes and tickets.

		panicked := true
		defer func() {
			// On a panic net/http logs the cause and closes the connection.
			status := rec.finalStatus(panicked)
			elapsed := time.Since(start)
			method, route := methodLabel(r.Method), routeLabel(r.Pattern)
			metrics.observe(method, route, status, elapsed)
			if err := req.cancelled.Load(); err != nil {
				logger.LogAttrs(r.Context(), slog.LevelInfo, "the client cancelled the request", slog.Any("error", *err))
			}
			logger.LogAttrs(r.Context(), slog.LevelInfo, "http request",
				slog.String("method", method),
				slog.String("route", route),
				slog.String("path", path),
				slog.Int("status", status),
				slog.Int64("bytes", rec.bytes),
				slog.Float64("duration_ms", float64(elapsed.Microseconds())/1000),
			)
		}()
		next.ServeHTTP(rec, r)
		panicked = false
	})
}

// methodLabel maps methods that a client made up to one value, so that clients
// cannot create any number of metric series.
func methodLabel(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return method
	default:
		return "other"
	}
}

// routeLabel returns the path part of a mux pattern such as "GET /matches/{id}".
// Every route must name its method. Anything else becomes "unmatched", because
// for some redirects the mux reports the raw path instead of a pattern.
func routeLabel(pattern string) string {
	method, route, ok := strings.Cut(pattern, " ")
	if !ok || methodLabel(method) != method {
		return "unmatched"
	}
	return route
}

// responseRecorder remembers the status and size of a response.
type responseRecorder struct {
	http.ResponseWriter
	request *request
	status  int
	bytes   int64
}

// begin notes the status of the answer, or that it goes to nobody.
func (r *responseRecorder) begin(status int) {
	if r.request.cancelled.Load() != nil {
		status = StatusClientGone
	}
	r.status = status
}

func (r *responseRecorder) WriteHeader(status int) {
	// Informational responses come before the real one, except for 101.
	if r.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		r.begin(status)
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *responseRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.begin(http.StatusOK)
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

// Unwrap lets http.ResponseController reach features such as Flush and Hijack.
func (r *responseRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *responseRecorder) finalStatus(panicked bool) int {
	switch {
	case r.status != 0:
		return r.status
	case panicked:
		return http.StatusInternalServerError
	default:
		r.begin(http.StatusOK) // net/http sends this when a handler writes nothing.
		return r.status
	}
}
