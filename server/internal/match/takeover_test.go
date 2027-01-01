package match

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// storedMatch returns a database with one match that has left the lobby.
func storedMatch(t *testing.T) (*pgxpool.Pool, store.MatchID) {
	t.Helper()
	pool := storetest.New(t)
	s := store.New(pool)
	host, err := s.SignIn(t.Context(), store.Identity{Issuer: "test", Subject: "host"}, "")
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.CreateMatch(t.Context(), store.NewMatch{
		Name: "Test match", Host: host.ID, DurationDays: 7, EndTick: 3_024_000, MaxSeats: 2, RulesetVersion: "1", ContentHash: []byte{1},
		Seed: []byte("sixteen byte seed"), BotLevels: []string{"easy"},
	}, func(int) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StartMatch(t.Context(), id, "1", []byte{1}, func(store.Match, []byte) (map[int]string, error) {
		return map[int]string{1: "nation_a", 2: "nation_b"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	return pool, id
}

// launch runs a host on a database and waits for its match.
func launch(t *testing.T, pool *pgxpool.Pool, id store.MatchID, clock Clock) (m *Running, stop func()) {
	t.Helper()
	h := NewHost(HostConfig{Store: store.New(pool), Rules: testGames(t), Clock: clock})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { h.Run(ctx); close(done) }()
	for range 3000 {
		if m, ok := h.Match(id); ok {
			return m, func() { cancel(); wait.Receive(t, time.Minute, "the host to stop", done) }
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the match does not run")
	return nil, nil
}

// This is the check of task P2-12. The clock of the old owner stands still, as if the process was
// paused: it neither renews its lease nor notices that the time is over.
func TestPausedOwnerCannotWrite(t *testing.T) {
	t.Parallel()
	for name, wake := range map[string]func(*testing.T, *Running, func()){
		"command": func(t *testing.T, m *Running, _ func()) {
			_, err := m.Submit(t.Context(), 1, store.SourceWeb, kernel.CommandID{66}, []byte("ok"))
			if !errors.Is(err, ErrStopped) {
				t.Errorf("the old owner took a command: %v", err)
			}
		},
		"last snapshot": func(_ *testing.T, _ *Running, stop func()) { stop() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool, id := storedMatch(t)
			old, stopOld := launch(t, pool, id, newClock())
			defer stopOld()
			if _, err := old.Submit(t.Context(), 1, store.SourceWeb, kernel.CommandID{1}, []byte("ok")); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(t.Context(), "UPDATE match_leases SET expires_at = now()"); err != nil {
				t.Fatal(err)
			}
			current, stop := launch(t, pool, id, SystemClock{})
			defer stop()
			if _, err := pool.Exec(t.Context(), "DELETE FROM match_snapshots WHERE tick = 0"); err != nil {
				t.Fatal(err)
			}

			wake(t, old, stopOld)
			wait.Receive(t, time.Minute, "the old owner to stop", old.Done())
			if !errors.Is(old.Err(), store.ErrLeaseLost) {
				t.Errorf("the old owner stopped with %v", old.Err())
			}
			var early, foreign int
			if err := pool.QueryRow(t.Context(), `
				SELECT (SELECT count(*) FROM match_snapshots WHERE tick = 0),
					(SELECT count(*) FROM match_commands WHERE client_command_id = $1)`,
				store.CommandID{66}.String()).Scan(&early, &foreign); err != nil || early+foreign != 0 {
				t.Errorf("the old owner wrote %d snapshots and %d commands, %v", early, foreign, err)
			}
			// The new owner has the command of the old one, and goes on.
			if r, err := current.Submit(t.Context(), 2, store.SourceBot, kernel.CommandID{2}, []byte("ok")); err != nil || r.Sequence != 2 {
				t.Errorf("the new owner answered %+v, %v", r, err)
			}
		})
	}
}
