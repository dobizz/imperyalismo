// Package wait lets a test wait for something, but never without a limit. A test that waits for ever tells nothing until the
// limit of the whole run, and then only where it was.
//
// A limit is there to end a hang, not to measure speed, so it is far longer than what it waits for takes on a busy machine.
package wait

import (
	"bytes"
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// pollEvery is the time between two looks. It divides the length of a tick, so that in a bubble of testing/synctest a wait for a
// match ends in the moment of a tick.
const pollEvery = 10 * time.Millisecond

// mostCalls is more than any budget of the server grants at once.
const mostCalls = 500

// BubbleTime is how long a test in a bubble may take on the clock of the bubble. Nearly all need less than half of it. Whoever needs more
// uses LongBubble. A longer limit for all would make a hang cost more: a match that ticks on takes real time.
const BubbleTime = 30 * time.Minute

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

// Bubble runs a test in a bubble of testing/synctest, and every such test uses it instead of synctest.Test. There a call that never
// returns is no deadlock if a timer goes on for ever, such as that of a match. After half an hour on the clock of the bubble this ends the
// whole run, as a deadlock does, and says where the test is. It cannot end only the test, because the call may not listen to its context.
//
// It does not see a test that computes for ever, or waits for a mutex or for something outside of the bubble, because the clock of the
// bubble stands still then.
func Bubble(t *testing.T, test func(t *testing.T)) {
	t.Helper()
	LongBubble(t, BubbleTime, test)
}

// LongBubble is Bubble with another limit, for a test that lets more time pass.
func LongBubble(t *testing.T, limit time.Duration, test func(t *testing.T)) {
	t.Helper()
	watched(t, limit, test, func(said string) {
		debug.SetTraceback("all") // What the test waits for is in other goroutines.
		panic(said)
	})
}

// watched runs a test in a bubble, and calls late with a message if the test and its cleanups have not ended after the limit.
func watched(t *testing.T, limit time.Duration, test func(t *testing.T), late func(said string)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) { // Ends without a limit: this is the limit.
		// The goroutine of the test, as in "goroutine 7 [running, ...".
		self, _, _ := bytes.Cut(stacks(false), []byte("["))
		// Nobody has to stop it. The clock of a bubble stops with the test.
		time.AfterFunc(limit, func() {
			where := []byte("unknown")
			for stack := range bytes.SplitSeq(stacks(true), []byte("\n\n")) {
				if bytes.HasPrefix(stack, self) {
					where = stack
				}
			}
			late(fmt.Sprintf("%s has not ended after %v on the clock of its bubble. It is here:\n\n%s\n", t.Name(), limit, where))
		})
		test(t)
	})
}

// stacks returns the stack of this goroutine, or those of all.
func stacks(all bool) []byte {
	for size := 1 << 16; ; size *= 2 {
		text := make([]byte, size)
		if n := runtime.Stack(text, all); n < size {
			return text[:n]
		}
	}
}
