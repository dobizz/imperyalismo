package match

import (
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

func TestSuspendedMatchesAreToldOnce(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := newMemory()
		older := store.Ruleset{Version: "0", ContentHash: []byte{9}}
		s.waiting = []store.SuspendedMatch{
			{ID: "old-1", Needs: older},
			{ID: "old-2", Needs: older},
			{ID: "mine", Needs: store.Ruleset{Version: "1", ContentHash: []byte{1}}}, // This server only has to claim it.
		}
		v := startServer(t, s, nil)
		second := func(n int) { v.ticks(n * int(time.Second/TickLength)) }
		told := func(line string, times int) {
			t.Helper()
			if got := strings.Count(v.logs.String(), line); got != times {
				t.Errorf("%q is in the log %d times, want %d:\n%s", line, got, times, &v.logs)
			}
		}
		second(5)
		told("matches are suspended, because", 1)
		v.wantLog(t, `suspended=2 new="[old-1 old-2]" need="[rules 0 with content 09]" this_program_has="rules 1 with content 01" see=docs/runbooks/suspended-match.md`)
		s.set(func() { s.waiting = append(s.waiting, store.SuspendedMatch{ID: "old-3", Needs: older}) })
		second(5)
		told("matches are suspended, because", 2)
		v.wantLog(t, "suspended=3 new=[old-3]")
		s.set(func() { s.waiting = s.waiting[2:] })
		second(5)
		told("matches are suspended, because", 2)
		told(`msg="fewer matches are suspended" suspended=1`, 1)
		if want := (store.Ruleset{Version: "1", ContentHash: []byte{1}}); s.asked.Version != want.Version || string(s.asked.ContentHash) != string(want.ContentHash) {
			t.Errorf("asked for matches of %+v, want %+v", s.asked, want)
		}
		v.stop()
	})
}

// A database that fails here must not keep a match from running, and is in the log once.
func TestSuspendedMatchesCannotBeRead(t *testing.T) {
	for _, operation := range []string{"mark", "suspended"} {
		wait.Bubble(t, func(t *testing.T) {
			s := newMemory()
			s.fail = func(o string) error {
				if o == operation {
					return errDatabase
				}
				return nil
			}
			v := startServer(t, s, func(c *HostConfig) { c.Metrics = telemetry.NewMetrics().Matches() })
			v.ticks(20)
			v.running(t)
			if got := strings.Count(v.logs.String(), "works=false"); got != 1 {
				t.Errorf("%s: %d complaints, want 1", operation, got)
			}
			v.stop()
		})
	}
}
