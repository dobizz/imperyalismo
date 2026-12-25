package vision

import (
	"math/rand/v2"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// What is kept of the holders is always what a search would find, whatever moves and changes hands. lands changes with
// every other answer.
func TestHoldersAreKept(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // Any numbers will do.
	w := worldtest.New()
	var units []world.UnitID
	for owner := range world.NationID(4) {
		for range 3 {
			units = append(units, addUnit(t, w, owner+1, at(random.IntN(30), random.IntN(30))))
		}
	}
	var provinces []world.Province
	for p := range w.Provinces() {
		if !p.Sea {
			provinces = append(provinces, p)
		}
	}
	v := start(w, ranges(2))
	changes := 0
	for tick := kernel.Tick(1); tick < 400; tick++ {
		u := units[random.IntN(len(units))]
		if err := w.MoveUnit(u, at(random.IntN(30), random.IntN(30))); err != nil {
			t.Fatal(err)
		}
		if p := provinces[random.IntN(len(provinces))]; tick%3 == 0 {
			occupy(t, w, p.ID, 0)
			if err := w.SetOwner(p.ID, world.NationID(1+random.IntN(4))); err != nil { //nolint:gosec // 1 to 4.
				t.Fatal(err)
			}
		} else if now, _ := w.Province(p.ID); tick%3 == 1 && now.Owner != 0 {
			occupy(t, w, p.ID, now.Owner%4+1)
		}
		v.Update(tick)
		for n := world.NationID(1); n <= 4; n++ {
			s := v.nations[n]
			if random.IntN(3) == 0 { // It may be asked late.
				continue
			}
			lands, before := s.lands, append([]holder(nil), s.holders...)
			v.refresh(s)
			different := false
			for _, p := range provinces {
				owner, known := v.KnownOwner(n, p.ID)
				wantOwner, wantKnown := v.findOwner(s, p.ID)
				occupier := v.known(s, v.townHexes[p.ID]).occupier
				if owner != wantOwner || known != wantKnown || v.KnownOccupier(n, p.ID) != occupier {
					t.Fatalf("tick %d: nation %d knows %d, %t, want %d, %t", tick, n, owner, known, wantOwner, wantKnown)
				}
			}
			for p := range before {
				before[p].stale = false
				different = different || before[p] != s.holders[p]
			}
			if different != (s.lands != lands) {
				t.Fatalf("tick %d: different %t, lands from %d to %d", tick, different, lands, s.lands)
			}
			if different {
				changes++
			}
		}
	}
	if changes < 50 {
		t.Errorf("only %d changes", changes)
	}
	if v.KnownOccupier(99, 1) != 0 || v.KnownOccupier(1, 9999) != 0 {
		t.Error("nobody knows an occupier")
	}
}
