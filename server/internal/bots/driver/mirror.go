package driver

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// mirror is the map of a view, kept up to date from the changes. Hexes count from west to east, row by row.
type mirror struct {
	hexes []hex
	names []string // Province and nation keys. The first is the empty one.
}

// hex is what a view says of one hex. It is zero for an unexplored one, whose terrain is unspecified.
type hex struct {
	lastSeen                  uint32
	province, owner, occupier uint16
	terrain                   uint8
	visible                   bool
}

func (m *mirror) name(key string) uint16 {
	i := slices.Index(m.names, key)
	if i < 0 {
		i = len(m.names)
		m.names = append(m.names, key)
	}
	return uint16(i) //nolint:gosec // There are a few hundred keys.
}

// put stores the runs of hexes of a message.
func (m *mirror) put(runs []*pb.HexRun) {
	for _, r := range runs {
		h := hex{
			lastSeen: r.GetLastSeenTick(), visible: r.GetVisible(), province: m.name(r.GetProvince()),
			owner: m.name(r.GetOwner()), occupier: m.name(r.GetOccupier()),
		}
		start := int(r.GetRow())*content.MapWidth + int(r.GetColumn())
		for i, terrain := range r.GetTerrain() {
			h.terrain = uint8(terrain) //nolint:gosec // A dozen kinds.
			m.hexes[start+i] = h
		}
	}
}

// update takes what [vision.Feed.Catch] returns. Without changes, all hexes are in the view.
func (m *mirror) update(view *pb.ViewSnapshot, changes *pb.ViewDelta) {
	if changes == nil || m.hexes == nil {
		m.hexes, m.names = make([]hex, content.MapWidth*content.MapHeight), []string{""}
		m.put(view.GetHexes())
		return
	}
	m.put(changes.GetNewHexes())
	for _, c := range changes.GetChangedHexes() {
		var owner, occupier uint16
		if c.Owner != nil {
			owner = m.name(c.GetOwner())
		}
		if c.Occupier != nil {
			occupier = m.name(c.GetOccupier())
		}
		stretches, end := c.GetStretches(), 0
		for i := 0; i+1 < len(stretches); i += 2 {
			start := end + int(stretches[i])
			end = start + int(stretches[i+1])
			for at := start; at < end; at++ {
				h := &m.hexes[at]
				h.visible, h.lastSeen = c.GetVisible(), c.GetLastSeenTick()
				if c.Owner != nil {
					h.owner = owner
				}
				if c.Occupier != nil {
					h.occupier = occupier
				}
			}
		}
	}
}

// runs returns the map as a snapshot has it.
func (m *mirror) runs() []*pb.HexRun {
	var runs []*pb.HexRun
	var run *pb.HexRun
	var last hex
	for i, h := range m.hexes {
		terrain := pb.Terrain(h.terrain)
		if terrain == pb.Terrain_TERRAIN_UNSPECIFIED {
			run = nil
			continue
		}
		h.terrain = 0 // The terrain may differ within a run.
		if column := i % content.MapWidth; run == nil || column == 0 || h != last {
			last = h
			run = &pb.HexRun{
				Column: uint32(column), Row: uint32(i / content.MapWidth), //nolint:gosec // Never negative.
				Province: m.names[h.province], Visible: h.visible, LastSeenTick: h.lastSeen,
				Owner: m.names[h.owner], Occupier: m.names[h.occupier],
			}
			runs = append(runs, run)
		}
		run.Terrain = append(run.Terrain, terrain)
	}
	return runs
}
