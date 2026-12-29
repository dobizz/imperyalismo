package state

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/espionage"
	"github.com/dobizz/imperyalismo/server/internal/sim/events"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/tech"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrSeats reports seats that do not match the nations: a seat number out of range, a nation with two
// seats or none, or no seats at all.
var ErrSeats = errors.New("invalid seats")

// Config is what a new match is built from. The same Config always gives the same match.
type Config struct {
	Content *content.Set
	// Seed is secret until the match ends, because it reveals all deposits.
	Seed []byte
	// Seats holds the key of the nation of each seat. These nations take part, and all minor ones of the content.
	Seats map[kernel.Seat]string
	// Days is how long the match lasts in days of real time, or 0 if it has no end. It sets the pace of
	// the calendar.
	Days int64
	// EndTick is the last tick of the match, or 0 if it has no end. See [Match.EndAt].
	EndTick kernel.Tick
}

// ErrEndTick reports a last tick that cannot be.
var ErrEndTick = errors.New("invalid last tick")

// Match is a match with all its rules. Create it with [New] or [Restore]. It is not safe for concurrent
// use.
//
// It has the methods that package match needs to run it, both as the simulation and as the commands.
type Match struct {
	*queue
	loop   *kernel.Loop[*State]
	vision *vision.System
}

type queue = kernel.Queue[*State, order]

// New returns a match at tick 0, with its deposits placed.
func New(config Config) (*Match, error) { return build(config, decode) }

func build(config Config, decode decoder) (*Match, error) {
	s, err := newState(config)
	if err != nil {
		return nil, fmt.Errorf("new match: %w", err)
	}
	m, systems, err := assemble(config.Content, decode)
	if err != nil {
		return nil, fmt.Errorf("new match: %w", err)
	}
	s.vision = m.vision
	if s.endTick = config.EndTick; s.endTick < 0 {
		return nil, fmt.Errorf("new match: %w: %d", ErrEndTick, s.endTick)
	}
	if m.loop, err = kernel.NewLoop(config.Seed, s, systems...); err != nil {
		return nil, fmt.Errorf("new match: %w", err)
	}
	if err := m.vision.Attach(s.World, s.books()); err != nil {
		return nil, fmt.Errorf("new match: %w", err)
	}
	s.meetMinors()
	m.vision.Vision().Follow(s.books()) // Now that they know each other, the first view tells of them.
	return m, nil
}

func newState(config Config) (*State, error) {
	s := &State{Ledger: economy.NewLedger(config.Content)}
	seats := slices.Sorted(maps.Keys(config.Seats))
	if len(seats) == 0 || seats[0] < 1 || seats[len(seats)-1] > kernel.MaxSeats {
		return nil, fmt.Errorf("%w: numbers must be from 1 to %d", ErrSeats, kernel.MaxSeats)
	}
	var err error
	if s.World, err = world.New(config.Content, slices.Sorted(maps.Values(config.Seats))); err != nil {
		return nil, err
	}
	for _, seat := range seats {
		for n := range s.World.Players() {
			if n.Key == config.Seats[seat] {
				s.seats[seat-1] = n.ID
			}
		}
	}
	random, err := kernel.NewStream(config.Seed, world.DepositStream)
	if err != nil {
		return nil, err
	}
	if err := s.World.PlaceDeposits(random); err != nil {
		return nil, err
	}
	if s.Relations, err = newRelations(s.World); err != nil {
		return nil, err
	}
	if s.Treaties, err = diplomacy.NewTreaties(config.Content); err != nil {
		return nil, err
	}
	if s.Wars, err = diplomacy.NewWars(s.World); err != nil {
		return nil, err
	}
	if s.Duties, err = diplomacy.NewDuties(config.Content); err != nil {
		return nil, err
	}
	if s.Conferences, err = diplomacy.NewConferences(config.Content); err != nil {
		return nil, err
	}
	if s.Courts, err = diplomacy.NewCourts(s.World); err != nil {
		return nil, err
	}
	s.Annals = new(diplomacy.Annals)
	s.Roll = new(victory.Roll)
	s.Archive = new(victory.Archive)
	if s.Board, err = newBoard(config.Content); err != nil {
		return nil, err
	}
	if s.Calendar, err = calendar.New(config.Days); err != nil {
		return nil, err
	}
	if s.Congress, err = diplomacy.NewCongress(config.Content, s.Calendar); err != nil {
		return nil, err
	}
	if s.Events, err = events.New(config.Content); err != nil {
		return nil, err
	}
	if s.Economy, err = economy.New(s.World); err != nil {
		return nil, err
	}
	if s.Military, err = military.New(s.World); err != nil {
		return nil, err
	}
	luck, err := kernel.NewStream(config.Seed, military.ChanceStream)
	if err != nil {
		return nil, err
	}
	if err := s.Military.SetChance(luck); err != nil {
		return nil, err
	}
	if s.Market, err = trade.New(s.World); err != nil {
		return nil, err
	}
	if s.Tech, err = tech.New(s.World, s.Calendar); err != nil {
		return nil, err
	}
	if s.Espionage, err = espionage.New(s.World); err != nil {
		return nil, err
	}
	if s.Standing, err = orders.New(s.World); err != nil {
		return nil, err
	}
	s.connect()
	s.Tech.Meet(s.World, s.Economy, s.Treaties)
	if err := s.Economy.Start(s.World, s.Ledger, int64(s.Calendar.YearLength())); err != nil {
		return nil, err
	}
	return s, s.foundMinors()
}

// Restore returns the match that [Match.Snapshot] saved. The content must be the same. The snapshot does not say when the
// match ends, so call [Match.EndAt] if it does. It returns an
// error that wraps one of world.ErrSnapshot, world.ErrSnapshotVersion, kernel.ErrEncoding and
// vision.ErrMemory if the data is damaged or does not fit.
func Restore(data []byte, set *content.Set) (*Match, error) { return restore(data, set, decode) }

func restore(data []byte, set *content.Set, decode decoder) (*Match, error) {
	m, systems, err := assemble(set, decode)
	if err != nil {
		return nil, fmt.Errorf("restore match: %w", err)
	}
	s := blank(set)
	s.vision = m.vision
	if m.loop, err = world.DecodeSnapshot(data, s, systems...); err != nil {
		return nil, fmt.Errorf("restore match: %w", err)
	}
	if err := s.Tech.ValidateYears(m.Tick()); err != nil { // The state itself does not know its tick.
		return nil, fmt.Errorf("restore match: %w: %w", kernel.ErrEncoding, err)
	}
	if err := m.vision.Attach(m.State().World, m.State().books()); err != nil {
		return nil, fmt.Errorf("restore match: %w", err)
	}
	if !s.Military.HasChance() { // The snapshot is from before there was combat.
		hash, err := m.Hash()
		if err != nil {
			return nil, fmt.Errorf("restore match: %w", err)
		}
		s.Military.SetChanceFrom(hash)
	}
	return m, nil
}

// EndAt sets the last tick of the match, or 0 for none. It must be the same whenever the match is restored, and before the
// next step, because the match would go on differently. If the match is past that tick already, it ends with the next one.
func (m *Match) EndAt(tick kernel.Tick) error {
	if tick < 0 {
		return fmt.Errorf("%w: %d", ErrEndTick, tick)
	}
	m.State().endTick = tick
	return nil
}

// Step runs the next tick. An error means that the match cannot go on.
func (m *Match) Step() error { return m.loop.Step() }

// Tick returns the last tick that ran.
func (m *Match) Tick() kernel.Tick { return m.loop.Tick() }

// State returns the state that the rules work on. It is secret, and only for the server's own use.
func (m *Match) State() *State { return m.loop.World() }

// Audit returns what does not add up in the goods, the money and the debts of the match, or nothing. It is secret and changes
// nothing.
func (m *Match) Audit() []economy.Discrepancy { return m.State().Economy.Audit(m.State().Ledger) }

// Sales returns the trades of the last economy tick between nations that have a seat. It is secret and changes nothing.
func (m *Match) Sales() (list []trade.SeatSale) {
	s := m.State()
	for _, x := range s.Market.Sales() {
		if buyer, seller := s.seatOf(x.Buyer), s.seatOf(x.Seller); buyer != 0 && seller != 0 {
			list = append(list, trade.SeatSale{Buyer: buyer, Seller: seller, Paid: x.Paid, Worth: x.Worth})
		}
	}
	return list
}

// Hash returns the hash of the whole match after the last tick.
func (m *Match) Hash() (kernel.Hash, error) { return kernel.HashState(m.loop) }

// Snapshot returns the whole match after the last tick, for [Restore]. It is secret.
func (m *Match) Snapshot() ([]byte, error) { return world.EncodeSnapshot(m.loop) }

// Capture copies the whole match like [Match.Snapshot], but leaves the slow part to pack, which may run in
// another goroutine while the match goes on.
func (m *Match) Capture() (pack func() ([]byte, error), err error) {
	return world.CaptureSnapshot(m.loop)
}

// Fall returns how the nation of a seat lost the game, and whether it did.
func (m *Match) Fall(seat kernel.Seat) (victory.Fall, bool) {
	s := m.State()
	if seat < 1 || seat > kernel.MaxSeats || s.seats[seat-1] == 0 {
		return victory.Fall{}, false
	}
	return s.Roll.Fall(s.seats[seat-1])
}

// Over returns how the match ended, and whether it did. No command changes it any more then, and there is no use in more
// steps.
func (m *Match) Over() (victory.End, bool) {
	s := m.State()
	winner, over := s.Roll.Over()
	if !over {
		return victory.End{}, false
	}
	left := len(s.delegates())
	end := victory.End{Tick: s.Roll.End(), TimeUp: left > 1 || left == 1 && winner == 0}
	if winner != 0 {
		nation, _ := s.World.Nation(winner)
		end.Winner, end.Nation = s.seatOf(winner), nation.Key
	}
	return end, true
}

// View returns everything that the player in a seat may know, and whether the seat has a nation in the game.
func (m *Match) View(seat kernel.Seat) (*pb.ViewSnapshot, bool) {
	nation, ok := m.State().Nation(seat)
	if !ok {
		return nil, false
	}
	return m.vision.Vision().Snapshot(nation)
}

// Journal returns what the player in a seat may read about the last days, and whether the seat has a nation. It is a copy.
func (m *Match) Journal(seat kernel.Seat) ([]vision.Entry, bool) {
	nation, ok := m.State().Nation(seat)
	if !ok {
		return nil, false
	}
	return m.vision.Vision().Journal(nation), true
}

// Feed returns the start of a feed with the view of the player in a seat, and whether the seat has a
// nation. Use it only between steps, see [vision.Feed].
func (m *Match) Feed(seat kernel.Seat) (*vision.Feed, bool) {
	nation, ok := m.State().Nation(seat)
	if !ok {
		return nil, false
	}
	return m.vision.Vision().Feed(nation)
}
