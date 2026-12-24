package economy

import (
	"math"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The length of a way is in hundredths of a hex, so that a sea stretch can count for a part of its length.

// hopOverLand is the length of a step from a province to the next by road or river: from town to town.
func (r *routes) hopOverLand(a, b world.ProvinceID) int64 {
	return int64(r.towns[a-1].Distance(r.towns[b-1])) * 100
}

// overSea returns by province position how many hexes a ship goes from the coast of one province to those of
// others, or 0 if it cannot. It says so only for the provinces asked for. The search ends with the last of them,
// and what it finds is kept, because the sea never changes.
func (r *routes) overSea(from world.ProvinceID, to []world.ProvinceID) []uint16 {
	length, ok := r.seas[from]
	if !ok {
		length = make([]uint16, len(r.shores))
		r.seas[from] = length
	}
	missing := map[world.ProvinceID]bool{} // For lookup only.
	for _, id := range to {
		if length[id-1] == 0 && r.shareWater(from, id) {
			missing[id] = true
		}
	}
	if len(missing) == 0 {
		return length
	}
	seen := make([]bool, world.Width*world.Height)
	var queue, next []world.Hex
	add := func(list []world.Hex, h world.Hex) []world.Hex {
		if at := h.Row()*world.Width + h.Col(); !seen[at] && r.tiles.Tile(h).Terrain.IsSea() {
			seen[at] = true
			list = append(list, h)
		}
		return list
	}
	for _, h := range r.shores[from-1] {
		queue = add(queue, h)
	}
	for steps := uint16(2); len(queue) > 0 && len(missing) > 0; steps++ { // One to leave land and one to reach it.
		next = next[:0]
		for _, h := range queue {
			for _, n := range h.Neighbours() {
				if t := r.tiles.Tile(n); !t.Terrain.IsSea() && length[t.Province-1] == 0 {
					length[t.Province-1] = steps
					delete(missing, t.Province)
				}
				next = add(next, n)
			}
		}
		queue, next = next, queue
	}
	return length
}

// shareWater reports whether two provinces are on the same body of water, so that a ship can go between them.
func (r *routes) shareWater(a, b world.ProvinceID) bool {
	return slices.ContainsFunc(r.waters[a-1], func(body uint16) bool { return slices.Contains(r.waters[b-1], body) })
}

// measure writes the lengths of the shortest ways of one kind from the capital of a nation, for the provinces
// whose connection is of that kind.
func (e *Economy) measure(
	lengths []int64, nodes []node, links []Connection, nation world.NationID, capital world.ProvinceID,
	by way, connection Connection,
) {
	r := &e.rules.routes
	var own, ports []world.ProvinceID
	for i, n := range nodes {
		if n.owner != nation {
			continue
		}
		id := world.ProvinceID(i + 1) //nolint:gosec // At most the number of provinces.
		own = append(own, id)
		if n.port && !n.blockaded {
			ports = append(ports, id)
		}
	}
	best := make([]int64, len(nodes))
	done := make([]bool, len(nodes))
	for _, id := range own {
		best[id-1] = math.MaxInt64
	}
	best[capital-1] = 0
	road := func(id world.ProvinceID) bool { return id == capital || nodes[id-1].road }
	open := func(id world.ProvinceID) bool { return nodes[id-1].port && !nodes[id-1].blockaded }
	for {
		var at world.ProvinceID
		for _, id := range own {
			if !done[id-1] && best[id-1] < math.MaxInt64 && (at == 0 || best[id-1] < best[at-1]) {
				at = id
			}
		}
		if at == 0 {
			break
		}
		done[at-1] = true
		step := func(to world.ProvinceID, length int64) {
			if nodes[to-1].owner == nation && !done[to-1] {
				best[to-1] = min(best[to-1], best[at-1]+length)
			}
		}
		if by.land {
			for _, next := range r.river[at-1] {
				step(next, r.hopOverLand(at, next))
			}
			if road(at) {
				for _, next := range r.land[at-1] {
					if road(next) {
						step(next, r.hopOverLand(at, next))
					}
				}
			}
		}
		if by.sea && open(at) {
			sea := r.overSea(at, ports)
			for _, next := range ports {
				if sea[next-1] > 0 {
					step(next, int64(sea[next-1])*e.rules.balance.seaDistance)
				}
			}
		}
	}
	for _, id := range own {
		if links[id-1] == connection && done[id-1] {
			lengths[id-1] = best[id-1]
		}
	}
}
