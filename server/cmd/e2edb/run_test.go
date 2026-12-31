package main

import (
	"crypto/rand"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/testdb"
)

func TestCreateAndDrop(t *testing.T) {
	t.Parallel()
	u, err := url.Parse(testdb.New(t)) // Skips the test without PostgreSQL.
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/imperyalismo_e2e_" + strings.ToLower(rand.Text())
	databaseURL := u.String()
	if err := run(t.Context(), []string{"create", databaseURL}); err != nil {
		t.Fatal(err)
	}
	pool, err := store.OpenPool(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := store.New(pool).SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "s"}, ""); err != nil {
		t.Errorf("the new database is not migrated: %v", err)
	}
	if err := run(t.Context(), []string{"create", databaseURL}); err == nil {
		t.Error("an existing database was created again")
	}
	user, err := store.New(pool).SignIn(t.Context(), store.Identity{Issuer: "i", Subject: "player"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for command, key := range map[string]billing.Key{"premium": billing.NationPick, "agents": billing.MCPAccess} {
		if ok, err := billing.NewEntitlements(store.New(pool)).Has(t.Context(), user.ID, key, time.Now()); err != nil || ok {
			t.Errorf("before %s: Has() = %v, %v", command, ok, err)
		}
		for range 2 {
			if err := run(t.Context(), []string{command, databaseURL, string(user.ID)}); err != nil {
				t.Fatal(err)
			}
		}
		if ok, err := billing.NewEntitlements(store.New(pool)).Has(t.Context(), user.ID, key, time.Now()); err != nil || !ok {
			t.Errorf("after %s: Has() = %v, %v", command, ok, err)
		}
	}
	if err := run(t.Context(), []string{"premium", databaseURL, "nobody"}); err == nil {
		t.Error("a player who is not there got something")
	}
	if err := run(t.Context(), []string{"moderator", databaseURL, string(user.ID)}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.New(pool).User(t.Context(), user.ID); err != nil || !got.IsModerator() {
		t.Errorf("the moderator is %+v, %v", got, err)
	}
	shortens(t, databaseURL, store.New(pool), user.ID)
	for _, when := range []string{"while it is in use", "when it is gone"} {
		if err := run(t.Context(), []string{"drop", databaseURL}); err != nil {
			t.Errorf("dropping %s: %v", when, err)
		}
	}
	if err := pool.Ping(t.Context()); err == nil {
		t.Error("the database still exists")
	}
}

// shortens checks that a match that has not started can be made to end soon.
func shortens(t *testing.T, databaseURL string, s *store.Store, host store.UserID) {
	t.Helper()
	id, err := s.CreateMatch(t.Context(), store.NewMatch{
		Name: "Short", Host: host, DurationDays: 7, EndTick: 3_024_000, MaxSeats: 2, RulesetVersion: "1", ContentHash: []byte{1}, Seed: []byte("sixteen byte seed"),
	}, func(int) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), []string{"shorten", databaseURL, string(id), "150"}); err != nil {
		t.Fatal(err)
	}
	if m, err := s.MatchToRun(t.Context(), id); err != nil || m.EndTick != 150 {
		t.Errorf("the match ends at tick %d, %v", m.EndTick, err)
	}
	if err := run(t.Context(), []string{"shorten", databaseURL, string(id), "soon"}); err == nil {
		t.Error("shortened to no number")
	}
}

func TestRefusals(t *testing.T) {
	const nowhere = "postgres://u@127.0.0.1:1/"
	for _, args := range [][]string{nil, {"create"}, {"reset", nowhere + "imperyalismo_e2e_a"}} {
		if err := run(t.Context(), args); !errors.Is(err, errUsage) {
			t.Errorf("run(%q) = %v, want usage", args, err)
		}
	}
	for _, name := range []string{"", "imperyalismo", "imperyalismo_e2e_", "imperyalismo_e2e_a;b", "x_imperyalismo_e2e_a", "%zz"} {
		if err := run(t.Context(), []string{"drop", nowhere + name}); err == nil || !strings.Contains(err.Error(), "must start with") {
			t.Errorf("drop %q: %v, want the name refused", name, err)
		}
	}
	if err := run(t.Context(), []string{"create", nowhere + "imperyalismo_e2e_a"}); err == nil {
		t.Error("created a database without a server")
	}
	for _, url := range []string{nowhere + "imperyalismo", "postgres://host:bad/imperyalismo_e2e_a"} {
		if err := run(t.Context(), []string{"premium", url, "someone"}); err == nil {
			t.Errorf("premium in %q was accepted", url)
		}
		if err := run(t.Context(), []string{"agents", url, "someone"}); err == nil {
			t.Errorf("agents in %q was accepted", url)
		}
		if err := run(t.Context(), []string{"moderator", url, "someone"}); err == nil {
			t.Errorf("moderator in %q was accepted", url)
		}
		if err := run(t.Context(), []string{"shorten", url, "some match", "5"}); err == nil {
			t.Errorf("shorten in %q was accepted", url)
		}
	}
	if err := migrate(t.Context(), "postgres://host:bad"); err == nil {
		t.Error("a bad URL was accepted")
	}
}
