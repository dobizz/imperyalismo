package mcpserver

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

const (
	testURL  = "http://localhost:8080/mcp"
	testGame = "http://localhost:5173"
	// challenge is what every refusal says that asks for another token.
	challenge = `resource_metadata="http://localhost:8080/.well-known/oauth-protected-resource/mcp", scope="game:read"`
)

// world is a server with a player alice, who has agent access, and everything that a test may change about it.
type world struct {
	t      *testing.T
	server *Server
	issuer *mcptest.Issuer
	mux    *http.ServeMux
	logs   bytes.Buffer

	mu     sync.Mutex
	now    time.Time
	users  map[string]store.User // By subject.
	paid   map[store.UserID]time.Time
	broken error
	// granted has the grants that count now.
	granted map[grantKey]store.AgentSeat
	// places are the matches of alice that the agent may play in.
	places []store.AgentPlace
	// view and report are what the player of every seat sees, unless blind says why there is none.
	view   *pb.ViewSnapshot
	report *pb.AwayReport
	blind  error
	// looked has the seats of which the view or the report was asked for, and since the ticks of those reports.
	looked []Seat
	since  []uint32
	// ordered has the commands of agents, and tried those that they only tried. Each gets the result, unless refused says why not.
	ordered, tried []givenOrder
	result         *pb.CommandResult
	refused        error
	// said has what agents wrote. Each gets the answer heard.
	said  []message
	heard pb.ChatResultCode
	// talk is what the player of every seat reads in the chat.
	talk Talk
	// asked counts the questions about accounts.
	asked int
	// mustWait and mustRest are how long a player has to wait before any call, and before something about no match. spent is what the
	// budget for reading in a match says. paid by whom is in calls, rests and reads.
	mustWait, mustRest time.Duration
	spent              error
	calls, rests       []string
	reads              []string
	// written is the log for the players, and counted has what the metrics count.
	written []store.AgentCall
	counted []string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, issuer: mcptest.NewIssuer(), mux: http.NewServeMux(), now: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)}
	t.Cleanup(w.issuer.Close)
	w.users = map[string]store.User{"alice-id": {ID: "alice", DisplayName: "Alice", Status: store.StatusActive}}
	w.paid = map[store.UserID]time.Time{"alice": w.now.Add(time.Hour)}
	server, err := New(Config{
		URL: testURL, Issuer: w.issuer.URL, PublicURL: testGame, Players: w, Grants: w, Views: w, Orders: w, Chats: w, Budgets: w, Log: w, Metrics: w, Catalogue: mcptest.Catalogue(),
		Logger: slog.New(slog.NewTextHandler(&w.logs, nil)),
		Now:    func() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.now },
		HasAccess: func(_ context.Context, user store.UserID, now time.Time) (bool, error) {
			w.mu.Lock()
			defer w.mu.Unlock()
			return w.paid[user].After(now), w.broken
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.server = server
	server.Register(w.mux)
	return w
}

// reading returns a tool that only reads.
func reading(name string) *mcp.Tool {
	return &mcp.Tool{Name: name, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}
}

func (w *world) UserOf(_ context.Context, identity store.Identity) (store.User, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked++
	user, ok := w.users[identity.Subject]
	if !ok || identity.Issuer != w.issuer.URL {
		return store.User{}, store.ErrNotFound
	}
	return user, nil
}

type grantKey struct {
	user          store.UserID
	match, client string
}

func (w *world) AgentSeat(_ context.Context, user store.UserID, match, client string) (store.AgentSeat, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if seat, ok := w.granted[grantKey{user, match, client}]; ok {
		return seat, nil
	}
	return store.AgentSeat{}, cmp.Or(w.broken, store.ErrNotFound)
}

func (w *world) AgentPlaces(_ context.Context, user store.UserID, client string) ([]store.AgentPlace, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if user != "alice" || client != testAgent {
		return nil, w.broken
	}
	return w.places, w.broken
}

func (w *world) View(_ context.Context, at Seat) (*pb.ViewSnapshot, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.looked = append(w.looked, at)
	return w.view, w.blind
}

func (w *world) Report(_ context.Context, at Seat, after uint32) (*pb.AwayReport, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.looked, w.since = append(w.looked, at), append(w.since, after)
	return w.report, w.blind
}

func (w *world) Talk(_ context.Context, at Seat) (Talk, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.looked = append(w.looked, at)
	return w.talk, w.blind
}

func (w *world) AgentCall(subject string) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, subject)
	return w.mustWait
}

func (w *world) AgentRead(user store.UserID) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rests = append(w.rests, string(user))
	return w.mustRest
}

func (w *world) Read(match store.MatchID, no int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reads = append(w.reads, fmt.Sprint(match, " ", no))
	return w.spent
}

func (w *world) Add(call store.AgentCall) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.written = append(w.written, call)
}

func (w *world) Called(tool, outcome string) { w.count(tool + " " + outcome) }

func (w *world) Refused(code string) { w.count("refused " + code) }

func (w *world) count(what string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.counted = append(w.counted, what)
}

// change changes the world while nobody looks at it.
func (w *world) change(f func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f()
}

// claims returns those of a good token of alice, changed by others. A nil value removes one.
func (w *world) claims(changes map[string]any) map[string]any {
	claims := w.issuer.Claims("alice-id", testURL, "openid "+ScopeRead, w.now)
	for name, value := range changes {
		claims[name] = value
		if value == nil {
			delete(claims, name)
		}
	}
	return claims
}

func (w *world) token(changes map[string]any) string { return w.issuer.Sign(w.claims(changes)) }

const callWhoami = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"whoami","arguments":{}}}`

// post returns a call without a token.
func (w *world) post(body io.Reader) *http.Request {
	r := httptest.NewRequestWithContext(w.t.Context(), http.MethodPost, Path, body)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Mcp-Protocol-Version", "2025-11-25")
	return r
}

func (w *world) do(r *http.Request) *http.Response {
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, r)
	return rec.Result()
}

// call sends a call with a token, or without one if it is empty.
func (w *world) call(token, body string) (int, string, http.Header) {
	w.t.Helper()
	r := w.post(strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	res := w.do(r)
	defer func() { _ = res.Body.Close() }()
	text, err := io.ReadAll(res.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	return res.StatusCode, string(text), res.Header
}

func (w *world) wantRefused(what, token string, status int, code, header, reason string) {
	w.t.Helper()
	w.logs.Reset()
	got, body, h := w.call(token, callWhoami)
	var answer map[string]string
	if err := json.Unmarshal([]byte(body), &answer); err != nil {
		w.t.Fatalf("%s: %d %s", what, got, body)
	}
	if got != status || answer["error"] != code || len(answer) != 2 || h.Get("WWW-Authenticate") != header || h.Get("Cache-Control") != "no-store" {
		w.t.Errorf("%s: %d %s, WWW-Authenticate %q; want %d %s, %q", what, got, body, h.Get("WWW-Authenticate"), status, code, header)
	}
	if reason != "" && !strings.Contains(w.logs.String(), reason) || reason == "" && w.logs.Len() > 0 {
		w.t.Errorf("%s: logged %q, want %q", what, &w.logs, reason)
	}
	if token != "" && strings.Contains(w.logs.String()+body, token) {
		w.t.Errorf("%s: the token is in the log or the answer", what)
	}
}

func (w *world) wantAnswered(what, token string) {
	w.t.Helper()
	if status, body, _ := w.call(token, callWhoami); status != http.StatusOK || !strings.Contains(body, `"untrusted_display_name":{"untrusted_text":"Alice","written_by":"your_player"}`) {
		w.t.Errorf("%s: %d %s", what, status, body)
	}
}

func TestTokens(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	at := func(d time.Duration) int64 { return w.now.Add(d).Unix() }
	for what, changes := range map[string]map[string]any{
		"right token":                   {},
		"several audiences":             {"aud": []string{"account", testURL}},
		"expired within the leeway":     {"exp": at(-20 * time.Second)},
		"valid soon, within the leeway": {"nbf": at(20 * time.Second)},
		"all scopes":                    {"scope": strings.Join(Scopes(), " ")},
	} {
		w.wantAnswered(what, w.token(changes))
	}

	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	private := w.issuer.Key().Key.(*rsa.PrivateKey)
	der, err := x509.MarshalPKIXPublicKey(private.Public())
	if err != nil {
		t.Fatal(err)
	}
	shared := func(key []byte) string {
		return mcptest.Sign(jose.HS256, jose.JSONWebKey{Key: key, KeyID: "first"}, w.claims(nil))
	}
	good := w.token(nil)
	parts := strings.Split(good, ".")
	encode := func(text string) string { return base64.RawURLEncoding.EncodeToString([]byte(text)) }
	forged, err := json.Marshal(w.claims(map[string]any{"sub": "bob-id"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ what, token, reason string }{
		{"audience of the website", w.token(map[string]any{"aud": "imperyalismo-server"}), "audience"},
		{"audience of another service", w.token(map[string]any{"aud": "https://elsewhere.example/mcp"}), "audience"},
		{"longer audience", w.token(map[string]any{"aud": testURL + "/x"}), "audience"},
		{"audience with a slash", w.token(map[string]any{"aud": testURL + "/"}), "audience"},
		{"shorter audience", w.token(map[string]any{"aud": testGame}), "audience"},
		{"audience in capitals", w.token(map[string]any{"aud": strings.ToUpper(testURL)}), "audience"},
		{"no audience", w.token(map[string]any{"aud": nil}), "audience"},
		{"our address only as the client", w.token(map[string]any{"aud": "account", "azp": testURL}), "audience"},
		{"expired", w.token(map[string]any{"exp": at(-leeway)}), "expired"},
		{"no expiry", w.token(map[string]any{"exp": nil}), "expired"},
		{"not valid yet", w.token(map[string]any{"nbf": at(leeway + time.Second)}), "not valid yet"},
		{"another issuer", w.token(map[string]any{"iss": "https://id.example/realms/other"}), "issuer"},
		{"longer issuer", w.token(map[string]any{"iss": w.issuer.URL + "/"}), "issuer"},
		{"no issuer", w.token(map[string]any{"iss": nil}), "issuer"},
		{"ID token", w.token(map[string]any{"typ": "ID"}), "type"},
		{"refresh token", w.token(map[string]any{"typ": "Refresh"}), "type"},
		{"offline token", w.token(map[string]any{"typ": "Offline"}), "type"},
		{"no type", w.token(map[string]any{"typ": nil}), "type"},
		{"no subject", w.token(map[string]any{"sub": nil}), "subject"},
		{"scope that is no text", w.token(map[string]any{"scope": 1}), "claims"},
		{"signed by a stranger", mcptest.Sign(jose.RS256, jose.JSONWebKey{Key: other, KeyID: "first"}, w.claims(nil)), "signature"},
		{"signed by a stranger with an unknown key ID", mcptest.Sign(jose.RS256, jose.JSONWebKey{Key: other, KeyID: "x"}, w.claims(nil)), "signature"},
		{"no algorithm", encode(`{"alg":"none"}`) + "." + parts[1] + ".", "signature"},
		{"no algorithm but a signature", encode(`{"alg":"none"}`) + "." + parts[1] + "." + parts[2], "signature"},
		{"public key as a shared key, DER", shared(der), "signature"},
		{"public key as a shared key, PEM", shared(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), "signature"},
		{"another algorithm of the same key", mcptest.Sign(jose.RS512, w.issuer.Key(), w.claims(nil)), "signature"},
		{"other claims under a good signature", parts[0] + "." + base64.RawURLEncoding.EncodeToString(forged) + "." + parts[2], "signature"},
		{"no signature", parts[0] + "." + parts[1] + ".", "signature"},
		{"no token at all", "x", "signature"},
		{"far too long", good + strings.Repeat("x", maxToken), "size"},
	} {
		w.wantRefused(c.what, c.token, http.StatusUnauthorized, "invalid_token", `Bearer error="invalid_token", `+challenge, c.reason)
	}
	w.wantRefused("no token", "", http.StatusUnauthorized, "not_signed_in", "Bearer "+challenge, "")
	w.wantAnswered("afterwards", good)
}

func TestOnlyTheHeaderCarriesAToken(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	good := w.token(nil)
	for what, c := range map[string]struct {
		change func(r *http.Request)
		want   int
	}{
		"as usual":       {func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+good) }, http.StatusOK},
		"small letters":  {func(r *http.Request) { r.Header.Set("Authorization", "bearer "+good) }, http.StatusOK},
		"two":            {func(r *http.Request) { r.Header["Authorization"] = []string{"Bearer " + good, "Bearer " + good} }, http.StatusUnauthorized},
		"another scheme": {func(r *http.Request) { r.Header.Set("Authorization", "Basic "+good) }, http.StatusUnauthorized},
		"no scheme":      {func(r *http.Request) { r.Header.Set("Authorization", good) }, http.StatusUnauthorized},
		"nothing after":  {func(r *http.Request) { r.Header.Set("Authorization", "Bearer ") }, http.StatusUnauthorized},
		"in the address": {func(r *http.Request) { r.URL.RawQuery = "access_token=" + good }, http.StatusUnauthorized},
		"as a cookie":    {func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "session", Value: good}) }, http.StatusUnauthorized}, //nolint:gosec // A request cookie has no flags.
	} {
		r := w.post(strings.NewReader(callWhoami))
		c.change(r)
		res := w.do(r)
		_ = res.Body.Close()
		if res.StatusCode != c.want {
			t.Errorf("%s: status = %d, want %d", what, res.StatusCode, c.want)
		}
	}
}

// Each of these happens between two calls with the same token.
func TestWhatEndsBetweenTwoCalls(t *testing.T) {
	t.Parallel()
	status := func(s string) func(w *world) {
		return func(w *world) { w.users["alice-id"] = store.User{ID: "alice", Status: s} }
	}
	for _, c := range []struct {
		what   string
		change func(w *world)
		status int
		code   string
		header string
		reason string
	}{
		{"account deleted", func(w *world) { delete(w.users, "alice-id") }, http.StatusForbidden, "account_refused", "", "no account"},
		{"suspended", status(store.StatusSuspended), http.StatusForbidden, "account_refused", "", "account is suspended"},
		{"banned", status(store.StatusBanned), http.StatusForbidden, "account_refused", "", "account is banned"},
		{"never paid", func(w *world) { delete(w.paid, "alice") }, http.StatusForbidden, "agent_access_required", "", "no agent access"},
		{"access ended a second ago", func(w *world) { w.paid["alice"] = w.now.Add(-time.Second) }, http.StatusForbidden, "agent_access_required", "", "no agent access"},
		{"access ends now", func(w *world) { w.paid["alice"] = w.now }, http.StatusForbidden, "agent_access_required", "", "no agent access"},
		{"token expired", func(w *world) { w.now = w.now.Add(6 * time.Minute) }, http.StatusUnauthorized, "invalid_token", `Bearer error="invalid_token", ` + challenge, "expired"},
		{"database gone", func(w *world) { w.broken = errors.New("no database") }, http.StatusInternalServerError, "internal", "", "no database"},
	} {
		w := newWorld(t)
		token := w.token(nil)
		w.wantAnswered("before: "+c.what, token)
		w.change(func() { c.change(w) })
		w.wantRefused(c.what, token, c.status, c.code, c.header, c.reason)
		if c.status == http.StatusForbidden && !strings.Contains(w.logs.String(), "subject=alice-id") {
			t.Errorf("%s: logged %s", c.what, &w.logs)
		}
	}
}

func TestScopes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	called := 0
	addTool(w.server, ScopeMilitary, reading("march"), func(context.Context, *caller, nothing) (nothing, error) {
		called++
		return nothing{}, nil
	})
	header := func(scope string) string {
		return `Bearer error="insufficient_scope", ` + strings.Replace(challenge, ScopeRead, scope, 1)
	}
	// The challenge has what the login allows already, because the next one replaces it.
	for scope, all := range map[any]string{
		nil: ScopeRead, "": ScopeRead, "openid": ScopeRead, "game:readx": ScopeRead, "game:": ScopeRead,
		ScopeChat: ScopeRead + " " + ScopeChat, ScopeMilitary: ScopeRead + " " + ScopeMilitary,
	} {
		w.wantRefused("whoami", w.token(map[string]any{"scope": scope}), http.StatusForbidden, "insufficient_scope", header(all), "reason=scope")
	}
	march := strings.Replace(callWhoami, "whoami", "march", 1)
	status, body, h := w.call(w.token(nil), march)
	if status != http.StatusForbidden || !strings.Contains(body, `"insufficient_scope"`) || h.Get("WWW-Authenticate") != header(ScopeRead+" "+ScopeMilitary) || called > 0 {
		t.Errorf("without its scope: %d %s %v, called %d times", status, body, h, called)
	}
	if status, body, _ = w.call(w.token(map[string]any{"scope": ScopeRead + " " + ScopeMilitary}), march); status != http.StatusOK || called != 1 {
		t.Errorf("with its scope: %d %s, called %d times", status, body, called)
	}
}

func TestOrigin(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		for _, c := range []struct {
			origins []string
			allowed bool
		}{
			{nil, true},
			{[]string{testGame}, true},
			{[]string{""}, false},
			{[]string{"null"}, false},
			{[]string{"https://evil.example"}, false},
			{[]string{testGame + ".evil.example"}, false},
			{[]string{testGame, "https://evil.example"}, false},
			{[]string{"http://localhost:6274"}, false},
		} {
			r := w.post(strings.NewReader(callWhoami))
			r.Method = method
			r.Header["Origin"] = c.origins
			res := w.do(r)
			_ = res.Body.Close()
			want := http.StatusForbidden
			if c.allowed {
				want = http.StatusUnauthorized // There is no token.
			}
			if res.StatusCode != want {
				t.Errorf("%s from %q: status = %d, want %d", method, c.origins, res.StatusCode, want)
			}
			for name := range res.Header {
				if strings.HasPrefix(name, "Access-Control-") {
					t.Errorf("%s from %q: %s is set", method, c.origins, name)
				}
			}
		}
	}
}

func TestMetadata(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	res := w.do(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/.well-known/oauth-protected-resource/mcp", nil))
	defer func() { _ = res.Body.Close() }()
	var got map[string]any
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"resource": testURL, "authorization_servers": []any{w.issuer.URL}, "scopes_supported": []any{ScopeRead},
		"bearer_methods_supported": []any{"header"}, "resource_name": "Imperyalismo",
	}
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/json" || !maps.EqualFunc(got, want, func(a, b any) bool {
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		return bytes.Equal(x, y)
	}) {
		t.Errorf("%d %v, want %v", res.StatusCode, got, want)
	}
}

func TestMethods(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for method, want := range map[string]int{
		http.MethodGet: http.StatusMethodNotAllowed, http.MethodDelete: http.StatusMethodNotAllowed,
		http.MethodPut: http.StatusMethodNotAllowed, http.MethodOptions: http.StatusMethodNotAllowed, http.MethodPost: http.StatusOK,
	} {
		r := w.post(strings.NewReader(callWhoami))
		r.Method = method
		r.Header.Set("Authorization", "Bearer "+w.token(nil))
		res := w.do(r)
		_ = res.Body.Close()
		if res.StatusCode != want || (want != http.StatusOK) != (res.Header.Get("Allow") != "") {
			t.Errorf("%s: %d, Allow %q", method, res.StatusCode, res.Header.Get("Allow"))
		}
	}
	// Some clients begin with a GET to learn where to sign in.
	res := w.do(httptest.NewRequestWithContext(t.Context(), http.MethodGet, Path, nil))
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized || res.Header.Get("WWW-Authenticate") != "Bearer "+challenge {
		t.Errorf("GET without a token: %d %v", res.StatusCode, res.Header)
	}
}

func TestCalls(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	token := w.token(nil)
	call := func(method string) string { return `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{}}` }
	for _, c := range []struct {
		what, body string
		status     int
		want       string
	}{
		{"the tools", call("tools/list"), http.StatusOK, `"name":"whoami"`},
		{"who may keep the tools", call("tools/list"), http.StatusOK, `"cacheScope":"private"`},
		{"an unknown tool", strings.Replace(callWhoami, "whoami", "win_the_match", 1), http.StatusOK, "unknown tool"},
		{"two calls at once", " [" + callWhoami + "," + strings.Replace(callWhoami, ":1,", ":2,", 1) + "]", http.StatusBadRequest, "one_call_only"},
		{"one call as a list", "[" + callWhoami + "]", http.StatusBadRequest, "one_call_only"},
		{"no JSON", "{", http.StatusBadRequest, ""},
		{"nothing", "", http.StatusBadRequest, ""},
		{"as long as allowed", callWhoami + strings.Repeat(" ", maxBody-len(callWhoami)), http.StatusOK, "Alice"},
		{"one byte too many", callWhoami + strings.Repeat(" ", maxBody+1-len(callWhoami)), http.StatusRequestEntityTooLarge, "too_large"},
	} {
		if status, body, _ := w.call(token, c.body); status != c.status || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s, want %d with %q", c.what, status, body, c.status, c.want)
		}
	}

	r := w.post(iotest.ErrReader(errors.New("gone")))
	r.Header.Set("Authorization", "Bearer "+token)
	res := w.do(r)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusRequestTimeout {
		t.Errorf("a body that never comes: %d", res.StatusCode)
	}

	// It would stay open for ever.
	r = w.post(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"subscriptions/listen","params":{"notifications":{"toolsListChanged":true},` +
		`"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Mcp-Protocol-Version", "2026-07-28")
	r.Header.Set("Mcp-Method", "subscriptions/listen")
	res = w.do(r)
	text, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound || !strings.Contains(string(text), "method not found") {
		t.Errorf("a subscription: %d %s", res.StatusCode, text)
	}
}

func TestCallsAtOnceAndSlowTools(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.users["bob-id"], w.paid["bob"] = store.User{ID: "bob", DisplayName: "Alice", Status: store.StatusActive}, w.now.Add(time.Hour)
	w.server.callTime = time.Second
	started := make(chan bool, maxCalls)
	addTool(w.server, ScopeRead, reading("wait"), func(ctx context.Context, _ *caller, _ nothing) (nothing, error) {
		started <- true
		<-ctx.Done()
		return nothing{}, ctx.Err()
	})
	addTool(w.server, ScopeRead, reading("fall"), func(context.Context, *caller, nothing) (nothing, error) { panic("over") })
	alice, bob := w.token(nil), w.token(map[string]any{"sub": "bob-id"})
	var answers sync.WaitGroup
	for range maxCalls {
		answers.Go(func() {
			if status, body, h := w.call(alice, strings.Replace(callWhoami, "whoami", "wait", 1)); status != http.StatusServiceUnavailable ||
				!strings.Contains(body, `"timeout"`) || h.Get("Retry-After") == "" {
				t.Errorf("a tool that never ends: %d %s", status, body)
			}
		})
	}
	for range maxCalls {
		wait.Receive(t, time.Minute, "a call to start", started)
	}
	before := w.asked
	if status, body, h := w.call(alice, callWhoami); status != http.StatusTooManyRequests || h.Get("Retry-After") == "" || w.asked != before {
		t.Errorf("one too many: %d %s, after %d questions to the database", status, body, w.asked-before)
	}
	w.wantAnswered("another player meanwhile", bob)
	wait.Done(t, time.Minute, "the calls to time out", answers.Wait)
	w.wantAnswered("afterwards", alice)
	if len(w.server.calls.running) > 0 {
		t.Errorf("still running: %v", w.server.calls.running)
	}

	if status, body, _ := w.call(alice, strings.Replace(callWhoami, "whoami", "fall", 1)); status != http.StatusOK || !strings.Contains(body, "internal error") || strings.Contains(body, "over") {
		t.Errorf("a tool that panics: %d %s", status, body)
	}
}

func TestKeysAreAskedForSparingly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	good := w.token(nil)
	w.wantRefused("no token yet that could be one", "x", http.StatusUnauthorized, "invalid_token", `Bearer error="invalid_token", `+challenge, "signature")
	if settings, keys := w.issuer.Asked(); settings+keys != 0 {
		t.Errorf("asked %d and %d times because of nonsense", settings, keys)
	}
	var first sync.WaitGroup
	for range maxCalls { // All of them need the keys, which only one fetches.
		first.Go(func() { w.wantAnswered("first", good) })
	}
	wait.Done(t, time.Minute, "the first calls", first.Wait)
	w.issuer.Rotate("second") // Everything signed from here on has an unknown key.
	for range 50 {
		_, _, _ = w.call(w.token(nil), callWhoami)
		w.wantAnswered("the old key", good)
	}
	if settings, keys := w.issuer.Asked(); settings != 1 || keys != 1 {
		t.Errorf("asked %d times for the settings and %d times for the keys, want once each", settings, keys)
	}
	w.change(func() { w.now = w.now.Add(askEvery) })
	w.wantAnswered("the new key, a little later", w.token(nil))
	for range 50 {
		_, _, _ = w.call(good, callWhoami) // The old key is gone.
	}
	if settings, keys := w.issuer.Asked(); settings != 1 || keys != 2 {
		t.Errorf("asked %d times for the settings and %d times for the keys, want 1 and 2", settings, keys)
	}
}

func TestLoginServiceIsAway(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	token := w.token(nil)
	w.issuer.Break(true)
	for range 20 { // Not "invalid", or agents would ask their players to sign in again.
		w.wantRefused("before the settings", token, http.StatusServiceUnavailable, "unavailable", "", "answered 502")
	}
	if settings, _ := w.issuer.Asked(); settings != 1 {
		t.Errorf("asked %d times", settings)
	}
	w.issuer.Break(false)
	w.change(func() { w.now = w.now.Add(askEvery) })
	w.wantAnswered("again there", token)

	w.issuer.Rotate("second")
	w.issuer.Break(true)
	w.change(func() { w.now = w.now.Add(askEvery) })
	for range 20 {
		w.wantRefused("an unknown key", w.token(nil), http.StatusServiceUnavailable, "unavailable", "", "answered 502")
	}
	if _, keys := w.issuer.Asked(); keys != 2 {
		t.Errorf("asked %d times for the keys", keys)
	}
	w.wantAnswered("a known key", token)
}

// An issuer without a list of keys is of no use.
func TestStrangeLoginService(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var strange *httptest.Server
	strange = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(rw, `{"issuer":"`+strange.URL+`","jwks_uri":1}`)
	}))
	defer strange.Close()
	w.server.tokens.issuer = strange.URL
	status, body, _ := w.call(w.token(map[string]any{"iss": strange.URL}), callWhoami)
	if status != http.StatusServiceUnavailable {
		t.Errorf("%d %s", status, body)
	}
}

func TestNew(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	full := w.server.cfg
	for _, c := range []struct {
		url, issuer, want string
	}{
		{"https://play.example/mcp", "https://id.example/realms/x", ""},
		{"https://play.example:8443/mcp", "https://id.example/realms/x", ""},
		{"http://localhost:8080/mcp", "http://localhost:8081/realms/x", ""},
		{"http://127.0.0.1:8080/mcp", "https://id.example/realms/x", ""},
		{"http://[::1]:8080/mcp", "http://127.0.0.1:1/x", ""},
		{"", "https://id.example", "MCP_URL"},
		{"/mcp", "https://id.example", "MCP_URL"},
		{"https://play.example", "https://id.example", "MCP_URL"},
		{"https://play.example/mcp/", "https://id.example", "MCP_URL"},
		{"https://play.example/x/mcp", "https://id.example", "MCP_URL"},
		{"https://play.example/mcp?x", "https://id.example", "MCP_URL"},
		{"https://play.example/mcp?", "https://id.example", "MCP_URL"},
		{"https://play.example/mcp#", "https://id.example", "MCP_URL"},
		{"https://me@play.example/mcp", "https://id.example", "MCP_URL"},
		{"https://Play.example/mcp", "https://id.example", "MCP_URL"},
		{"http://play.example/mcp", "https://id.example", "MCP_URL"},
		{"ftp://localhost/mcp", "https://id.example", "MCP_URL"},
		{"https://[/mcp", "https://id.example", "MCP_URL"},
		{"https://play.example/mcp", "", "OIDC_ISSUER"},
		{"https://play.example/mcp", "http://id.example/realms/x", "OIDC_ISSUER"},
		{"https://play.example/mcp", "http://localhost:8081/realms/x", "OIDC_ISSUER"}, // The default, so it was forgotten.
	} {
		cfg := full
		cfg.URL, cfg.Issuer = c.url, c.issuer
		if _, err := New(cfg); (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q with %q: %v, want %q", c.url, c.issuer, err, c.want)
		}
	}
	full.Now = nil
	if s, err := New(full); err != nil || time.Since(s.cfg.Now()) > time.Minute {
		t.Errorf("without a clock: %v", err)
	}
	for what, forget := range map[string]func(*Config){
		"players": func(c *Config) { c.Players = nil }, "grants": func(c *Config) { c.Grants = nil },
		"views": func(c *Config) { c.Views = nil }, "a catalogue": func(c *Config) { c.Catalogue = nil },
		"budgets": func(c *Config) { c.Budgets = nil }, "a log": func(c *Config) { c.Log = nil }, "metrics": func(c *Config) { c.Metrics = nil },
		"goods in the catalogue": func(c *Config) { c.Catalogue = []byte(`{}`) },
		"keys in the catalogue":  func(c *Config) { c.Catalogue = bytes.ReplaceAll(c.Catalogue, []byte(`"key"`), []byte(`"name"`)) },
	} {
		cfg := full
		forget(&cfg)
		if _, err := New(cfg); err == nil {
			t.Errorf("a server without %s", what)
		}
	}
}

// Whatever somebody sends as a token, it is refused and nothing breaks.
func FuzzAuthorization(f *testing.F) {
	issuer := mcptest.NewIssuer()
	f.Cleanup(issuer.Close)
	now := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	server, err := New(Config{
		URL: testURL, Issuer: issuer.URL, PublicURL: testGame, Players: nobody{}, Grants: nobody{}, Views: nobody{}, Orders: nobody{}, Chats: nobody{},
		Budgets: mcptest.Unlimited{}, Log: mcptest.Unlimited{}, Metrics: mcptest.Unlimited{}, Catalogue: mcptest.Catalogue(), Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return now },
		HasAccess: func(context.Context, store.UserID, time.Time) (bool, error) { panic("a token was accepted") },
	})
	if err != nil {
		f.Fatal(err)
	}
	mux := http.NewServeMux()
	server.Register(mux)
	bad := issuer.Sign(issuer.Claims("x", "elsewhere", ScopeRead, now))
	for _, seed := range []string{"", "Bearer", "Bearer ", "Bearer x", "bearer a.b.c", "Bearer " + bad, "Bearer " + bad[:len(bad)/2], "Bearer eyJhbGciOiJub25lIn0.e30."} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, header string) {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, Path, strings.NewReader(callWhoami))
		r.Header["Authorization"] = []string{header}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%q: %d %s", header, rec.Code, rec.Body)
		}
	})
}

type nobody struct {
	Views
	Orders
	Chats
}

func (nobody) AgentPlaces(context.Context, store.UserID, string) ([]store.AgentPlace, error) {
	panic("a token was accepted")
}

func (nobody) AgentSeat(context.Context, store.UserID, string, string) (store.AgentSeat, error) {
	panic("a token was accepted")
}

func (nobody) UserOf(context.Context, store.Identity) (store.User, error) {
	panic("a token was accepted")
}

func TestWhoami(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, body, _ := w.call(w.token(map[string]any{"scope": "openid " + ScopeChat + " offline_access " + ScopeRead}), callWhoami)
	var answer struct {
		Result struct{ StructuredContent self }
	}
	if err := json.Unmarshal([]byte(body), &answer); err != nil {
		t.Fatal(err)
	}
	if got := answer.Result.StructuredContent; got.Name == nil || got.Name.Text != "Alice" || got.Name.WrittenBy != byPlayer || got.ClientID != "imperyalismo-agent" || !slices.Equal(got.Scopes, []string{ScopeRead, ScopeChat}) {
		t.Errorf("%+v in %s", got, body)
	}
}
