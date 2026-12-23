package economy

import (
	"errors"
	"math/rand/v2"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// save returns the economy as bytes.
func (g *game) save() []byte {
	g.Helper()
	loop, err := kernel.NewLoop([]byte(someSeed), g.e)
	if err != nil {
		g.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		g.Fatal(err)
	}
	return data
}

// load returns the economy in the data.
func load(w *world.World, data []byte) (*Economy, error) {
	e, err := New(w)
	if err != nil {
		return nil, err
	}
	if _, err := kernel.DecodeState(data, e); err != nil {
		return nil, err
	}
	return e, e.Validate(w)
}

func TestSavedEconomyCarriesOn(t *testing.T) {
	g := newBusyGame(t)
	data := g.save()
	e, err := load(g.w, data)
	if err != nil {
		t.Fatal(err)
	}
	if string((&game{T: t, w: g.w, l: g.l, e: e}).save()) != string(data) {
		t.Error("the loaded economy differs")
	}
}

// Damage must give an error or an economy that can run, and never a panic.
func TestDamagedDataDoesNotPanic(t *testing.T) {
	g := newBusyGame(t)
	data := g.save()
	random := rand.New(rand.NewPCG(4, 7)) //nolint:gosec // A fixed seed repeats the test.
	refused := 0
	for range 300 {
		damaged := append([]byte(nil), data...)
		for range 1 + random.IntN(3) {
			damaged[random.IntN(len(damaged))] = small[uint8](random.IntN(256))
		}
		if random.IntN(4) == 0 {
			damaged = damaged[:random.IntN(len(damaged))]
		}
		e, err := load(g.w, damaged)
		if err != nil {
			if !errors.Is(err, kernel.ErrEncoding) && !errors.Is(err, ErrState) {
				t.Fatalf("damage gave %v", err)
			}
			refused++
			continue
		}
		ledger := NewLedger(realContent())
		if err := e.Run(g.w, ledger); err != nil && !errors.Is(err, kernel.ErrOverflow) {
			t.Fatalf("a changed economy: %v", err)
		}
	}
	if refused < 100 {
		t.Errorf("only %d of 300 damaged economies were refused", refused)
	}
}

// newBusyGame returns a match in which every part of the economy is in use.
func newBusyGame(t *testing.T) *game {
	t.Helper()
	g := newGame(t, someSeed)
	if err := g.e.Run(g.w, g.l); err != nil {
		t.Fatal(err)
	}
	return g
}
