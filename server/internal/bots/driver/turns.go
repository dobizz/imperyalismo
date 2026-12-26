package driver

import "github.com/dobizz/imperyalismo/server/internal/sim/kernel"

// Levels are all levels of bots, from the weakest to the strongest.
var Levels = []string{"easy", "medium", "hard", "insane"}

// intervals is how many ticks lie between two decisions of a bot, at 5 ticks a second.
var intervals = map[string]kernel.Tick{"easy": 300, "medium": 100, "hard": 25, "insane": 5}

// defaultLevel is used for a level that is not known.
const defaultLevel = "medium"

// Turns says at which ticks the bot of a seat decides. It counts ticks of the match, not time.
type Turns struct {
	interval, phase kernel.Tick
	next            kernel.Tick // Is 0 before the first look.
}

// NewTurns returns the turns of a seat. The seats of a match are spread over the interval, so that their
// bots do not all decide in the same tick.
func NewTurns(level string, seat kernel.Seat) Turns {
	interval, ok := intervals[level]
	if !ok {
		interval = intervals[defaultLevel]
	}
	n := kernel.Tick(seat - 1)
	if interval >= kernel.MaxSeats {
		return Turns{interval: interval, phase: n * interval / kernel.MaxSeats}
	}
	return Turns{interval: interval, phase: n % interval}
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
