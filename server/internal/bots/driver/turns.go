package driver

import (
	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// Turns says at which ticks the bot of a seat decides. It counts ticks of the match, not time.
type Turns struct {
	interval, phase kernel.Tick
	next            kernel.Tick // Is 0 before the first look.
}

// NewTurns returns the turns of a seat, by the interval of the level of its bot. The seats of a match are spread over the
// interval, so that their bots do not all decide in the same tick. An error is that of [bots.LevelOf].
func NewTurns(set *content.Set, level string, seat kernel.Seat) (Turns, error) {
	how, err := bots.LevelOf(set, level)
	if err != nil {
		return Turns{}, err
	}
	interval, n := kernel.Tick(how.Interval), kernel.Tick(seat-1)
	if interval >= kernel.MaxSeats {
		return Turns{interval: interval, phase: n * interval / kernel.MaxSeats}, nil
	}
	return Turns{interval: interval, phase: n % interval}, nil
}

// Due reports whether the bot decides now that the match is at this tick. Call it with every tick, or with
// the last of several. The first call only notes where the match is, and a turn that has passed is not made
// up for.
func (t *Turns) Due(tick kernel.Tick) bool {
	due := t.next != 0 && tick >= t.next
	if due || t.next == 0 {
		t.next = tick + 1 + (t.phase+t.interval-(tick+1)%t.interval)%t.interval
	}
	return due
}
