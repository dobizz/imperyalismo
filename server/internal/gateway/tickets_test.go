package gateway_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/gateway"
	"github.com/dobizz/imperyalismo/server/internal/httpapi"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const origin = "http://localhost:5173"

// site is the REST API with real sessions and a database of its own.
type site struct {
	pool    *pgxpool.Pool
	store   *store.Store
	rooms   *lobby.Lobby
	handler http.Handler
	logs    bytes.Buffer
}

func newSite(t *testing.T) *site {
	s := &site{pool: storetest.New(t)}
	s.store = store.New(s.pool)
	logger := telemetry.NewLogger(&s.logs)
	gate := auth.New(auth.Config{PublicURL: origin}, s.store, logger)
	s.rooms = lobby.New(s.store, billing.NewEntitlements(s.store), lobby.Config{
		Nations: []string{"ming", "venice", "mali"}, ContentHash: []byte{1}, RulesetVersion: "1",
	})
	g := gateway.New(gateway.Config{
		PublicURL: origin, Store: s.store, Gate: gate, Lobby: s.rooms, Logger: logger,
		Running: func(store.MatchID) (gateway.Match, bool) { return nil, false },
	})
	s.handler = telemetry.Middleware(logger, telemetry.NewMetrics(), httpapi.NewHandler(nil, origin, g))
	return s
}

// signIn returns a new player whose session token is the name.
func (s *site) signIn(t *testing.T, name string) store.UserID {
	t.Helper()
	user, err := s.store.SignIn(t.Context(), store.Identity{Issuer: "i", Subject: name}, "")
	if err != nil {
		t.Fatal(err)
	}
	token := sha256.Sum256([]byte(name))
	if err := s.store.CreateSession(t.Context(), user.ID, token[:], "", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	return user.ID
}

func (s *site) exec(t *testing.T, sql string) {
	t.Helper()
	if _, err := s.pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

// ask requests a ticket and returns the status and the body.
func (s *site) ask(t *testing.T, player, id, from string) (int, string) {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/matches/"+id+"/ticket", nil)
	r.Header.Set("Origin", from)
	if player != "" {
		r.AddCookie(&http.Cookie{Name: "session", Value: player}) //nolint:gosec // A request cookie has no flags.
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	if w.Code < 300 && w.Header().Get("Cache-Control") != "no-store" {
		t.Error("a ticket may be cached")
	}
	return w.Code, strings.TrimSpace(w.Body.String())
}

func TestIssueTicket(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	alice := s.signIn(t, "alice")
	s.signIn(t, "mallory")
	m, err := s.rooms.Create(t.Context(), alice, lobby.Settings{Name: "Test match", DurationDays: 7, Seats: 2, Bots: []string{"easy"}})
	if err != nil {
		t.Fatal(err)
	}
	id := string(m.ID)
	want := func(what, player, id string, status int, code string) {
		t.Helper()
		if got, body := s.ask(t, player, id, origin); got != status || body != `{"error":"`+code+`"}` {
			t.Errorf("%s: %d %s, want %d %s", what, got, body, status, code)
		}
	}
	const missing = "00000000-0000-4000-8000-000000000000"
	want("in the lobby", "alice", id, http.StatusConflict, "match_not_running")
	s.exec(t, "UPDATE matches SET status = 'paused'")
	want("paused", "alice", id, http.StatusConflict, "match_paused")
	want("somebody else's paused match", "mallory", id, http.StatusNotFound, "not_found")
	for _, status := range []string{"starting", "running"} {
		s.exec(t, "UPDATE matches SET suspended_since = now() - interval '1 hour', status = '"+status+"'")
		want("suspended while "+status, "alice", id, http.StatusConflict, "match_suspended")
		want("somebody else's suspended match", "mallory", id, http.StatusNotFound, "not_found")
	}
	s.exec(t, "UPDATE matches SET suspended_since = NULL")
	want("signed out", "", id, http.StatusUnauthorized, "not_signed_in")
	want("somebody else's match", "mallory", id, http.StatusNotFound, "not_found")
	want("missing match", "alice", missing, http.StatusNotFound, "not_found")
	want("no match ID", "alice", "nonsense", http.StatusNotFound, "not_found")
	if status, _ := s.ask(t, "alice", id, "https://evil.example"); status != http.StatusForbidden {
		t.Errorf("foreign origin: %d", status)
	}

	status, body := s.ask(t, "alice", id, origin)
	var answer struct{ Ticket string }
	if err := json.Unmarshal([]byte(body), &answer); err != nil || status != http.StatusCreated {
		t.Fatalf("%d %s, %v", status, body, err)
	}
	if !regexp.MustCompile(`^[A-Z2-7]{26}$`).MatchString(answer.Ticket) { // Has to be a token in a header.
		t.Errorf("ticket %q", answer.Ticket)
	}
	hash := sha256.Sum256([]byte(answer.Ticket))
	var lasts float64
	if err := s.pool.QueryRow(t.Context(), `
		SELECT extract(epoch FROM expires_at - now()) FROM socket_tickets WHERE ticket_hash = $1`, hash[:]).Scan(&lasts); err != nil || lasts > 30 || lasts < 1 {
		t.Errorf("the ticket lasts %v seconds, %v", lasts, err)
	}
	if got, err := s.store.RedeemTicket(t.Context(), hash[:]); err != nil || got.User != alice || got.Match != m.ID {
		t.Errorf("the ticket is for %+v, %v", got, err)
	}
	if strings.Contains(s.logs.String(), answer.Ticket) {
		t.Error("the ticket is in the log")
	}

	s.exec(t, "UPDATE matches SET status = 'finished'")
	want("the match is over", "alice", id, http.StatusConflict, "match_over")
	s.exec(t, "UPDATE match_seats SET eliminated_tick = 5, elimination = 'resigned' WHERE user_id IS NOT NULL")
	want("lost, and the match is over", "alice", id, http.StatusConflict, "eliminated")
	s.exec(t, "UPDATE matches SET status = 'running'")
	want("lost", "alice", id, http.StatusConflict, "eliminated")
	s.exec(t, "UPDATE match_seats SET eliminated_tick = NULL, elimination = NULL")

	s.exec(t, "UPDATE match_seats SET controller = 'bot', bot_level = 'easy'")
	want("a bot plays the seat", "alice", id, http.StatusNotFound, "not_found")
	s.exec(t, "UPDATE match_seats SET controller = 'human', bot_level = NULL WHERE user_id IS NOT NULL")
	s.exec(t, "DROP TABLE socket_tickets")
	want("database trouble", "alice", id, http.StatusInternalServerError, "internal")
	s.exec(t, "DROP TABLE match_seats CASCADE")
	want("more database trouble", "alice", id, http.StatusInternalServerError, "internal")
}

func TestTicketsAreLimitedForEachPlayer(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	alice := s.signIn(t, "alice")
	s.signIn(t, "mallory")
	m, err := s.rooms.Create(t.Context(), alice, lobby.Settings{Name: "Test match", DurationDays: 7, Seats: 2, Bots: []string{"easy"}})
	if err != nil {
		t.Fatal(err)
	}
	s.exec(t, "UPDATE matches SET status = 'running'")
	id := string(m.ID)
	// A stranger gets the same answer as before until the limit, and then one that says nothing of the match.
	const missing = "00000000-0000-4000-8000-000000000000"
	for _, asked := range []string{id, missing} {
		for range 10 {
			if status, body := s.ask(t, "mallory", asked, origin); status != http.StatusNotFound {
				t.Fatalf("%d %s", status, body)
			}
		}
	}
	for _, asked := range []string{id, missing} {
		if status, body := s.ask(t, "mallory", asked, origin); status != http.StatusTooManyRequests || body != `{"error":"rate_limited"}` {
			t.Errorf("%d %s", status, body)
		}
	}
	if status, body := s.ask(t, "alice", id, origin); status != http.StatusCreated {
		t.Errorf("another player: %d %s", status, body)
	}
}
