package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

// A release with other game data meets a match of the one before: everybody is told, and a server of the old release can still
// run it beside the new one.
func TestAMatchOfAnOlderReleaseIsSuspendedUntilAServerFits(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	data := store.New(pool)
	set, err := loadContent(testConfig().ContentDir)
	if err != nil {
		t.Fatal(err)
	}
	var oldLogs, newLogs bytes.Buffer // Read only after the servers have stopped.
	old, stopOld := withDatabase(t, pool, telemetry.NewLogger(&oldLogs))
	alice := newBrowser(t, data, old.public.listener.Addr().String(), "alice")
	rooms := lobby.New(data, billing.NewEntitlements(data), lobbyConfig(set))
	m, err := rooms.Create(t.Context(), alice.user, lobby.Settings{Name: "Test match", DurationDays: 7, Seats: 2, Bots: []string{"easy"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rooms.Start(t.Context(), alice.user, string(m.ID)); err != nil {
		t.Fatal(err)
	}
	runsOn := func(a *app) bool { _, ok := a.matches.Match(m.ID); return ok }
	eventually(t, "the match to run", func() bool { return runsOn(old) })
	marked := func() (since *time.Time, token int) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), `
			SELECT suspended_since, fencing_token FROM matches JOIN match_leases ON match_id = id`).Scan(&since, &token); err != nil {
			t.Fatal(err)
		}
		return since, token
	}
	suspended := func() bool {
		t.Helper()
		status, body := alice.ask(http.MethodGet, "", "")
		var lists struct {
			Mine []struct {
				Status    string
				Suspended bool
			}
		}
		if err := json.Unmarshal(body, &lists); err != nil || status != http.StatusOK || len(lists.Mine) != 1 || lists.Mine[0].Status != store.StatusRunning {
			t.Fatalf("%d %s, %v", status, body, err)
		}
		return lists.Mine[0].Suspended
	}
	enter := func() string {
		t.Helper()
		status, body := alice.ask(http.MethodPost, "/"+string(m.ID)+"/ticket", "")
		return fmt.Sprintf("%d %s", status, strings.TrimSpace(string(body)))
	}

	// Beside the old server, the new one finds nothing to complain about.
	dir := hastyContent(t)
	fresh, stopFresh := withContent(t, pool, telemetry.NewLogger(&newLogs), dir)
	eventually(t, "the new server to look", func() bool { return scrape(t, fresh, "matches_suspended 0") })
	if since, _ := marked(); since != nil || suspended() {
		t.Error("a match that runs is suspended")
	}

	stopOld()
	alice.addr = fresh.public.listener.Addr().String()
	eventually(t, "the match to be marked", func() bool { since, _ := marked(); return since != nil })
	if suspended() || !strings.HasPrefix(enter(), "201 ") { // The old server may be back in a moment, so the page tries again.
		t.Error("the player is told before it is certain")
	}
	if _, err := pool.Exec(t.Context(), "UPDATE matches SET suspended_since = suspended_since - interval '15 seconds'"); err != nil {
		t.Fatal(err)
	}
	if !suspended() {
		t.Error("the list of matches does not say it")
	}
	if got := enter(); got != `409 {"error":"match_suspended"}` {
		t.Errorf("the answer to a player who enters is %s", got)
	}
	eventually(t, "the metric", func() bool { return scrape(t, fresh, "matches_suspended 1") })
	if _, token := marked(); token != 1 || runsOn(fresh) {
		t.Errorf("the new server had the lease: token %d, runs %v", token, runsOn(fresh))
	}

	// The operator runs a server of the old release beside the new one.
	old, stopOld = withDatabase(t, pool, telemetry.NewLogger(&oldLogs))
	eventually(t, "the old server to take the match", func() bool { return runsOn(old) })
	if since, token := marked(); since != nil || token != 2 || suspended() {
		t.Errorf("still suspended since %v, with token %d", since, token)
	}
	eventually(t, "the metric to fall", func() bool { return scrape(t, fresh, "matches_suspended 0") })
	alice.addr = old.public.listener.Addr().String()
	if _, err := alice.join(m.ID, alice.ticket(m.ID)); err != nil {
		t.Errorf("alice cannot play on: %v", err)
	}
	stopOld()
	stopFresh()

	log := newLogs.String()
	if strings.Count(log, "matches are suspended, because") != 1 || !strings.Contains(log, string(m.ID)) || !strings.Contains(log, "docs/runbooks/suspended-match.md") {
		t.Errorf("the new server does not say it once:\n%s", log)
	}
	if strings.Contains(oldLogs.String(), "matches are suspended") || strings.Contains(oldLogs.String()+log, "match does not run") {
		t.Errorf("a server complains:\n%s\n%s", &oldLogs, log)
	}
}
