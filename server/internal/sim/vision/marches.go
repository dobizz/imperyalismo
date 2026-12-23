package vision

import (
	"iter"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Marches says which units are on their way.
type Marches interface {
	// Marches iterates over the units that are on a step, in the order of their IDs.
	Marches() iter.Seq[world.March]
}

// leg is a unit on its way from its hex to the next one. It is zero for a unit that stands.
type leg struct {
	on       bool
	next     int32  // The index of that hex.
	from, to uint32 // Ticks.
}

// readMarches notes the step and route of each unit, which must be in the order of their IDs.
func (v *Vision) readMarches(units []source) {
	for i := range units {
		units[i].leg, units[i].route = leg{}, nil
	}
	if v.books.Marches == nil {
		return
	}
	i := 0
	for m := range v.books.Marches.Marches() {
		for i < len(units) && units[i].ID < m.Unit {
			i++
		}
		if i == len(units) || units[i].ID != m.Unit {
			continue
		}
		units[i].leg = leg{
			on: true, next: indexOf(m.Route[0]),
			from: uint32(m.From), to: uint32(m.To), //nolint:gosec // 32 bits last 27 years.
		}
		units[i].route = m.Route
	}
}

// way returns what a nation may know of the way of a unit that it sees. It knows all of that of its own
// units. Of others it learns the step only while it sees where that leads, and never the route.
func way(u *source, s *sight, nation world.NationID) (leg, []world.Hex) {
	switch {
	case u.Owner == nation:
		return u.leg, u.route
	case u.leg.on && s.sources[u.leg.next] > 0:
		return u.leg, nil
	}
	return leg{}, nil
}

func viewStep(s leg) *pb.UnitStep {
	if !s.on {
		return nil
	}
	col, row := position(s.next)
	return &pb.UnitStep{Column: col, Row: row, FromTick: s.from, ToTick: s.to}
}

// viewRoute returns nil for no route.
func viewRoute(route []world.Hex) *pb.UnitRoute {
	if len(route) == 0 {
		return nil
	}
	hexes := make([]uint32, len(route))
	for i, h := range route {
		hexes[i] = uint32(indexOf(h)) //nolint:gosec // Never negative.
	}
	return &pb.UnitRoute{Hexes: hexes}
}

// unitMove describes how a unit that stays in view has changed. The route is left out if the client can
// work it out: it is the same as before, without the first hex if the unit is on that now.
func unitMove(id uint64, old, now visibleUnit) *pb.UnitMove {
	col, row := position(now.index)
	move := &pb.UnitMove{Id: id, Column: col, Row: row, Step: viewStep(now.leg)}
	expected := old.route
	if len(expected) > 0 && indexOf(expected[0]) == now.index {
		expected = expected[1:]
	}
	if !slices.Equal(expected, now.route) {
		move.Route = viewRoute(now.route)
		if move.Route == nil {
			move.Route = &pb.UnitRoute{} // Takes the route away.
		}
	}
	return move
}
