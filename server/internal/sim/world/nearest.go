package world

import "slices"

// Nearest returns for each start the cheapest way to whichever of the goals is cheapest to reach, from the start to
// the goal, or nil if there is none. It is one search from all goals at once, so it costs the same for any number of
// starts and goals. It stops as soon as all starts are settled, and [Pathfinder.Expanded] says what it cost.
//
// The rules are those of [Pathfinder.Find]: the start of a way need not be passable, and every other hex on it must
// be. Of goals that are equally cheap to reach, the one furthest north and then west wins, and the same arguments
// always give the same ways. The caller owns them.
func (f *Pathfinder) Nearest(goals, starts []Hex, known Knowledge, costs *Costs) [][]Hex {
	f.expanded = 0
	f.start()
	// In a node of this search, distance is the index of the goal that the way leads to.
	node := func(h Hex) *pathNode {
		n := &f.nodes[h.index()]
		if n.search != f.search {
			*n = pathNode{search: f.search, cost: unreached, enter: enterCost(h, known, costs)}
		}
		return n
	}
	for _, goal := range goals {
		if n := node(goal); n.enter != 0 && n.cost != 0 {
			n.cost, n.distance = 0, uint16(goal.index()) //nolint:gosec // Below 54,000.
			f.push(n, goal.index(), 0)
		}
	}
	waiting := make(map[Hex]bool, len(starts)) // For lookup only.
	for _, start := range starts {
		waiting[start] = true
	}
	for len(f.open) > 0 && len(waiting) > 0 {
		next := f.pop()
		index := int(next & 0xffff) //nolint:gosec // 16 bits.
		here := &f.nodes[index]
		if uint32(next>>32) != here.cost || uint16(next>>16) != here.distance { //nolint:gosec // The same bits.
			continue // A better way here was found after this was added.
		}
		f.expanded++
		at := hexAtIndex(index)
		delete(waiting, at)
		if here.enter == 0 {
			continue // A way can start here, but none goes through.
		}
		cost := here.cost + uint32(here.enter)
		for direction := range neighbourSteps {
			hex, ok := at.neighbour(direction)
			if !ok {
				continue
			}
			if n := node(hex); cost < n.cost || cost == n.cost && here.distance < n.distance {
				n.cost, n.distance, n.previous = cost, here.distance, uint16(index) //nolint:gosec // Below 54,000.
				f.push(n, hex.index(), 0)
			}
		}
	}
	ways := make([][]Hex, len(starts))
	for i, start := range starts {
		if n := &f.nodes[start.index()]; n.search != f.search || n.cost == unreached {
			continue
		}
		way := []Hex{start}
		for h := start; f.nodes[h.index()].cost > 0; {
			h = hexAtIndex(int(f.nodes[h.index()].previous))
			way = append(way, h)
		}
		ways[i] = slices.Clip(way)
	}
	return ways
}
