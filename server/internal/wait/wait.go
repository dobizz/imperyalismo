// Package wait lets a test wait for something, but never without a limit. A test that waits for ever tells nothing until the
// limit of the whole run, and then only where it was.
//
// A limit is there to end a hang, not to measure speed, so it is far longer than what it waits for takes on a busy machine.
package wait

import (
	"strings"
	"testing"
	"time"
)

// pollEvery is the time between two looks. It divides the length of a tick, so that in a bubble of testing/synctest a wait for a
// match ends in the moment of a tick.
const pollEvery = 10 * time.Millisecond

// mostCalls is more than any budget of the server grants at once.
const mostCalls = 500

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

// Receive returns what comes from a channel, or the zero value once that is closed. After the limit it ends the test, and says what
// it has waited for. Like Fatalf it is only for the goroutine of the test. In a bubble of testing/synctest the limit is on its clock, so
// it costs no time, and it ends also a wait beside a timer that goes on for ever.
func Receive[T any](t testing.TB, limit time.Duration, what string, from <-chan T) (got T) {
	t.Helper()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case got = <-from:
	case <-timer.C:
		t.Fatalf("still waiting for %s after %v", what, limit)
	}
	return got
}

// Done calls something that blocks, such as the Wait of a wait group, and returns when that does. After the limit it ends the test,
// and says what it has waited for. The call runs in a goroutine of its own, so it must not end the test itself.
func Done(t testing.TB, limit time.Duration, what string, block func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		block()
	}()
	Receive(t, limit, what, done)
}

// UseUp asks until a budget no longer grants anything, and returns how often it did. If the budget never refuses, it ends the test.
func UseUp(t testing.TB, budget string, granted func() bool) (times int) {
	t.Helper()
	for times < mostCalls {
		if !granted() {
			return times
		}
		times++
	}
	t.Fatalf("%s is not used up after %d calls", budget, mostCalls)
	return times
}
