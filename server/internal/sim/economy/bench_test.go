package economy

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// BenchmarkRun is one economy tick of a match of all nations, at the start and in the worst case: every
// land province has 8 buildings that work, for one of the nations. It should stay well under 10 ms.
func BenchmarkRun(b *testing.B) {
	for _, full := range []bool{false, true} {
		b.Run(map[bool]string{false: "start", true: "full"}[full], func(b *testing.B) {
			w := newWorld(b, someSeed)
			l := NewLedger(realContent())
			e, err := New(w)
			if err != nil {
				b.Fatal(err)
			}
			if err := e.Start(w, l, weekYear); err != nil {
				b.Fatal(err)
			}
			if full {
				fill(b, w, l, e)
			}
			b.ReportAllocs()
			for b.Loop() {
				if err := e.Run(w, l, 300); err != nil {
					b.Fatal(err)
				}
				if err := l.Check(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func fill(b *testing.B, w *world.World, l *Ledger, e *Economy) {
	for n := range w.Nations() {
		for _, a := range l.Assets() {
			if err := l.Move(Transfer{Outside, NationAccount(n.ID), a, 1_000_000_000_000, Endowment}); err != nil {
				b.Fatal(err)
			}
		}
	}
	for p := range w.Provinces() {
		if p.Sea || !w.IsPlayer(p.Owner) {
			continue
		}
		at := e.province(p.ID)
		at.laborers, at.artisans, at.masters, at.buildings = 100*kernel.One, 10*kernel.One, 10*kernel.One, nil
		// Only owned land works, so three times as many buildings make up for the rest.
		for i := range 3 * e.rules.balance.slots {
			kind := i % len(e.rules.buildings)
			for len(e.rules.buildings[kind].options) == 0 || slices.Contains([]string{"cash_crop_farm"}, e.rules.buildings[kind].key) {
				kind = (kind + 1) % len(e.rules.buildings)
			}
			at.buildings = append(at.buildings, building{kind: small[uint16](kind)})
		}
		// A road and a port in each, so that the goods of every province can be carried.
		for _, road := range []bool{true, false} {
			at.buildings = append(at.buildings, building{kind: small[uint16](e.linkBuilding(road))})
		}
	}
}
