package vision

import (
	"errors"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrNoSecret reports a new match whose [System] was attached before the loop was created.
var ErrNoSecret = errors.New("vision needs a loop before it is attached")

// ErrNotAttached reports a [System] that was used before [System.Attach].
var ErrNotAttached = errors.New("vision is not attached to a world")

// System runs vision in the tick loop. What the nations remember is its memory, so the loop hashes
// and saves it together with the world.
//
// A snapshot is read before its world is complete, so using it takes two steps. Give Kernel to
// [kernel.NewLoop] or [world.DecodeSnapshot], and then call Attach with the world of the loop.
type System struct {
	params Params
	secret *Secret // Of a new match. Nil until Start.
	vision *Vision
	saved  []byte // Memory from a snapshot, until Attach. Nil in a new match.
}

// NewSystem returns a system that is not attached yet.
func NewSystem(params Params) *System { return &System{params: params} }

// Kernel returns the system for the loop.
func (s *System) Kernel() kernel.System[*world.World] {
	return kernel.System[*world.World]{Slot: kernel.SlotVision, Cadence: kernel.Base, Run: s.run, Memory: s}
}

// Attach works out what the nations see in a new match, or restores what a snapshot says. The books may be
// empty, see [Vision.Follow]. It returns [ErrNoSecret] if the loop of a new match does not exist yet, and
// an error that wraps [ErrMemory] if the memory in the snapshot does not fit the world.
func (s *System) Attach(w *world.World, books Books) error {
	if books.Espionage != nil {
		s.params.Watched = books.Espionage.Watches()
	}
	if books.Armies != nil {
		s.params.Allies = books.Armies.Allies
	}
	if s.saved == nil {
		if s.secret == nil {
			return ErrNoSecret
		}
		s.vision = New(w, s.params, *s.secret)
		s.follow(books)
		return nil
	}
	v, err := Restore(w, s.params, s.saved)
	if err != nil {
		return err
	}
	s.vision, s.saved = v, nil
	s.follow(books)
	return nil
}

func (s *System) follow(books Books) {
	if books.Economy != nil {
		s.vision.Follow(books)
	}
}

// Vision returns what the nations see. It is nil before Attach.
func (s *System) Vision() *Vision { return s.vision }

// Start implements [kernel.Starter]. It draws the secret behind the IDs that players see, so that there
// are IDs from tick 0 on.
func (s *System) Start(random *kernel.Stream) error {
	secret, err := drawSecret(random)
	if err != nil {
		return err
	}
	s.secret = &secret
	return nil
}

// State implements [kernel.Stateful]. When reading it only keeps the data, which Attach checks.
func (s *System) State(c *kernel.Coder) {
	if c.Reading() {
		c.Bytes(&s.saved)
		return
	}
	if s.vision == nil {
		c.Fail("%v", ErrNotAttached)
		return
	}
	memory := s.vision.AppendMemory(nil)
	c.Bytes(&memory)
}

// Load makes the system carry on from memory that [Vision.AppendMemory] or [Vision.AppendMemoryOf] wrote, once it is
// attached. It is for a copy of a match without a loop.
func (s *System) Load(memory []byte) { s.saved = memory }

func (s *System) run(_ *world.World, tick kernel.Tick, _ *kernel.Stream) error {
	if s.vision == nil {
		return ErrNotAttached
	}
	s.vision.Update(tick)
	return nil
}
