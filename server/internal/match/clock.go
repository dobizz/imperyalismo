package match

import "time"

// Clock tells a match the time. Tests pass one that they control.
type Clock interface {
	Now() time.Time
	// After returns a channel that receives a value once d has passed, at once if d is not positive.
	After(d time.Duration) <-chan time.Time
}

// SystemClock is the clock of the computer. It is not affected when somebody sets the time.
type SystemClock struct{}

// Now returns the current time.
func (SystemClock) Now() time.Time { return time.Now() }

// After works like [time.After].
func (SystemClock) After(d time.Duration) <-chan time.Time { return time.After(d) }
