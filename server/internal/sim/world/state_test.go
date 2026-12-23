package world_test

import (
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
