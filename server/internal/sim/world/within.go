package world

// Within calls reached once for every hex that can be reached from one of the sources at a cost of at most
// limit, the sources among them. The cost of a way is that of every hex on it but the source. It is one search
// from all sources at once, so it costs the same for any number of them.
//
// The rules are those of [Pathfinder.Find]: a source need not be passable, and every other hex on a way must
// be. The hexes come in the order of their cost, and of equally cheap ones the one furthest north and then
// west first. known is asked at most once about each hex.
func (f *Pathfinder) Within(sources []Hex, limit uint32, known Knowledge, costs *Costs, reached func(Hex)) {
	f.expanded = 0
	f.start()
	node := func(h Hex) *pathNode {
		n := &f.nodes[h.index()]
		if n.search != f.search {
			*n = pathNode{search: f.search, cost: unreached, enter: enterCost(h, known, costs)}
		}
		return n
	}
	for _, source := range sources {
		if n := node(source); n.cost != 0 {
			n.cost = 0
			f.push(n, source.index(), 0)
		}
	}
	for len(f.open) > 0 {
		next := f.pop()
		index := int(next & 0xffff) //nolint:gosec // 16 bits.
		here := &f.nodes[index]
		if uint32(next>>32) != here.cost {
			continue // A cheaper way here was found after this was added.
		}
		f.expanded++
		at := hexAtIndex(index)
		reached(at)
		for direction := range neighbourSteps {
			hex, ok := at.neighbour(direction)
			if !ok {
				continue
			}
			n := node(hex)
			if cost := here.cost + uint32(n.enter); n.enter != 0 && cost < n.cost && cost <= limit {
				n.cost = cost
				f.push(n, hex.index(), 0)
			}
		}
	}
}
