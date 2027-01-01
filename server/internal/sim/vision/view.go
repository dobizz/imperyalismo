package vision

import (
	"cmp"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Snapshot returns everything that a nation may know after the last update, and whether there is
// such a nation. The caller owns the result, but must not change its economy, market, technology,
// espionage, embassies, sieges, wars, occupations, standing orders, supply reach, obligations, relations,
// treaties, peace talks, minor nations, vassals, eliminated nations, Congress, blockades, scoreboard and
// historical events, which other views share. It has no sequence number: use a [Feed] for a client.
//
// This is an allow-list: only what the code below, in economy.go, market.go, technology.go, espionage.go,
// embassy.go, siege.go, standing.go, war.go, army.go, obligations.go, treaties.go, peace.go, minors.go, vassals.go, eliminations.go, congress.go, blockade.go,
// scoreboard.go, history.go, fights.go and feed.go copies is sent.
// TestEveryFieldHasADecision records the decision for every field in the state, and fails for a field that
// has none.
//
// Whatever changes during a match must come from what the last update found and never from the world,
// where units may have moved out of sight since.
func (v *Vision) Snapshot(nation world.NationID) (*pb.ViewSnapshot, bool) {
	return v.snapshot(nation, (*sight).knownHexes)
}

// snapshot is [Vision.Snapshot] with only the hexes that list returns, which must be in ascending order.
func (v *Vision) snapshot(nation world.NationID, list func(*sight) []int32) (*pb.ViewSnapshot, bool) {
	s := v.sightOf(nation)
	if s == nil {
		return nil, false
	}
	return v.snapshotWith(nation, s, list(s), v.viewUnits(nation, v.appendVisible(nil, s, nation))), true
}

// snapshotWith returns a snapshot with some hexes and units, which must be ones that the nation sees or knows now.
func (v *Vision) snapshotWith(nation world.NationID, s *sight, hexes []int32, units []*pb.Unit) *pb.ViewSnapshot {
	return &pb.ViewSnapshot{
		Tick:           uint32(v.tick), //nolint:gosec // 32 bits last 27 years.
		Nation:         v.nationKey(nation),
		Hexes:          v.viewHexes(s, hexes),
		Towns:          v.knownTowns(s),
		Units:          units,
		LastSeenUnits:  v.viewLastSeenUnits(s),
		Economy:        s.economy,
		Market:         s.market,
		Technology:     s.technology,
		Espionage:      s.espionage,
		Embassies:      s.embassies,
		Contracts:      s.contracts,
		Sieges:         s.sieges,
		StandingOrders: s.standing,
		Warfare:        s.warfare,
		Occupations:    s.occupations,
		SupplyReach:    v.reach(nation, s),
		Obligations:    s.obligations,
		Relations:      s.relations,
		Treaties:       s.treaties,
		PeaceTalks:     s.peace,
		MinorNations:   s.minors,
		Vassalages:     v.vassalages,
		Eliminated:     v.eliminated,
		Congress:       s.congress,
		Blockades:      s.blockades,
		Scoreboard:     v.scoreboard,

		HistoricalEvents: s.events,
	}
}

// nationKey returns the content key of a nation, or nothing for 0.
func (v *Vision) nationKey(id world.NationID) string {
	n, _ := v.world.Nation(id)
	return n.Key
}

// hexState is what a nation knows of a hex and can change: how well it knows the hex, as one of the
// marks of saved memory, who owns the province as far as it knows, and who occupies the town on the hex. It is zero
// for a hex that is unexplored.
type hexState struct {
	mark            uint32
	owner, occupier world.NationID
}

func (h hexState) visible() bool { return h.mark == markVisible }

// lastSeenTick returns the tick at which an explored hex was last visible, and 0 for others.
func (h hexState) lastSeenTick() uint32 { return max(h.mark, markExplored) - markExplored }

// known returns what a nation knows of a hex.
func (v *Vision) known(s *sight, i int32) hexState {
	h := hexState{s.mark(i), s.lastOwner[i], s.lastOccupier[i]}
	if h.visible() {
		h.owner = v.state.owners[v.world.Tile(hexAt(i)).Province]
		h.occupier = v.state.occupiers[v.townAt[i]] // 0 for a hex without a town.
	}
	return h
}

// knownHexes returns all hexes that are not unexplored, in ascending order.
func (s *sight) knownHexes() []int32 {
	hexes := make([]int32, 0, s.known)
	for i := range int32(hexCount) {
		if s.level(i) != Unexplored {
			hexes = append(hexes, i)
		}
	}
	return hexes
}

// viewHexes returns known hexes, which must be in ascending order.
func (v *Vision) viewHexes(s *sight, hexes []int32) []*pb.HexRun {
	var runs []*pb.HexRun
	var run *pb.HexRun
	var province world.ProvinceID // These three are shared by all hexes of the run.
	var state hexState
	next := int32(-1)
	for _, i := range hexes {
		col, row := position(i)
		tile, here := v.world.Tile(hexAt(i)), v.known(s, i)
		if i != next || col == 0 || tile.Province != province || here != state {
			province, state = tile.Province, here
			p, _ := v.world.Province(province)
			run = &pb.HexRun{
				Column: col, Row: row,
				Province:     p.Key,
				Visible:      here.visible(),
				LastSeenTick: here.lastSeenTick(),
				Owner:        v.nationKey(here.owner),
				Occupier:     v.nationKey(here.occupier),
			}
			runs = append(runs, run)
		}
		next = i + 1
		run.Terrain = append(run.Terrain, pb.Terrain(tile.Terrain)) // The numbers are the same.
	}
	return runs
}

// knownTowns returns the towns that a nation knows. Hexes are never forgotten and towns stay where they are, so the list
// is the same until the nation knows more hexes.
func (v *Vision) knownTowns(s *sight) []*pb.Town {
	if s.towns == nil || s.townsKnown != s.known {
		s.towns, s.townsKnown = v.viewTowns(func(i int32) bool { return s.level(i) != Unexplored }), s.known
	}
	return s.towns
}

// viewTowns returns the towns on the hexes for which shown is true.
func (v *Vision) viewTowns(shown func(int32) bool) []*pb.Town {
	var known []int32
	for town := range v.world.Towns() {
		if i := indexOf(town.Hex); shown(i) {
			known = append(known, i)
		}
	}
	slices.Sort(known) // The order of town IDs would tell more.
	towns := make([]*pb.Town, 0, len(known))
	for _, i := range known {
		col, row := position(i)
		towns = append(towns, &pb.Town{Column: col, Row: row})
	}
	return towns
}

// visibleUnit is a unit that a nation sees.
type visibleUnit struct {
	seenUnit
	index  int32
	serial uint64 // See [issuer].
	unit   world.UnitID
	// step and route are what the viewer may know of the way of the unit, see [Vision.way].
	leg   leg
	route []world.Hex
	task  task // See [Vision.taskOf].
	force force
	// aboard is the serial number that the nation has for the ship that its unit is aboard, or 0.
	aboard uint64
}

// appendVisible appends the units that a nation sees, in the order of their server IDs.
func (v *Vision) appendVisible(list []visibleUnit, s *sight, nation world.NationID) []visibleUnit {
	for position, serial := range s.serials {
		if serial != 0 {
			u := &v.state.units[position]
			unit := visibleUnit{seenUnit: u.seen(), index: u.index, serial: serial, unit: u.ID}
			unit.leg, unit.route = way(u, s, nation)
			unit.task = v.taskOf(u, s, nation)
			unit.force = forceOf(u, nation)
			if u.Owner == nation && u.Carrier != 0 {
				unit.aboard = s.serials[v.unitAt(u.Carrier)] // A ship of the same nation, which sees it.
			}
			list = append(list, unit)
		}
	}
	return list
}

func (v *Vision) viewUnits(nation world.NationID, units []visibleUnit) []*pb.Unit {
	visible := make([]shownUnit, 0, len(units))
	for i := range units {
		visible = append(visible, v.show(nation, &units[i]))
	}
	return inOrder(visible)
}

// shownUnit is a unit in a view, with what decides its place there.
type shownUnit struct {
	seenUnit
	index int32
	unit  *pb.Unit
}

// show turns a visible unit into what the viewer gets.
func (v *Vision) show(nation world.NationID, u *visibleUnit) shownUnit {
	unit := v.viewUnit(u.index, u.seenUnit)
	unit.Id = v.issuer.id(nation, u.serial)
	unit.Step, unit.Route = viewStep(u.leg), viewRoute(u.route)
	unit.Order, unit.Stance = v.viewOrder(nation, &u.task), pb.Stance(u.task.stance)
	unit.Routed = u.task.routed
	unit.Strength, unit.Morale = u.force.strength, u.force.viewMorale()
	unit.Supply = pb.SupplyStage(u.force.supply)
	unit.FullStrength, unit.LacksGoods = u.force.full, u.force.dry
	if u.aboard != 0 {
		unit.Aboard = v.issuer.id(nation, u.aboard)
	}
	return shownUnit{u.seenUnit, u.index, unit}
}

// inOrder sorts units and returns their messages. The order of server IDs or serial numbers would tell which of two equal
// units is older.
func inOrder(units []shownUnit) []*pb.Unit {
	slices.SortFunc(units, func(a, b shownUnit) int {
		if a.index != b.index {
			return cmp.Compare(a.index, b.index)
		}
		return cmp.Or(compareSeen(a.seenUnit, b.seenUnit), cmp.Compare(a.unit.GetId(), b.unit.GetId()))
	})
	list := make([]*pb.Unit, len(units))
	for i := range units {
		list[i] = units[i].unit
	}
	return list
}

func (v *Vision) viewLastSeenUnits(s *sight) []*pb.Unit {
	var units []*pb.Unit
	for _, i := range s.darkWithUnits() {
		units = v.appendLastSeen(units, s, i)
	}
	return units
}

// appendLastSeen appends the units that a nation remembers on one hex.
func (v *Vision) appendLastSeen(units []*pb.Unit, s *sight, i int32) []*pb.Unit {
	for _, u := range s.lastUnits[i] {
		units = append(units, v.viewUnit(i, u))
	}
	return units
}

// unitAt returns the place of a unit in v.state, where it must be.
func (v *Vision) unitAt(id world.UnitID) int {
	at, _ := slices.BinarySearchFunc(v.state.units, id, func(u source, id world.UnitID) int { return cmp.Compare(u.ID, id) })
	return at
}

// viewUnit is the only place that turns a unit into something a player sees. It sets no ID, because a
// remembered unit has none. The ID of a visible one comes from [issuer], never from the [world.UnitID].
func (v *Vision) viewUnit(i int32, u seenUnit) *pb.Unit {
	col, row := position(i)
	return &pb.Unit{Column: col, Row: row, Owner: v.nationKey(u.owner), Type: u.kind}
}

func position(i int32) (col, row uint32) {
	return uint32(i % world.Width), uint32(i / world.Width) //nolint:gosec // Never negative.
}

// Known returns the map as a nation knows it, for the [world.Pathfinder]. It is valid until the next
// update.
//
// Terrain is known on explored hexes. A hex is passable unless the nation knows of a foreign unit
// there whose owner is one that blocks: one that it sees now, or that was there when it last saw the
// hex. Whose units block is a rule of movement and diplomacy, so the caller decides. It must decide
// only by what the nation knows. If blocks is nil, nothing does.
func (v *Vision) Known(nation world.NationID, blocks func(owner world.NationID) bool) world.Knowledge {
	s := v.sightOf(nation)
	if s == nil {
		return func(world.Hex) (world.Terrain, bool) { return world.UnknownTerrain, true }
	}
	var blocked []bool
	if blocks != nil {
		blocked = make([]bool, hexCount)
		for _, u := range v.state.units {
			if u.Owner != nation && u.Carrier == 0 && s.sources[u.index] > 0 && blocks(u.Owner) {
				blocked[u.index] = true
			}
		}
		for _, i := range s.darkWithUnits() {
			for _, u := range s.lastUnits[i] {
				if blocks(u.owner) {
					blocked[i] = true
				}
			}
		}
	}
	return func(h world.Hex) (world.Terrain, bool) {
		i := indexOf(h)
		if s.level(i) == Unexplored {
			return world.UnknownTerrain, true
		}
		return v.world.Tile(h).Terrain, blocked == nil || !blocked[i]
	}
}
