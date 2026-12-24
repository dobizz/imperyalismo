package world

import (
	"errors"
	"math"
	"math/bits"
	"slices"
)

// ErrNoPath reports that no path is known. It does not say why.
var ErrNoPath = errors.New("no path")

// Costs is what a unit pays to enter a hex, by terrain. Zero means that it cannot enter. A land unit
// has no cost for coast and ocean, and a ship has none for land. The numbers come from the balance
// content, never from code.
//
// The cost of UnknownTerrain decides what happens beyond the explored map: zero keeps units out, and
// any other number is the guess that they plan with.
type Costs [TerrainCount]uint16

// Knowledge is the map as one nation knows it. For each hex it gives the terrain, or UnknownTerrain,
// and whether the nation believes that a unit may enter.
//
// It is all that a path depends on, so anything in it that the nation does not know would leak
// through the shape of the path: see "Side channels" in docs/design/anti-cheat.md. Build it from
// what sim/vision says the nation knows, never straight from a [World]. It must give the same
// answer for a hex throughout one search.
type Knowledge func(Hex) (terrain Terrain, passable bool)

// Path is a way across the map.
type Path struct {
	// Hexes holds every hex on the way, including both ends. Each is next to the one before.
	Hexes []Hex
	// Cost is the sum of the costs of all hexes but the first.
	Cost int64
}

// Pathfinder finds the cheapest paths. The zero value is ready to use. It keeps its working memory
// between searches, about 1 MB, but earlier searches never affect a result, so it is not part of
// the match state. It is not safe for concurrent use.
type Pathfinder struct {
	nodes  [Width * Height]pathNode
	search uint32 // The number of this search. Nodes of earlier ones are blank.
	open   []openHex
	// expanded counts the hexes that the last search expanded.
	expanded int
}

// Expanded returns how many hexes the last search expanded, which is what it cost. Equal searches give
// equal numbers, so a rule may use it to limit the work.
func (f *Pathfinder) Expanded() int { return f.expanded }

// pathNode is what a search knows about one hex.
type pathNode struct {
	search   uint32
	cost     uint32 // Of the best path found so far. At most 54,000 × 65,535, which fits.
	previous uint16 // Index of the hex before this one on that path.
	enter    uint16 // Cost of entering the hex, or 0 if that is impossible.
	distance uint16 // Steps to the goal, ignoring terrain.
}

// unreached is the cost of a hex to which no path has been found yet.
const unreached = math.MaxUint32

// openHex is a hex waiting to be expanded. From the highest bits down it holds the estimated cost of
// the whole path (32 bits), the distance to the goal (16) and the index of the hex (16). Comparing
// two of these as numbers is the tie-break: lower estimate, then closer to the goal, then further
// north, then further west. No two different hexes are equal, so the order is always the same.
type openHex uint64

// Find returns the cheapest path between two hexes, or ErrNoPath. The cost and passability of the
// first hex do not matter, because the unit is already there. A path from a hex to itself is that
// hex alone.
//
// The same arguments always give the same path, also when several are equally cheap.
//
// Provinces play no part. The map wraps, so column 359 and column 0 are neighbours like any other
// two, and a unit in the far east simply walks on into the far west when that way is cheaper. The
// result then has column 0 directly after column 359, or the reverse. This also holds inside a
// province that lies on both sides of the seam.
//
// It is an A* search. The estimate for the rest of the way is the distance times the lowest cost of
// any terrain. That is never too high and falls by at most the cost of each step, so the first
// path to reach the goal is the cheapest and no hex is expanded twice.
func (f *Pathfinder) Find(from, to Hex, known Knowledge, costs *Costs) (Path, error) {
	f.expanded = 0
	if from == to {
		return Path{Hexes: []Hex{from}}, nil
	}
	if cost := enterCost(to, known, costs); cost == 0 {
		return Path{}, ErrNoPath // Otherwise the search would try every reachable hex first.
	}
	cheapest := cheapestCost(costs)

	f.start()
	start := f.node(from, to, known, costs)
	start.cost = 0
	f.push(start, from.index(), cheapest)
	for len(f.open) > 0 {
		next := f.pop()
		index := int(next & 0xffff) //nolint:gosec // 16 bits.
		here := hexAtIndex(index)
		if here == to {
			return f.path(from, to), nil
		}
		node := &f.nodes[index]
		if uint32(next>>32) != node.estimate(cheapest) {
			continue // A cheaper way here was found and expanded since this was added.
		}
		f.expanded++
		for direction := range neighbourSteps {
			hex, ok := here.neighbour(direction)
			if !ok {
				continue
			}
			neighbour := f.node(hex, to, known, costs)
			cost := node.cost + uint32(neighbour.enter)
			if neighbour.enter == 0 || cost >= neighbour.cost {
				continue
			}
			neighbour.cost = cost
			neighbour.previous = uint16(index) //nolint:gosec // Below 54,000.
			f.push(neighbour, hex.index(), cheapest)
		}
	}
	return Path{}, ErrNoPath
}

func enterCost(h Hex, known Knowledge, costs *Costs) uint16 {
	terrain, passable := known(h)
	if !passable {
		return 0
	}
	return costs[terrain]
}

// cheapestCost returns the lowest cost that is not zero, or 0 if there is none.
func cheapestCost(costs *Costs) uint32 {
	cheapest := uint16(0)
	for _, cost := range costs {
		if cost != 0 && (cheapest == 0 || cost < cheapest) {
			cheapest = cost
		}
	}
	return uint32(cheapest)
}

// start blanks all nodes, in one step except once in 2^32 searches.
func (f *Pathfinder) start() {
	f.open = f.open[:0]
	f.search++
	if f.search == 0 {
		clear(f.nodes[:])
		f.search = 1
	}
}

// node returns the node of a hex and fills it in if this search has not seen it yet.
func (f *Pathfinder) node(h, goal Hex, known Knowledge, costs *Costs) *pathNode {
	n := &f.nodes[h.index()]
	if n.search != f.search {
		*n = pathNode{
			search:   f.search,
			cost:     unreached,
			enter:    enterCost(h, known, costs),
			distance: uint16(h.Distance(goal)), //nolint:gosec // At most 254.
		}
	}
	return n
}

// estimate returns the cost of the best path to the goal that could go through this hex. It fits:
// the estimate adds at most 254 × 65,535 to the largest cost.
func (n *pathNode) estimate(cheapest uint32) uint32 { return n.cost + uint32(n.distance)*cheapest }

// path follows the previous hexes back from the goal.
func (f *Pathfinder) path(from, to Hex) Path {
	hexes := []Hex{to}
	for h := to; h != from; {
		h = hexAtIndex(int(f.nodes[h.index()].previous))
		hexes = append(hexes, h)
	}
	slices.Reverse(hexes)
	return Path{Hexes: hexes, Cost: int64(f.nodes[to.index()].cost)}
}

// push and pop keep open as a binary heap with the lowest value first. The standard library's heap
// calls through an interface for each comparison, which takes too long here.
func (f *Pathfinder) push(n *pathNode, index int, cheapest uint32) {
	item := openHex(n.estimate(cheapest))<<32 | openHex(n.distance)<<16 | openHex(index) //nolint:gosec // Below 54,000.
	f.open = append(f.open, item)
	f.raise(len(f.open)-1, item)
}

func (f *Pathfinder) pop() openHex {
	top := f.open[0]
	last := len(f.open) - 1
	item := f.open[last]
	f.open = f.open[:last]
	if last == 0 {
		return top
	}
	// The last item nearly always belongs near the bottom. So move the gap all the way down first,
	// without comparing with the item, and then move the item up from there.
	open, gap := f.open, 0
	for 2*gap+2 < len(open) {
		child := 2*gap + 1
		// Adds 1 if the right child is lower. An if would do the same, but the processor cannot
		// predict it, which makes a whole search about 15% slower.
		_, right := bits.Sub64(uint64(open[child+1]), uint64(open[child]), 0)
		child += int(right) //nolint:gosec // 0 or 1.
		open[gap] = open[child]
		gap = child
	}
	if child := 2*gap + 1; child < len(open) {
		open[gap] = open[child]
		gap = child
	}
	f.raise(gap, item)
	return top
}

// raise puts an item in a gap in the heap, or above it if the item is lower than what is there.
func (f *Pathfinder) raise(gap int, item openHex) {
	for gap > 0 {
		parent := (gap - 1) / 2
		if f.open[parent] <= item {
			break
		}
		f.open[gap] = f.open[parent]
		gap = parent
	}
	f.open[gap] = item
}
