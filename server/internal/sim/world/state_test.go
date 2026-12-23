package world_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

func newLoop(t testing.TB, w *world.World, systems ...kernel.System[*world.World]) *kernel.Loop[*world.World] {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), w, systems...)
	if err != nil {
		t.Fatal(err)
	}
	return loop
}

func hash(t testing.TB, loop *kernel.Loop[*world.World]) kernel.Hash {
	t.Helper()
	h, err := kernel.HashState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// If this fails, somebody added a field to the state. Add it to state.go, next to the others.
func TestEveryFieldIsEncoded(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	addUnit(t, w, 1, at(0, 20))
	loop := newLoop(t, w)
	encode := func() []byte {
		h := hash(t, loop)
		return h[:]
	}
	// The content is covered by its hash, which TestHashCoversTheContent checks.
	for _, path := range kerneltest.Unencoded(w, encode, "World.content") {
		t.Errorf("%s is not encoded", path)
	}
}

func TestHashCoversTheContent(t *testing.T) {
	t.Parallel()
	other := *worldtest.Content()
	other.Hash[0]++
	w, err := world.New(&other, worldtest.Nations())
	if err != nil {
		t.Fatal(err)
	}
	if hash(t, newLoop(t, w)) == hash(t, newLoop(t, worldtest.New())) {
		t.Error("worlds from different content have the same hash")
	}
}

func BenchmarkHashState(b *testing.B) {
	loop := newLoop(b, worldtest.New())
	for b.Loop() {
		hash(b, loop)
	}
}

// Version 1 had no morale. Its units start with all of it.
func TestReadsUnitsOfVersion1(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	id := addUnit(t, w, 1, at(0, 20))
	encode := func(morale kernel.Quantity) []byte {
		if err := w.SetMorale(id, morale); err != nil {
			t.Fatal(err)
		}
		data, err := kernel.EncodeState(newLoop(t, w))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	data, other := encode(world.FullMorale), encode(world.FullMorale-1)
	start := 0
	for data[start] == other[start] {
		start++
	}
	const length = 2 // Of both numbers. Only the first byte of them differs.
	if !bytes.Equal(data[start+1:], other[start+1:]) {
		t.Fatal("this test no longer knows where the morale is")
	}
	old := slices.Delete(slices.Clone(data), start, start+length)
	loop, err := kernel.DecodeOldState(1, old, world.Blank(worldtest.Content()))
	if err != nil {
		t.Fatal(err)
	}
	if u, ok := loop.World().Unit(id); !ok || u.Morale != world.FullMorale {
		t.Errorf("unit %+v, want full morale", u)
	}
}
