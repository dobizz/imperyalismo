package military

import (
	"cmp"
	"errors"
	"iter"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Military units and merchant ships eat from the national stockpile every economy tick, if they are within
// reach of a source. A military unit that gets less than it needs goes through the stages of [world.SupplyStage].
// See "Supply" in docs/design/gameplay.md. All that decides how far supply reaches is what the nation has and
// knows.

// supplyRules are the balance numbers of supply, and what each type of unit uses.
type supplyRules struct {
	// land and sea are how far supply reaches, as a cost of travel: see [TerrainCosts].
	land, sea uint32
	// A unit that has been short for more than shortTicks economy ticks is short of supply, and for more than
	// starveTicks it is starving. recovery is how many ticks of shortage one fed tick makes up for.
	shortTicks, starveTicks, recovery int64
	// moraleLoss is per economy tick from the short stage on, and starveLoss what a starving unit loses in one,
	// in thousandths of its full strength.
	moraleLoss kernel.Quantity
	starveLoss int64
	// shortStrength, starveStrength and dryStrength are what a unit deals in combat, in percent.
	shortStrength, starveStrength, dryStrength int64

	// rations says what each type of unit uses in an economy tick. It is for lookup only. Types that use nothing
	// are not in it.
	rations map[string]ration
	// goods lists what units use besides food, in key order.
	goods []economy.Asset
	// shores holds the sea hexes next to the land of each province, by province ID less 1.
	shores [][]world.Hex
}

type ration struct {
	food kernel.Quantity
	// goods are the other goods, by their position in supplyRules.goods.
	goods []use
}

type use struct {
	good   int
	amount kernel.Quantity
}

func newSupplyRules(number func(key string, least, most int64) int64) supplyRules {
	r := supplyRules{
		land: uint32(number("supply_range_land", 0, 100_000)), //nolint:gosec // In range.
		sea:  uint32(number("supply_range_sea", 0, 100_000)),  //nolint:gosec // The same.
	}
	r.shortTicks = number("supply_short_ticks", 0, 10_000)
	r.starveTicks = number("supply_starve_ticks", r.shortTicks+1, 20_000)
	r.recovery = number("supply_recovery", 1, 20_000)
	r.moraleLoss = kernel.Quantity(number("supply_morale_loss", 0, int64(world.FullMorale)))
	r.starveLoss = number("supply_starve_loss", 0, 1000)
	r.shortStrength = number("combat_supply_short", 1, 100)
	r.starveStrength = number("combat_supply_starving", 1, r.shortStrength)
	r.dryStrength = number("combat_supply_dry", 1, 100)
	return r
}

// ration reads what every type of unit uses.
func (r *supplyRules) ration(set *content.Set) {
	for _, u := range set.Units.All() {
		for _, s := range u.Supplies {
			if at, found := slices.BinarySearch(r.goods, economy.Asset(s.Good)); !found {
				r.goods = slices.Insert(r.goods, at, economy.Asset(s.Good))
			}
		}
	}
	r.rations = map[string]ration{}
	for key, u := range set.Units.All() {
		x := ration{food: kernel.Quantity(u.Food)}
		for _, s := range u.Supplies {
			at, _ := slices.BinarySearch(r.goods, economy.Asset(s.Good))
			x.goods = append(x.goods, use{at, kernel.Quantity(s.Amount)})
		}
		if x.food > 0 || len(x.goods) > 0 {
			r.rations[key] = x
		}
	}
}

// findShores returns for each province the sea hexes next to its land. Geography never changes, so this is done
// once.
func findShores(w *world.World) [][]world.Hex {
	var shores [][]world.Hex
	for range w.Provinces() {
		shores = append(shores, nil)
	}
	for row := range world.Height {
		for col := range world.Width {
			sea, _ := world.HexAt(col, row) // Always on the map.
			if !w.Tile(sea).Terrain.IsSea() {
				continue
			}
			for _, land := range sea.Neighbours() {
				if tile := w.Tile(land); !tile.Terrain.IsSea() {
					shores[tile.Province-1] = append(shores[tile.Province-1], sea)
				}
			}
		}
	}
	return shores
}

func (r *supplyRules) stage(ticks int64) world.SupplyStage {
	switch {
	case ticks <= 0:
		return world.Supplied
	case ticks <= r.shortTicks:
		return world.OnRations
	case ticks <= r.starveTicks:
		return world.ShortOfSupply
	}
	return world.StarvingUnit
}

// shortage is what is wrong with the supply of one military unit.
type shortage struct {
	unit world.UnitID
	// ticks is for how many economy ticks it has had less than it needs, less those of recovery. It stops one
	// past the last tick of the short stage.
	ticks int64
	// dry is true if it got less than it needs of a good besides food when it last could draw any.
	dry bool
}

func (m *Military) shortage(unit world.UnitID) (int, bool) {
	return slices.BinarySearchFunc(m.shortages, unit, func(a shortage, id world.UnitID) int { return cmp.Compare(a.unit, id) })
}

// stage returns the supply stage of a unit.
func (m *Military) stage(unit world.UnitID) world.SupplyStage {
	if i, ok := m.shortage(unit); ok {
		return m.rules.supply.stage(m.shortages[i].ticks)
	}
	return world.Supplied
}

// fighting returns what a unit deals because of its supply, in percent.
func (m *Military) fighting(unit world.UnitID) int64 {
	i, ok := m.shortage(unit)
	if !ok {
		return 100
	}
	r, percent := &m.rules.supply, int64(100)
	switch r.stage(m.shortages[i].ticks) {
	case world.ShortOfSupply:
		percent = r.shortStrength
	case world.StarvingUnit:
		percent = r.starveStrength
	case world.Supplied, world.OnRations:
	}
	if m.shortages[i].dry {
		percent = min(percent, r.dryStrength)
	}
	return percent
}

// SupplyStages iterates over the units that are not supplied or lack another good than food, in the order of their IDs.
func (m *Military) SupplyStages() iter.Seq[world.Supply] {
	return func(yield func(world.Supply) bool) {
		for _, x := range m.shortages {
			stage := m.rules.supply.stage(x.ticks)
			if (stage != world.Supplied || x.dry) && !yield(world.Supply{Unit: x.unit, Stage: stage, Dry: x.dry}) {
				return
			}
		}
	}
}

// The domains of supply.
const (
	byLand = iota
	bySea
)

// supplyArea is how far the supply of a nation reaches, by land or by sea.
type supplyArea struct {
	// sources and unexplored are what it was worked out from: where it starts, and the hexes that the search met
	// and the nation had not explored. Geography never changes and nothing explored is forgotten, so it holds
	// as long as both do.
	sources, unexplored []world.Hex
	// reached has a bit for each hex, row by row. It is nil before the first search.
	reached []uint64
}

func (a *supplyArea) has(h world.Hex) bool {
	i := index(h)
	return a.reached[i/64]&(1<<(i%64)) != 0
}

// area returns how far the supply of a nation reaches from some sources. It searches again only if the sources
// are others than before, or the nation has explored a hex that the last search had to guess.
func (m *Military) area(nation world.NationID, domain int, sources []world.Hex, known world.Knowledge) *supplyArea {
	a := &m.areas[nation-1][domain]
	explored := func(h world.Hex) bool {
		terrain, _ := known(h)
		return terrain != world.UnknownTerrain
	}
	if a.reached != nil && slices.Equal(a.sources, sources) && !slices.ContainsFunc(a.unexplored, explored) {
		return a
	}
	a.sources, a.unexplored = sources, a.unexplored[:0]
	if a.reached == nil {
		a.reached = make([]uint64, (world.Width*world.Height+63)/64)
	}
	clear(a.reached)
	costs, limit := &m.rules.land, m.rules.supply.land
	if domain == bySea {
		costs, limit = &m.rules.sea, m.rules.supply.sea
	}
	noting := func(h world.Hex) (world.Terrain, bool) {
		terrain, passable := known(h)
		if terrain == world.UnknownTerrain {
			a.unexplored = append(a.unexplored, h)
		}
		return terrain, passable
	}
	m.finder.Within(sources, limit, noting, costs, func(h world.Hex) {
		i := index(h)
		a.reached[i/64] |= 1 << (i % 64)
	})
	return a
}

// supplier answers in one economy tick whether units are within reach of supply.
type supplier struct {
	*Military
	w     *world.World
	sight Sight
	bases []economy.SupplyBase
	areas [][2]*supplyArea // By nation ID less 1. Nil until a unit asks.
}

func (s *supplier) inRange(u world.Unit, naval bool) bool {
	domain := byLand
	if naval {
		domain = bySea
	} else if id := s.w.Tile(u.Hex).Province; s.bases[id-1].Connected {
		if p, _ := s.w.Province(id); p.Owner == u.Owner {
			return true
		}
	}
	a := s.areas[u.Owner-1][domain]
	if a == nil {
		a = s.reaching(u.Owner, domain)
		s.areas[u.Owner-1][domain] = a
	}
	return a.has(u.Hex)
}

// reaching returns how far the supply of a nation reaches by land or by sea.
func (s *supplier) reaching(nation world.NationID, domain int) *supplyArea {
	known := unexplored
	if s.sight.Known != nil {
		known = s.sight.Known(nation)
	}
	return s.area(nation, domain, s.sources(nation, domain == bySea), known)
}

// unexplored is the map of a nation that has seen nothing.
func unexplored(world.Hex) (world.Terrain, bool) { return world.UnknownTerrain, true }

// sources returns where the supply of a nation starts: by land the towns of its connected provinces and those
// that it occupies, and by sea the water at the connected ones with an open port. The provinces that it last saw
// an ally hold count too.
func (s *supplier) sources(nation world.NationID, naval bool) []world.Hex {
	var sources []world.Hex
	for p := range s.w.Provinces() {
		if p.Sea {
			continue
		}
		base := s.bases[p.ID-1]
		ally := p.Owner != nation && s.sight.allyHolds(nation, p.ID)
		switch {
		case !naval && p.Occupier == nation: // The town that the nation occupies.
			town, _ := s.w.Town(p.Town)
			sources = append(sources, town.Hex)
		case !ally && (p.Owner != nation || !base.Connected):
		case !naval:
			town, _ := s.w.Town(p.Town) // Every land province has one.
			sources = append(sources, town.Hex)
		case ally || base.Port:
			sources = append(sources, s.rules.supply.shores[p.ID-1]...)
		}
	}
	return sources
}

// demand is what the units of a nation that are within reach of supply use in an economy tick.
type demand struct {
	food  kernel.Quantity
	goods []kernel.Quantity // By position in supplyRules.goods.
	// hungry and lacking say what the stock did not cover: the food, and each of the goods.
	hungry  bool
	lacking []bool
}

// supply feeds the armies, and moves every military unit along the stages. A starving unit loses strength. It
// returns what each unit loses of its morale for want of supply in this tick. The map is for lookup only.
//
// Every unit within reach draws what it needs from the stock of its nation. If that is not enough, all get the
// same share, so all have less than they need, whatever their order.
func (m *Military) supply(
	w *world.World, e *economy.Economy, l *economy.Ledger, sight Sight,
) (map[world.UnitID]kernel.Quantity, error) {
	rules := &m.rules.supply
	s := &supplier{Military: m, w: w, sight: sight, bases: e.SupplyBases(w), areas: make([][2]*supplyArea, len(m.areas))}
	demands := make([]demand, len(m.areas))
	for i := range demands {
		demands[i].goods, demands[i].lacking = make([]kernel.Quantity, len(rules.goods)), make([]bool, len(rules.goods))
	}
	var drawing []world.UnitID // The units within reach, in the order of their IDs.
	for u := range w.Units() {
		x, ok := rules.rations[u.Type]
		if w.IsMinor(u.Owner) { // Its garrison lives off the land, and never leaves it.
			continue
		}
		// A unit aboard draws where its ship does, by sea.
		if !ok || !s.inRange(u, m.rules.movers[u.Type].naval || u.Carrier != 0) {
			continue
		}
		drawing = append(drawing, u.ID)
		d := &demands[u.Owner-1]
		d.food += x.food // Far too few units to overflow.
		for _, g := range x.goods {
			d.goods[g.good] += g.amount
		}
	}
	if err := rules.issue(e, l, demands); err != nil {
		return nil, err
	}

	var next []shortage
	var starved []world.UnitID
	lost := map[world.UnitID]kernel.Quantity{}
	for u := range w.Units() {
		for len(drawing) > 0 && drawing[0] < u.ID {
			drawing = drawing[1:]
		}
		if !m.rules.movers[u.Type].fights || w.IsMinor(u.Owner) {
			continue // Merchant ships and civilians do not suffer.
		}
		near := len(drawing) > 0 && drawing[0] == u.ID
		x := shortage{unit: u.ID}
		if i, ok := m.shortage(u.ID); ok {
			x = m.shortages[i]
		}
		used, d := rules.rations[u.Type], &demands[u.Owner-1]
		short := used.food > 0 && (!near || d.hungry)
		if near { // Out of reach, a unit keeps what it last had.
			x.dry = slices.ContainsFunc(used.goods, func(g use) bool { return d.lacking[g.good] })
		}
		if short {
			x.ticks = min(x.ticks+1, rules.starveTicks+1)
		} else {
			x.ticks = max(x.ticks-rules.recovery, 0)
		}
		if stage := rules.stage(x.ticks); short && stage >= world.ShortOfSupply {
			lost[u.ID] = rules.moraleLoss
			if stage == world.StarvingUnit && rules.starveLoss > 0 {
				loss := max(1, kernel.Quantity(int64(u.FullStrength)*rules.starveLoss/1000))
				if loss >= u.Strength {
					starved = append(starved, u.ID)
					continue
				}
				if err := w.SetStrength(u.ID, u.Strength-loss); err != nil {
					return nil, err
				}
			}
		}
		if x.ticks > 0 || x.dry {
			next = append(next, x)
		}
	}
	m.shortages = next
	// A unit without strength is gone, and its people with it, like one that fell in battle.
	for _, id := range starved {
		if err := m.remove(w, id, Starved); err != nil {
			return nil, err
		}
	}
	return lost, nil
}

// issue takes what the demands ask for from the stocks, as far as they go.
func (r *supplyRules) issue(e *economy.Economy, l *economy.Ledger, demands []demand) error {
	for i := range demands {
		d, nation := &demands[i], world.NationID(i+1) //nolint:gosec // At most the number of nations.
		if d.food > 0 {
			fed, err := e.Ration(l, nation, d.food)
			if err != nil {
				return err
			}
			d.hungry = !fed
		}
		for g, need := range d.goods {
			if need == 0 {
				continue
			}
			covered, err := e.Draw(l, nation, r.goods[g], need)
			if err != nil {
				return err
			}
			d.lacking[g] = !covered
		}
	}
	return nil
}

func (m *Military) validateShortages(w *world.World) error {
	for i, x := range m.shortages {
		u, ok := w.Unit(x.unit)
		switch {
		case i > 0 && x.unit <= m.shortages[i-1].unit:
			return errors.New("shortages out of order")
		case !ok || !m.rules.movers[u.Type].fights:
			return errors.New("a shortage of a unit that cannot have one")
		case x.ticks < 0 || x.ticks > m.rules.supply.starveTicks+1 || x.ticks == 0 && !x.dry:
			return errors.New("a shortage of a wrong length")
		case x.dry && len(m.rules.supply.rations[u.Type].goods) == 0:
			return errors.New("a unit lacks what it does not use")
		}
	}
	return nil
}
