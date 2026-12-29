package ruleset

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

// fastClock makes a match tick 40 times as fast as in the game.
type fastClock struct{ start time.Time }

const speed = 40

func (c fastClock) Now() time.Time { return c.start.Add(time.Since(c.start) * speed) }

func (fastClock) After(d time.Duration) <-chan time.Time { return time.After(d / speed) }

// robbed is a match from which 5 ducats vanish right after a tick.
type robbed struct {
	*state.Match
	after kernel.Tick
}

const stolen = 5 * kernel.One

func (g robbed) Step() error {
	if err := g.Match.Step(); err != nil || g.Tick() != g.after {
		return err
	}
	// The books say that the money was made, but the account that got it, the last one, is forgotten.
	ledger := g.State().Ledger
	before := *ledger
	if err := ledger.Move(economy.Transfer{
		From: economy.Outside, To: economy.RecruitmentAccount(math.MaxUint32), Asset: economy.Money, Amount: stolen, Reason: economy.Endowment,
	}); err != nil {
		return err
	}
	*ledger = before
	return nil
}

// robbing returns the real rules, with which one match is robbed. The matches of this test differ in their last tick.
func robbing(set *content.Set, victim, after kernel.Tick) match.Rules {
	rules := New(set)
	begin, restore := rules.New, rules.Restore
	with := func(g match.Game, err error, end kernel.Tick) (match.Game, error) {
		if err != nil || end != victim {
			return g, err
		}
		return robbed{g.(*state.Match), after}, nil
	}
	rules.New = func(s match.Setup) (match.Game, error) { g, err := begin(s); return with(g, err, s.EndTick) }
	rules.Restore = func(data []byte, end kernel.Tick) (match.Game, error) {
		g, err := restore(data, end)
		return with(g, err, end)
	}
	return rules
}

const firstEnd = 3_000_000

func startMatches(t *testing.T, s *store.Store, set *content.Set, count int) (ids []store.MatchID) {
	t.Helper()
	host, err := s.SignIn(t.Context(), store.Identity{Issuer: "test", Subject: "host"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range count {
		id, err := s.CreateMatch(t.Context(), store.NewMatch{
			Name: fmt.Sprintf("Match %d", i), Host: host.ID, DurationDays: 7, EndTick: int64(firstEnd + i), MaxSeats: 2,
			RulesetVersion: Version, ContentHash: set.Hash[:], Seed: []byte("sixteen byte seed"), BotLevels: []string{"easy"},
		}, func(int) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		if err := s.StartMatch(t.Context(), id, Version, set.Hash[:], func(store.Match, []byte) (map[int]string, error) {
			return map[int]string{1: "venice", 2: "france"}, nil
		}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

// This is the check of task P10-03, with the real rules and the real database: of three matches on a server one loses money.
func TestPlantedErrorPausesOnlyThatMatch(t *testing.T) {
	t.Parallel()
	set, err := content.Load(os.DirFS("../../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	for name, after := range map[string]kernel.Tick{
		"between two ticks of the economy": 450, // The rules notice it themselves at tick 600.
		"after the checks of the rules":    600, // Only the audit can notice it in the same tick.
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := store.New(storetest.New(t))
			ids := startMatches(t, s, set, 3)
			victim := ids[1]
			var logs bytes.Buffer
			host, stop := serve(t, s, robbing(set, firstEnd+1, after), &logs)
			status := func(id store.MatchID) string {
				m, err := s.Match(t.Context(), id)
				if err != nil {
					t.Fatal(err)
				}
				return m.Status
			}
			reach := func(host *match.Host, tick kernel.Tick, ids ...store.MatchID) {
				t.Helper()
				for _, id := range ids {
					wait(t, func() bool { m, ok := host.Match(id); return ok && m.Tick() >= tick })
				}
			}
			reach(host, 700, ids[0], ids[2])
			wait(t, func() bool { return status(victim) == store.StatusPaused })

			pauses, err := s.OpenPauses(t.Context())
			if err != nil || len(pauses) != 1 || pauses[0].Match != victim || pauses[0].Tick != 600 {
				t.Fatalf("pauses %+v, %v, want one of %s at tick 600", pauses, err, victim)
			}
			var details struct {
				Last  kernel.Tick           `json:"last_good_tick"`
				Found []economy.Discrepancy `json:"discrepancies"`
			}
			if err := json.Unmarshal(pauses[0].Details, &details); err != nil {
				t.Fatal(err)
			}
			if details.Last != 300 || len(details.Found) != 1 || details.Found[0].Asset != economy.Money ||
				details.Found[0].Problem != economy.WrongTotal || details.Found[0].Expected-details.Found[0].Actual != stolen {
				t.Errorf("details = %s", pauses[0].Details)
			}
			if m, err := s.MatchToRun(t.Context(), victim); err != nil || m.CurrentTick != 599 {
				t.Errorf("reached tick %d, %v", m.CurrentTick, err)
			}
			if _, ok := host.Match(victim); ok || status(ids[0]) != store.StatusRunning || status(ids[2]) != store.StatusRunning {
				t.Error("the wrong matches run")
			}
			stop()
			if log := logs.String(); strings.Count(log, "so the match is paused") != 1 || !strings.Contains(log, "tick=600") {
				t.Errorf("log:\n%s", log)
			}

			// After a restart only the others go on. The state with the error was never saved, so without the thief the match is
			// sound once it is resumed, and it goes on where the players left it.
			host, stop = serve(t, s, New(set), &logs)
			defer stop()
			reach(host, 900, ids[0], ids[2])
			if _, ok := host.Match(victim); ok || status(victim) != store.StatusPaused {
				t.Error("the match went on by itself")
			}
			if err := s.ResumeMatch(t.Context(), victim); err != nil {
				t.Fatal(err)
			}
			reach(host, 599, victim)
			reach(host, 950, ids...)
			if pauses, err := s.OpenPauses(t.Context()); err != nil || len(pauses) != 0 || status(victim) != store.StatusRunning {
				t.Errorf("after the resumption: %+v, %v, %s", pauses, err, status(victim))
			}
		})
	}
}

func serve(t *testing.T, s *store.Store, rules match.Rules, logs *bytes.Buffer) (host *match.Host, stop func()) {
	t.Helper()
	host = match.NewHost(match.HostConfig{
		Store: s, Rules: rules, Clock: fastClock{time.Now()}, SnapshotEvery: 100, LeaseTime: 10 * time.Minute,
		Logger: slog.New(slog.NewTextHandler(logs, nil)),
	})
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() { host.Run(ctx); close(stopped) }()
	return host, func() { cancel(); <-stopped }
}

func wait(t *testing.T, happened func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Minute); !happened(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it does not happen")
		}
	}
}
