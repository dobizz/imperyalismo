package planner

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

const (
	plenty    = 300 * unit // With this much of a material in stock, more of it is not worth a slot.
	paperKept = 30 * unit  // Three governor's seats.
	// timberWanted is what a nation without a place for a logging camp buys, if anybody sells it.
	timberWanted = 100 * unit
)

// supply makes sure of the materials for building: timber, then lumber, then paper.
func (t *plan) supply() {
	if t.frozen {
		return
	}
	if t.lastTimber() {
		// One sawmill makes all the wood that there is into lumber, so it comes when the lumber is needed.
		if t.load+3 > t.capacity {
			if mill := t.rules.makers(lumber); len(mill) > 0 {
				if at := t.site(mill[0], "", unit); at != nil {
					t.build(step{mill[0], "", at}, false)
				}
			}
		}
		return
	}
	if t.noTimber() && t.stock[timber] < timberWanted {
		t.wanted[timber] = timberWanted - t.stock[timber]
	}
	for _, good := range []string{timber, lumber, paper} {
		if t.stock[good] < plenty {
			t.ensure(good, flowSpare)
		}
	}
}

// lastTimber reports whether the nation can make no timber, has enough for a sawmill, a governor's seat and
// a farm, and no lumber yet.
func (t *plan) lastTimber() bool {
	if t.flow[lumber] > 0 || t.stock[lumber] > 0 {
		return false
	}
	return t.noTimber() && t.stock[timber] >= 55*unit
}

// noTimber reports whether the nation makes no timber and has no place for a camp. Every
// nation starts with a place, but may lose it in a war.
func (t *plan) noTimber() bool {
	return t.flow[timber] <= 0 && !slices.ContainsFunc(t.rules.makers(timber), func(kind *building) bool {
		return slices.ContainsFunc(t.provinces, func(p *province) bool { return p.can(kind.key, timber) })
	})
}

// connect builds the roads and ports that carry what the nation makes.
func (t *plan) connect() {
	if t.frozen {
		return
	}
	road, port := t.rules.withRole(content.RoleRoad), t.rules.withRole(content.RolePort)
	for _, p := range t.provinces { // A province that was won may have no way to the capital.
		if p.linked || !p.idle || p.free == 0 {
			continue
		}
		if road != nil && p.roads == 0 && p.can(road.key, "") {
			t.build(step{road, "", p}, false)
		} else if port != nil && p.ports == 0 && p.can(port.key, "") {
			t.build(step{port, "", p}, false)
		}
	}
	overseas := false
	for _, p := range t.provinces {
		overseas = overseas || p.ports > 0
	}
	if road != nil && t.land < carried {
		if at := t.site(road, "", 0); at != nil {
			t.build(step{road, "", at}, false)
		}
	}
	if port != nil && overseas && t.sea < carried {
		if at := t.site(port, "", 0); at != nil {
			t.build(step{port, "", at}, false)
		}
	}
}

// carried is the transport that is kept free for the next building.
const carried = 5 * unit
