package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
)

// StatusClientGone is what the access log and the metrics say of a request whose client left before there was an answer.
// Nobody receives it. It is no status of HTTP, but nginx uses the same.
const StatusClientGone = 499

type requestKey struct{}

// request is what [Middleware] keeps about a request.
type request struct {
	id string
	// ctx is the context that net/http gave the request. Those that handlers derive from it can also end for reasons of their own.
	ctx context.Context //nolint:containedctx // It lives as long as the request.
	// cancelled is why the handler gave up, once Cancelled has reported true.
	cancelled atomic.Pointer[error]
}

func requestOf(ctx context.Context) *request {
	r, _ := ctx.Value(requestKey{}).(*request)
	return r
}

// Cancelled reports whether err is there only because the client has given up the request that ctx belongs to. Then nothing is
// wrong here. The middleware logs it as cancelled, and counts the request with [StatusClientGone] unless the answer had begun.
// Ask before answering.
//
// A time limit of ours and the end of the server are something else, and so is an error that did not come from the end of a
// context, even if the client has left meanwhile.
func Cancelled(ctx context.Context, err error) bool {
	r := requestOf(ctx)
	// net/http gives no cause when a connection ends, and then the cause is this very error. The server gives one when it stops.
	if r == nil || !errors.Is(err, context.Canceled) || context.Cause(r.ctx) != context.Canceled { //nolint:errorlint // See above.
		return false
	}
	r.cancelled.CompareAndSwap(nil, &err)
	return true
}

// LogFailure logs an error that keeps the server from answering a request, unless the client has cancelled it. Every handler
// that answers with a failure of the server calls it first.
func LogFailure(ctx context.Context, logger *slog.Logger, message string, err error) {
	if Cancelled(ctx, err) {
		return
	}
	args := []any{"error", err}
	if cause := context.Cause(ctx); cause != nil && !errors.Is(err, cause) {
		args = append(args, "cause", cause.Error())
	}
	logger.ErrorContext(ctx, message, args...)
}
