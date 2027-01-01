// Package wait lets a test wait for something, but never without a limit. A test that waits for ever tells nothing until the
// limit of the whole run, and then only where it was.
package wait

import (
	"strings"
	"testing"
	"time"
)

// pollEvery is the time between two looks. It divides the length of a tick, so that in a bubble of testing/synctest a wait for a
// match ends in the moment of a tick.
const pollEvery = 10 * time.Millisecond

// Until waits until happened reports true. After the limit it ends the test, and says what it has waited for and what each of seen
// returns, which is the state then.
func Until(t testing.TB, limit time.Duration, what string, happened func() bool, seen ...func() string) {
	t.Helper()
	for start := time.Now(); !happened(); time.Sleep(pollEvery) {
		if time.Since(start) < limit {
			continue
		}
		var state []string
		for _, s := range seen {
			state = append(state, s())
		}
		if len(state) == 0 {
			t.Fatalf("still waiting for %s after %v", what, limit)
		}
		t.Fatalf("still waiting for %s after %v: %s", what, limit, strings.Join(state, ", "))
	}
}
