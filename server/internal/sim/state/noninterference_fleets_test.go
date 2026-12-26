package state

import (
	"encoding/binary"
	"regexp"
	"slices"
	"testing/fstest"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file gives the pairs of noninterference_test.go fleets that blockade the ports of others and take their cargo, out
// of sight of the player.

const (
	fleetsChange = "fleets that blockade others"
	portsChange  = "ports of others that are closed"
	raidsChange  = "raids on the cargo of others"
	// cargoTicks is how long cargo takes for a hex in a pair.
	cargoTicks = 3
)

// quickFleets makes a blockade and a voyage short enough to happen within a short run.
func quickFleets(files fstest.MapFS) {
	number := func(name, key, value string) {
		file := files["balance/"+name]
		file.Data = regexp.MustCompile(`(key: `+key+` .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}"+value))
	}
	number("military.yaml", "blockade_ticks", "50")
	number("economy.yaml", "cargo_speed_land", "100000")
	number("economy.yaml", "cargo_speed_sea", "100000")
}

// harbourAt returns the sea hex next to the land of a province that is nearest to its town, which is where the military has
// its harbour.
func harbourAt(w *world.World, id world.ProvinceID) (best world.Hex, ok bool) {
	p, _ := w.Province(id)
	town, _ := w.Town(p.Town)
	for row := range world.Height {
		for col := range world.Width {
			h, _ := world.HexAt(col, row) // Always on the map.
			if !w.Tile(h).Terrain.IsSea() || ok && town.Hex.Distance(h) >= town.Hex.Distance(best) {
				continue
			}
			for _, next := range h.Neighbours() {
				if at := w.Tile(next); at.Province == id && !at.Terrain.IsSea() {
					best, ok = h, true
				}
			}
		}
	}
	return best, ok
}

// secretFleets gives the besieger of a pair, which is at war in both matches, fleets at the harbours of its victim, and
// one in the way of cargo that the victim buys from a third nation.
func (p *pair) secretFleets() {
	raider, victim := p.other.siege[0], p.other.siege[1]
	if victim == 0 {
		return
	}
	w := p.other.State().World
	fleet := func(at world.Hex) {
		for range 3 {
			p.late = append(p.late, unitPlan{raider, "galleons", at})
		}
	}
	for x := range w.Provinces() {
		if x.Owner != victim {
			continue
		}
		if at, ok := harbourAt(w, x.ID); ok && p.isFar[at] {
			fleet(at)
		}
	}
	for _, i := range p.fleetRNG.Perm(len(p.rivals)) {
		seller := p.rivals[i]
		at, ok := p.atSea(seller, victim)
		if !ok || seller == raider || seller == victim || seller == p.foe || seller == p.target ||
			slices.Contains(p.traders[:], seller) || slices.Contains(p.partners, seller) {
			continue
		}
		fleet(at)
		give(p.t, p.other.Match, seller, "coal", 10_000)
		give(p.t, p.other.Match, victim, economy.Money, 1_000_000)
		tick := kernel.Tick(p.fleetRNG.IntN(200))
		p.commandAt(tick, fleetsChange, p.seats[seller], p.pack(postCommand(sells, "coal", 1+p.fleetRNG.Int64N(9), 100, p.keys[victim])))
		p.commandAt(tick, fleetsChange, p.seats[victim], p.pack(postCommand(buys, "coal", 1+p.fleetRNG.Int64N(9), 1000, p.keys[seller])))
		return
	}
}

// atSea returns a hex of the sea on the way of cargo between the capitals of two nations, which the cargo reaches within a
// short run and which is far away from the player.
func (p *pair) atSea(from, to world.NationID) (world.Hex, bool) {
	w := p.other.State().World
	var costs world.Costs
	for i := range costs {
		costs[i] = cargoTicks
	}
	a, _ := w.Nation(from)
	b, _ := w.Nation(to)
	// As the market searches it: a way and the one back are the same.
	start, end := p.town(from), p.town(to)
	if a.Capital > b.Capital {
		start, end = end, start
	}
	path, err := new(world.Pathfinder).Find(start, end, func(h world.Hex) (world.Terrain, bool) { return w.Tile(h).Terrain, true }, &costs)
	if err != nil {
		p.t.Fatal(err)
	}
	if a.Capital > b.Capital {
		slices.Reverse(path.Hexes)
	}
	for _, h := range path.Hexes[:min(len(path.Hexes), 15/cargoTicks)] {
		if w.Tile(h).Terrain.IsSea() && p.isFar[h] {
			return h, true
		}
	}
	return world.Hex{}, false
}

// countFleets notes whether the fleets of the second match did something that those of the first did not.
func (p *pair) countFleets() {
	delete(p.used, fleetsChange) // Offers alone do not count.
	for b := range (blockadeBook{p.other.State()}).Blockades() {
		if b.Blockader == p.other.siege[0] {
			p.used[fleetsChange] = true
			if b.Port {
				p.used[portsChange] = true
			}
		}
	}
	if p.raids(p.other) > p.raids(p.plain) {
		p.used[raidsChange] = true
	}
}

// raids returns how many raids others were told of.
func (p *pair) raids(s *side) (count int) {
	for _, rival := range p.rivals {
		count += len(s.State().Market.Report(s.State().tradeMatch(), rival).Raids)
	}
	return count
}

func init() {
	leaks["the blockades of others"] = func(p *pair, s *side, batch []delivery) []delivery {
		return p.changeView(batch, func(view *pb.ViewSnapshot) {
			view.Blockades = &pb.Blockades{}
			for b := range (blockadeBook{s.State()}).Blockades() {
				view.Blockades.Blockades = append(view.Blockades.Blockades, &pb.Blockade{Blockader: p.keys[b.Blockader]})
			}
		})
	}
	leaks["a message when others are raided"] = func(p *pair, s *side, batch []delivery) []delivery {
		if len(batch) == 0 {
			return batch
		}
		return append(batch, delivery{"raids", s.Tick(), binary.AppendUvarint(nil, uint64(p.raids(s)))}) //nolint:gosec // Not negative.
	}
}
