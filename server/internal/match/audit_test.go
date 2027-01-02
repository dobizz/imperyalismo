package match

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// lost is what an audit finds when five ducats are gone.
var lost = economy.Discrepancy{Problem: economy.WrongTotal, Asset: economy.Money, Expected: 9000, Actual: 4000}

// lostFrom is a game whose ledger is wrong from a tick on.
func lostFrom(at kernel.Tick) plot {
	return plot{audit: func(tick kernel.Tick) []economy.Discrepancy {
		if tick < at {
			return nil
		}
		return []economy.Discrepancy{lost}
	}}
}

func with(p plot, t *testing.T) func(*HostConfig) {
	return func(c *HostConfig) { c.Rules = p.rules(t) }
}

func (s *memory) wantPause(t *testing.T, tick, good kernel.Tick) {
	t.Helper()
	if s.match.Status != store.StatusPaused || len(s.pauses) != 1 {
		t.Fatalf("status %s with pauses %+v", s.match.Status, s.pauses)
	}
	var details struct {
		LastGoodTick  kernel.Tick `json:"last_good_tick"`
		Discrepancies []economy.Discrepancy
	}
	if err := json.Unmarshal(s.pauses[0].Details, &details); err != nil {
		t.Fatal(err)
	}
	if s.pauses[0].Tick != int64(tick) || details.LastGoodTick != good || !slices.Equal(details.Discrepancies, []economy.Discrepancy{lost}) {
		t.Errorf("paused at tick %d with %s, want tick %d after %d", s.pauses[0].Tick, s.pauses[0].Details, tick, good)
	}
}

func TestMismatchPausesTheMatch(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := newMemory()
		v := startServer(t, s, with(lostFrom(450), t)) // Found at the next tick of the economy.
		v.ticks(599)
		m := v.running(t)
		var seen eye
		if _, err := m.Attach(t.Context(), 1, &seen); err != nil {
			t.Fatal(err)
		}
		views := seen.views
		v.ticks(1)
		if _, ok := v.Match(matchID); ok {
			t.Fatal("the match still runs")
		}
		if seen.views != views || len(seen.over) != 0 {
			t.Error("players were shown the wrong tick, or told that the game is over")
		}
		s.wantPause(t, 600, 300)
		if _, err := m.Submit(t.Context(), 1, store.SourceWeb, kernel.CommandID{1}, []byte("ok")); !errors.Is(err, ErrStopped) {
			t.Errorf("a command got %v", err)
		}
		if m.Tick() != 599 || s.match.CurrentTick != 599 || s.newest() != 0 || len(s.hashes) != 1 {
			t.Errorf("tick %d, stored %d, snapshot at %d, %d hashes: something of the wrong tick got out",
				m.Tick(), s.match.CurrentTick, s.newest(), len(s.hashes))
		}
		for _, want := range []string{"level=ERROR", "match=" + string(matchID), "tick=600", "expected", "9000", "4000"} {
			v.wantLog(t, want)
		}
		if strings.Contains(v.logs.String(), "match does not run") {
			t.Error("the pause counts as a failure")
		}

		// It stays so after a restart, until somebody resumes it. Then the server takes it without a restart.
		v.ticks(50)
		v.stop()
		v = startServer(t, s, nil)
		v.ticks(50)
		if _, ok := v.Match(matchID); ok || len(s.pauses) != 1 {
			t.Fatal("the match went on by itself")
		}
		s.set(func() { s.match.Status = store.StatusRunning })
		v.ticks(6)
		if got := v.running(t).Tick(); got < 599 {
			t.Errorf("resumed at tick %d", got)
		}
		v.ticks(300)
		v.stop()
		if s.match.Status != store.StatusRunning || len(s.pauses) != 1 {
			t.Errorf("status %s, %d pauses", s.match.Status, len(s.pauses))
		}
		s.wantStraight(t)
	})
}

// A check of the rules can fail in the middle of a tick, and in any tick.
func TestMismatchThatTheRulesFind(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := newMemory()
		p := lostFrom(0)
		p.step = func(tick kernel.Tick) error {
			if tick == 7 {
				return fmt.Errorf("market: %w", economy.ErrNotConserved)
			}
			return nil
		}
		v := startServer(t, s, with(p, t))
		v.ticks(8)
		s.wantPause(t, 7, 0)
		if !strings.Contains(string(s.pauses[0].Details), "market: ") {
			t.Errorf("no cause in %s", s.pauses[0].Details)
		}
		v.stop()
	})
}

// If the rules or the log are the cause, the ticks that a recovery plays again are wrong again.
func TestMismatchDuringRecovery(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := crash(t)
		s.match.CurrentTick = 700
		v := startServer(t, s, with(lostFrom(250), t))
		if _, ok := v.Match(matchID); ok {
			t.Error("the match runs")
		}
		s.wantPause(t, 300, 80)
		if s.match.CurrentTick != 700 {
			t.Errorf("forgot that the match had reached tick 700, now %d", s.match.CurrentTick)
		}
		v.stop()
	})
}

func TestPauseIsStoredAsSoonAsPossible(t *testing.T) {
	failing := func(s *memory, err error) {
		s.fail = func(operation string) error {
			if operation == "pause" {
				return err
			}
			return nil
		}
	}
	wait.Bubble(t, func(t *testing.T) {
		s := newMemory()
		failing(s, errDatabase)
		v := startServer(t, s, with(lostFrom(1), t))
		v.ticks(400)
		if _, ok := v.Match(matchID); ok || s.match.Status != store.StatusRunning || !s.held {
			t.Errorf("runs: %v, status %s, lease held: %v", ok, s.match.Status, s.held)
		}
		s.set(func() { s.fail = nil })
		v.ticks(6)
		s.wantPause(t, 300, 0)
		if s.held {
			t.Error("the lease was not given back")
		}
		v.stop()
	})
	wait.Bubble(t, func(t *testing.T) { // The server stops before it worked.
		s := newMemory()
		failing(s, errDatabase)
		v := startServer(t, s, with(lostFrom(1), t))
		v.ticks(310)
		v.stop()
		v.wantLog(t, "pause not saved")
		if len(s.pauses) != 0 || s.newest() != 0 {
			t.Errorf("%d pauses, newest snapshot at %d", len(s.pauses), s.newest())
		}
		s.fail = nil
		v = startServer(t, s, with(lostFrom(1), t)) // Finds it again.
		v.ticks(300)
		s.wantPause(t, 300, 0)
		v.stop()
	})
	wait.Bubble(t, func(t *testing.T) { // Another server has the match, and has to judge for itself.
		s := newMemory()
		failing(s, store.ErrLeaseLost)
		v := startServer(t, s, with(lostFrom(1), t))
		v.ticks(300)
		s.set(func() { s.fail = nil })
		v.ticks(310) // Once the lease is free again, this server may take the match like any other.
		if s.token != 2 {
			t.Errorf("the match had %d owners, want 2", s.token)
		}
		s.wantPause(t, 300, 0)
		v.stop()
	})
	wait.Bubble(t, func(t *testing.T) { // The lease is lost while it tries.
		s := newMemory()
		failing(s, errDatabase)
		v := startServer(t, s, with(lostFrom(1), t))
		v.ticks(301)
		s.set(func() { s.token++ })
		v.ticks(int(leaseTime / TickLength))
		if len(s.pauses) != 0 || slices.Contains(v.untouchable(), matchID) {
			t.Errorf("%d pauses, given up: %v", len(s.pauses), v.untouchable())
		}
		v.stop()
	})
}

func TestAuditedGame(t *testing.T) {
	t.Parallel()
	tooLarge := func(tick kernel.Tick) error {
		if tick == 5 {
			return fmt.Errorf("market: %w", kernel.ErrOverflow)
		}
		return nil
	}
	for name, tt := range map[string]struct {
		plot     plot
		steps    int
		mismatch bool
		want     error // The cause, or nil.
	}{
		"all is well":                            {plot{}, 900, false, nil},
		"nobody looks between the ticks":         {lostFrom(301), 599, false, nil},
		"the first tick of the economy":          {lostFrom(1), 300, true, nil},
		"a total too large for the rules":        {plot{audit: lostFrom(0).audit, step: tooLarge}, 5, true, kernel.ErrOverflow},
		"another number is too large":            {plot{step: tooLarge}, 5, false, kernel.ErrOverflow},
		"another error":                          {plot{audit: lostFrom(0).audit, step: func(kernel.Tick) error { return errBroken }}, 1, false, errBroken},
		"the rules find what the audit does not": {plot{step: func(kernel.Tick) error { return economy.ErrNotConserved }}, 1, true, economy.ErrNotConserved},
	} {
		inner, err := tt.plot.rules(t).New(Setup{
			Seed: []byte("sixteen byte seed"), Seats: map[kernel.Seat]string{1: "nation_a", 2: "nation_b"}, Days: 7, EndTick: 3_024_000,
		})
		if err != nil {
			t.Fatal(err)
		}
		game := audited(inner)
		for i := range tt.steps {
			if err = game.Step(); err != nil && i != tt.steps-1 {
				t.Fatalf("%s: step %d: %v", name, i+1, err)
			}
		}
		found, ok := errors.AsType[*mismatch](err)
		if ok != tt.mismatch || (err != nil) != (tt.mismatch || tt.want != nil) || tt.want != nil && !errors.Is(err, tt.want) {
			t.Errorf("%s: %v", name, err)
		}
		if ok && (found.tick != kernel.Tick(tt.steps) || !strings.Contains(err.Error(), fmt.Sprintf("at tick %d", tt.steps))) {
			t.Errorf("%s: names tick %d in %q", name, found.tick, err)
		}
	}
}

func TestRecordOfAMismatchIsShort(t *testing.T) {
	t.Parallel()
	record, err := (&mismatch{tick: 600, good: 300, found: slices.Repeat([]economy.Discrepancy{lost}, 1000)}).record()
	if err != nil || record.Tick != 600 || strings.Count(string(record.Details), "$money") != maxDiscrepancies ||
		!strings.Contains(string(record.Details), `"found":1000`) {
		t.Errorf("%+v, %v", record, err)
	}
}

// The alarm must not wait for the database.
func TestMismatchIsLoggedAtOnce(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := newMemory()
		s.fail = func(operation string) error {
			if operation == "pause" {
				return errDatabase
			}
			return nil
		}
		v := startServer(t, s, with(lostFrom(1), t))
		v.ticks(300)
		v.wantLog(t, "the ledger does not add up")
		v.clock.advance(time.Second)
		v.stop()
	})
}
