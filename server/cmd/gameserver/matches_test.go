package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

// withDatabase serves an app on the database of a test, until the returned function is called.
func withDatabase(t *testing.T, pool *pgxpool.Pool, logger *slog.Logger) (a *app, stop func()) {
	t.Helper()
	return withContent(t, pool, logger, testConfig().ContentDir)
}

func withContent(t *testing.T, pool *pgxpool.Pool, logger *slog.Logger, dir string) (a *app, stop func()) {
	t.Helper()
	cfg := testConfig()
	cfg.ContentDir = dir
	cfg.DatabaseURL = config.Secret(pool.Config().ConnString())
	ctx, cancel := context.WithCancel(t.Context())
	a, err := newApp(ctx, cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- a.serve(ctx) }()
	return a, func() {
		cancel()
		if err := waitFor(t, done); err != nil {
			t.Errorf("serve() = %v", err)
		}
	}
}

func eventually(t *testing.T, what string, happened func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !happened(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still waiting for %s", what)
		}
	}
}

func TestMatchLengthSetsThePace(t *testing.T) {
	t.Parallel()
	set, err := loadContent(testConfig().ContentDir)
	if err != nil {
		t.Fatal(err)
	}
	for days, want := range map[int64]kernel.Tick{7: 10_080, 14: 20_160, 30: 43_200, 0: 43_200} {
		game, err := matchRules(set).New(match.Setup{
			Seed: []byte("sixteen byte seed"), Seats: map[kernel.Seat]string{1: "venice"}, Days: days,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := game.(*state.Match).State().Calendar.YearLength(); got != want {
			t.Errorf("a year of a %d-day match lasts %d ticks, want %d", days, got, want)
		}
	}
}

// The end of a match is not in its snapshot, so it must reach the game whichever way it starts.
func TestMatchKnowsItsEnd(t *testing.T) {
	t.Parallel()
	set, err := loadContent(testConfig().ContentDir)
	if err != nil {
		t.Fatal(err)
	}
	rules := matchRules(set)
	game, err := rules.New(match.Setup{
		Seed: []byte("sixteen byte seed"), Seats: map[kernel.Seat]string{1: "venice", 2: "japan"}, Days: 7, EndTick: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	run := func(what string, game match.Game) {
		t.Helper()
		for range 3 {
			if end, over := game.Over(); over {
				t.Fatalf("%s: over at tick %d: %+v", what, game.Tick(), end)
			}
			if err := game.Step(); err != nil {
				t.Fatal(err)
			}
		}
		if end, over := game.Over(); !over || !end.TimeUp || end.Winner == 0 {
			t.Errorf("%s: at its last tick: %+v, %t", what, end, over)
		}
	}
	pack, err := game.Capture()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := pack()
	if err != nil {
		t.Fatal(err)
	}
	run("new", game)
	restored, err := rules.Restore(snapshot, 3)
	if err != nil {
		t.Fatal(err)
	}
	run("restored", restored)
	if _, err := rules.Restore(snapshot, -1); !errors.Is(err, state.ErrEndTick) {
		t.Errorf("an impossible end: %v", err)
	}
	if _, err := rules.Restore(nil, 3); err == nil {
		t.Error("restored nothing")
	}
}

func TestMatchStartedInTheLobbyRunsAndSurvivesARestart(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	data := store.New(pool)
	host, err := data.SignIn(t.Context(), store.Identity{Issuer: "test", Subject: "host"}, "")
	if err != nil {
		t.Fatal(err)
	}
	set, err := loadContent(testConfig().ContentDir)
	if err != nil {
		t.Fatal(err)
	}
	a, stop := withDatabase(t, pool, slog.New(slog.DiscardHandler))
	rooms := lobby.New(data, billing.NewEntitlements(data), lobbyConfig(set))
	m, err := rooms.Create(t.Context(), host.ID, lobby.Settings{Name: "Test match", DurationDays: 7, Seats: 2, Bots: []string{"easy"}})
	if err != nil {
		t.Fatal(err)
	}
	if m, err = rooms.Start(t.Context(), host.ID, string(m.ID)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the match to run", func() bool { _, ok := a.matches.Match(m.ID); return ok })
	running, _ := a.matches.Match(m.ID)
	if seats := running.Seats(); len(seats) != 2 || seats[0].User != host.ID || seats[0].Nation != m.Seats[0].Nation {
		t.Errorf("seats = %+v", seats)
	}
	stop()
	if got, err := data.Match(t.Context(), m.ID); err != nil || got.Status != store.StatusRunning {
		t.Errorf("status %q after the stop, %v", got.Status, err)
	}

	a, stop = withDatabase(t, pool, slog.New(slog.DiscardHandler))
	eventually(t, "the match to run again", func() bool { _, ok := a.matches.Match(m.ID); return ok })
	running, _ = a.matches.Match(m.ID)
	eventually(t, "the bot to run", func() bool { return scrape(t, a, "bots_running 1") })
	eventually(t, "a command to have its turn", func() bool {
		receipt, err := running.Submit(t.Context(), 1, store.SourceWeb, kernel.CommandID{1}, []byte("noise"))
		if err != nil {
			t.Fatal(err)
		}
		return receipt.Result == kernel.Malformed
	})
	stop()
	if snapshot, err := data.SnapshotBefore(t.Context(), m.ID, math.MaxInt64); err != nil || snapshot.Tick == 0 {
		t.Errorf("newest snapshot at tick %d, %v", snapshot.Tick, err)
	}
}

// scrape reports whether the metrics of a server have a line.
func scrape(t *testing.T, a *app, line string) bool {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+a.metrics.listener.Addr().String()+"/metrics", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(body), "\n"+line+"\n")
}
