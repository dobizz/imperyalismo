package telemetry

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type accessLine struct {
	Msg       string `json:"msg"`
	RequestID string `json:"request_id"`
	Method    string `json:"method"`
	Route     string `json:"route"`
	Path      string `json:"path"`
	Status    int    `json:"status"`
	Bytes     int64  `json:"bytes"`
}

func testMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /matches/{id}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "hello")
	})
	mux.HandleFunc("POST /matches", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /silent", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("GET /panic", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	mux.HandleFunc("GET /flush", func(w http.ResponseWriter, _ *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	mux.HandleFunc("CONNECT /tree/{id}/", func(http.ResponseWriter, *http.Request) {})
	return mux
}

func scrape(t *testing.T, m *Metrics) string {
	t.Helper()
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics = %d, want 200", rec.Code)
	}
	return rec.Body.String()
}

func TestMiddleware(t *testing.T) {
	const get, unmatched = http.MethodGet, "unmatched"
	tests := []struct {
		name   string
		method string
		target string
		want   accessLine
	}{
		{"route pattern", get, "/matches/42?token=" + secret, accessLine{Method: get, Route: "/matches/{id}", Path: "/matches/42", Status: 200, Bytes: 5}},
		{"early hints", "POST", "/matches", accessLine{Method: "POST", Route: "/matches", Path: "/matches", Status: 201}},
		{"no explicit status", get, "/silent", accessLine{Method: get, Route: "/silent", Path: "/silent", Status: 200}},
		{"flush", get, "/flush", accessLine{Method: get, Route: "/flush", Path: "/flush", Status: 200}},
		{"unknown path", get, "/random-1", accessLine{Method: get, Route: unmatched, Path: "/random-1", Status: 404, Bytes: 19}},
		{"made-up method", "BREW", "/silent", accessLine{Method: "other", Route: unmatched, Path: "/silent", Status: 405, Bytes: 19}},
		{"raw path from the mux", "CONNECT", "/tree/a%20b", accessLine{Method: "CONNECT", Route: unmatched, Path: "/tree/a b", Status: 307}},
		{"panic", get, "/panic", accessLine{Method: get, Route: "/panic", Path: "/panic", Status: 500}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			metrics := NewMetrics()
			handler := Middleware(NewLogger(&logs), metrics, testMux())
			req := httptest.NewRequest(tt.method, tt.target, nil)
			const forged = "forged-id"
			req.Header.Set(RequestIDHeader, forged)
			rec := httptest.NewRecorder()
			func() {
				defer func() {
					if p := recover(); (p != nil) != (tt.name == "panic") {
						t.Errorf("recovered %v", p)
					}
				}()
				handler.ServeHTTP(rec, req)
			}()

			var got accessLine
			if err := json.Unmarshal(logs.Bytes(), &got); err != nil {
				t.Fatalf("want exactly one JSON line, got %q: %v", logs.String(), err)
			}
			id := rec.Header().Get(RequestIDHeader)
			if id == "" || id == forged || got.RequestID != id {
				t.Errorf("request ID: header %q, log %q; want the same generated ID", id, got.RequestID)
			}
			want := tt.want
			want.Msg, want.RequestID = "http request", id
			if got != want {
				t.Errorf("access log = %+v, want %+v", got, want)
			}
			if strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), "?") {
				t.Errorf("access log contains the query: %s", logs.String())
			}

			exposed := scrape(t, metrics)
			if !strings.Contains(exposed, `http_requests_total{method="`+want.Method+`",route="`+want.Route+`",status="`) {
				t.Errorf("no request counter for %s %s in:\n%s", want.Method, want.Route, exposed)
			}
			if want.Route != want.Path && strings.Contains(exposed, want.Path) {
				t.Errorf("metrics contain the raw path %s", want.Path)
			}
		})
	}
}

func TestRequestIDsDiffer(t *testing.T) {
	handler := Middleware(NewLogger(io.Discard), NewMetrics(), http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, RequestID(r.Context())) }))
	seen := map[string]bool{}
	for range 2 {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		seen[rec.Body.String()] = true
	}
	if len(seen) != 2 || seen[""] {
		t.Errorf("IDs seen by the handler = %v, want two different ones", seen)
	}
}

func TestMetricsExposeRuntimeAndDuration(t *testing.T) {
	metrics := NewMetrics()
	Middleware(NewLogger(io.Discard), metrics, testMux()).ServeHTTP(
		httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/matches/42", nil))
	exposed := scrape(t, metrics)
	for _, want := range []string{
		"go_goroutines ",
		`http_request_duration_seconds_count{method="GET",route="/matches/{id}"} 1`,
	} {
		if !strings.Contains(exposed, want) {
			t.Errorf("metrics lack %q", want)
		}
	}
}
