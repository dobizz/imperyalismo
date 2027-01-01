// These tests use storetest, which imports store, so they live outside the package.
package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

const unknownUser = store.UserID("00000000-0000-4000-8000-000000000000")

func signIn(t *testing.T, s *store.Store, subject string) store.User {
	t.Helper()
	user, err := s.SignIn(t.Context(), store.Identity{Issuer: "https://id.example", Subject: subject}, subject+"@example.com")
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func count(t *testing.T, pool *pgxpool.Pool, table string) (n int) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func wantErr(t *testing.T, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: error = %v, want %v", what, got, want)
	}
}

func TestSignIn(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))

	first := signIn(t, s, "alice")
	if first.ID == "" || first.DisplayName != "" || first.Email != "alice@example.com" ||
		first.Role != "player" || first.Status != "active" || first.Locale != "en" || first.CreatedAt.IsZero() {
		t.Errorf("new account = %+v", first)
	}
	if again := signIn(t, s, "alice"); again != first {
		t.Errorf("second login = %+v, want %+v", again, first)
	}
	if bob := signIn(t, s, "bob"); bob.ID == first.ID {
		t.Error("two people share an account")
	}

	other, err := s.SignIn(t.Context(), store.Identity{Issuer: "https://other.example", Subject: "alice"}, "alice@example.com")
	if err != nil || other.ID == first.ID {
		t.Errorf("same subject and email at another issuer gave account %v, error %v; want a new account", other.ID, err)
	}

	moved, err := s.SignIn(t.Context(), store.Identity{Issuer: "https://id.example", Subject: "alice"}, "new@example.com")
	if err != nil || moved.ID != first.ID || moved.Email != "new@example.com" {
		t.Errorf("login with a new address = %+v, %v", moved, err)
	}
	hidden, err := s.SignIn(t.Context(), store.Identity{Issuer: "https://id.example", Subject: "alice"}, "")
	if err != nil || hidden.Email != "new@example.com" {
		t.Errorf("login without an address = %+v, %v; want the known address kept", hidden, err)
	}
	if got, err := s.User(t.Context(), first.ID); err != nil || got != hidden {
		t.Errorf("User() = %+v, %v", got, err)
	}
	_, err = s.User(t.Context(), unknownUser)
	wantErr(t, "unknown user", err, store.ErrNotFound)

	alice := store.Identity{Issuer: "https://id.example", Subject: "alice"}
	if got, err := s.UserOf(t.Context(), alice); err != nil || got != hidden {
		t.Errorf("UserOf() = %+v, %v", got, err)
	}
	for _, unknown := range []store.Identity{{Issuer: alice.Issuer, Subject: "carol"}, {Issuer: "https://third.example", Subject: alice.Subject}, {}} {
		for range 2 { // The first must not have made an account.
			_, err = s.UserOf(t.Context(), unknown)
			wantErr(t, "unknown identity", err, store.ErrNotFound)
		}
	}
}

func TestSimultaneousFirstLoginsShareOneAccount(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)

	const logins = 20
	ids := make([]store.UserID, logins)
	var wg sync.WaitGroup
	for i := range logins {
		wg.Go(func() {
			user, err := s.SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "s"}, "")
			if err != nil {
				t.Error(err)
			}
			ids[i] = user.ID
		})
	}
	wait.Done(t, time.Minute, "the first logins", wg.Wait)
	if distinct := len(slices.Compact(slices.Sorted(slices.Values(ids)))); distinct != 1 {
		t.Errorf("%d accounts, want 1", distinct)
	}
	if n := count(t, pool, "users"); n != 1 {
		t.Errorf("%d users stored, want 1", n)
	}
}

func TestSetDisplayName(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))
	alice, bob := signIn(t, s, "alice"), signIn(t, s, "bob")

	if err := s.SetDisplayName(t.Context(), alice.ID, "Lapulapu"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.User(t.Context(), alice.ID); got.DisplayName != "Lapulapu" {
		t.Errorf("name = %q", got.DisplayName)
	}
	for _, name := range []string{"Lapulapu", "lapulapu", "LAPULAPU", "Lapu Lapu", "lapu_1apu", "Iapu-iapu"} {
		wantErr(t, name, s.SetDisplayName(t.Context(), bob.ID, name), store.ErrNameTaken)
	}
	if err := s.SetDisplayName(t.Context(), alice.ID, "LapuLapu"); err != nil {
		t.Errorf("changing the case of one's own name: %v", err)
	}
	if err := s.SetDisplayName(t.Context(), bob.ID, "Lapulapo"); err != nil {
		t.Errorf("a different name: %v", err)
	}
	if err := s.SetDisplayName(t.Context(), bob.ID, "ab"); err == nil {
		t.Error("a name of two characters was accepted")
	}
	wantErr(t, "unknown user", s.SetDisplayName(t.Context(), unknownUser, "Nobody"), store.ErrNotFound)
}

func TestSessions(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	ctx := t.Context()
	alice, bob := signIn(t, s, "alice"), signIn(t, s, "bob")
	now := time.Now()
	laptop, phone, old := []byte("laptop"), []byte("phone"), []byte("old")
	for _, c := range []struct {
		hash    []byte
		agent   string
		expires time.Time
	}{{old, "", now.Add(-time.Second)}, {laptop, "Firefox", now.Add(time.Hour)}, {phone, "", now.Add(time.Hour)}} {
		if err := s.CreateSession(ctx, alice.ID, c.hash, c.agent, c.expires); err != nil {
			t.Fatal(err)
		}
	}

	if got, err := s.SessionUser(ctx, laptop, now); err != nil || got.ID != alice.ID {
		t.Errorf("SessionUser() = %+v, %v", got, err)
	}
	for what, hash := range map[string][]byte{"expired": old, "unknown": []byte("x")} {
		_, err := s.SessionUser(ctx, hash, now)
		wantErr(t, what, err, store.ErrNotFound)
	}
	list, err := s.Sessions(ctx, alice.ID, now)
	if err != nil || len(list) != 2 || string(list[0].TokenHash) != "phone" || list[1].UserAgent != "Firefox" {
		t.Errorf("Sessions() = %+v, %v", list, err)
	}

	for _, status := range []string{"suspended", "banned", "deleted", "active"} {
		if _, err := pool.Exec(ctx, "UPDATE users SET status = $1 WHERE id = $2", status, alice.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SessionUser(ctx, laptop, now); (err == nil) != (status == store.StatusActive) {
			t.Errorf("live session of a player who is %s: error = %v", status, err)
		}
	}

	wantErr(t, "revoking someone else's", s.RevokeSession(ctx, bob.ID, laptop, now), store.ErrNotFound)
	if err := s.RevokeSession(ctx, alice.ID, laptop, now); err != nil {
		t.Fatal(err)
	}
	_, err = s.SessionUser(ctx, laptop, now)
	wantErr(t, "revoked", err, store.ErrNotFound)
	wantErr(t, "revoking twice", s.RevokeSession(ctx, alice.ID, laptop, now), store.ErrNotFound)
}

func TestQueriesReportDatabaseErrors(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	now := time.Now()
	_, signInErr := s.SignIn(ctx, store.Identity{}, "")
	_, listErr := s.Sessions(ctx, unknownUser, now)
	_, hasErr := s.HasEntitlement(ctx, unknownUser, "nation_pick", now)
	for name, err := range map[string]error{
		"sign in": signInErr, "list": listErr, "has": hasErr,
		"name":    s.SetDisplayName(ctx, unknownUser, "Someone"),
		"session": s.CreateSession(ctx, unknownUser, nil, "", now),
		"revoke":  s.RevokeSession(ctx, unknownUser, nil, now),
		"grant":   s.GrantEntitlement(ctx, store.Entitlement{User: unknownUser}),
		"end":     s.RevokeEntitlements(ctx, unknownUser, "", now),
	} {
		wantErr(t, name, err, context.Canceled)
	}
	// An empty issuer or subject would let unrelated people share an account.
	_, err := s.SignIn(t.Context(), store.Identity{Issuer: "i"}, "")
	var answer *pgconn.PgError
	if !errors.As(err, &answer) || answer.Code != "23514" {
		t.Errorf("identity without a subject: %v, want a check violation", err)
	}
}

// TestMatchConstraints proves that the database itself refuses impossible matches.
func TestMatchConstraints(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	s := store.New(pool)
	alice, bob := signIn(t, s, "alice").ID, signIn(t, s, "bob").ID

	const seed = `'\x000102030405060708090a0b0c0d0e0f'`
	match := func(columns, values string) string {
		return fmt.Sprintf(`INSERT INTO matches (name, ruleset_version, content_hash, seed%s) VALUES ('Test match', '1', '\x00', %s%s)`, columns, seed, values)
	}
	var id string
	if err := pool.QueryRow(t.Context(), match(", duration_days, end_tick", ", 7, 3024000")+" RETURNING id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	seat := func(columns, values string) string {
		return fmt.Sprintf(`INSERT INTO match_seats (match_id, seat_no, %s) VALUES ('%s', %s)`, columns, id, values)
	}
	human := func(no int, user store.UserID, nation string) string {
		return seat("controller, user_id, nation_key", fmt.Sprintf("%d, 'human', '%s', %s", no, user, nation))
	}
	const command = `INSERT INTO match_commands (match_id, seq, tick, seat_no, source, client_command_id, payload, ruleset_version)
		VALUES ('%s', %d, 1, %d, '%s', '%s', '', '1')`

	event := func(values string) string {
		return fmt.Sprintf(`INSERT INTO match_events (match_id, event_no, tick, kind, seat_no, other_seat, province_key) VALUES ('%s', %s)`, id, values)
	}
	day := func(values string) string {
		return fmt.Sprintf(`INSERT INTO match_daily_scores (match_id, seat_no, tick, total_score) VALUES ('%s', %s)`, id, values)
	}

	const unique, check, foreign = "23505", "23514", "23503"
	for _, c := range []struct{ name, sql, code string }{
		{"infinite match", match("", ""), ""},
		{"finished without an ending", match(", status", ", 'finished'"), ""}, // From before there were results.
		{"finished", match(", status, finished_tick, ended_by", ", 'finished', 5, 'nobody'"), ""},
		{"ended for no reason", match(", status, finished_tick", ", 'finished', 5"), check},
		{"ended at no tick", match(", status, ended_by", ", 'finished', 'time'"), check},
		{"ended while running", match(", status, finished_tick, ended_by", ", 'running', 5, 'time'"), check},
		{"infinite match with an end", match(", end_tick", ", 5"), check},
		{"timed match without an end", match(", duration_days", ", 7"), check},
		{"unsupported length", match(", duration_days, end_tick", ", 8, 5"), check},
		{"unknown status", match(", status", ", 'lost'"), check},
		{"17 seats", match(", max_seats", ", 17"), check},
		{"private match without a code", match(", is_private", ", true"), check},
		{"public match with a code", match(", invite_code", ", 'ABCDEFGHIJKLMNOPQRSTUVWXYZ'"), check},
		{"short code", match(", is_private, invite_code", ", true, 'ABC'"), check},
		{"private match", match(", is_private, invite_code", ", true, 'ABCDEFGHIJKLMNOPQRSTUVWXYZ'"), ""},
		{"short seed", `INSERT INTO matches (name, ruleset_version, content_hash, seed) VALUES ('Test match', '1', '', '\x00')`, check},

		{"first seat", human(1, alice, "'ming'"), ""},
		{"same player twice", human(2, alice, "'venice'"), unique},
		{"same nation twice", human(2, bob, "'ming'"), unique},
		{"same seat twice", human(1, bob, "'venice'"), unique},
		{"seat 17", human(17, bob, "'venice'"), check},
		{"no nation yet", human(2, bob, "NULL"), ""},
		{"another without a nation", seat("controller, bot_level", "3, 'bot', 'easy'"), ""},
		{"bot without a level", seat("controller", "4, 'bot'"), check},
		{"human with a level", seat("controller, bot_level", "4, 'human', 'easy'"), check},
		{"unknown level", seat("controller, bot_level", "4, 'bot', 'godlike'"), check},
		{"pick without a nation", seat("controller, picked", "4, 'human', true"), check},
		{"eliminated without a cause", seat("controller, eliminated_tick", "4, 'human', 5"), check},

		{"command", fmt.Sprintf(command, id, 1, 1, "web", unknownUser), ""},
		{"repeated command", fmt.Sprintf(command, id, 2, 1, "web", unknownUser), unique},
		{"same command ID from another seat", fmt.Sprintf(command, id, 2, 2, "mcp", unknownUser), ""},
		{"command from an empty seat", fmt.Sprintf(command, id, 3, 9, "web", unknownUser), foreign},
		{"embargo", event("1, 5, 'embargo', 1, 2, NULL"), ""},
		{"same event twice", event("1, 5, 'embargo', 1, 2, NULL"), unique},
		{"embargo on a province", event("2, 5, 'embargo', 1, 2, 'luzon'"), check},
		{"claim on nothing", event("2, 5, 'claim', 1, 2, NULL"), check},
		{"event with oneself", event("2, 5, 'embargo', 1, 1, NULL"), check},
		{"event with an empty seat", event("2, 5, 'embargo', 1, 9, NULL"), foreign},
		{"secret event", event("2, 5, 'alliance', 1, 2, NULL"), check},
		{"daily score", day("1, 5, 3000"), ""},
		{"same day twice", day("1, 5, 1"), unique},
		{"too high a score", day("1, 6, 3001"), check},
		{"score of an empty seat", day("9, 5, 1"), foreign},
		{"command from an unknown source", fmt.Sprintf(command, id, 3, 1, "email", unknownUser), check},
	} {
		_, err := pool.Exec(t.Context(), c.sql)
		var answer *pgconn.PgError
		code := ""
		if errors.As(err, &answer) {
			code = answer.Code
		}
		if (err == nil) != (c.code == "") || code != c.code {
			t.Errorf("%s: error = %v, want code %q", c.name, err, c.code)
		}
	}

	if _, err := pool.Exec(t.Context(), "DELETE FROM users"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, "match_seats"); n != 3 {
		t.Errorf("%d seats after deleting accounts, want all 3 kept", n)
	}
}
