package kernel

import (
	"errors"
	"slices"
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

func TestDecodeStateRestoresTheLoop(t *testing.T) {
	t.Parallel()
	saved := draws{}
	loop := mustLoop(t, saved, drawer(SlotTech, Base, 1), drawer(SlotEvents, Economy, 2))
	step(t, loop, 450)
	data, err := EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	again := draws{}
	restored, err := DecodeState(data, again, drawer(SlotTech, Base, 1), drawer(SlotEvents, Economy, 2))
	if err != nil {
		t.Fatal(err)
	}
	if restored.Tick() != 450 || mustHash(t, restored) != mustHash(t, loop) {
		t.Errorf("restored at tick %d with another hash", restored.Tick())
	}
	clear(saved)
	step(t, loop, 200)
	step(t, restored, 200)
	for name, want := range saved {
		if !slices.Equal(again[name], want) || len(want) == 0 {
			t.Errorf("%s drew %v, want %v", name, again[name], want)
		}
	}
}

// State is empty: these tests look at what the systems draw, not at the world.
func (draws) State(*Coder) {}

func TestDecodeStateRefuses(t *testing.T) {
	t.Parallel()
	idle := func(slot Slot) System[*counter] {
		return System[*counter]{Slot: slot, Cadence: Base, Run: func(*counter, Tick, *Stream) error { return nil }}
	}
	encoded := func(change func(*Loop[*counter])) []byte {
		loop := mustLoop(t, &counter{}, idle(SlotTech))
		change(loop)
		data, err := EncodeState(loop)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	good := encoded(func(*Loop[*counter]) {})
	for _, tt := range []struct {
		name    string
		data    []byte
		systems []System[*counter]
		want    error
	}{
		{"valid", good, []System[*counter]{idle(SlotTech)}, nil},
		{"left over", append(slices.Clone(good), 0), []System[*counter]{idle(SlotTech)}, ErrEncoding},
		{"other system", good, []System[*counter]{idle(SlotEvents)}, ErrEncoding},
		{"missing system", good, nil, ErrEncoding},
		{"invalid system", good, []System[*counter]{{Slot: -1}}, ErrUnknownSlot},
		{"negative tick", encoded(func(l *Loop[*counter]) { l.tick = -1 }), []System[*counter]{idle(SlotTech)}, ErrEncoding},
		{"no stream", encoded(func(l *Loop[*counter]) { l.systems[0].random = &Stream{} }), []System[*counter]{idle(SlotTech)}, ErrEncoding},
	} {
		if _, err := DecodeState(tt.data, &counter{}, tt.systems...); !errors.Is(err, tt.want) {
			t.Errorf("%s: error = %v, want %v", tt.name, err, tt.want)
		}
	}
}

func TestEncodeAndDecodeAPart(t *testing.T) {
	t.Parallel()
	data, err := Encode(&counter{n: 7})
	if err != nil {
		t.Fatal(err)
	}
	var again counter
	if err := Decode(data, &again); err != nil || again.n != 7 {
		t.Errorf("it is %+v, %v", again, err)
	}
	if err := Decode(append(data, 0), &again); !errors.Is(err, ErrEncoding) {
		t.Errorf("with a byte too many: %v", err)
	}
}
