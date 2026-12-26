// Package calendar turns the ticks of a match into game years. No other code may do so.
//
// Every timed match spans the same 300 years, so a year is shorter in a shorter match. See "Time" in
// docs/design/architecture.md for what follows the calendar and what follows real time.
package calendar

import (
	"errors"
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

const (
	yearsPerMatch = 300
	ticksPerDay   = 24 * kernel.Tick(kernel.Governance)
	// infiniteDays is the length of the timed match whose pace an infinite match has.
	infiniteDays = 30
	maxDays      = 3650
)

// ErrDays reports a match length that is not possible.
var ErrDays = errors.New("invalid match length")

// Calendar is the pace of a match. The zero value is that of an infinite match.
type Calendar struct{ days int64 }

// New returns the calendar of a match that lasts a number of days of real time, or 0 for one without an
// end.
func New(days int64) (Calendar, error) {
	if days < 0 || days > maxDays {
		return Calendar{}, fmt.Errorf("%w: %d days", ErrDays, days)
	}
	return Calendar{days}, nil
}

// YearLength returns the number of ticks in a game year.
func (c Calendar) YearLength() kernel.Tick {
	days := c.days
	if days == 0 {
		days = infiniteDays
	}
	return kernel.Tick(days) * ticksPerDay / yearsPerMatch
}

// End returns the tick at which the last year of a match is over, or 0 for one without an end.
func (c Calendar) End() kernel.Tick { return kernel.Tick(c.days) * ticksPerDay }

// Year returns the game year at a tick. An infinite match goes on past 1800.
func (c Calendar) Year(tick kernel.Tick) int64 {
	return content.FirstYear + int64(tick/c.YearLength())
}

// State implements [kernel.Stateful].
func (c *Calendar) State(coder *kernel.Coder) {
	kernel.CodeInt(coder, &c.days)
	if _, err := New(c.days); coder.Reading() && coder.Err() == nil && err != nil {
		coder.Fail("%v", err)
	}
}
