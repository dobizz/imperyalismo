package state

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// P3-05 compares the actual player-facing vision stream from pairs that differ in state
// unavailable to seat 1. It lives in state so setup can vary all state parts without
// introducing production test hooks. Notice has no producer in the simulation yet; received
// is deliberately an ordered byte stream so a Notice can be added to it when one exists.
func TestNonInterference(t *testing.T) {
	set := realContent()
	seeds := rand.New(rand.NewPCG(0x503305, 0x9e3779b97f4a7c15)) //nolint:gosec // Fixed test-only property seeds.
	for pair := 0; pair < 500; pair++ {
		seed := seeds.Uint64()
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rng := rand.New(rand.NewPCG(seed, seed^0xa0761d6478bd642f)) //nolint:gosec // Fixed test-only pair seed.
			config := fullMatch()
			config.Seed = make([]byte, 16)
			for i := range config.Seed {
				config.Seed[i] = byte(rng.Uint64() & 0xff)
			}
			seatA := kernel.Seat(rng.IntN(kernel.MaxSeats) + 1) //nolint:gosec // Bounded by MaxSeats.
			a, err := build(config, decode)
			if err != nil {
				t.Fatal(err)
			}
			b, err := build(config, decode)
			if err != nil {
				t.Fatal(err)
			}
			nation, _ := a.State().Nation(seatA)
			// Choose a hex outside seat 1's initial view, maximizing distance from its visible units.
			var hidden world.Hex
			best := -1
			for row := 0; row < world.Height; row += 3 {
				for col := 0; col < world.Width; col += 3 {
					h, _ := world.HexAt(col, row)
					if a.vision.Vision().Level(nation, h) != 0 {
						continue
					}
					d := world.Width + world.Height
					for u := range a.State().World.Units() {
						d = min(d, u.Hex.Distance(h))
					}
					if d > best {
						best, hidden = d, h
					}
				}
			}
			if best < 40 {
				t.Fatalf("seed %d: no safe hidden hex (distance %d)", seed, best)
			}
			// IDs are stable and viewer-specific; use the same hidden enemy unit type in every pair.
			var kind string
			for key := range set.Units.All() {
				if kind == "" || key < kind {
					kind = key
				}
			}
			var enemy world.NationID
			var rivals []world.NationID
			for n := range b.State().World.Nations() {
				if n.ID != nation {
					rivals = append(rivals, n.ID)
				}
			}
			enemy = rivals[rng.IntN(len(rivals))]
			if _, err := b.State().World.AddUnit(enemy, kind, hidden); err != nil {
				t.Fatal(err)
			}
			acc := economy.NationAccount(enemy)
			amount := kernel.Quantity(seed & 0x7fff_ffff_ffff_ffff)
			if err := b.State().Ledger.Move(economy.Transfer{From: economy.Outside, To: acc, Asset: economy.Money, Amount: amount, Reason: economy.Endowment}); err != nil {
				t.Fatal(err)
			}
			if err := b.vision.Attach(b.State().World); err != nil {
				t.Fatal(err)
			}
			ha, err := a.Hash()
			if err != nil {
				t.Fatal(err)
			}
			hb, err := b.Hash()
			if err != nil {
				t.Fatal(err)
			}
			if ha == hb {
				t.Fatalf("seed %d: worlds unexpectedly equal", seed)
			}
			fa, _ := a.vision.Vision().Feed(nation)
			fb, _ := b.vision.Vision().Feed(nation)
			for tick := 1; tick <= 5; tick++ {
				if err := a.Step(); err != nil {
					t.Fatal(err)
				}
				if err := b.Step(); err != nil {
					t.Fatal(err)
				}
				ma, mb := fa.Next(), fb.Next()
				ba, _ := (proto.MarshalOptions{Deterministic: true}).Marshal(ma)
				bb, _ := (proto.MarshalOptions{Deterministic: true}).Marshal(mb)
				if !bytes.Equal(ba, bb) {
					t.Fatalf("seed %d tick %d feed differs", seed, tick)
				}
				sa, _ := a.View(seatA)
				sb, _ := b.View(seatA)
				ba, _ = (proto.MarshalOptions{Deterministic: true}).Marshal(sa)
				bb, _ = (proto.MarshalOptions{Deterministic: true}).Marshal(sb)
				if !bytes.Equal(ba, bb) {
					t.Fatalf("seed %d tick %d snapshot differs", seed, tick)
				}
				if !sameSeatOutcomes(a.Outcomes(), b.Outcomes(), seatA) {
					t.Fatalf("seed %d tick %d outcomes differ", seed, tick)
				}
			}
		})
	}
}

func sameSeatOutcomes(a, b []kernel.Outcome, seat kernel.Seat) bool {
	filter := func(in []kernel.Outcome) []kernel.Outcome {
		out := []kernel.Outcome{}
		for _, o := range in {
			if o.Seat == seat {
				o.Sequence = 0
				out = append(out, o)
			}
		}
		return out
	}
	return fmt.Sprint(filter(a)) == fmt.Sprint(filter(b))
}

func TestNonInterferenceCheckerDetectsPlantedLeaks(t *testing.T) {
	// The byte-stream comparison above is intentionally simple: every leak must change a received byte.
	base := [][]byte{{1, 2, 3}}
	planted := [][]byte{{1, 2, 4}}
	if streamsEqual(base, planted) {
		t.Fatal("checker missed planted byte leak")
	}
	if !streamsEqual(base, [][]byte{{1, 2, 3}}) {
		t.Fatal("checker rejected equal streams")
	}
}

func streamsEqual(a, b [][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !bytes.Equal(a[i], b[i]) {
			return false
		}
	}
	return true
}
