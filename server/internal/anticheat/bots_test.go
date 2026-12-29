package anticheat

import (
	"fmt"
	"maps"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/bots/planner"
	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// Bots play here as if each were a person at a browser, so nothing is left out because they are bots. The match is short unless
// SIGNAL_TRIAL_HOURS says otherwise, as `make bot-signals` does.
//
// They must raise none of the signals about cheating. Two kinds look for programs, which bots are: they keep no rest, and may have a
// steady pace. Even so few of them do anything often enough to be noticed. In a real match a bot has no account, and its commands say
// that they come from one, so it raises nothing at all.
func TestBotMatchesRaiseAlmostNothing(t *testing.T) {
	t.Parallel()
	hours := 1
	if text := os.Getenv("SIGNAL_TRIAL_HOURS"); text != "" {
		var err error
		if hours, err = strconv.Atoi(text); err != nil || hours < 1 {
			t.Fatalf("SIGNAL_TRIAL_HOURS=%s", text)
		}
	}
	set, err := content.Load(os.DirFS("../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	for name, levels := range map[string][]string{"mixed": {"easy", "medium", "hard", "insane"}, "insane": {"insane"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			config := trial.Config{Content: set, Seed: fmt.Appendf(nil, "signal trial, %s bots", name), Days: 7}
			for key, n := range set.Playable() {
				if at := len(config.Seats); len(n.Provinces) > 0 && at < kernel.MaxSeats {
					config.Seats = append(config.Seats, trial.Seat{Nation: key, Brain: planner.New, Level: levels[at%len(levels)]})
				}
			}
			counted := playBots(t, newTable(t), config, hours)
			t.Logf("%d hours, %d commands, %d trades between seats, players with a signal of 16: %v",
				hours, counted.commands, counted.trades, counted.signals)
			if counted.commands < 50 || counted.malformed > 0 {
				t.Errorf("%d commands, of which %d are malformed", counted.commands, counted.malformed)
			}
			for kind, most := range map[string]int{HiddenTargets: 0, MalformedInputs: 0, OneSidedTrades: 0, ConstantPace: 2, NoRest: 2} {
				if counted.signals[kind] > most {
					t.Errorf("%d players raised %s, want %d at most", counted.signals[kind], kind, most)
				}
			}
		})
	}
}

type counted struct {
	commands, malformed, trades int
	signals                     map[string]int // Players by kind.
}

func playBots(t *testing.T, x *table, config trial.Config, hours int) counted {
	t.Helper()
	m, err := trial.New(config)
	if err != nil {
		t.Fatal(err)
	}
	r := New(Config{Store: x.store})
	var c counted
	var ticks []entry // With the tick in place of the time.
	raised := map[string]map[store.UserID]bool{}
	collect := func() {
		for _, s := range r.pending {
			if raised[s.Kind] == nil {
				raised[s.Kind] = map[store.UserID]bool{}
			}
			raised[s.Kind][s.User] = true
		}
		r.save(t.Context())
	}
	for i := 1; i <= hours*int(hour); i++ {
		if err := m.Step(); err != nil {
			t.Fatal(err)
		}
		for _, o := range m.Outcomes() {
			ticks = append(ticks, entry{int(o.Seat), time.Duration(i) * match.TickLength})
			switch o.Result {
			case kernel.Malformed:
				c.malformed++
			case kernel.InvalidTarget:
				r.InvalidTarget(x.id, x.seats[o.Seat-1].User, m.Tick())
			}
		}
		if m.Tick()%kernel.Tick(kernel.Economy) == 0 {
			for _, s := range m.Sales() {
				c.trades++
				r.Sold(x.id, m.Tick(), x.seats[s.Buyer-1], x.seats[s.Seller-1], s)
			}
		}
		if i%(24*int(hour)) == 0 || i == hours*int(hour) { // The log as it is now.
			if _, err := x.pool.Exec(t.Context(), "TRUNCATE match_commands"); err != nil {
				t.Fatal(err)
			}
			log := make([]entry, len(ticks))
			for at, e := range ticks {
				log[at] = entry{e.seat, time.Duration(i)*match.TickLength - e.ago}
			}
			x.write(store.SourceWeb, log)
			r.look(t.Context(), x.id)
			collect()
		}
	}
	collect()
	c.commands, c.signals = len(ticks), map[string]int{}
	for kind := range maps.Keys(raised) {
		c.signals[kind] = len(raised[kind])
	}
	return c
}
