package economy

import (
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// Every nation starts with the links that its provinces need, and they carry all that it makes.
func TestStartIsConnected(t *testing.T) {
	for _, seed := range []string{someSeed, "another seed of a match", "and a third one for luck"} {
		g := newGame(t, seed)
		links := g.e.links(g.w)
		for n := range g.w.Nations() {
			var provinces, roads, ports, need, farmed, upkeep, seats, taxes int64
			count := map[Connection]int{}
			for p := range g.w.Provinces() {
				if p.Owner != n.ID {
					continue
				}
				provinces++
				count[links[p.ID-1]]++
				if c := links[p.ID-1]; c == NoLink || c == Blockaded {
					t.Errorf("%s, %s: %s has no connection", seed, n.Key, p.Key)
				}
				for _, b := range g.e.Buildings(p.ID) {
					switch b.Key {
					case "road":
						roads++
					case "port":
						ports++
					}
				}
				state := g.e.province(p.ID)
				need += int64(state.population())
				tax, err := g.e.rules.tax(state)
				if err != nil {
					t.Fatal(err)
				}
				taxes += int64(tax)
				for _, b := range state.buildings {
					rule := &g.e.rules.buildings[b.kind]
					if rule.governor {
						seats += int64(rule.upkeep)
					} else {
						upkeep += int64(rule.upkeep)
					}
					if len(rule.options) > 0 && rule.options[b.option].food {
						farmed += int64(rule.options[b.option].outputs[0].amount)
					}
				}
			}
			g.produce()
			for p := range g.w.Provinces() {
				if p.Owner != n.ID {
					continue
				}
				for i, r := range g.e.province(p.ID).runs {
					if r.limit == LackOfTransport {
						t.Errorf("%s, %s: building %d of %s lacks transport", seed, n.Key, i, p.Key)
					}
				}
			}
			carried := g.e.nation(n.ID).transport
			// The start promises 125% of what is eaten, as far as land and labour allow.
			if farmed < need*110/100 {
				t.Errorf("%s, %s: farms for %d, %d eaten", seed, n.Key, farmed, need)
			}
			if upkeep*2 > taxes || upkeep+seats >= taxes {
				t.Errorf("%s, %s: upkeep %d and seats %d take too much of the taxes %d", seed, n.Key, upkeep, seats, taxes)
			}
			if seed == someSeed {
				t.Logf("%-22s provinces %2d roads %2d ports %2d | capital %d land %2d sea %2d both %d | land %3d/%3d sea %3d/%4d | upkeep %5d taxes %5d",
					n.Key, provinces, roads, ports, count[ByCapital], count[ByLand], count[BySea], count[ByLandAndSea],
					carried.LandUsed/kernel.One, carried.Land/kernel.One, carried.SeaUsed/kernel.One, carried.Sea/kernel.One, upkeep, taxes)
			}
		}
	}
}
