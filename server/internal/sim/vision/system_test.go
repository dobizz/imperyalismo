package vision

import (
	"errors"
	"slices"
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
	if err := s.Attach(w, Books{}); err != nil {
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
	if err := again.Attach(restored.World(), Books{}); err != nil {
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

// A copy with the memory of one nation knows for it all that the match does, and nothing that others remember.
func TestMemoryOfOneNation(t *testing.T) {
	t.Parallel()
	loop, s := newMatch(t)
	steps(t, loop, 60)
	whole := s.Vision().AppendMemory(nil)
	remembered := 0
	for n := range loop.World().Nations() {
		memory := s.Vision().AppendMemoryOf(nil, n.ID)
		if len(memory) >= len(whole) {
			t.Errorf("the memory of nation %d has %d of %d bytes", n.ID, len(memory), len(whole))
		}
		part := NewSystem(ranges(3))
		part.Load(memory)
		if err := part.Attach(loop.World(), Books{}); err != nil {
			t.Fatal(err)
		}
		if !proto.Equal(snapshot(t, part.Vision(), n.ID), snapshot(t, s.Vision(), n.ID)) {
			t.Errorf("nation %d sees something else in its copy", n.ID)
		}
		for other := range loop.World().Nations() {
			if other.ID != n.ID {
				remembered += len(snapshot(t, part.Vision(), other.ID).GetLastSeenUnits())
			}
		}
	}
	if remembered != 0 {
		t.Errorf("others remember %d units", remembered)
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

func TestSystemNeedsALoopFirst(t *testing.T) {
	t.Parallel()
	s := NewSystem(ranges(3))
	if err := s.Attach(worldtest.New(), Books{}); !errors.Is(err, ErrNoSecret) || s.Vision() != nil {
		t.Errorf("Attach before the loop = %v, want ErrNoSecret", err)
	}
	if err := s.Start(new(kernel.Stream)); !errors.Is(err, kernel.ErrStreamState) || s.secret != nil {
		t.Errorf("Start without random numbers = %v, want ErrStreamState", err)
	}
}

// The IDs depend on the seed of the match and on nothing else.
func TestSeedDecidesIDs(t *testing.T) {
	t.Parallel()
	ids := func(seed string) (ids []uint64) {
		w := worldtest.New()
		addUnit(t, w, 1, far)
		s := NewSystem(ranges(3))
		loop, err := kernel.NewLoop([]byte(seed), w, s.Kernel())
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Attach(loop.World(), Books{}); err != nil {
			t.Fatal(err)
		}
		for _, u := range snapshot(t, s.Vision(), 1).GetUnits() {
			ids = append(ids, u.GetId())
		}
		return ids
	}
	a, again, b := ids("0123456789abcdef"), ids("0123456789abcdef"), ids("0123456789abcdeg")
	if len(a) != 1 || !slices.Equal(a, again) || slices.Equal(a, b) {
		t.Errorf("IDs %v and %v with one seed, %v with another", a, again, b)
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
		if err := s.Attach(worldtest.New(), Books{}); !errors.Is(err, ErrMemory) {
			t.Errorf("Attach with memory %v = %v, want ErrMemory", saved, err)
		}
	}
}
