package vision

import (
	"cmp"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Snapshot returns everything that a nation may know after the last update, and whether there is
// such a nation. The caller owns the result. Task P3-04 sets the sequence number.
//
// This is an allow-list: only what the code below copies is sent. TestEveryFieldHasADecision records
// the decision for every field in the world, and fails for a field that has none.
//
// Whatever changes during a match must come from what the last update found and never from the world,
// where units may have moved out of sight since.
func (v *Vision) Snapshot(nation world.NationID) (*pb.ViewSnapshot, bool) {
	s := v.sightOf(nation)
	if s == nil {
		return nil, false
	}
	return &pb.ViewSnapshot{
		Tick:          uint32(v.tick), //nolint:gosec // 32 bits last 27 years.
		Nation:        v.nationKey(nation),
		Hexes:         v.viewHexes(s),
		Towns:         v.viewTowns(s),
		Units:         v.viewUnits(nation, s),
		LastSeenUnits: v.viewLastSeenUnits(s),
	}, true
}

// nationKey returns the content key of a nation, or nothing for 0.
func (v *Vision) nationKey(id world.NationID) string {
	n, _ := v.world.Nation(id)
	return n.Key
}

func (v *Vision) viewHexes(s *sight) []*pb.HexRun {
	// known is what all hexes of a run share.
	type known struct {
		province world.ProvinceID
		owner    world.NationID
		mark     uint64
	}
	var runs []*pb.HexRun
	var run *pb.HexRun // Nil if the next hex starts a new one.
	var shared known
	for i := range int32(hexCount) {
		col, row := position(i)
		if col == 0 {
			run = nil
		}
		level := s.level(i)
		if level == Unexplored {
			run = nil
			continue
		}
		tile := v.world.Tile(hexAt(i))
		here := known{tile.Province, s.lastOwner[i], s.mark(i)}
		if level == Visible {
			here.owner = v.state.owners[tile.Province]
		}
		if run == nil || here != shared {
			province, _ := v.world.Province(tile.Province)
			run = &pb.HexRun{
				Column: col, Row: row,
				Province: province.Key,
				Visible:  level == Visible,
				Owner:    v.nationKey(here.owner),
			}
			if level == Explored {
				run.LastSeenTick = s.lastSeen[i] - 1
			}
			shared = here
			runs = append(runs, run)
		}
		run.Terrain = append(run.Terrain, pb.Terrain(tile.Terrain)) // The numbers are the same.
	}
	return runs
}

func (v *Vision) viewTowns(s *sight) []*pb.Town {
	var known []int32
	for town := range v.world.Towns() {
		if i := indexOf(town.Hex); s.level(i) != Unexplored {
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

func (v *Vision) viewUnits(nation world.NationID, s *sight) []*pb.Unit {
	type placed struct {
		seenUnit
		index int32
	}
	var visible []placed
	for _, u := range v.state.units {
		// A nation always sees its own units, so the first condition is only a safeguard.
		if u.Owner == nation || s.sources[u.index] > 0 {
			visible = append(visible, placed{seenUnit{u.Owner, u.Type}, u.index})
		}
	}
	// The order of unit IDs would tell which unit is older.
	slices.SortFunc(visible, func(a, b placed) int {
		return cmp.Or(cmp.Compare(a.index, b.index), compareSeen(a.seenUnit, b.seenUnit))
	})
	units := make([]*pb.Unit, 0, len(visible))
	for _, u := range visible {
		units = append(units, v.viewUnit(u.index, u.seenUnit))
	}
	return units
}

func (v *Vision) viewLastSeenUnits(s *sight) []*pb.Unit {
	var units []*pb.Unit
	for _, i := range s.darkWithUnits() {
		for _, u := range s.lastUnits[i] {
			units = append(units, v.viewUnit(i, u))
		}
	}
	return units
}

// viewUnit is the only place that turns a unit into something a player sees.
//
// Units have no ID here yet. Task P3-03 adds one that is random for each viewer: to seenUnit, so that
// remembered units keep theirs, and to the message. It must never be the [world.UnitID] or anything
// computed from it alone.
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
			if u.Owner != nation && s.sources[u.index] > 0 && blocks(u.Owner) {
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
