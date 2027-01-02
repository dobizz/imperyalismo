package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const testOrigin = "http://localhost:5173"

// site is the whole API with real sessions and a database of its own.
type site struct {
	t       *testing.T
	store   *store.Store
	pool    *pgxpool.Pool
	handler http.Handler
	log     *bytes.Buffer
	metrics *telemetry.Metrics
	// agents can be changed before a request.
	agents *Agents
}

func newSite(t *testing.T, nations ...string) *site {
	t.Helper()
	s := &site{t: t, pool: storetest.New(t), log: &bytes.Buffer{}, metrics: telemetry.NewMetrics()}
	s.store = store.New(s.pool)
	logger := telemetry.NewLogger(s.log)
	gate := auth.New(auth.Config{PublicURL: testOrigin}, s.store, logger)
	l := lobby.New(s.store, billing.NewEntitlements(s.store), lobby.Config{Nations: nations, ContentHash: []byte{1}, RulesetVersion: "1", NationNames: map[string]string{"france": "France"}, Minor: []lobby.Nation{{Key: "kilwa", Name: "Kilwa"}}})
	entitlements := billing.NewEntitlements(s.store)
	s.agents = NewAgents(AgentsConfig{
		MayReadLog: func(store.UserID) time.Duration { return 0 }, Budgets: func(store.MatchID, store.UserID) []AgentBudget { return nil },
		Store: s.store, Gate: gate, Logger: logger, Address: "https://play.example/mcp", Client: "imperyalismo-agent", Scopes: mcpserver.Scopes(),
		HasAccess: func(ctx context.Context, user store.UserID, now time.Time) (bool, error) {
			return entitlements.Has(ctx, user, billing.MCPAccess, now)
		},
		// What the match does with a confirmed command is tested in internal/gateway.
		Confirm: func(ctx context.Context, user store.UserID, request string) (string, error) {
			_, err := s.store.AnswerRequest(ctx, user, request, true)
			if err == nil {
				err = s.store.FinishRequest(ctx, request, 1, 7)
			}
			return "accepted", err
		},
		Decline: func(ctx context.Context, user store.UserID, request string) error {
			_, err := s.store.AnswerRequest(ctx, user, request, false)
			return err
		},
	})
	s.handler = telemetry.Middleware(logger, s.metrics, NewHandler(nil, testOrigin, NewMatches(l, gate, logger), NewModeration(s.store, gate, logger), s.agents))
	return s
}

// signIn returns the account of a named player. Their session token is the name.
func (s *site) signIn(name string) store.UserID {
	s.t.Helper()
	user, err := s.store.SignIn(s.t.Context(), store.Identity{Issuer: "i", Subject: name}, name+"@example.com")
	if err != nil {
		s.t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(name))
	if err := s.store.CreateSession(s.t.Context(), user.ID, hash[:], "", time.Now().Add(time.Hour)); err != nil {
		s.t.Fatal(err)
	}
	if err := s.store.SetDisplayName(s.t.Context(), user.ID, name); err != nil {
		s.t.Fatal(err)
	}
	return user.ID
}

// do sends a request as the named player, or as nobody.
func (s *site) do(player, method, path, body string) *httptest.ResponseRecorder {
	s.t.Helper()
	r := httptest.NewRequestWithContext(s.t.Context(), method, path, strings.NewReader(body))
	r.Header.Set("Origin", testOrigin)
	if player != "" {
		r.AddCookie(&http.Cookie{Name: "session", Value: player}) //nolint:gosec // A request cookie has no flags.
	}
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, r)
	return rec
}

// want sends a request, checks the status and decodes the answer.
func (s *site) want(status int, player, method, path, body string) map[string]any {
	s.t.Helper()
	rec := s.do(player, method, path, body)
	if rec.Code != status {
		s.t.Errorf("%s %s %s as %q: status = %d %s, want %d", method, path, body, player, rec.Code, rec.Body, status)
	}
	var answer map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	return answer
}

func (s *site) refuse(status int, code, player, method, path, body string) {
	s.t.Helper()
	if got := s.want(status, player, method, path, body)["error"]; got != code {
		s.t.Errorf("%s %s %s: error = %v, want %s", method, path, body, got, code)
	}
}

// equal compares JSON values by their text.
func (s *site) equal(what string, got any, want string) {
	s.t.Helper()
	text, err := json.Marshal(got)
	if err != nil {
		s.t.Fatal(err)
	}
	if string(text) != want {
		s.t.Errorf("%s = %s\nwant %s", what, text, want)
	}
}

const (
	get, post, matchesPath = http.MethodGet, http.MethodPost, "/api/matches"
	missingMatch           = matchesPath + "/00000000-0000-4000-8000-000000000000"
)

func TestMatchesNeedASessionAndTheOrigin(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.signIn("alice")
	for _, route := range [][2]string{
		{get, matchesPath},
		{post, matchesPath},
		{get, missingMatch},
		{get, missingMatch + "/results"},
		{post, missingMatch + "/join"},
		{post, matchesPath + "/join"},
		{http.MethodPut, missingMatch + "/nation"},
		{post, missingMatch + "/start"},
		{http.MethodDelete, missingMatch + "/seat"},
		{get, "/api/nations"},
	} {
		s.refuse(http.StatusUnauthorized, "not_signed_in", "", route[0], route[1], "{}")
		if route[0] == get {
			continue
		}
		r := httptest.NewRequestWithContext(t.Context(), route[0], route[1], strings.NewReader("{}"))
		r.AddCookie(&http.Cookie{Name: "session", Value: "alice"}) //nolint:gosec // A request cookie has no flags.
		rec := httptest.NewRecorder()
		s.handler.ServeHTTP(rec, r)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%v without an origin: status = %d", route, rec.Code)
		}
	}
}

func TestCreateListAndJoin(t *testing.T) {
	t.Parallel()
	s := newSite(t, "ming", "venice", "mali", "inca")
	s.signIn("alice")
	s.signIn("bob")

	created := s.want(http.StatusCreated, "alice", post, matchesPath,
		`{"name":"Friday game","duration_days":7,"max_seats":4,"private":true,"bots":["hard"]}`)
	id, code := fmt.Sprint(created["id"]), fmt.Sprint(created["invite_code"])
	at, _ := json.Marshal(created["created_at"])
	common := `"created_at":` + string(at) + `,"duration_days":7,"host":"alice","id":"` + id + `",`
	detailed := strings.Replace(common, `"host"`, `"ended_by":null,"host"`, 1)
	aliceSeat := `{"agent":false,"bot_level":null,"controller":"human","eliminated":false,"eliminated_tick":null,"elimination":null,"nation":null,"picked":false,"player":"alice","seat_no":1,"you":%t},`
	botSeat := `{"agent":false,"bot_level":"hard","controller":"bot","eliminated":false,"eliminated_tick":null,"elimination":null,"nation":null,"picked":false,"player":null,"seat_no":2,"you":false}`
	s.equal("created", created, `{"bots":1,`+detailed+`"invite_code":"`+code+
		`","is_host":true,"late_join":false,"max_seats":4,"name":"Friday game","private":true,"seats":[`+fmt.Sprintf(aliceSeat, true)+botSeat+
		`],"seats_taken":2,"status":"lobby","suspended":false,"tutorial":false,"winner":null}`)

	path := matchesPath + "/" + id
	s.equal("bob's list", s.want(http.StatusOK, "bob", get, matchesPath, ""), `{"finished":[],"mine":[],"open":[]}`)
	// A private match and one that does not exist answer the same, byte for byte.
	for _, body := range []string{`{}`, `{"invite_code":"wrong"}`} {
		private, missing := s.do("bob", post, path+"/join", body), s.do("bob", post, missingMatch+"/join", body)
		if private.Code != http.StatusNotFound || private.Code != missing.Code || private.Body.String() != missing.Body.String() {
			t.Errorf("private answers %d %s, missing answers %d %s", private.Code, private.Body, missing.Code, missing.Body)
		}
	}
	s.refuse(http.StatusNotFound, "not_found", "bob", get, path, "")
	s.refuse(http.StatusNotFound, "not_found", "bob", get, matchesPath+"/nonsense", "")

	joined := s.want(http.StatusOK, "bob", post, path+"/join", `{"invite_code":"`+code+`"}`)
	s.equal("joined", joined, `{"bots":1,`+detailed+
		`"is_host":false,"late_join":false,"max_seats":4,"name":"Friday game","private":true,"seats":[`+fmt.Sprintf(aliceSeat, false)+botSeat+
		`,{"agent":false,"bot_level":null,"controller":"human","eliminated":false,"eliminated_tick":null,"elimination":null,"nation":null,"picked":false,"player":"bob","seat_no":3,"you":true}],"seats_taken":3,"status":"lobby","suspended":false,"tutorial":false,"winner":null}`)
	s.equal("seen again", s.want(http.StatusOK, "bob", get, path, ""), func() string { b, _ := json.Marshal(joined); return string(b) }())
	s.equal("bob's list after joining", s.want(http.StatusOK, "bob", get, matchesPath, ""), `{"finished":[],"mine":[{"bots":1,`+common+
		`"is_host":false,"late_join":false,"max_seats":4,"name":"Friday game","private":true,"seats_taken":3,"status":"lobby","suspended":false,"tutorial":false}],"open":[]}`)

	if log := s.log.String(); strings.Contains(log, code) || !strings.Contains(log, `"/api/matches/{id}/join"`) {
		t.Errorf("want an access log without the invite code, got:\n%s", log)
	}
}

// Everybody in a match learns who has lost and won, but only the loser how.
func TestEliminatedPlayers(t *testing.T) {
	t.Parallel()
	s := newSite(t, "ming", "venice")
	s.signIn("alice")
	bob := s.signIn("bob")
	created := s.want(http.StatusCreated, "alice", post, matchesPath, `{"name":"Friday game","duration_days":7,"max_seats":2}`)
	path := matchesPath + "/" + fmt.Sprint(created["id"])
	s.want(http.StatusOK, "bob", post, path+"/join", `{}`)
	for _, sql := range []string{
		"UPDATE matches SET status = 'finished', winner_seat = 1",
		"UPDATE match_seats SET eliminated_tick = 1234, elimination = 'economic' WHERE user_id = '" + string(bob) + "'",
	} {
		if _, err := s.pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	for player, want := range map[string]string{
		"alice": `[false,true,null,null]`, "bob": `[false,true,"economic",1234]`,
	} {
		m := s.want(http.StatusOK, player, get, path, "")
		if m["winner"] != 1.0 || m["status"] != "finished" {
			t.Errorf("%s sees %v", player, m)
		}
		seats, _ := m["seats"].([]any)
		first, _ := seats[0].(map[string]any)
		second, _ := seats[1].(map[string]any)
		s.equal(player, []any{first["eliminated"], second["eliminated"], second["elimination"], second["eliminated_tick"]}, want)
	}
	s.refuse(http.StatusConflict, "eliminated", "bob", post, path+"/join", `{}`)
}

func TestJoinByCode(t *testing.T) {
	t.Parallel()
	s := newSite(t, "ming", "venice")
	s.signIn("alice")
	s.signIn("bob")
	created := s.want(http.StatusCreated, "alice", post, matchesPath,
		`{"name":"Friday game","duration_days":7,"max_seats":2,"private":true}`)
	code := fmt.Sprint(created["invite_code"])
	const join = matchesPath + "/join"
	s.refuse(http.StatusBadRequest, "bad_request", "bob", post, join, `[]`)
	s.refuse(http.StatusNotFound, "not_found", "bob", post, join, `{}`)
	joined := s.want(http.StatusOK, "bob", post, join, `{"invite_code":"`+code+`"}`)
	if joined["id"] != created["id"] || joined["seats_taken"] != 2.0 || joined["invite_code"] != nil {
		t.Errorf("joined = %v", joined)
	}
	if strings.Contains(s.log.String(), code) {
		t.Error("the access log holds the invite code")
	}
}

func TestTutorial(t *testing.T) {
	t.Parallel()
	s := newSite(t, lobby.TutorialSeats...)
	s.signIn("alice")
	s.signIn("bob")
	path := matchesPath + "/tutorial"
	s.refuse(http.StatusUnauthorized, "not_signed_in", "", post, path, "")
	got := s.want(http.StatusOK, "alice", post, path, "")
	if got["tutorial"] != true || got["status"] != "starting" || got["is_host"] != true || got["late_join"] != false {
		t.Errorf("the tutorial is %v", got)
	}
	if _, ok := got["invite_code"]; ok {
		t.Error("the host could invite somebody")
	}
	if again := s.want(http.StatusOK, "alice", post, path, ""); again["id"] != got["id"] {
		t.Errorf("%v and %v", got["id"], again["id"])
	}
	s.refuse(http.StatusNotFound, "not_found", "bob", get, matchesPath+"/"+fmt.Sprint(got["id"]), "")
	other := newSite(t, "ming", "mali")
	other.signIn("alice")
	other.refuse(http.StatusServiceUnavailable, "too_few_nations", "alice", post, path, "")
}

func TestPickNationAndStart(t *testing.T) {
	t.Parallel()
	s := newSite(t, "ming", "venice")
	alice := s.signIn("alice")
	s.signIn("bob")
	if err := billing.NewEntitlements(s.store).Grant(t.Context(), alice, billing.NationPick, "test", time.Now().Add(-time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	created := s.want(http.StatusCreated, "alice", post, matchesPath, `{"name":"Game one","max_seats":2,"duration_days":7}`)
	path := fmt.Sprint(matchesPath, "/", created["id"])
	const put = http.MethodPut
	ming := `{"nation":"ming"}`

	s.refuse(http.StatusConflict, "too_few_players", "alice", post, path+"/start", "")
	s.refuse(http.StatusForbidden, "premium_required", "bob", put, path+"/nation", ming)
	s.refuse(http.StatusBadRequest, "unknown_nation", "alice", put, path+"/nation", `{}`)
	s.refuse(http.StatusBadRequest, "bad_request", "alice", put, path+"/nation", `{"nation":1}`)
	s.refuse(http.StatusNotFound, "not_found", "alice", put, missingMatch+"/nation", ming)
	s.want(http.StatusOK, "bob", post, path+"/join", `{}`)
	seat := func(match map[string]any, i int) map[string]any { return match["seats"].([]any)[i].(map[string]any) }
	if got := seat(s.want(http.StatusOK, "alice", put, path+"/nation", ming), 0); got["nation"] != "ming" || got["picked"] != true {
		t.Errorf("alice's seat = %v", got)
	}
	s.refuse(http.StatusForbidden, "not_host", "bob", post, path+"/start", "")
	started := s.want(http.StatusOK, "alice", post, path+"/start", "")
	if got := seat(started, 1); started["status"] != "starting" || got["nation"] != "venice" || got["picked"] != false {
		t.Errorf("match = %v", started)
	}
	s.refuse(http.StatusConflict, "match_closed", "alice", post, path+"/start", "")
}

func TestMatchRefusals(t *testing.T) {
	t.Parallel()
	s := newSite(t, "ming", "venice", "mali")
	alice := s.signIn("alice")
	s.signIn("bob")
	const bad = http.StatusBadRequest
	for _, tt := range []struct {
		status     int
		code, body string
	}{
		{bad, "bad_request", ``},
		{bad, "bad_request", `[]`},
		{bad, "bad_request", `{"name":"Game one","max_seats":2,"duration_days":7}{}`},
		{bad, "bad_request", `{"name":"Game one","max_seats":2,"duration_days":7,"host":"bob"}`},
		{bad, "bad_request", `{"name":"Game one","max_seats":"2"}`},
		{http.StatusRequestEntityTooLarge, "too_large", `{"name":"` + strings.Repeat("a", maxLobbyBody) + `"}`},
		{http.StatusRequestEntityTooLarge, "too_large", `{}` + strings.Repeat(" ", maxLobbyBody)},
		{bad, "invalid_name", `null`},
		{bad, "invalid_name", `{"name":"x","max_seats":2,"duration_days":7}`},
		{bad, "invalid_duration", `{"name":"Game one","max_seats":2,"duration_days":0}`},
		{bad, "invalid_duration", `{"name":"Game one","max_seats":2,"duration_days":8}`},
		{bad, "invalid_seats", `{"name":"Game one","duration_days":7}`},
		{bad, "invalid_bots", `{"name":"Game one","max_seats":2,"duration_days":7,"bots":["x"]}`},
		{http.StatusForbidden, "premium_required", `{"name":"Game one","max_seats":2,"duration_days":null}`},
		{http.StatusServiceUnavailable, "too_few_nations", `{"name":"Game one","max_seats":4,"duration_days":7}`},
	} {
		s.refuse(tt.status, tt.code, "alice", post, matchesPath, tt.body)
	}

	small := `{"name":"Game one","max_seats":2,"duration_days":7,"bots":["easy"]}`
	full := s.want(http.StatusCreated, "alice", post, matchesPath, small)
	s.want(http.StatusCreated, "alice", post, matchesPath, small)
	s.refuse(http.StatusConflict, "too_many_matches", "alice", post, matchesPath, small)
	join := fmt.Sprint(matchesPath, "/", full["id"], "/join")
	s.refuse(http.StatusConflict, "match_full", "bob", post, join, `{}`)
	s.refuse(bad, "bad_request", "bob", post, join, `{"user_id":"`+string(alice)+`"}`)

	if _, err := s.pool.Exec(t.Context(), "DELETE FROM users WHERE id = $1", alice); err != nil {
		t.Fatal(err)
	}
	orphan := s.want(http.StatusOK, "bob", get, strings.TrimSuffix(join, "/join"), "")
	if orphan["host"] != nil || orphan["is_host"] != false {
		t.Errorf("match without a host = %v", orphan)
	}

	if _, err := s.pool.Exec(t.Context(), "DROP TABLE match_seats CASCADE"); err != nil {
		t.Fatal(err)
	}
	s.refuse(http.StatusInternalServerError, "internal", "bob", get, matchesPath, "")
	s.refuse(http.StatusInternalServerError, "internal", "bob", post, join, `{}`)
}

func TestLeaveMatch(t *testing.T) {
	t.Parallel()
	s := newSite(t, "england", "france")
	s.signIn("alice")
	s.signIn("bob")
	m := s.want(http.StatusCreated, "alice", post, matchesPath, `{"name":"Test match","duration_days":7,"max_seats":2}`)
	path := fmt.Sprint(matchesPath, "/", m["id"])
	s.refuse(http.StatusNotFound, "not_found", "bob", http.MethodDelete, path+"/seat", "")
	s.want(http.StatusOK, "bob", post, path+"/join", "{}")
	if rec := s.do("bob", http.MethodDelete, path+"/seat", ""); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Errorf("leave = %d %s, want 204", rec.Code, rec.Body)
	}
	s.equal("seats taken", s.want(http.StatusOK, "alice", get, path, "")["seats_taken"], "1")
	if rec := s.do("alice", http.MethodDelete, path+"/seat", ""); rec.Code != http.StatusNoContent {
		t.Errorf("the host leaves = %d %s, want 204", rec.Code, rec.Body)
	}
	s.refuse(http.StatusConflict, "match_closed", "alice", http.MethodDelete, path+"/seat", "")
	s.equal("status", s.want(http.StatusOK, "alice", get, path, "")["status"], `"cancelled"`)
}

func TestJoinAndLeaveARunningMatch(t *testing.T) {
	t.Parallel()
	s := newSite(t, "england", "france", "mali")
	for _, name := range []string{"alice", "bob", "carol"} {
		s.signIn(name)
	}
	begin := func(settings string) (path, code string) {
		m := s.want(http.StatusCreated, "alice", post, matchesPath, `{"name":"Test match","duration_days":7,`+settings+`}`)
		path = fmt.Sprint(matchesPath, "/", m["id"])
		s.want(http.StatusOK, "alice", post, path+"/start", "")
		s.refuse(http.StatusConflict, "match_closed", "alice", http.MethodDelete, path+"/seat", "")
		for _, sql := range []string{
			"UPDATE matches SET status = 'running' WHERE status = 'starting'",
			"INSERT INTO match_leases (match_id, owner, fencing_token, expires_at) SELECT id, 'server', 1, now() + interval '1 hour' FROM matches ON CONFLICT DO NOTHING",
		} {
			if _, err := s.pool.Exec(t.Context(), sql); err != nil {
				t.Fatal(err)
			}
		}
		return path, fmt.Sprint(m["invite_code"])
	}
	leave := func(player, path string) {
		t.Helper()
		if rec := s.do(player, http.MethodDelete, path+"/seat", ""); rec.Code != http.StatusNoContent {
			t.Errorf("%s leaves = %d %s, want 204", player, rec.Code, rec.Body)
		}
	}
	path, _ := begin(`"max_seats":2,"bots":["easy"]`)

	// A stranger learns that there is room and nothing about who plays what.
	open, _ := s.want(http.StatusOK, "bob", get, matchesPath, "")["open"].([]any)
	if len(open) != 1 || open[0].(map[string]any)["late_join"] != true || open[0].(map[string]any)["status"] != "running" {
		t.Errorf("open = %v", open)
	}
	details := s.want(http.StatusOK, "bob", get, path, "")
	s.equal("seats for a stranger", []any{details["late_join"], details["seats"]}, `[true,[]]`)

	joined := s.want(http.StatusOK, "bob", post, path+"/join", "{}")
	if seats, _ := joined["seats"].([]any); len(seats) != 2 || joined["late_join"] != false {
		t.Errorf("joined = %v", joined)
	}
	s.refuse(http.StatusConflict, "match_full", "carol", post, path+"/join", "{}")
	s.refuse(http.StatusNotFound, "not_found", "carol", get, path, "")
	leave("bob", path)
	s.refuse(http.StatusConflict, "left_match", "bob", post, path+"/join", "{}")
	s.refuse(http.StatusNotFound, "not_found", "bob", get, path, "")
	s.refuse(http.StatusNotFound, "not_found", "bob", get, path+"/results", "")
	s.refuse(http.StatusNotFound, "not_found", "bob", http.MethodDelete, path+"/seat", "")
	s.equal("lists of who left", s.want(http.StatusOK, "bob", get, matchesPath, "")["open"], `[]`)

	secret, code := begin(`"max_seats":2,"bots":["easy"],"private":true`)
	if m := s.want(http.StatusOK, "alice", get, secret, ""); m["invite_code"] != code || m["late_join"] != true {
		t.Errorf("the host sees %v", m)
	}
	s.refuse(http.StatusNotFound, "not_found", "carol", post, secret+"/join", "{}")
	invite := `{"invite_code":"` + code + `"}`
	s.want(http.StatusOK, "carol", post, matchesPath+"/join", invite)
	leave("carol", secret)
	s.refuse(http.StatusNotFound, "not_found", "carol", post, secret+"/join", "{}")
	s.refuse(http.StatusConflict, "left_match", "carol", post, matchesPath+"/join", invite)

	if _, err := s.pool.Exec(t.Context(), "UPDATE match_seats SET eliminated_tick = 1, elimination = 'resigned' WHERE controller = 'human'"); err != nil {
		t.Fatal(err)
	}
	s.refuse(http.StatusConflict, "eliminated", "alice", http.MethodDelete, path+"/seat", "")
}

func TestListNations(t *testing.T) {
	t.Parallel()
	s := newSite(t, "france")
	s.signIn("alice")
	s.equal("nations", s.want(http.StatusOK, "alice", get, "/api/nations", ""), `{"minor":[{"key":"kilwa","name":"Kilwa"}],"nations":[{"key":"france","name":"France"}]}`)
}

// asked returns everything that the API answers to a player about a match that runs.
func (s *site) asked(player, path string) string {
	s.t.Helper()
	var all strings.Builder
	for _, p := range []string{matchesPath, path, path + "/results", "/api/nations"} {
		rec := s.do(player, get, p, "")
		rec.Header().Del("X-Request-Id") // Random.
		fmt.Fprintf(&all, "%s: %d %v %s\n", p, rec.Code, rec.Header(), rec.Body)
	}
	return all.String()
}

// running returns the path of a match of alice and bob that runs.
func (s *site) running() string {
	s.t.Helper()
	s.signIn("alice")
	s.signIn("bob")
	m := s.want(http.StatusCreated, "alice", post, matchesPath, `{"name":"Test match","duration_days":7,"max_seats":3,"bots":["easy"]}`)
	path := fmt.Sprint(matchesPath, "/", m["id"])
	s.want(http.StatusOK, "bob", post, path+"/join", "{}")
	s.want(http.StatusOK, "alice", post, path+"/start", "")
	s.exec("UPDATE matches SET status = 'running'")
	return path
}

// Whether somebody is there, and when they last were, changes no answer to a rival or to themselves.
func TestNobodyLearnsWhoIsOnline(t *testing.T) {
	t.Parallel()
	s := newSite(t, "england", "france", "mali")
	path := s.running()
	for _, player := range []string{"alice", "bob"} {
		s.exec("UPDATE match_seats SET last_seen_tick = NULL")
		before := s.asked(player, path)
		for _, tick := range []int{0, 5, 123456} {
			s.exec("UPDATE match_seats SET last_seen_tick = $1 WHERE user_id IS NOT NULL", tick)
			if now := s.asked(player, path); now != before {
				t.Errorf("after a visit until tick %d %s gets\n%s\nand before it\n%s", tick, player, now, before)
			}
		}
	}
}

// The seed tells where all deposits are, and the hashes come from the whole hidden state. No answer or log has them.
func TestNoAnswerHasTheSeedOrAHash(t *testing.T) {
	t.Parallel()
	s := newSite(t, "england", "france", "mali")
	path := s.running()
	secrets := map[string][]byte{"seed": []byte("the seed of this match, 32 bytes"), "hash": []byte("the hash of the state of a match")}
	s.exec("UPDATE matches SET seed = $1", secrets["seed"])
	s.exec("INSERT INTO match_state_hashes (match_id, tick, last_seq, ruleset_version, state_hash) SELECT id, 300, 0, '1', $1 FROM matches", secrets["hash"])
	answers := s.asked("alice", path) + s.asked("bob", path) + s.log.String()
	for name, secret := range secrets {
		for _, form := range []string{string(secret), hex.EncodeToString(secret), base64.StdEncoding.EncodeToString(secret), base64.RawURLEncoding.EncodeToString(secret)} {
			if strings.Contains(answers, form) {
				t.Errorf("the %s is in\n%s", name, answers)
			}
		}
	}
}
