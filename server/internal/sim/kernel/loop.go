package kernel

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
)

// Tick counts simulation steps of 200 ms. Tick 0 is the world as it was built, before any system has
// run. The first step runs tick 1, so the state "at tick n" is the state after n steps.
type Tick int64

// Cadence is how often a system runs, in ticks.
type Cadence int64

// The cadences. A system runs on every tick that its cadence divides, starting from tick 1. The
// slower ones therefore first run at the end of their first full period, on tick 300 and tick
// 18,000, and nothing runs on tick 0: no time has passed yet that could be produced, taxed or paid
// for. A match that lasts a whole number of hours ends with a governance run.
const (
	Base       Cadence = 1
	Economy    Cadence = 300    // 1 minute.
	Governance Cadence = 18_000 // 1 hour.
)

func (c Cadence) String() string {
	switch c {
	case Base:
		return "base"
	case Economy:
		return "economy"
	case Governance:
		return "governance"
	}
	return fmt.Sprintf("Cadence(%d)", int64(c))
}

// Slot is a system's place in the order within a tick.
type Slot int

// The slots, in the order in which they run. docs/design/architecture.md defines it.
const (
	SlotCommands Slot = iota
	SlotOrders
	SlotMovement
	SlotCombat
	SlotEconomy
	SlotDiplomacy
	SlotTech
	SlotEvents
	SlotVictory
	SlotVision
	slotCount = iota
)

var slotNames = [slotCount]string{
	"commands", "orders", "movement", "combat", "economy", "diplomacy", "tech", "events", "victory", "vision",
}

func (s Slot) known() bool { return s >= 0 && s < slotCount }

func (s Slot) String() string {
	if !s.known() {
		return fmt.Sprintf("Slot(%d)", int(s))
	}
	return slotNames[s]
}

// System is one part of the game rules. W is the type of the world.
type System[W any] struct {
	Slot    Slot
	Cadence Cadence
	// Run advances the world by one run of the system. The stream belongs to this system alone. Run
	// must depend on nothing but its arguments. An error means that the state can no longer be
	// trusted, so a rule that merely says no, such as a rejected command, must not return one.
	Run func(world W, tick Tick, random *Stream) error
	// Memory is what the system itself keeps from one run to the next, or nil. It is hashed and saved
	// with the world. Game rules keep their state in the world instead.
	Memory Stateful
	// NoRandom is for a system that draws no random numbers and has no Memory. It gets no stream, and the
	// state of the loop says nothing about it. Adding such a system therefore leaves the format of the state
	// as it was, so older snapshots can still be read.
	NoRandom bool
}

// Starter is implemented by the Memory of a system that needs random numbers before the first tick.
type Starter interface {
	// Start is called once for a new match, by NewLoop, with the stream of the system. A match that is
	// read from a snapshot does not call it, because its memory is in the snapshot.
	Start(random *Stream) error
}

// name identifies the system in errors. It also names its random stream, so changing the name of a
// slot or cadence changes every match.
func (s System[W]) name() string { return s.Slot.String() + "/" + s.Cadence.String() }

var (
	// ErrUnknownSlot reports a system whose slot is not one of the Slot constants.
	ErrUnknownSlot = errors.New("unknown slot")
	// ErrUnknownCadence reports a system whose cadence is not one of the Cadence constants.
	ErrUnknownCadence = errors.New("unknown cadence")
	// ErrDuplicateSystem reports a second system with the same slot and cadence.
	ErrDuplicateSystem = errors.New("duplicate system")
	// ErrMemoryWithoutRandom reports a system with NoRandom that has a Memory, which would not be saved.
	ErrMemoryWithoutRandom = errors.New("a system without randomness has memory")
	// ErrNoRun reports a system without a Run function.
	ErrNoRun = errors.New("system has no run function")
	// ErrInterrupted reports a tick that ended in a panic, which a caller recovered from.
	ErrInterrupted = errors.New("a tick was interrupted")
)

// Loop runs the systems of one match tick by tick. Create it with NewLoop. It reads no clock: the
// caller decides when to step. It is not safe for concurrent use.
//
// The loop works with any type of world, because the world package builds on this one.
type Loop[W any] struct {
	world   W
	tick    Tick
	systems []scheduled[W]
	failed  error
}

type scheduled[W any] struct {
	System[W]
	random *Stream
}

// NewLoop returns a loop at tick 0. Systems may be given in any order. They run by slot, and within a
// slot from the fastest cadence to the slowest, so a slot can hold one system for each cadence.
//
// It returns an error that wraps one of the errors above for each system that is not valid.
func NewLoop[W any](seed []byte, world W, systems ...System[W]) (*Loop[W], error) {
	loop, err := newLoop(world, systems)
	if err != nil {
		return nil, err
	}
	for i := range loop.systems {
		s := &loop.systems[i]
		if s.NoRandom {
			continue
		}
		if s.random, err = NewStream(seed, s.name()); err != nil {
			return nil, err
		}
		if memory, ok := s.Memory.(Starter); ok {
			if err := memory.Start(s.random); err != nil {
				return nil, fmt.Errorf("start system %s: %w", s.name(), err)
			}
		}
	}
	return loop, nil
}

// newLoop returns a loop whose random streams have no position yet.
func newLoop[W any](world W, systems []System[W]) (*Loop[W], error) {
	systems = slices.Clone(systems)
	slices.SortStableFunc(systems, func(a, b System[W]) int {
		return cmp.Or(cmp.Compare(a.Slot, b.Slot), cmp.Compare(a.Cadence, b.Cadence))
	})

	loop := &Loop[W]{world: world}
	var problems []error
	report := func(s System[W], err error) { problems = append(problems, fmt.Errorf("system %s: %w", s.name(), err)) }
	for i, s := range systems {
		if !s.Slot.known() {
			report(s, ErrUnknownSlot)
		}
		if s.Cadence != Base && s.Cadence != Economy && s.Cadence != Governance {
			report(s, ErrUnknownCadence)
		}
		if i > 0 && s.Slot == systems[i-1].Slot && s.Cadence == systems[i-1].Cadence {
			report(s, ErrDuplicateSystem)
		}
		if s.Run == nil {
			report(s, ErrNoRun)
		}
		if s.NoRandom && s.Memory != nil {
			report(s, ErrMemoryWithoutRandom)
		}
		var random *Stream
		if !s.NoRandom {
			random = new(Stream)
		}
		loop.systems = append(loop.systems, scheduled[W]{s, random})
	}
	if len(problems) > 0 {
		return nil, errors.Join(problems...)
	}
	return loop, nil
}

// World returns the world that the loop drives.
func (l *Loop[W]) World() W { return l.world }

// Tick returns the last tick that ran completely.
func (l *Loop[W]) Tick() Tick { return l.tick }

// Step runs the next tick.
//
// If a system fails, the rest of the tick does not run and Step returns an error with the system and
// the tick. The world is then half way through a tick and must not be saved or shown. The loop stays
// stopped: Step keeps returning the same error, so a caller cannot carry on by mistake.
func (l *Loop[W]) Step() error {
	if l.failed != nil {
		return l.failed
	}
	l.failed = ErrInterrupted // This stays if a system panics.
	tick := l.tick + 1
	for _, s := range l.systems {
		if int64(tick)%int64(s.Cadence) != 0 {
			continue
		}
		if err := s.Run(l.world, tick, s.random); err != nil {
			l.failed = fmt.Errorf("tick %d: system %s: %w", tick, s.name(), err)
			return l.failed
		}
	}
	l.tick = tick
	l.failed = nil
	return nil
}
