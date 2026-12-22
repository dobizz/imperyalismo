package kernel

import (
	"errors"
	"testing"
)

// counter is a world, or the memory of a system.
type counter struct{ n int }

func (w *counter) State(c *Coder) { CodeInt(c, &w.n) }

func mustHash[W Stateful](t *testing.T, loop *Loop[W]) Hash {
	t.Helper()
	hash, err := HashState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestHashCoversEveryPartOfTheLoop(t *testing.T) {
	t.Parallel()
	idle := func(*counter, Tick, *Stream) error { return nil }
	build := func() (*Loop[*counter], *counter) {
		memory := &counter{}
		return mustLoop(t, &counter{},
			System[*counter]{Slot: SlotOrders, Cadence: Base, Run: idle, Memory: memory},
			System[*counter]{Slot: SlotTech, Cadence: Base, Run: idle}), memory
	}
	loop, _ := build()
	want := mustHash(t, loop)
	if again, _ := build(); mustHash(t, again) != want || mustHash(t, loop) != want {
		t.Error("equal states have different hashes")
	}
	if text := want.String(); len(text) != 64 {
		t.Errorf("String() = %q", text)
	}
	for name, change := range map[string]func(*Loop[*counter], *counter){
		"tick":   func(l *Loop[*counter], _ *counter) { l.tick++ },
		"stream": func(l *Loop[*counter], _ *counter) { draw(t, l.systems[1].random, 2) },
		"slot":   func(l *Loop[*counter], _ *counter) { l.systems[1].Slot = SlotEvents },
		"memory": func(_ *Loop[*counter], memory *counter) { memory.n++ },
		"world":  func(l *Loop[*counter], _ *counter) { l.World().n++ },
	} {
		loop, memory := build()
		change(loop, memory)
		if mustHash(t, loop) == want {
			t.Errorf("the hash does not cover the %s", name)
		}
	}
}

func TestNoHashHalfWayThroughATick(t *testing.T) {
	t.Parallel()
	errBroken := errors.New("broken")
	failing := mustLoop(t, &counter{}, System[*counter]{Slot: SlotTech, Cadence: Base, Run: func(*counter, Tick, *Stream) error {
		return errBroken
	}})
	if err := failing.Step(); !errors.Is(err, errBroken) {
		t.Fatal(err)
	}
	if _, err := HashState(failing); !errors.Is(err, errBroken) {
		t.Errorf("after an error: %v", err)
	}

	panicking := mustLoop(t, &counter{}, System[*counter]{Slot: SlotTech, Cadence: Base, Run: func(*counter, Tick, *Stream) error {
		panic("bug")
	}})
	func() {
		defer func() { _ = recover() }()
		_ = panicking.Step()
	}()
	if _, err := HashState(panicking); !errors.Is(err, ErrInterrupted) {
		t.Errorf("after a panic: %v", err)
	}
	if err := panicking.Step(); !errors.Is(err, ErrInterrupted) || panicking.Tick() != 0 {
		t.Errorf("step after a panic: %v at tick %d", err, panicking.Tick())
	}
}
