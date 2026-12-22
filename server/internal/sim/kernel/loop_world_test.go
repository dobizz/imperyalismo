package kernel_test

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// The loop does not know the world package, so this checks that the two fit together: units wander
// at random, and two matches with one seed end the same.
func TestLoopDrivesTheWorld(t *testing.T) {
	wander := kernel.System[*world.World]{
		Slot: kernel.SlotMovement, Cadence: kernel.Base,
		Run: func(w *world.World, _ kernel.Tick, random *kernel.Stream) error {
			for u := range w.Units() {
				neighbours := u.Hex.Neighbours()
				i, err := random.Int64N(int64(len(neighbours)))
				if err != nil {
					return err
				}
				if err := w.MoveUnit(u.ID, neighbours[i]); err != nil {
					return err
				}
			}
			return nil
		},
	}
	play := func(seed string) []world.Unit {
		w := worldtest.New()
		start, err := world.HexAt(0, 140)
		if err != nil {
			t.Fatal(err)
		}
		for n := range w.Nations() {
			if _, err := w.AddUnit(n.ID, worldtest.UnitType, start); err != nil {
				t.Fatal(err)
			}
		}
		loop, err := kernel.NewLoop([]byte(seed), w, wander)
		if err != nil {
			t.Fatal(err)
		}
		for range 100 {
			if err := loop.Step(); err != nil {
				t.Fatal(err)
			}
		}
		return slices.Collect(w.Units())
	}

	first, again, other := play("sixteen byte seed"), play("sixteen byte seed"), play("a different seed!")
	if !slices.Equal(first, again) {
		t.Error("two matches with the same seed differ")
	}
	if slices.Equal(first, other) {
		t.Error("the seed has no effect")
	}
}
