package kernel_test

import (
	"encoding/binary"
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// march is an order to move a unit north. In this test seat n plays nation n.
type march struct{ unit world.UnitID }

func marchRules() kernel.Rules[*world.World, march] {
	return kernel.Rules[*world.World, march]{
		Decode: func(payload []byte) (march, error) {
			if len(payload) != 4 {
				return march{}, errors.New("want 4 bytes")
			}
			return march{world.UnitID(binary.BigEndian.Uint32(payload))}, nil
		},
		Owns: func(w *world.World, seat kernel.Seat, m march) bool {
			unit, ok := w.Unit(m.unit)
			return ok && unit.Owner == world.NationID(seat)
		},
		Apply: func(w *world.World, _ kernel.Tick, _ *kernel.Stream, _ kernel.Seat, m march) (kernel.Result, error) {
			unit, _ := w.Unit(m.unit)
			return kernel.Accepted, w.MoveUnit(m.unit, unit.Hex.Neighbours()[1])
		},
	}
}

func newMarch(t *testing.T) (*kernel.Queue[*world.World, march], *kernel.Loop[*world.World]) {
	t.Helper()
	w := worldtest.New()
	start, err := world.HexAt(0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []world.NationID{1, 2} {
		if _, err := w.AddUnit(owner, worldtest.UnitType, start); err != nil {
			t.Fatal(err)
		}
	}
	queue, err := kernel.NewQueue(marchRules())
	if err != nil {
		t.Fatal(err)
	}
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), w, queue.System())
	if err != nil {
		t.Fatal(err)
	}
	return queue, loop
}

func TestForeignAndMissingUnitsLookTheSame(t *testing.T) {
	const own, foreign, missing = 1, 2, 3
	order := func(unit uint32) (kernel.Outcome, bool) {
		queue, loop := newMarch(t)
		before := slices.Collect(loop.World().Units())
		payload := binary.BigEndian.AppendUint32(nil, unit)
		if _, err := queue.Submit(1, kernel.CommandID{1}, payload); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := loop.Step(); err != nil {
				t.Fatal(err)
			}
		}
		outcomes := queue.Outcomes()
		if len(outcomes) != 1 {
			t.Fatalf("outcomes = %v, want one", outcomes)
		}
		return outcomes[0], !slices.Equal(before, slices.Collect(loop.World().Units()))
	}
	if got, moved := order(own); got.Result != kernel.Accepted || !moved {
		t.Errorf("own unit: %+v, moved: %v", got, moved)
	}
	a, movedA := order(foreign)
	b, movedB := order(missing)
	if a != b || a.Result != kernel.InvalidTarget || movedA || movedB {
		t.Errorf("foreign unit: %+v, moved: %v; missing unit: %+v, moved: %v", a, movedA, b, movedB)
	}
}

// If this fails, somebody added a field to the queue. Add it to its State method.
func TestEveryFieldOfTheQueueIsEncoded(t *testing.T) {
	queue, loop := newMarch(t)
	encode := func() []byte {
		data, err := kernel.EncodeState(loop)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	if got := kerneltest.Unencoded(queue, encode, "Queue.rules", "Queue.outcomes", "Queue.reserved", "Queue.issued"); len(got) > 0 {
		t.Errorf("not encoded: %q", got)
	}
}
