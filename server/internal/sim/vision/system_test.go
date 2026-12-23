package vision

import (
	"errors"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// wander moves every unit one step in a random direction in each tick.
var wander = kernel.System[*world.World]{
	Slot: kernel.SlotMovement, Cadence: kernel.Base,
	Run: func(w *world.World, _ kernel.Tick, random *kernel.Stream) error {
		for u := range w.Units() {
			next := u.Hex.Neighbours()
			i, err := random.Int64N(int64(len(next)))
			if err != nil {
				return err
			}
			if err := w.MoveUnit(u.ID, next[i]); err != nil {
				return err
			}
		}
		return nil
	},
}

func steps(t *testing.T, loop *kernel.Loop[*world.World], n int) {
	t.Helper()
	for range n {
		if err := loop.Step(); err != nil {
			t.Fatal(err)
		}
	}
}

func hash(t *testing.T, loop *kernel.Loop[*world.World]) kernel.Hash {
	t.Helper()
	h, err := kernel.HashState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// newMatch returns a match at tick 0 with a few units that wander.
func newMatch(t *testing.T) (*kernel.Loop[*world.World], *System) {
	t.Helper()
	w := worldtest.New()
	for n := range w.Nations() {
		for col := range 4 {
			addUnit(t, w, n.ID, at(col*7, 40+int(n.ID)*3))
		}
	}
	s := NewSystem(ranges(3))
	loop, err := kernel.NewLoop([]byte("0123456789abcdef"), w, wander, s.Kernel())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Attach(w); err != nil {
		t.Fatal(err)
	}
	return loop, s
}

func TestSnapshotKeepsWhatNationsRemember(t *testing.T) {
	t.Parallel()
	loop, s := newMatch(t)
	steps(t, loop, 60)
	data, err := world.EncodeSnapshot(loop)
	if err != nil {
		t.Fatal(err)
	}

	again := NewSystem(ranges(3))
	restored, err := world.DecodeSnapshot(data, world.Blank(worldtest.Content()), wander, again.Kernel())
	if err != nil {
		t.Fatal(err)
	}
	if err := again.Attach(restored.World()); err != nil {
		t.Fatal(err)
	}
	for _, more := range []int{0, 60} {
		steps(t, loop, more)
		steps(t, restored, more)
		if hash(t, loop) != hash(t, restored) {
			t.Errorf("the hashes differ %d ticks after the restart", more)
		}
		remembered := 0
		for n := range loop.World().Nations() {
			want := snapshot(t, s.Vision(), n.ID)
			remembered += len(want.GetLastSeenUnits())
			if !proto.Equal(snapshot(t, again.Vision(), n.ID), want) {
				t.Errorf("nation %d sees something else %d ticks after the restart", n.ID, more)
			}
		}
		if remembered == 0 {
			t.Error("nobody remembers a unit, so this tests little")
		}
	}
}

func TestHashCoversMemory(t *testing.T) {
	t.Parallel()
	loop, s := newMatch(t)
	before := hash(t, loop)
	s.vision.nations[1].lastSeen[indexOf(far)] = 1
	if hash(t, loop) == before {
		t.Error("the hash ignores what a nation remembers")
	}
}

func TestSystemNeedsAWorld(t *testing.T) {
	t.Parallel()
	s := NewSystem(ranges(3))
	loop, err := kernel.NewLoop([]byte("0123456789abcdef"), worldtest.New(), s.Kernel())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.HashState(loop); err == nil {
		t.Error("a match without vision has a hash")
	}
	if s.Vision() != nil {
		t.Error("there is vision before Attach")
	}
	if err := loop.Step(); !errors.Is(err, ErrNotAttached) {
		t.Errorf("Step() = %v, want ErrNotAttached", err)
	}
	for _, saved := range [][]byte{{}, {99}} { // Empty memory is damaged too, not a new match.
		s.saved = saved
		if err := s.Attach(worldtest.New()); !errors.Is(err, ErrMemory) {
			t.Errorf("Attach with memory %v = %v, want ErrMemory", saved, err)
		}
	}
}
