package kernel

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
)

const (
	// MaxSeats is the most seats in a match. Seats are numbered from 1.
	MaxSeats = 16
	// MinDelay is how many ticks ahead of the last complete tick a new command runs. It leaves time to
	// store the command first.
	MinDelay Tick = 2
	// MaxPayload is the size of the largest command, in bytes.
	MaxPayload = 4096
	// MaxWaiting is how many submitted commands of one seat can wait at a time.
	MaxWaiting = 64
	// MaxRemembered is how many results are kept for each seat. A repeat of an older command counts as
	// a new one, which gives a player nothing that a new ID would not.
	MaxRemembered = 256
)

type (
	// Seat is a player's place in the match. It comes from the session and never from a message.
	Seat uint8
	// Sequence is the order in which the match received a command. The first is 1.
	Sequence int64
	// CommandID is the UUID that the client chose. It is unique only within a seat.
	CommandID [16]byte
)

// Result says what became of a command. Snapshots hold these numbers, so add new ones at the end.
type Result uint8

// The results. They match CommandResultCode in proto/.
const (
	// Waiting means that the command has not run yet.
	Waiting Result = iota
	// Accepted means that the command ran.
	Accepted
	// Malformed means that the command makes no sense, whatever the state of the world.
	Malformed
	// RateLimited means that the seat has too many commands waiting.
	RateLimited
	// InvalidTarget means that the target is missing, hidden or not under the seat's control. The
	// player must not learn which, so there is no result for each.
	InvalidTarget
	// NotAble means that the seat's own nation cannot do it now, because it lacks the goods or money or
	// has reached a limit. Use it only for reasons that the player can see, never for one that depends on
	// another nation.
	NotAble
	resultCount
)

var (
	// ErrSeat reports a seat number outside 1 to MaxSeats.
	ErrSeat = errors.New("no such seat")
	// ErrTooLate reports a command for a tick that has already run.
	ErrTooLate = errors.New("the tick of the command is over")
	// ErrCommand reports a command that does not fit in the queue.
	ErrCommand = errors.New("invalid command")
	// ErrRules reports rules that lack a function or return something undefined.
	ErrRules = errors.New("invalid command rules")
)

// Command is a player's intention, with the place in the match that the server gave it.
type Command struct {
	Tick     Tick
	Sequence Sequence
	Seat     Seat
	ID       CommandID
	Payload  []byte
}

// Receipt answers a submitted command.
type Receipt struct {
	// Result is Waiting if the command will run. Anything else is final.
	Result Result
	// Tick and Sequence say when a waiting command runs. They are zero for any other result.
	Tick     Tick
	Sequence Sequence
}

// Outcome is the result of a command that has run.
type Outcome struct {
	Seat     Seat
	ID       CommandID
	Sequence Sequence
	Result   Result
}

// Rules says what commands do. W is the type of the world and C that of a decoded command. All
// functions must depend on nothing but their arguments.
type Rules[W, C any] struct {
	// Decode reads a payload, which can be any bytes. It returns an error if a value is missing or out
	// of range, and the player gets Malformed.
	Decode func(payload []byte) (C, error)
	// Owns reports whether everything that the command gives orders to exists and belongs to the seat.
	// It can only say no, so that the player gets InvalidTarget for a missing unit and for a foreign
	// one alike.
	Owns func(world W, seat Seat, command C) bool
	// Apply runs a command that passed the checks above. If it returns any other result than Accepted,
	// it must not have changed anything. An error means that the state can no longer be trusted.
	Apply func(world W, tick Tick, random *Stream, seat Seat, command C) (Result, error)
}

// Queue holds the commands of a match until their tick, and remembers what became of them. Create it
// with NewQueue and give its System to the loop. Use it only between steps of that loop.
type Queue[W, C any] struct {
	rules    Rules[W, C]
	tick     Tick                       // The last tick that ran.
	last     Sequence                   // The newest command.
	waiting  []Command                  // In the order in which they run.
	results  [MaxSeats][]rememberedItem // Oldest first.
	outcomes []Outcome                  // Of the last tick, for the caller. Not part of the state.

	// Commands that are not stored yet are not part of the state either: after a restart they never were.
	reserved []Command // In the order of their sequence.
	issued   Sequence  // The newest number that was given out, so that none is used twice.
}

type rememberedItem struct {
	id     CommandID
	result Result
}

// NewQueue returns an empty queue, or ErrRules if a function is missing.
func NewQueue[W, C any](rules Rules[W, C]) (*Queue[W, C], error) {
	if rules.Decode == nil || rules.Owns == nil || rules.Apply == nil {
		return nil, fmt.Errorf("%w: a function is missing", ErrRules)
	}
	return &Queue[W, C]{rules: rules}, nil
}

// System returns the system that runs the commands. The queue is its memory, so the loop hashes and
// saves the queue too.
func (q *Queue[W, C]) System() System[W] {
	return System[W]{Slot: SlotCommands, Cadence: Base, Run: q.run, Memory: q}
}

// Submit takes a new command from a seat and places it MinDelay ticks ahead, after all earlier ones. It
// is for matches without a command log. Others use Reserve, Place and Commit. The answer is that of
// Reserve.
func (q *Queue[W, C]) Submit(seat Seat, id CommandID, payload []byte) (Receipt, error) {
	receipt, fresh, err := q.Reserve(seat, id, payload)
	if err != nil || !fresh {
		return receipt, err
	}
	return receipt, q.Commit(receipt.Sequence)
}

// Reserve gives a new command from a seat a place MinDelay ticks ahead, after all earlier ones, and
// reports it as fresh. It does not run before Commit, so that the caller can store it first.
//
// If the seat has sent the ID before, nothing new happens, whatever the payload: the receipt says how
// the first command fared. A command that is refused at once, for its size or because too many are
// waiting, never enters the match, so its ID can be used again.
func (q *Queue[W, C]) Reserve(seat Seat, id CommandID, payload []byte) (receipt Receipt, fresh bool, err error) {
	if !seat.valid() {
		return Receipt{}, false, fmt.Errorf("%w: %d", ErrSeat, seat)
	}
	if receipt, ok := q.find(seat, id); ok {
		return receipt, false, nil
	}
	if len(payload) > MaxPayload {
		return Receipt{Result: Malformed}, false, nil
	}
	count := 0
	for _, list := range [][]Command{q.waiting, q.reserved} {
		for _, c := range list {
			if c.Seat == seat {
				count++
			}
		}
	}
	if count >= MaxWaiting {
		return Receipt{Result: RateLimited}, false, nil
	}
	newest := max(q.last, q.issued)
	if newest == math.MaxInt64 {
		return Receipt{}, false, fmt.Errorf("%w: no sequence numbers are left", ErrCommand)
	}
	q.issued = newest + 1
	command := Command{q.tick + MinDelay, q.issued, seat, id, bytes.Clone(payload)}
	q.reserved = append(q.reserved, command)
	return Receipt{Tick: command.Tick, Sequence: command.Sequence}, true, nil
}

// Place moves every reserved command that is due earlier to the given number of ticks ahead, and returns
// all of them in order of their sequence. The caller stores them where they are now. The payloads must
// not be changed.
func (q *Queue[W, C]) Place(ahead Tick) []Command {
	for i := range q.reserved {
		q.reserved[i].Tick = max(q.reserved[i].Tick, q.tick+ahead)
	}
	return slices.Clone(q.reserved)
}

// Commit makes the oldest reserved command, which is stored now, run at its tick. If that tick is over it
// returns ErrTooLate and the command stays reserved: Place it again, and store the new tick.
func (q *Queue[W, C]) Commit(sequence Sequence) error {
	if len(q.reserved) == 0 || q.reserved[0].Sequence != sequence {
		return fmt.Errorf("%w: sequence %d is not the oldest reserved one", ErrCommand, sequence)
	}
	command := q.reserved[0]
	if err := command.check(q.tick); err != nil {
		return err
	}
	q.Release(sequence)
	return q.Enqueue(command)
}

// Release forgets a reserved command that could not be stored, so its ID can be used again.
func (q *Queue[W, C]) Release(sequence Sequence) {
	q.reserved = slices.DeleteFunc(q.reserved, func(c Command) bool { return c.Sequence == sequence })
}

// Last returns the sequence of the newest command that the queue has taken. A snapshot holds everything
// up to it, and none of the reserved commands after it.
func (q *Queue[W, C]) Last() Sequence { return q.last }

// Enqueue adds a command that already has its place, such as one from the command log. Sequence
// numbers must rise from call to call, but may skip some. The limit on waiting commands does not
// apply, because the match has accepted the command before.
//
// An ID that the results remember is no error. Once the log has forgotten a command, a seat can use its ID again as soon as
// the results have too. A recovery from a snapshot of before then adds the new command while they still remember the old one.
func (q *Queue[W, C]) Enqueue(command Command) error {
	if err := command.check(q.tick); err != nil {
		return err
	}
	if command.Sequence <= q.last {
		return fmt.Errorf("%w: sequence %d comes after %d", ErrCommand, command.Sequence, q.last)
	}
	if _, ok := q.findWaiting(command.Seat, command.ID); ok {
		return fmt.Errorf("%w: sequence %d repeats an ID", ErrCommand, command.Sequence)
	}
	command.Payload = bytes.Clone(command.Payload)
	place, _ := slices.BinarySearchFunc(q.waiting, command, compareCommands)
	q.waiting = slices.Insert(q.waiting, place, command)
	q.last = command.Sequence
	return nil
}

// Outcomes returns the results of the commands that the last step ran, in order. The slice stays
// valid after the next step.
func (q *Queue[W, C]) Outcomes() []Outcome { return q.outcomes }

// State codes the queue. A hash covers only the results, because the commands that wait at a given
// tick depend on when they arrived and differ when the command log is replayed.
func (q *Queue[W, C]) State(c *Coder) {
	CodeInt(c, &q.tick)
	for i := range q.results {
		CodeList(c, &q.results[i], func(c *Coder, r *rememberedItem) {
			c.Fixed(r.id[:])
			CodeInt(c, &r.result)
			if c.Reading() && !r.result.final() {
				c.Fail("%d is not the result of a command", r.result)
			}
		})
		if c.Reading() && len(q.results[i]) > MaxRemembered {
			c.Fail("seat %d has too many results", i+1)
		}
	}
	if c.Hashing() {
		return
	}
	CodeInt(c, &q.last)
	CodeList(c, &q.waiting, func(c *Coder, command *Command) {
		CodeInt(c, &command.Tick)
		CodeInt(c, &command.Sequence)
		CodeInt(c, &command.Seat)
		c.Fixed(command.ID[:])
		c.Bytes(&command.Payload)
	})
	if c.Reading() && c.Err() == nil {
		q.checkWaiting(c)
	}
}

func (q *Queue[W, C]) checkWaiting(c *Coder) {
	for i, command := range q.waiting {
		if err := command.check(q.tick); err != nil {
			c.Fail("%v", err)
		}
		if command.Sequence > q.last || i > 0 && compareCommands(q.waiting[i-1], command) >= 0 {
			c.Fail("command %d is out of order", command.Sequence)
		}
	}
}

func (q *Queue[W, C]) find(seat Seat, id CommandID) (Receipt, bool) {
	for _, r := range q.results[seat-1] {
		if r.id == id {
			return Receipt{Result: r.result}, true
		}
	}
	return q.findWaiting(seat, id)
}

func (q *Queue[W, C]) findWaiting(seat Seat, id CommandID) (Receipt, bool) {
	for _, list := range [][]Command{q.waiting, q.reserved} {
		for _, c := range list {
			if c.Seat == seat && c.ID == id {
				return Receipt{Tick: c.Tick, Sequence: c.Sequence}, true
			}
		}
	}
	return Receipt{}, false
}

func (q *Queue[W, C]) run(world W, tick Tick, random *Stream) error {
	q.tick = tick
	q.outcomes = nil
	due := 0
	for ; due < len(q.waiting) && q.waiting[due].Tick <= tick; due++ {
		command := q.waiting[due]
		if command.Tick < tick {
			return fmt.Errorf("command %d: %w", command.Sequence, ErrTooLate)
		}
		result, err := q.execute(world, random, command)
		if err != nil {
			return fmt.Errorf("command %d: %w", command.Sequence, err)
		}
		remembered := &q.results[command.Seat-1]
		*remembered = append(*remembered, rememberedItem{command.ID, result})
		if extra := len(*remembered) - MaxRemembered; extra > 0 {
			*remembered = slices.Delete(*remembered, 0, extra)
		}
		q.outcomes = append(q.outcomes, Outcome{command.Seat, command.ID, command.Sequence, result})
	}
	q.waiting = slices.Delete(q.waiting, 0, due)
	return nil
}

func (q *Queue[W, C]) execute(world W, random *Stream, c Command) (Result, error) {
	command, err := q.rules.Decode(c.Payload)
	if err != nil {
		return Malformed, nil //nolint:nilerr // The player is at fault, not the match.
	}
	if !q.rules.Owns(world, c.Seat, command) {
		return InvalidTarget, nil
	}
	result, err := q.rules.Apply(world, c.Tick, random, c.Seat, command)
	if err == nil && !result.final() {
		err = fmt.Errorf("%w: result %d", ErrRules, result)
	}
	return result, err
}

// check returns an error if the command can never run after the given tick.
func (c Command) check(now Tick) error {
	switch {
	case !c.Seat.valid():
		return fmt.Errorf("%w: %d", ErrSeat, c.Seat)
	case len(c.Payload) > MaxPayload:
		return fmt.Errorf("%w: a payload of %d bytes", ErrCommand, len(c.Payload))
	case c.Tick <= now:
		return fmt.Errorf("%w: tick %d has run, the command is for %d", ErrTooLate, now, c.Tick)
	}
	return nil
}

// compareCommands orders commands by when they run.
func compareCommands(a, b Command) int {
	return cmp.Or(cmp.Compare(a.Tick, b.Tick), cmp.Compare(a.Sequence, b.Sequence))
}

func (s Seat) valid() bool { return s >= 1 && s <= MaxSeats }

// final reports whether a command that ran can have the result.
func (r Result) final() bool { return r > Waiting && r < resultCount }
