package economy

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"slices"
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
func load(w *world.World, l *Ledger, data []byte) (*Economy, error) {
	e, err := New(w)
	if err != nil {
		return nil, err
	}
	if _, err := kernel.DecodeState(data, e); err != nil {
		return nil, err
	}
	return e, e.Validate(w, l)
}

func TestSavedEconomyCarriesOn(t *testing.T) {
	g := newBusyGame(t)
	data := g.save()
	e, err := load(g.w, g.l, data)
	if err != nil {
		t.Fatal(err)
	}
	if string((&game{T: t, w: g.w, l: g.l, e: e}).save()) != string(data) {
		t.Error("the loaded economy differs")
	}
}

// Version 1 ended before what the buildings did, which is two empty values for each province at the start,
// and version 2 before surveys, blockades and what nations carried: five values for each province and four for
// each nation.
func TestReadsOldVersions(t *testing.T) {
	for version := 1; version <= 2; version++ {
		g := newGame(t, someSeed)
		for i := range g.e.nations {
			g.e.nations[i].transport = Transport{} // What a state without it is read as.
		}
		data := g.save()
		added := 5*len(g.e.provinces) + 4*len(g.e.nations)
		if version == 1 {
			added += 2 * len(g.e.provinces)
		}
		old := data[:len(data)-added]
		if slices.Max(data[len(old):]) != 0 {
			t.Fatalf("this test no longer knows where version %d ends", version)
		}
		e, err := New(g.w)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := kernel.DecodeOldState(version, old, e); err != nil {
			t.Fatal(err)
		}
		again := &game{T: t, w: g.w, l: g.l, e: e}
		again.check()
		if !bytes.Equal(again.save(), data) {
			t.Errorf("the economy of version %d differs", version)
		}
		if _, err := kernel.DecodeState(old, e); !errors.Is(err, kernel.ErrEncoding) {
			t.Errorf("version %d read as the newest one: %v", version, err)
		}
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
		e, err := load(g.w, g.l, damaged)
		if err != nil {
			if !errors.Is(err, kernel.ErrEncoding) && !errors.Is(err, ErrState) {
				t.Fatalf("damage gave %v", err)
			}
			refused++
			continue
		}
		ledger := NewLedger(realContent())
		if saved, err := g.l.MarshalBinary(); err != nil || ledger.UnmarshalBinary(saved) != nil {
			t.Fatal("cannot copy the ledger")
		}
		if err := e.Run(g.w, ledger, 600); err != nil && !errors.Is(err, kernel.ErrOverflow) {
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
	nation, capital := g.home("ming_china")
	g.queue(nation, capital, "logging_camp", "")
	g.queue(nation, capital, "port", "")
	g.prospect(nation, capital)
	if err := g.e.Train(g.l, nation, capital, 3, 1); err != nil {
		t.Fatal(err)
	}
	g.run()
	return g
}
