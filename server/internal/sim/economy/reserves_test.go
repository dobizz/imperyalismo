package economy

import (
	"errors"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Whatever rules ordered and whatever the stock and the reserves are, paying for it never takes an asset below
// its reserve, and does not touch one that is below it already.
func TestRuledTrainingKeepsTheReserves(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // A repeatable test.
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	reserves := map[Asset]kernel.Quantity{}
	g.e.Keep(func(_ world.NationID, a Asset) kernel.Quantity { return reserves[a] })
	trained := 0
	for i := range 400 {
		g.give(nation, Money, kernel.Quantity(rng.IntN(150_000)))
		g.give(nation, "paper", kernel.Quantity(rng.IntN(3000)))
		reserves[Money] = kernel.Quantity(rng.IntN(1_000_000))
		reserves["paper"] = kernel.Quantity(rng.IntN(20_000))
		p.laborers, p.artisans, p.hunger = 5000, 5000, 0
		if err := g.e.Train(g.l, nation, capital, small[uint16](1+rng.IntN(3)), small[uint16](1+rng.IntN(3))); err != nil {
			t.Fatal(err)
		}
		g.e.Bind(capital, 3, 3)
		money, paper := g.has(nation, Money), g.has(nation, "paper")
		artisans := p.artisans
		if err := g.e.train(g.w, g.l); err != nil {
			t.Fatal(err)
		}
		if p.artisans != artisans {
			trained++
		}
		for a, before := range map[Asset]kernel.Quantity{Money: money, "paper": paper} {
			if after := g.has(nation, a); after < min(before, reserves[a]) {
				t.Fatalf("run %d: %s fell from %d to %d, reserve %d", i, a, before, after, reserves[a])
			}
		}
	}
	if trained == 0 || trained == 400 {
		t.Fatalf("trained in %d runs, so the test proves little", trained)
	}
}

func TestStaffAndCommitted(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.laborers, p.artisans, p.masters = 3000, 2000, 1000
	if err := g.e.Train(g.l, nation, capital, 2, 1); err != nil {
		t.Fatal(err)
	}
	g.e.Bind(capital, 9, -1) // As many as wait at the most, and none at the least.
	s := g.e.Staff(nation, capital, Artisans)
	if s.Have != 2000 || s.Source != 3000 || s.Waiting != 2 || s.Ruled != 2 || s.Hungry || s.Insolvent || len(s.Cost) != 2 {
		t.Errorf("artisans %+v", s)
	}
	if s := g.e.Staff(nation, capital, Masters); s.Have != 1000 || s.Source != 2000 || s.Waiting != 1 || s.Ruled != 0 {
		t.Errorf("masters %+v", s)
	}
	want := []Amount{{Money, 2*100_000 + 300_000}, {"paper", 2*2000 + 4000}}
	if got := g.e.Committed(g.w, nation); !slices.Equal(got, want) {
		t.Errorf("committed %v", got)
	}
	// What the reserves stand in the way of is missing, but only for what a rule asked for.
	g.give(nation, Money, 100_000)
	g.give(nation, "paper", 2000)
	g.e.Keep(func(world.NationID, Asset) kernel.Quantity { return 500 })
	report := func() TrainingReport {
		r := g.e.Report(g.w, g.l, nation)
		at := slices.IndexFunc(r.Provinces, func(p ProvinceReport) bool { return p.ID == capital })
		return r.Provinces[at].Artisans
	}
	if got := report(); got.Wait != WaitForGoods || !slices.Equal(got.Missing, []Amount{{Money, 500}, {"paper", 500}}) {
		t.Errorf("report %+v", got)
	}
	p.ruledArtisans = 1 // One of them is the player's, and comes first.
	if got := report(); got.Wait != NoWait {
		t.Errorf("report %+v", got)
	}
	// Another owner has ordered nothing.
	other := nation + 1
	if s := g.e.Staff(other, capital, Artisans); s.Waiting != 0 || s.Ruled != 0 {
		t.Errorf("staff of another %+v", s)
	}
	if s := g.e.Staff(nation, 0, Artisans); s.Cost != nil {
		t.Errorf("staff of no province %+v", s)
	}
	if got := g.e.Committed(g.w, 0); got != nil {
		t.Errorf("committed of nobody %v", got)
	}
}

type ruledState struct{ e *Economy }

func (s ruledState) State(c *kernel.Coder) { s.e.StateRuled(c) }

func TestRuledIsSavedAndChecked(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	if err := g.e.Train(g.l, nation, capital, 2, 2); err != nil {
		t.Fatal(err)
	}
	g.e.Bind(capital, 2, 1)
	encode := func() []byte {
		loop, err := kernel.NewLoop([]byte("sixteen byte seed"), ruledState{g.e})
		if err != nil {
			t.Fatal(err)
		}
		data, err := kernel.EncodeState(loop)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	data := encode()
	p := g.e.province(capital)
	p.ruledArtisans, p.ruledMasters = 0, 0
	if _, err := kernel.DecodeState(data, ruledState{g.e}); err != nil || p.ruledArtisans != 2 || p.ruledMasters != 1 {
		t.Fatal(err, p.ruledArtisans, p.ruledMasters)
	}
	p.ruledMasters = 3
	if _, err := kernel.DecodeState(encode(), ruledState{g.e}); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("more ruled than wait: %v", err)
	}
}
