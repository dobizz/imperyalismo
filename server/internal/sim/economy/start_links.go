package economy

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// startLinks gives a new nation the roads and ports that its provinces need to reach the capital: roads where
// own land leads there, and ports where only the sea does. A province that a river links needs neither. own
// holds the provinces of the nation, the capital first.
func (e *Economy) startLinks(n world.Nation, own []world.ProvinceID) {
	road, port := e.linkBuilding(true), e.linkBuilding(false)
	ports := e.startPorts(own, port)
	for _, id := range ports {
		e.startBuilding(id, port)
	}
	if road < 0 {
		return
	}
	// First a road everywhere, then none where everything stays connected without it.
	ids := slices.Sorted(slices.Values(own))
	roads := map[world.ProvinceID]bool{} // For lookup only.
	for _, id := range ids {
		roads[id] = id != n.Capital && e.suits(id, road) && len(e.provinces[id-1].buildings) < e.rules.balance.slots
	}
	nodes := make([]node, len(e.provinces))
	connected := func() (count int) {
		for _, id := range ids {
			nodes[id-1] = node{owner: n.ID, road: roads[id], port: slices.Contains(ports, id)}
		}
		for _, reached := range e.rules.routes.reach(nodes, n.ID, n.Capital, way{land: true, sea: true}) {
			if reached {
				count++
			}
		}
		return count
	}
	all := connected()
	for _, id := range slices.Backward(ids) {
		if roads[id] {
			roads[id] = false
			roads[id] = connected() < all
		}
	}
	for _, id := range ids {
		if roads[id] {
			e.startBuilding(id, road)
		}
	}
}

// startPorts returns where a new nation needs ports, so that the sea joins the land that it cannot reach by
// land or river to the capital. port is the position of the port in rules.buildings, or -1.
func (e *Economy) startPorts(own []world.ProvinceID, port int) (ports []world.ProvinceID) {
	if port < 0 {
		return nil
	}
	routes := &e.rules.routes
	// The groups of provinces that own land and rivers connect. That of the capital comes first.
	grouped := map[world.ProvinceID]bool{} // For lookup only.
	var groups [][]world.ProvinceID
	for _, first := range own {
		if grouped[first] {
			continue
		}
		members := []world.ProvinceID{first}
		grouped[first] = true
		for i := 0; i < len(members); i++ {
			for _, next := range slices.Concat(routes.land[members[i]-1], routes.river[members[i]-1]) {
				if !grouped[next] && slices.Contains(own, next) {
					grouped[next] = true
					members = append(members, next)
				}
			}
		}
		groups = append(groups, members)
	}

	// touching returns a province of the groups that can have a port on a body of water, preferring one
	// that has one, or 0.
	touching := func(list []int, body uint16) (found world.ProvinceID) {
		for _, g := range list {
			for _, id := range groups[g] {
				if !e.suits(id, port) || !slices.Contains(routes.waters[id-1], body) {
					continue
				}
				if slices.Contains(ports, id) {
					return id
				}
				if found == 0 {
					found = id
				}
			}
		}
		return found
	}
	joined := []int{0}
	// link joins one more group, if it can, over a body of water with a port already if possible.
	link := func() bool {
		for _, withPort := range []bool{true, false} {
			for g := range groups {
				if slices.Contains(joined, g) {
					continue
				}
				for body := range routes.bodies {
					water := uint16(body + 1) //nolint:gosec // Bodies are numbered from 1.
					there, here := touching([]int{g}, water), touching(joined, water)
					if there == 0 || here == 0 || withPort && !slices.Contains(ports, here) {
						continue
					}
					for _, id := range []world.ProvinceID{here, there} {
						if !slices.Contains(ports, id) {
							ports = append(ports, id)
						}
					}
					joined = append(joined, g)
					return true
				}
			}
		}
		return false
	}
	for {
		if !link() {
			return ports
		}
	}
}

// linkBuilding returns the position of the road or the port in rules.buildings, or -1 if there is none.
func (e *Economy) linkBuilding(road bool) int {
	return slices.IndexFunc(e.rules.buildings, func(r buildingRule) bool { return road && r.road || !road && r.port })
}

func (e *Economy) suits(id world.ProvinceID, kind int) bool {
	return e.rules.suits(int(id)-1, &e.rules.buildings[kind])
}

func (e *Economy) startBuilding(id world.ProvinceID, kind int) {
	p := &e.provinces[id-1]
	if len(p.buildings) < e.rules.balance.slots {
		p.buildings = append(p.buildings, building{kind: uint16(kind)}) //nolint:gosec // newRules checks it.
	}
}
