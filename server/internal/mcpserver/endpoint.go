package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const (
	// maxBody is the most bytes of a call.
	maxBody = 64 << 10
	// bodyTime is how long a client may take to send a call.
	bodyTime = 10 * time.Second
	// callTime is how long an answer may take.
	callTime = 20 * time.Second
	// maxCalls is how many calls of one player are answered at the same time, over all agents of the player.
	maxCalls = 4
)

// refusal is why a call gets no answer. The client learns the status, the code and the hint. The log also gets the reason.
type refusal struct {
	status int
	code   string
	hint   string
	reason string
	// challenge is the error code of RFC 6750 in the header WWW-Authenticate, for errors that a new token can solve.
	challenge string
	// scope is what the token needs.
	scope string
	// wait is when to try again, for a status that says so. The least is a second.
	wait time.Duration
	// left says that the client has cancelled the call, so nobody is refused anything.
	left bool
}

var (
	foreignOrigin = refusal{status: http.StatusForbidden, code: "foreign_origin", hint: "Pages of other websites may not call this server."}
	noToken       = refusal{status: http.StatusUnauthorized, code: "not_signed_in", hint: "Sign in first.", scope: ScopeRead}
	badToken      = refusal{status: http.StatusUnauthorized, code: "invalid_token", hint: "The access token is not valid here.", challenge: "invalid_token", scope: ScopeRead}
	// The same for an account that does not exist and one that is barred. No challenge, because another login changes nothing.
	noAccount = refusal{status: http.StatusForbidden, code: "account_refused", hint: "This account cannot play. Sign in on the website to find out more."}
	noAccess  = refusal{status: http.StatusForbidden, code: "agent_access_required", hint: "This player has no agent access."}
	tooMany   = refusal{status: http.StatusTooManyRequests, code: "too_many_calls", hint: "Wait for the answers to earlier calls.", reason: "calls at once"}
	tooFast   = refusal{status: http.StatusTooManyRequests, code: "too_fast", hint: "Too many calls. Wait for as many seconds as the header Retry-After says.", reason: "calls per second"}
	tooLarge  = refusal{status: http.StatusRequestEntityTooLarge, code: "too_large", hint: "The call is too long.", reason: "size"}
	tooSlow   = refusal{status: http.StatusRequestTimeout, code: "too_slow", hint: "The call did not arrive in time.", reason: "body"}
	batch     = refusal{status: http.StatusBadRequest, code: "one_call_only", hint: "Send each call in a request of its own.", reason: "batch"}
	tookLong  = refusal{status: http.StatusServiceUnavailable, code: "timeout", hint: "The answer took too long. Try again.", reason: "timeout"}
	outage    = refusal{status: http.StatusServiceUnavailable, code: "unavailable", hint: "Try again later."}
	internal  = refusal{status: http.StatusInternalServerError, code: "internal", hint: "Something went wrong."}
)

// insufficientScope asks for scopes that a call needs. The new login replaces the old one, so the challenge names what the
// agent has already too, or it would lose that.
func insufficientScope(missing, has []string) refusal {
	all := slices.DeleteFunc(Scopes(), func(s string) bool { return !slices.Contains(missing, s) && !slices.Contains(has, s) })
	return refusal{
		status: http.StatusForbidden, code: "insufficient_scope", hint: "The player has not allowed this. It needs " + strings.Join(missing, " and ") + ".",
		reason: "scope", challenge: "insufficient_scope", scope: strings.Join(all, " "),
	}
}

// refuse answers a call that is not carried out.
func (s *Server) refuse(w http.ResponseWriter, why refusal) {
	if why.scope != "" {
		challenge := `Bearer resource_metadata="` + s.metadataURL + `", scope="` + why.scope + `"`
		if why.challenge != "" {
			challenge = `Bearer error="` + why.challenge + `", resource_metadata="` + s.metadataURL + `", scope="` + why.scope + `"`
		}
		w.Header().Set("WWW-Authenticate", challenge)
	}
	if why.status == http.StatusTooManyRequests || why.status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", strconv.Itoa(seconds(why.wait)))
	}
	writeJSON(w, why.status, map[string]string{"error": why.code, "error_description": why.hint})
}

// seconds returns a time to wait in whole seconds, never too few, and at least 1.
func seconds(wait time.Duration) int { return max(1, int((wait+time.Second-1)/time.Second)) }

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// caller is who makes a call, and what the player has allowed that agent.
type caller struct {
	user store.User
	// subject and client are the names of the player and the agent at the login service.
	subject, client string
	scopes          []string
	// arguments are those of the call as the agent sent them.
	arguments json.RawMessage
	// call ends when the answer is given up.
	call context.Context
	// missing is the scope that the call turned out to need.
	missing atomic.Pointer[[]string]
	// ran says that the arguments fitted, and the tool itself has answered.
	ran atomic.Bool
}

type callerKey struct{}

// serve checks a call, and passes it on only if everything is right.
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// A deadline of the connection, so it needs the real clock. The server waits for some of the body even of a call that is
	// refused, and clears the deadline before the next request. Not every ResponseWriter of a test has one.
	connection := http.NewResponseController(w)
	if r.Body != http.NoBody { // Without a body net/http is reading already, to notice a client that leaves, and would take the deadline for that.
		_ = connection.SetReadDeadline(time.Now().Add(s.bodyTime))
	}

	subject, why := s.answer(w, r, connection)
	if why == nil {
		return
	}
	if !why.left {
		s.cfg.Metrics.Refused(why.code)
	}
	// The first call of every client has no token. The access log has it anyway.
	if why.reason != "" && r.Context().Err() == nil {
		s.cfg.Logger.InfoContext(r.Context(), "agent refused", "reason", why.reason, "subject", subject)
	}
	s.refuse(w, *why)
}

// answer answers a call, or returns why not. It also returns the subject of the token as soon as that is known to be genuine.
func (s *Server) answer(w http.ResponseWriter, r *http.Request, connection *http.ResponseController) (string, *refusal) {
	// Agents send none. It is there only if a page in a browser makes the call, and then it may only be the game.
	if origin := r.Header.Values("Origin"); len(origin) > 0 && (len(origin) > 1 || origin[0] != s.cfg.PublicURL) {
		return "", because(foreignOrigin, "origin")
	}
	raw, ok := bearer(r.Header)
	if !ok {
		return "", &noToken
	}
	token, err := s.tokens.check(r.Context(), raw)
	if reason, ok := errors.AsType[invalid](err); ok {
		return "", because(badToken, "token: "+string(reason))
	}
	if err != nil {
		return "", s.failed(r.Context(), outage, err)
	}
	// Before the first question to the database. Whatever becomes of the call, it counts.
	if wait := s.cfg.Budgets.AgentCall(token.subject); wait > 0 {
		why := tooFast
		why.wait = wait
		return token.subject, &why
	}
	if !s.calls.begin(token.subject) {
		return token.subject, &tooMany
	}
	defer s.calls.end(token.subject)
	from, why := s.identify(r.Context(), token)
	if why != nil {
		return token.subject, why
	}
	if !slices.Contains(from.scopes, ScopeRead) {
		return token.subject, new(insufficientScope([]string{ScopeRead}, from.scopes))
	}
	if r.Method == http.MethodPost {
		body, why := readCall(w, r)
		if why != nil {
			return token.subject, why
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	_ = connection.SetReadDeadline(time.Time{}) // Or it would end a call that takes longer.

	ctx, cancel := context.WithTimeout(r.Context(), s.callTime)
	defer cancel()
	from.call = ctx
	r = r.WithContext(context.WithValue(ctx, callerKey{}, from))
	r.Header = r.Header.Clone()
	r.Header.Del("Authorization") // Nothing behind this needs the token, so nothing can pass it on.
	// Kept back until it is complete, because a tool can still turn out to need another scope.
	result := &recorder{header: http.Header{}}
	s.protocol.ServeHTTP(result, r)
	if missing := from.missing.Load(); missing != nil {
		return token.subject, new(insufficientScope(*missing, from.scopes))
	}
	if ctx.Err() != nil { // The answer is missing, or says only that the tool was stopped.
		why := tookLong
		why.left = telemetry.Cancelled(r.Context(), ctx.Err())
		return token.subject, &why
	}
	for name, values := range result.header {
		if name != "Cache-Control" {
			w.Header()[name] = values
		}
	}
	if result.status != 0 {
		w.WriteHeader(result.status)
	}
	_, _ = w.Write(result.body.Bytes())
	return token.subject, nil
}

// identify returns who a valid token stands for, asking the database every time. So a ban, or the end of what was paid for,
// takes effect at the next call and not when the token expires.
func (s *Server) identify(ctx context.Context, token claims) (*caller, *refusal) {
	user, err := s.cfg.Players.UserOf(ctx, store.Identity{Issuer: s.cfg.Issuer, Subject: token.subject})
	switch {
	case errors.Is(err, store.ErrNotFound): // Only the login on the website makes an account.
		return nil, because(noAccount, "no account")
	case err != nil:
		return nil, s.failed(ctx, internal, err)
	case user.Status != store.StatusActive:
		return nil, because(noAccount, "account is "+user.Status)
	}
	paid, err := s.cfg.HasAccess(ctx, user.ID, s.cfg.Now())
	switch {
	case err != nil:
		return nil, s.failed(ctx, internal, err)
	case !paid:
		return nil, because(noAccess, "no agent access")
	}
	return &caller{user: user, subject: token.subject, client: token.client, scopes: token.scopes}, nil
}

func because(why refusal, reason string) *refusal {
	why.reason = reason
	return &why
}

// failed logs what went wrong on our side, unless the client has just left.
func (s *Server) failed(ctx context.Context, why refusal, err error) *refusal {
	telemetry.LogFailure(ctx, s.cfg.Logger, "agent not answered", err)
	why.left = telemetry.Cancelled(ctx, err)
	return &why
}

// bearer returns the token in the header, the only place where one is accepted.
func bearer(h http.Header) (string, bool) {
	values := h.Values("Authorization")
	if len(values) != 1 {
		return "", false
	}
	scheme, token, _ := strings.Cut(values[0], " ")
	return token, strings.EqualFold(scheme, "Bearer") && token != ""
}

// readCall reads one call.
func readCall(w http.ResponseWriter, r *http.Request) ([]byte, *refusal) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return nil, &tooLarge
	}
	if err != nil {
		return nil, &tooSlow
	}
	// Old revisions of the protocol allow many calls in one request, which would get around every limit.
	if bytes.HasPrefix(bytes.TrimLeft(body, " \t\r\n"), []byte("[")) {
		return nil, &batch
	}
	return body, nil
}

// calls counts the calls of each player that are being answered.
type calls struct {
	mu      sync.Mutex
	running map[string]int // By subject, so that it can count before the account is known.
}

func (c *calls) begin(subject string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running[subject] >= maxCalls {
		return false
	}
	c.running[subject]++
	return true
}

func (c *calls) end(subject string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running[subject]--; c.running[subject] == 0 {
		delete(c.running, subject)
	}
}

// recorder keeps an answer in memory.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *recorder) Write(b []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	return r.body.Write(b)
}
