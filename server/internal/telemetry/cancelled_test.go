package telemetry

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/wait"
)

var errStopped = errors.New("the server stops")

func TestCancelledRequests(t *testing.T) {
	t.Parallel()
	const fail = http.StatusInternalServerError
	database := errors.New("the disk is full")
	// wrapped is how an error of the database reaches a handler.
	wrapped := func(err error) error { return fmt.Errorf("list matches: %w", errors.Join(errors.New("query"), err)) }
	leave := func(_ context.Context, leave context.CancelCauseFunc) { leave(nil) }
	stay := func(context.Context, context.CancelCauseFunc) {}
	for name, tt := range map[string]struct {
		// happen is what happens while the handler works.
		happen func(context.Context, context.CancelCauseFunc)
		// limit is a time limit of the handler.
		limit time.Duration
		// err is what the handler gets. Without one it gets the error of its own context.
		err error
		// begun says that a part of the answer is sent before.
		begun bool
		// want is the status in the log and the metrics, and cancelled says that the log has no error.
		want      int
		cancelled bool
	}{
		"client left":                          {happen: leave, want: StatusClientGone, cancelled: true},
		"client left, error wrapped":           {happen: leave, err: wrapped(context.Canceled), want: StatusClientGone, cancelled: true},
		"client left after a part":             {happen: leave, begun: true, want: http.StatusOK, cancelled: true},
		"client left, and something broke":     {happen: leave, err: wrapped(database), want: fail},
		"client left after the time was up":    {happen: leave, err: wrapped(context.DeadlineExceeded), want: fail},
		"time limit":                           {happen: stay, limit: time.Nanosecond, want: fail},
		"time limit after a part":              {happen: stay, limit: time.Nanosecond, begun: true, want: http.StatusOK},
		"database":                             {happen: stay, err: wrapped(database), want: fail},
		"something else here was cancelled":    {happen: stay, err: wrapped(context.Canceled), want: fail},
		"the server stops":                     {happen: func(_ context.Context, end context.CancelCauseFunc) { end(errStopped) }, want: fail},
		"the server stops, and then they left": {happen: func(_ context.Context, end context.CancelCauseFunc) { end(errStopped); end(nil) }, want: fail},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			logger, metrics := NewLogger(&logs), NewMetrics()
			ctx, end := context.WithCancelCause(t.Context())
			defer end(nil)
			mux := http.NewServeMux()
			mux.HandleFunc("GET /x", func(w http.ResponseWriter, r *http.Request) {
				if tt.begun {
					_, _ = io.WriteString(w, "a part")
				}
				ctx, cancel := context.WithTimeout(r.Context(), time.Hour)
				if tt.limit > 0 {
					ctx, cancel = context.WithTimeout(r.Context(), tt.limit)
				}
				defer cancel()
				tt.happen(ctx, end)
				err := tt.err
				if err == nil {
					<-ctx.Done()
					err = ctx.Err()
				}
				LogFailure(ctx, logger, "request failed", err)
				w.WriteHeader(fail)
				_, _ = io.WriteString(w, "internal")
			})
			rec := httptest.NewRecorder()
			wait.Done(t, time.Minute, "the answer", func() {
				Middleware(logger, metrics, mux).ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/x", nil))
			})

			// What is sent is the same for all, because nobody knows for sure that it reaches nobody.
			if want := map[bool]int{false: fail, true: http.StatusOK}[tt.begun]; rec.Code != want || !strings.HasSuffix(rec.Body.String(), "internal") {
				t.Errorf("sent %d %s, want %d", rec.Code, rec.Body, want)
			}
			if log := logs.String(); strings.Contains(log, `"ERROR"`) == tt.cancelled || strings.Contains(log, "the client cancelled the request") != tt.cancelled ||
				!strings.Contains(log, fmt.Sprintf(`"status":%d,`, tt.want)) {
				t.Errorf("log = %s, want status %d, cancelled = %t", log, tt.want, tt.cancelled)
			}
			if exposed, want := scrape(t, metrics), fmt.Sprintf(`http_requests_total{method="GET",route="/x",status="%d"} 1`, tt.want); !strings.Contains(exposed, want) {
				t.Errorf("metrics lack %s", want)
			}
		})
	}
}

func TestCancelledWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	for name, tt := range map[string]struct {
		panics bool
		want   string
	}{"returns": {false, `status="499"`}, "panics": {true, `status="500"`}} {
		metrics := NewMetrics()
		handler := Middleware(NewLogger(io.Discard), metrics, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if !Cancelled(r.Context(), r.Context().Err()) {
				t.Error("the request does not count as cancelled")
			}
			if tt.panics {
				panic(http.ErrAbortHandler)
			}
		}))
		func() {
			defer func() { _ = recover() }()
			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(gone, http.MethodGet, "/", nil))
		}()
		if exposed := scrape(t, metrics); !strings.Contains(exposed, tt.want) {
			t.Errorf("%s: metrics lack %s", name, tt.want)
		}
	}
}

// Without the middleware nobody knows whose context it is, so nothing may be kept quiet.
func TestFailureOutsideARequest(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(errStopped)
	var logs bytes.Buffer
	LogFailure(ctx, NewLogger(&logs), "not done", ctx.Err())
	if log := logs.String(); !strings.Contains(log, `"ERROR"`) || !strings.Contains(log, `"cause":"the server stops"`) {
		t.Errorf("log = %s, want an error with its cause", log)
	}
}

// What net/http does when a real connection ends is the base of it all.
func TestRealClientLeaves(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer // Read only after the handler has ended.
	logger, metrics := NewLogger(&logs), NewMetrics()
	started, ended := make(chan struct{}), make(chan struct{})
	handler := Middleware(logger, metrics, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-r.Context().Done():
		case <-time.After(30 * time.Second):
			t.Error("the handler does not hear that the client left")
		}
		LogFailure(r.Context(), logger, "request failed", r.Context().Err())
		w.WriteHeader(http.StatusInternalServerError)
	}))
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(ended)
		handler.ServeHTTP(w, r)
	}))
	server.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	server.Start()
	defer server.Close()
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	go func() {
		select {
		case <-started:
		case <-time.After(30 * time.Second): // Then the request below ends too.
			t.Error("the request did not arrive")
		}
		leave()
	}()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := server.Client().Do(r); !errors.Is(err, context.Canceled) {
		t.Errorf("the client got %v, %v", res, err)
		if err == nil {
			_ = res.Body.Close()
		}
	}
	wait.Until(t, 30*time.Second, "the end of the request", over(ended))
	if log := logs.String(); strings.Contains(log, `"ERROR"`) || !strings.Contains(log, `"status":499`) {
		t.Errorf("log = %s, want status 499 and no error", log)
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
