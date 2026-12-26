package trade

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The buyer and the raider read of a raid, the raider not whose it was and the buyer who it was only if it knows. The
// seller keeps the money and reads nothing.
func TestWhoReadsOfARaid(t *testing.T) {
	g := newGame(t)
	for _, good := range []economy.Asset{"grain", "wool"} {
		g.try(1, 1, Sell, good, 4, 1)
		g.try(1, 2, Buy, good, 4, 1000)
	}
	g.run(minute)
	paid := g.has(1, economy.Money)
	revision := g.x.Revision()
	for id, seen := range map[uint32]bool{1: true, 2: false} {
		if err := g.x.Capture(g.Ledger, minute+kernel.Tick(5*id), id, 3, seen); err != nil {
			t.Fatal(err)
		}
	}
	if g.x.Revision() == revision {
		t.Error("nothing says that the market has changed")
	}
	if g.has(1, economy.Money) != paid || len(g.x.Report(g.Match, 1).Raids) != 0 {
		t.Error("the seller has a part in the raid")
	}
	byGood := func(nation world.NationID) []Raid {
		list := g.x.Report(g.Match, nation).Raids
		for i := range list {
			if list[i].Number != uint32(i+1) { //nolint:gosec // Two.
				t.Errorf("raid %d has number %d", i, list[i].Number)
			}
			list[i].Number = 0
		}
		slices.SortFunc(list, func(a, b Raid) int { return int(a.Tick - b.Tick) })
		return list
	}
	if got, want := byGood(2), []Raid{
		{Tick: minute + 5, Good: "grain", Quantity: 4000, Lost: true, Raider: 3}, {Tick: minute + 10, Good: "wool", Quantity: 4000, Lost: true},
	}; !slices.Equal(got, want) {
		t.Errorf("the buyer reads %+v, want %+v", got, want)
	}
	if got, want := byGood(3), []Raid{{Tick: minute + 5, Good: "grain", Quantity: 4000}, {Tick: minute + 10, Good: "wool", Quantity: 4000}}; !slices.Equal(got, want) {
		t.Errorf("the raider reads %+v, want %+v", got, want)
	}
	if len(g.x.Report(g.Match, 2).Arrivals) != 0 {
		t.Error("captured cargo still arrives")
	}
}

// Whatever is captured, nothing is made or lost, and only the latest raids stay.
func TestRaidsCreateAndLoseNothing(t *testing.T) {
	g := newGame(t)
	random := rand.New(rand.NewPCG(5, 9)) //nolint:gosec // Only a test.
	total := func(asset economy.Asset) (sum kernel.Quantity) {
		for _, a := range g.Ledger.Accounts() {
			sum += g.Ledger.Balance(a, asset)
		}
		return sum
	}
	assets := []economy.Asset{economy.Money, "grain", "wool", "coal"}
	before := map[economy.Asset]kernel.Quantity{}
	for _, a := range assets {
		before[a] = total(a)
	}
	captured := 0
	for tick := minute; tick <= 90*minute; tick += minute {
		for range 4 {
			seller := g.x.nations[random.IntN(len(g.x.nations))]
			buyer := g.x.nations[random.IntN(len(g.x.nations))]
			good := assets[1+random.IntN(3)]
			if seller != buyer {
				g.try(tick-1, seller, Sell, good, 1+random.Int64N(5), 1)
				g.try(tick-1, buyer, Buy, good, 1+random.Int64N(5), 50)
			}
		}
		g.run(tick)
		for _, c := range g.x.Cargoes(g.World, tick) {
			captor := g.x.nations[random.IntN(len(g.x.nations))]
			if random.IntN(3) > 0 || captor == c.Buyer {
				continue
			}
			had := g.has(captor, c.Good)
			if err := g.x.Capture(g.Ledger, tick, c.ID, captor, random.IntN(2) == 0); err != nil {
				t.Fatal(err)
			}
			if g.has(captor, c.Good) != had+c.Quantity {
				t.Fatal("the raider does not have all of the cargo")
			}
			captured++
		}
		if err := g.x.Validate(g.World, g.Ledger); err != nil {
			t.Fatal(err)
		}
		for _, a := range assets {
			if total(a) != before[a] {
				t.Fatalf("there are %d of %s, were %d", total(a), a, before[a])
			}
		}
	}
	if captured < 50 {
		t.Fatalf("only %d raids", captured)
	}
	for i := range g.x.raids {
		if n := len(g.x.raids[i]); n > g.x.rules.raids {
			t.Errorf("nation %d reads of %d raids", g.x.nations[i], n)
		}
	}
	// They are saved.
	loaded := &Market{raids: make([][]Raid, len(g.x.raids))}
	data := encodeRaids(t, g.x)
	if _, err := kernel.DecodeState(data, raidState{loaded}); err != nil {
		t.Fatal(err)
	}
	if !slices.EqualFunc(loaded.raids, g.x.raids, slices.Equal[[]Raid]) {
		t.Error("the raids changed in the snapshot")
	}
}

type raidState struct{ x *Market }

func (s raidState) State(c *kernel.Coder) { s.x.StateRaids(c) }

func encodeRaids(t *testing.T, x *Market) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("a seed of 16 or more bytes"), raidState{x})
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestValidateRaids(t *testing.T) {
	good := Raid{Number: 3, Tick: 5, Good: "wool", Quantity: 1000, Lost: true, Raider: 2}
	for name, spoil := range map[string]func(x *Market){
		"no number":         func(x *Market) { x.raids[0][0].Number = 0 },
		"a gap":             func(x *Market) { x.raids[0][1].Number++ },
		"nothing":           func(x *Market) { x.raids[0][0].Quantity = 0 },
		"an unknown good":   func(x *Market) { x.raids[0][0].Good = "dreams" },
		"before the match":  func(x *Market) { x.raids[0][0].Tick = -1 },
		"nobody":            func(x *Market) { x.raids[0][0].Raider = 99 },
		"itself":            func(x *Market) { x.raids[0][0].Raider = x.nations[0] },
		"a raider of goods": func(x *Market) { x.raids[0][0].Lost = false },
		"too many": func(x *Market) {
			x.raids[0] = nil
			for range x.rules.raids + 1 {
				r := good
				r.Number = uint32(len(x.raids[0]) + 1) //nolint:gosec // Few.
				x.raids[0] = append(x.raids[0], r)
			}
		},
	} {
		g := newGame(t)
		second := good
		second.Number++
		g.x.raids[0] = []Raid{good, second}
		if err := g.x.Validate(g.World, g.Ledger); err != nil {
			t.Fatal(err)
		}
		spoil(g.x)
		if g.x.Validate(g.World, g.Ledger) == nil {
			t.Errorf("%s: valid", name)
		}
	}
}
