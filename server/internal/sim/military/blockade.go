package military

import (
	"cmp"
	"errors"
	"iter"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// A nation blockades a harbour, and raids cargo, by command of the water: its warships on and next to a hex of the
// sea are stronger than all those there that are hostile to it. No command of a player starts or ends either. See
// "Blockade" and "Raiding" in docs/design/gameplay.md.

// blockade is the hold of one nation on the harbour of a province of another.
type blockade struct {
	province  world.ProvinceID
	blockader world.NationID
	// held is for how long it has had command of the water without a break, at most the time that a blockade needs.
	held kernel.Tick
}

func compareBlockades(a, b blockade) int {
	return cmp.Or(cmp.Compare(a.province, b.province), cmp.Compare(a.blockader, b.blockader))
}

// fleet is the warships of one nation on and next to a hex, in quarters of their strength.
type fleet struct {
	nation   world.NationID
	quarters int64
}

// waters holds the fleets around each hex that has any. It is for lookup only.
type waters map[world.Hex][]fleet

// Raiders is where the fleets are in one round, to raid cargo.
type Raiders struct {
	world  *world.World
	sight  Sight
	rules  *rules
	fleets waters
	ships  []world.Unit
}

// warships returns the ships that fight and obey, by ID.
func (m *Military) warships(w *world.World) []world.Unit {
	var list []world.Unit
	for u := range w.Units() {
		if kind, ok := m.rules.find(u.Type); ok && m.rules.units[kind].class == content.ClassNavy && m.Obeys(u.ID) {
			list = append(list, u)
		}
	}
	return list
}

func fleetsOf(ships []world.Unit) waters {
	y := waters{}
	for _, u := range ships {
		for _, h := range append(u.Hex.Neighbours(), u.Hex) {
			at := slices.IndexFunc(y[h], func(f fleet) bool { return f.nation == u.Owner })
			if at < 0 {
				at, y[h] = len(y[h]), append(y[h], fleet{nation: u.Owner})
			}
			y[h][at].quarters += int64(u.Quarters())
		}
	}
	return y
}

// commands reports whether a fleet around a hex is stronger than all hostile ones there together. Only wars count,
// which are public, and what can be seen from the ships.
func (y waters) commands(sight *Sight, h world.Hex, of fleet) bool {
	against := int64(0)
	for _, f := range y[h] {
		if sight.hostile(of.nation, f.nation) {
			against += f.quarters
		}
	}
	return of.quarters > against
}

// Blockade works out once in [RoundTicks] ticks who holds which harbour. It comes after combat, and returns the fleets
// for the raids of the round, or nil if there is nothing to raid with.
func (m *Military) Blockade(w *world.World, sight Sight, tick kernel.Tick) *Raiders {
	if tick%RoundTicks != 0 {
		return nil
	}
	old := m.blockades
	m.blockades = nil
	if sight.Hostile == nil || sight.Peaceful {
		return nil
	}
	ships := m.warships(w)
	if len(ships) == 0 {
		return nil
	}
	fleets := fleetsOf(ships)
	for p := range w.Provinces() {
		harbour := m.rules.harbours[p.ID-1]
		if !harbour.exists || p.Owner == 0 {
			continue
		}
		from := len(m.blockades)
		for _, f := range fleets[harbour.hex] {
			// Who holds the town has no use for a blockade of it.
			if f.nation == p.Occupier || !sight.hostile(f.nation, p.Owner) || !fleets.commands(&sight, harbour.hex, f) {
				continue
			}
			b := blockade{province: p.ID, blockader: f.nation}
			if at, ok := slices.BinarySearchFunc(old, b, compareBlockades); ok {
				b.held = min(old[at].held+RoundTicks, m.rules.blockade)
			}
			m.blockades = append(m.blockades, b)
		}
		slices.SortFunc(m.blockades[from:], compareBlockades)
	}
	return &Raiders{w, sight, m.rules, fleets, ships}
}

// Blockades iterates over the blockades that have held long enough, by province and then blockader.
func (m *Military) Blockades() iter.Seq[world.Blockade] {
	return func(yield func(world.Blockade) bool) {
		for _, b := range m.blockades {
			if b.held >= m.rules.blockade && !yield(world.Blockade{Province: b.province, Blockader: b.blockader}) {
				return
			}
		}
	}
}

// Blockaded reports whether any nation blockades the harbour of a province.
func (m *Military) Blockaded(id world.ProvinceID) bool {
	at, _ := slices.BinarySearchFunc(m.blockades, id, func(b blockade, id world.ProvinceID) int { return cmp.Compare(b.province, id) })
	for ; at < len(m.blockades) && m.blockades[at].province == id; at++ {
		if m.blockades[at].held >= m.rules.blockade {
			return true
		}
	}
	return false
}

// endBlockades forgets those that match, so that the next one takes the whole time again.
func (m *Military) endBlockades(match func(blockade) bool) {
	m.blockades = slices.DeleteFunc(m.blockades, match)
}

// Captor returns the nation that takes the cargo of a buyer on a hex, or 0 if nobody does. It is at war with the buyer
// and has command of the water there. Of several it is the strongest, and of equal ones that with the lowest ID.
func (r *Raiders) Captor(buyer world.NationID, h world.Hex) world.NationID {
	if !r.world.Tile(h).Terrain.IsSea() {
		return 0
	}
	var best fleet
	for _, f := range r.fleets[h] {
		if !r.sight.hostile(f.nation, buyer) || !r.fleets.commands(&r.sight, h, f) {
			continue
		}
		if f.quarters > best.quarters || f.quarters == best.quarters && f.nation < best.nation {
			best = f
		}
	}
	return best.nation
}

// Witnessed reports whether a nation sees a warship of another that is close enough to a hex to raid there.
func (r *Raiders) Witnessed(nation, raider world.NationID, h world.Hex) bool {
	if r.sight.Targets == nil {
		return false
	}
	for id, c := range r.sight.Targets(nation) {
		if c.Owner != raider {
			continue
		}
		at, ok := slices.BinarySearchFunc(r.ships, id, func(u world.Unit, id world.UnitID) int { return cmp.Compare(u.ID, id) })
		if ok && r.ships[at].Owner == raider && r.ships[at].Hex.Distance(h) <= 1 {
			return true
		}
	}
	return false
}

// StateBlockades codes the blockades, which version 16 of the state added. It is not a part of [Military.State], so
// that the parts before it keep their places.
func (m *Military) StateBlockades(c *kernel.Coder) {
	kernel.CodeList(c, &m.blockades, func(c *kernel.Coder, b *blockade) {
		kernel.CodeInt(c, &b.province)
		kernel.CodeInt(c, &b.blockader)
		kernel.CodeInt(c, &b.held)
	})
}

func (m *Military) validateBlockades(w *world.World) error {
	for i, b := range m.blockades {
		p, ok := w.Province(b.province)
		_, known := w.Nation(b.blockader)
		switch {
		case i > 0 && compareBlockades(m.blockades[i-1], b) >= 0:
			return errors.New("blockades out of order")
		case !ok || p.Sea || !m.rules.harbours[b.province-1].exists || p.Owner == 0 || !known || p.Owner == b.blockader:
			return errors.New("a blockade that nobody can lay")
		case b.held < 0 || b.held > m.rules.blockade:
			return errors.New("a blockade with an impossible time")
		}
	}
	return nil
}
