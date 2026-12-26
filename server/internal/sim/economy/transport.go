package economy

import (
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Connection is how the goods of a province get to the capital of its owner. The rules are in the Transport
// section of docs/design/gameplay.md.
type Connection uint8

// The connections.
const (
	// NoLink is for a province that no chain of roads, rivers and ports leads to.
	NoLink Connection = iota
	// Blockaded is for one that a chain would lead to if no port were blockaded.
	Blockaded
	// ByCapital is for the capital, whose goods are there already.
	ByCapital
	// ByLand uses wagons.
	ByLand
	// BySea uses ships.
	BySea
	// ByLandAndSea uses both, because no way leads there by land or by sea alone.
	ByLandAndSea
)

// Transport is what a nation could carry in an economy tick, and what it did.
type Transport struct {
	LandUsed, Land kernel.Quantity
	SeaUsed, Sea   kernel.Quantity
}

func (t Transport) valid() bool {
	return t.LandUsed >= 0 && t.LandUsed <= t.Land && t.SeaUsed >= 0 && t.SeaUsed <= t.Sea
}

// routes is what never changes about where goods can go. All lists are by position in Economy.provinces.
type routes struct {
	land   [][]world.ProvinceID // The land provinces next to each.
	river  [][]world.ProvinceID // The ones next to it on a river.
	waters [][]uint16           // The bodies of water that its land touches, in ascending order.
	bodies int
	// towns holds the hex of the town of each province, and shores the sea hexes next to its land.
	towns  []world.Hex
	shores [][]world.Hex
	// tiles is the map, and seas what overSea has worked out, by the province that the ships leave from.
	tiles *world.World
	seas  map[world.ProvinceID][]uint16 // For lookup only.
}

func newRoutes(w *world.World, provinces int) routes {
	r := routes{
		land: make([][]world.ProvinceID, provinces), river: make([][]world.ProvinceID, provinces),
		waters: make([][]uint16, provinces), towns: make([]world.Hex, provinces), shores: make([][]world.Hex, provinces),
		tiles: w, seas: map[world.ProvinceID][]uint16{},
	}
	for town := range w.Towns() {
		r.towns[town.Province-1] = town.Hex
	}
	// Sea hexes that touch form one body of water, so a lake is one of its own.
	body := make([]uint16, world.Width*world.Height) // 0 for land and water not reached yet.
	var queue []world.Hex
	index := func(h world.Hex) int { return h.Row()*world.Width + h.Col() }
	for row := range world.Height {
		for col := range world.Width {
			start, _ := world.HexAt(col, row) // Always on the map.
			if !w.Tile(start).Terrain.IsSea() || body[index(start)] != 0 {
				continue
			}
			r.bodies++
			id := uint16(r.bodies) //nolint:gosec // Far fewer than the hexes of the map.
			body[index(start)] = id
			for queue = append(queue[:0], start); len(queue) > 0; queue = queue[1:] {
				for _, n := range queue[0].Neighbours() {
					if w.Tile(n).Terrain.IsSea() && body[index(n)] == 0 {
						body[index(n)] = id
						queue = append(queue, n)
					}
				}
			}
		}
	}
	for row := range world.Height {
		for col := range world.Width {
			h, _ := world.HexAt(col, row)
			tile := w.Tile(h)
			if tile.Terrain.IsSea() {
				continue
			}
			at := int(tile.Province) - 1
			for _, n := range h.Neighbours() {
				switch next := w.Tile(n); {
				case next.Terrain.IsSea():
					r.waters[at] = insert(r.waters[at], body[index(n)])
					r.shores[at] = append(r.shores[at], n)
				case next.Province != tile.Province:
					r.land[at] = insert(r.land[at], next.Province)
				}
			}
		}
	}
	r.addRivers(w)
	return r
}

func (r *routes) addRivers(w *world.World) {
	ids := map[string]world.ProvinceID{} // For lookup only.
	for p := range w.Provinces() {
		ids[p.Key] = p.ID
	}
	for _, river := range w.Content().Rivers.All() {
		for i := 1; i < len(river.Provinces); i++ {
			a, b := ids[string(river.Provinces[i-1])], ids[string(river.Provinces[i])]
			r.river[a-1] = insert(r.river[a-1], b)
			r.river[b-1] = insert(r.river[b-1], a)
		}
	}
}

// insert adds a value to a sorted list that does not have it yet.
func insert[T ~uint16](list []T, v T) []T {
	i, found := slices.BinarySearch(list, v)
	if found {
		return list
	}
	return slices.Insert(list, i, v)
}

// node is what the connections depend on in a province.
type node struct {
	owner                           world.NationID
	road, port, blockaded, occupied bool
}

// network holds the connections of every province, and what they were worked out from. It is not part of the
// state, because it follows from it.
type network struct {
	nodes    []node
	capitals []world.ProvinceID // Of the nations, in ID order.
	links    []Connection       // By position in Economy.provinces.
	// lengths is how far each province with an owner is from the capital, see distance.go.
	lengths []int64
}

func (e *Economy) node(id int, owner world.NationID) node {
	n := node{owner: owner}
	for at, b := range e.provinces[id].buildings {
		if e.provinces[id].isBroken(at) {
			continue
		}
		rule := &e.rules.buildings[b.kind]
		n.road, n.port = n.road || rule.road, n.port || rule.port
	}
	n.blockaded = n.port && e.provinces[id].blockaded // Without a port it changes nothing.
	return n
}

// links returns the connection of every province, by position. They are worked out again only if an owner, a
// road, a port, a blockade or a capital is not what it was.
func (e *Economy) links(w *world.World) []Connection {
	nodes := make([]node, len(e.provinces))
	occupied := e.occupied(w)
	for i, owner := range e.owners(w) {
		nodes[i] = e.node(i, owner)
		nodes[i].occupied = occupied[i]
	}
	var capitals []world.ProvinceID
	for n := range w.Players() {
		capitals = append(capitals, n.Capital)
	}
	if slices.Equal(nodes, e.network.nodes) && slices.Equal(capitals, e.network.capitals) {
		return e.network.links
	}
	links := make([]Connection, len(nodes))
	lengths := make([]int64, len(nodes))
	for n := range w.Players() {
		e.rules.routes.connect(nodes, links, n.ID, n.Capital)
		e.lengths(lengths, nodes, links, n)
	}
	e.network = network{nodes, capitals, links, lengths}
	return links
}

// lengths writes how far each province of a nation is from its capital: along the way that its goods take, or in
// a straight line if there is none. A nation without its capital, or whose capital is occupied, measures from the
// province that its trade goes from, see [homeOf].
func (e *Economy) lengths(lengths []int64, nodes []node, links []Connection, n world.Nation) {
	home := homeOf(nodes, n)
	if home == 0 {
		return
	}
	for i, at := range nodes {
		if at.owner == n.ID && (links[i] == NoLink || links[i] == Blockaded) {
			lengths[i] = e.rules.routes.hopOverLand(home, world.ProvinceID(i+1)) //nolint:gosec // The same.
		}
	}
	for _, step := range []struct {
		way        way
		connection Connection
	}{{way{land: true}, ByLand}, {way{sea: true}, BySea}, {way{land: true, sea: true}, ByLandAndSea}} {
		if slices.ContainsFunc(links, func(c Connection) bool { return c == step.connection }) {
			e.measure(lengths, nodes, links, n.ID, home, step.way, step.connection)
		}
	}
}

// way says which links a search may take.
type way struct {
	land, sea    bool
	runBlockades bool
}

// connect writes the connections of one nation. A way without sea is preferred, then one without land.
func (r *routes) connect(nodes []node, links []Connection, nation world.NationID, capital world.ProvinceID) {
	if !nodes[capital-1].serves(nation) {
		return // A nation without its capital, or whose capital is occupied, has no connections.
	}
	for _, step := range []struct {
		way        way
		connection Connection
	}{
		{way{land: true}, ByLand},
		{way{sea: true}, BySea},
		{way{land: true, sea: true}, ByLandAndSea},
		{way{land: true, sea: true, runBlockades: true}, Blockaded},
	} {
		for i, reached := range r.reach(nodes, nation, capital, step.way) {
			if reached && links[i] == NoLink {
				links[i] = step.connection
			}
		}
	}
	links[capital-1] = ByCapital
}

// reach returns the provinces of a nation that a chain of links of some kinds leads to from the capital.
func (r *routes) reach(nodes []node, nation world.NationID, capital world.ProvinceID, by way) []bool {
	reached := make([]bool, len(nodes))
	var queue []world.ProvinceID
	visit := func(id world.ProvinceID) {
		if !reached[id-1] && nodes[id-1].serves(nation) {
			reached[id-1] = true
			queue = append(queue, id)
		}
	}
	open := func(id world.ProvinceID) bool {
		n := nodes[id-1]
		return n.port && (by.runBlockades || !n.blockaded)
	}
	// harbours holds the provinces with an open port on each body of water.
	harbours := make([][]world.ProvinceID, r.bodies+1)
	if by.sea {
		for i, n := range nodes {
			id := world.ProvinceID(i + 1) //nolint:gosec // At most the number of provinces.
			if n.serves(nation) && open(id) {
				for _, body := range r.waters[i] {
					harbours[body] = append(harbours[body], id)
				}
			}
		}
	}
	road := func(id world.ProvinceID) bool { return id == capital || nodes[id-1].road }
	for visit(capital); len(queue) > 0; queue = queue[1:] {
		at := queue[0]
		if by.land {
			for _, next := range r.river[at-1] {
				visit(next)
			}
			if road(at) {
				for _, next := range r.land[at-1] {
					if road(next) {
						visit(next)
					}
				}
			}
		}
		if by.sea && open(at) {
			for _, body := range r.waters[at-1] {
				for _, next := range harbours[body] {
					visit(next)
				}
				harbours[body] = nil // All of them are reached now.
			}
		}
	}
	return reached
}

// SetBlockade sets or lifts the blockade of a province, which stops everything through its port. It reports
// whether there is such a land province. Only the rules of war may call it: no command of a player does.
func (e *Economy) SetBlockade(w *world.World, id world.ProvinceID, blockaded bool) bool {
	if at, ok := w.Province(id); !ok || at.Sea {
		return false
	}
	if p := e.province(id); p.blockaded != blockaded {
		p.blockaded = blockaded
		e.revision++
	}
	return true
}

// HasPort reports whether a province has a port, also one that is sabotaged or blockaded.
func (e *Economy) HasPort(id world.ProvinceID) bool {
	p := e.province(id)
	return p != nil && slices.ContainsFunc(p.buildings, func(b building) bool { return e.rules.buildings[b.kind].port })
}

// refill sets what every nation can carry in an economy tick, with nothing carried yet.
func (e *Economy) refill(w *world.World) error {
	type count struct{ roads, ports, ships int64 }
	counts := make([]count, len(e.nations)) // By position in Economy.nations.
	for p := range w.Provinces() {
		at, ok := e.position(p.Owner)
		if !ok || p.Occupier != 0 {
			continue
		}
		for position, b := range e.provinces[p.ID-1].buildings {
			switch rule := &e.rules.buildings[b.kind]; {
			case e.provinces[p.ID-1].isBroken(position):
			case rule.road:
				counts[at].roads++
			case rule.port:
				counts[at].ports++
			}
		}
	}
	loaded := map[world.UnitID]bool{} // For lookup only.
	for u := range w.Units() {
		if u.Carrier != 0 {
			loaded[u.Carrier] = true
		}
	}
	for u := range w.Units() {
		// A ship with units aboard carries no goods.
		if e.rules.carriers[u.Type] && !loaded[u.ID] {
			if at, ok := e.position(u.Owner); ok {
				counts[at].ships++
			}
		}
	}
	for i, c := range counts {
		balance := &e.nations[i].rules.balance
		// The balance numbers and the counts are far too small to overflow.
		wagons := balance.wagonsBase + balance.wagonsPerRoad*c.roads
		ships := balance.shipsPerPort*c.ports + c.ships
		var t Transport
		var err error
		if t.Land, err = balance.perWagon.Scale(wagons, 1); err != nil {
			return fmt.Errorf("wagons: %w", err)
		}
		if t.Sea, err = balance.perShip.Scale(ships, 1); err != nil {
			return fmt.Errorf("ships: %w", err)
		}
		e.nations[i].transport = t
	}
	return nil
}

// demand is what the buildings of a pass would make, by the capacity that carries it.
type demand struct{ land, sea, both kernel.Quantity }

func (l *demand) add(c Connection, q kernel.Quantity) {
	switch c {
	case ByLand:
		l.land += q
	case BySea:
		l.sea += q
	case ByLandAndSea:
		l.both += q
	}
}

// shares is the part of its output, from 0 to 1, that each building of a pass can have carried.
type shares struct{ land, sea, both kernel.Quantity }

func (s shares) of(c Connection) kernel.Quantity {
	switch c {
	case ByLand:
		return s.land
	case BySea:
		return s.sea
	default:
		return s.both
	}
}

// divide gives every building that needs a capacity the same share of what it would make, if there is not
// enough of it. A building that needs both gets the smaller share, and what that leaves of the other
// capacity goes to the buildings that need only that one.
func divide(land, sea kernel.Quantity, l demand) shares {
	byLand, bySea := share(land, l.land+l.both), share(sea, l.sea+l.both)
	if bySea <= byLand {
		return shares{land: share(land-partUp(l.both, bySea), l.land), sea: bySea, both: bySea}
	}
	return shares{land: byLand, sea: share(sea-partUp(l.both, byLand), l.sea), both: byLand}
}

// carry books what a building made against the capacity of its owner.
func (t *Transport) carry(c Connection, q kernel.Quantity) {
	if c == ByLand || c == ByLandAndSea {
		t.LandUsed += q
	}
	if c == BySea || c == ByLandAndSea {
		t.SeaUsed += q
	}
}

// transportState codes what version 3 of the state added.
func (e *Economy) transportState(c *kernel.Coder) {
	for i := range e.provinces {
		c.Bool(&e.provinces[i].blockaded)
	}
	for i := range e.nations {
		t := &e.nations[i].transport
		kernel.CodeInt(c, &t.LandUsed)
		kernel.CodeInt(c, &t.Land)
		kernel.CodeInt(c, &t.SeaUsed)
		kernel.CodeInt(c, &t.Sea)
	}
}
