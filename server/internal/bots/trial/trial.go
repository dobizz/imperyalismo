// Package trial drives a match and its bots in step with the ticks, for tests and tools. It has no server,
// goroutines or clock: a decision takes no time in the match, and its commands run as soon as a player's
// could. So the same seeds always give the same match.
package trial

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/bots/driver"
	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
)

// ErrSeats reports a trial with too many seats.
var ErrSeats = errors.New("too many seats")

// Seat is one nation of a trial.
type Seat struct {
	Nation string
	// Brain starts the bot of the seat. Without one nobody gives orders to the nation.
	Brain bots.New
	// Level is easy, medium, hard or insane. Another one plays like medium.
	Level string
	// Caretaker is set for a bot with the limits of one that looks after the nation of a player who is away.
	Caretaker bool
}

// Config describes a trial. The same one always gives the same match.
type Config struct {
	Content *content.Set
	// Seed is that of the match. The bots get others, which say nothing about it.
	Seed []byte
	// Seats are at most 16, in order from seat 1.
	Seats []Seat
	// Days is the length of the match, which sets the pace of the calendar.
	Days int64
	// EndTick is the last tick of the match, or 0 if it has no end. It can come before the days are over.
	EndTick kernel.Tick
}

// Orders counts what became of the commands of a seat.
type Orders struct {
	Given   int `json:"given"`
	Refused int `json:"refused"`
	// Most is the most commands that one decision gave.
	Most int `json:"most"`
}

// Trial is a match with bots. It is not safe for concurrent use, but several can run side by side.
type Trial struct {
	*state.Match
	seats []seat
}

type seat struct {
	nation, level string
	player        *driver.Player // Is nil if nobody plays.
	turns         driver.Turns
	feed          *vision.Feed
	newID         func() kernel.CommandID
	seed          uint64
	orders        Orders
	choices       Choices
	growth        Growth
	view          *pb.ViewSnapshot
}

// New returns a trial at tick 0.
func New(config Config) (*Trial, error) {
	if len(config.Seats) > kernel.MaxSeats {
		return nil, ErrSeats
	}
	nations := map[kernel.Seat]string{}
	for i, s := range config.Seats {
		nations[number(i)] = s.Nation
	}
	m, err := state.New(state.Config{Content: config.Content, Seed: config.Seed, Seats: nations, Days: config.Days, EndTick: config.EndTick})
	if err != nil {
		return nil, err
	}
	t := &Trial{Match: m, seats: make([]seat, len(config.Seats))}
	for i, s := range config.Seats {
		t.seats[i] = seat{nation: s.Nation, newID: newIDs(i)}
		var seed int64
		random, err := kernel.NewStream(config.Seed, fmt.Sprintf("trial bot %d", i+1))
		if err == nil {
			seed, err = random.Int64N(1 << 62)
		}
		if err != nil {
			return nil, err
		}
		t.seats[i].seed = uint64(seed) //nolint:gosec // Not negative.
		if err := t.Pass(number(i), s); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// Pass gives a seat to another bot, which knows nothing of what the one before it did, or to nobody. The nation of the seat
// stays the same, whatever next says.
func (t *Trial) Pass(to kernel.Seat, next Seat) error {
	s := &t.seats[to-1]
	s.level, s.player, s.feed = next.Level, nil, nil
	if next.Brain == nil {
		return nil
	}
	set := t.State().World.Content()
	turns, err := driver.NewTurns(set, next.Level, to)
	if err != nil {
		return err
	}
	feed, _ := t.Feed(to) // The seat has a nation.
	s.turns, s.feed = turns, feed
	s.player = driver.NewPlayer(driver.PlayerConfig{
		Content: set, Brain: next.Brain, Level: next.Level, Caretaker: next.Caretaker, Seed: s.seed, NewID: s.newID,
	})
	return nil
}

func number(i int) kernel.Seat { return kernel.Seat(i + 1) } //nolint:gosec // At most 16.

// newIDs returns a source of command IDs that no other seat has.
func newIDs(seat int) func() kernel.CommandID {
	var last uint64
	return func() kernel.CommandID {
		last++
		id := kernel.CommandID{0: byte(seat + 1)} //nolint:gosec // At most 16.
		binary.BigEndian.PutUint64(id[8:], last)
		return id
	}
}

// Step runs one tick, tells the bots what became of their commands, and lets those decide whose turn it is.
// An error means that the trial cannot go on. A brain that crashes is one.
func (t *Trial) Step() error {
	if err := t.Match.Step(); err != nil {
		return err
	}
	for _, o := range t.Outcomes() {
		if s := &t.seats[o.Seat-1]; s.player != nil {
			s.result(o.ID, o.Result, t.Tick())
		}
	}
	for i := range t.seats {
		if s := &t.seats[i]; s.player != nil && s.turns.Due(t.Tick()) && t.plays(number(i)) {
			if err := t.decide(s, number(i)); err != nil {
				return fmt.Errorf("the bot of %s at tick %d: %w", s.nation, t.Tick(), err)
			}
		}
	}
	return nil
}

// plays reports whether the game goes on for a seat.
func (t *Trial) plays(seat kernel.Seat) bool {
	_, lost := t.Fall(seat)
	_, over := t.Over()
	return !lost && !over
}

func (t *Trial) decide(s *seat, seat kernel.Seat) error {
	view, changes := s.feed.Catch()
	s.view = view
	s.player.See(view, changes)
	answer, err := s.player.Think(context.Background())
	if err != nil {
		return err
	}
	orders, refused := s.player.Orders(answer)
	s.choices.see(view)
	s.growth.see(view)
	for _, c := range answer {
		s.choices.order(c)
	}
	s.orders.Given += len(orders) + refused
	s.orders.Refused += refused
	s.orders.Most = max(s.orders.Most, len(answer))
	for _, o := range orders {
		receipt, err := t.Submit(seat, o.ID, o.Payload)
		if err != nil {
			return err
		}
		if receipt.Result != kernel.Waiting {
			s.result(o.ID, receipt.Result, 0)
		}
	}
	return nil
}

func (s *seat) result(id kernel.CommandID, result kernel.Result, tick kernel.Tick) {
	if s.player.Result(id, result, tick) && result != kernel.Accepted {
		s.orders.Refused++
	}
}

// Orders returns what became of the commands of a seat so far.
func (t *Trial) Orders(seat kernel.Seat) Orders { return t.seats[seat-1].orders }

// Seen returns the view, without hexes, that the bot of a seat decided on last, or nil if there is none. It must not be
// changed.
func (t *Trial) Seen(seat kernel.Seat) *pb.ViewSnapshot { return t.seats[seat-1].view }
