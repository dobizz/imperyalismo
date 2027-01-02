package match

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

func TestHostClearsMatchesThatEndedLongAgo(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := newMemory()
		s.expired = map[store.MatchID][]store.Cleared{
			"old-1": {{Snapshots: 20, Messages: 1}, {Commands: 5000, Hashes: 7}, {Commands: 20}},
			"old-2": {{Messages: 3}},
			"old-3": nil, // Another server has it.
		}
		calls := func() (list []store.MatchID) {
			s.set(func() { list, s.clearings = s.clearings, nil })
			return list
		}
		v := startServer(t, s, nil)
		v.clock.advance(clearEvery - time.Second)
		if got := calls(); got != nil {
			t.Errorf("cleared %v within the first hour", got)
		}
		s.set(func() {
			s.fail = func(operation string) error {
				if operation == "clear old-1" {
					return errDatabase
				}
				return nil
			}
		})
		v.clock.advance(time.Second)
		// It does not insist, and the others do not wait for it.
		if got, want := calls(), []store.MatchID{"old-1", "old-2", "old-2", "old-3"}; !slices.Equal(got, want) {
			t.Errorf("calls %v, want %v", got, want)
		}
		v.wantLog(t, "match that ended long ago not cleared")
		v.wantLog(t, "match=old-2 commands=0 state_hashes=0 snapshots=0 chat_messages=3")

		s.set(func() {
			s.fail = func(operation string) error {
				if operation == "expired" {
					return errDatabase
				}
				return nil
			}
		})
		v.clock.advance(clearEvery)
		if got := calls(); got != nil {
			t.Errorf("cleared %v without knowing them", got)
		}
		v.wantLog(t, "matches that ended long ago not found")

		s.set(func() { s.fail = nil })
		v.clock.advance(clearEvery)
		if got, want := calls(), []store.MatchID{"old-1", "old-1", "old-1", "old-1", "old-2", "old-3"}; !slices.Equal(got, want) {
			t.Errorf("calls %v, want %v", got, want)
		}
		v.wantLog(t, "match=old-1 commands=5020 state_hashes=7 snapshots=20 chat_messages=1")

		// The match that runs here has noticed nothing.
		tick := v.running(t).Tick()
		v.ticks(3)
		if got := v.running(t).Tick(); got != tick+3 {
			t.Errorf("the match is at tick %d, want %d", got, tick+3)
		}
		v.stop()
		if strings.Contains(v.logs.String(), "match=old-3") {
			t.Errorf("nothing was removed from old-3, but the log says:\n%s", &v.logs)
		}
	})
}

// What agents did in matches that go on goes after 90 days too, whether a match has ended or not.
func TestHostRemovesOldCallsOfAgents(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s := newMemory()
		s.oldCalls = []int{5000, 7}
		v := startServer(t, s, nil)
		v.clock.advance(clearEvery)
		v.wantLog(t, "old calls of agents removed")
		v.wantLog(t, "agent_calls=5007")
		s.set(func() {
			s.fail = func(operation string) error {
				if operation == "prune calls" {
					return errDatabase
				}
				return nil
			}
		})
		v.clock.advance(clearEvery)
		v.wantLog(t, "old calls of agents not removed")
		v.stop()
	})
}
