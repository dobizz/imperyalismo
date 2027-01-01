package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// hastyContent returns a copy of the content in which the caretaker comes after an hour.
func hastyContent(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(testConfig().ContentDir)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "balance", "bots.yaml")
	text, err := os.ReadFile(path) //nolint:gosec // The copy.
	if err != nil {
		t.Fatal(err)
	}
	hasty := regexp.MustCompile(`(key: caretaker_after_hours.*\n  value:) 72`).ReplaceAll(text, []byte("${1} 1"))
	if bytes.Equal(hasty, text) {
		t.Fatal("the number is not where it was")
	}
	if err := os.WriteFile(path, hasty, 0o600); err != nil { //nolint:gosec // The copy.
		t.Fatal(err)
	}
	return dir
}

// This is the check of task P8-09 with nothing replaced but the hours: a caretaker takes over from who never came, after a
// restart of the server, and hands back when the player opens the game.
func TestACaretakerLooksAfterASeat(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	data := store.New(pool)
	dir := hastyContent(t)
	set, err := loadContent(dir)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer // Read only after the servers have stopped.
	a, stop := withContent(t, pool, telemetry.NewLogger(&logs), dir)
	alice := newBrowser(t, data, a.public.listener.Addr().String(), "alice")
	bob := newBrowser(t, data, alice.addr, "bob")
	rooms := lobby.New(data, billing.NewEntitlements(data), lobbyConfig(set))
	m, err := rooms.Create(t.Context(), alice.user, lobby.Settings{Name: "Test match", DurationDays: 7, Seats: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rooms.Join(t.Context(), bob.user, string(m.ID), ""); err != nil {
		t.Fatal(err)
	}
	if m, err = rooms.Start(t.Context(), alice.user, string(m.ID)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the match to run", func() bool { _, ok := a.matches.Match(m.ID); return ok })
	stop()

	const hour = 18_000
	for _, change := range []string{
		"UPDATE match_seats SET last_seen_tick = 17000 WHERE match_id = $1 AND seat_no = 1", // Alice was here not long ago.
		"UPDATE matches SET current_tick = 17985 WHERE id = $1",                             // The next server catches up to that.
	} {
		if _, err := pool.Exec(t.Context(), change, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	a, stop = withContent(t, pool, telemetry.NewLogger(&logs), dir)
	defer func() { stop() }()
	alice.addr, bob.addr = a.public.listener.Addr().String(), a.public.listener.Addr().String()
	// The recovery plays an hour of the match and works out 60 hashes, which takes long with the race detector.
	wait.Until(t, 3*time.Minute, "the match to recover", func() bool { _, ok := a.matches.Match(m.ID); return ok })
	eventually(t, "the caretaker", func() bool { return scrape(t, a, "bots_running 1") })
	running, _ := a.matches.Match(m.ID)
	if running.Tick() < hour || running.Away(1) || !running.Away(2) {
		t.Errorf("tick %d, away: %v and %v", running.Tick(), running.Away(1), running.Away(2))
	}
	now, err := data.Match(t.Context(), m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if seat := now.Seats[1]; seat.Controller != store.ControllerHuman || seat.User != bob.user || seat.BotLevel != "" {
		t.Errorf("the seat of bob is %+v", seat)
	}
	if status, body := alice.ask("GET", "/"+string(m.ID), ""); status != 200 || strings.Contains(string(body), "away") || strings.Contains(string(body), "caretaker") {
		t.Errorf("alice reads %d %s", status, body)
	}

	if err := bob.open(m.ID, bob.ticket(m.ID)); err != nil { // The ticket alone is no visit.
		t.Fatal(err)
	}
	view := false
	report := bob.until("the report", func(got *pb.ServerMessage) bool {
		view = view || got.GetViewSnapshot() != nil
		if view && running.Away(2) {
			t.Fatal("bob sees the match, and is still taken to be away")
		}
		return got.GetAwayReport() != nil
	}).GetAwayReport()
	if report.GetCaretakerSinceTick() != hour || report.GetLastVisitTick() != 0 {
		t.Errorf("the report is %v", report)
	}
	eventually(t, "the caretaker to go", func() bool { return scrape(t, a, "bots_running 0") })
	eventually(t, "the visit to be noted", func() bool {
		visits, err := data.LastVisits(t.Context(), m.ID)
		return err == nil && visits[2] >= hour
	})
	stop()
	stop = func() {}

	// The next server knows of the visit.
	b, stopLast := withContent(t, pool, telemetry.NewLogger(&logs), dir)
	eventually(t, "the match to run again", func() bool { _, ok := b.matches.Match(m.ID); return ok })
	time.Sleep(1500 * time.Millisecond) // Longer than the driver takes to look.
	if running, _ := b.matches.Match(m.ID); running.Away(2) || !scrape(t, b, "bots_running 0") {
		t.Error("the caretaker came back after a restart")
	}
	stopLast()
	if text := logs.String(); strings.Contains(text, "caretaker") || strings.Contains(text, "away") {
		t.Errorf("the logs tell of it:\n%s", text)
	}
}
