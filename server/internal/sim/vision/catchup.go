package vision

import (
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// Tick returns the tick of the last update of vision. It is used like the rest of the feed.
func (f *Feed) Tick() kernel.Tick { return f.vision.tick }

// Catch is for a viewer that lives in this program and keeps the map itself, so that it can look seldom
// without paying for the whole map each time. It returns the view after the last update of vision, and in
// hexes what has changed on the map since the last call, as the NewHexes and ChangedHexes of a delta. The
// view then has no hexes. On the first call, and if the viewer is too far behind, hexes is nil and the view
// has all of them.
//
// Both hold only what [Vision.Snapshot] would tell the nation, and the view must be treated like its result. Besides, the
// views of one feed share the units that look the same, so nobody may change those either.
// A feed is used either with Catch or with [Feed.Next], never with both.
func (f *Feed) Catch() (view *pb.ViewSnapshot, hexes *pb.ViewDelta) {
	var known []int32
	if f.based && f.position >= f.sight.log.dropped {
		delta := &pb.ViewDelta{}
		f.addHexes(delta)
		hexes = &pb.ViewDelta{NewHexes: delta.NewHexes, ChangedHexes: delta.ChangedHexes}
	} else {
		known = f.sight.knownHexes()
	}
	f.based, f.position = true, f.sight.log.end()
	return f.vision.snapshotWith(f.nation, f.sight, known, f.catchUnits()), hexes
}

// catchUnits returns what [Vision.viewUnits] does for all units that the nation sees now. A unit that looks the same as in
// the last call is the same message again, and so is the whole list if that goes for all.
func (f *Feed) catchUnits() []*pb.Unit {
	v := f.vision
	now := v.appendVisible(f.spare[:0], f.sight, f.nation)
	before, shown, same := f.units, make([]shownUnit, 0, len(now)), len(now) == len(f.units)
	at := 0
	for i := range now {
		u := &now[i]
		for at < len(before) && before[at].unit < u.unit {
			at++
		}
		if at < len(before) && before[at].equal(u) {
			shown = append(shown, f.shown[at])
			continue
		}
		same = false
		shown = append(shown, v.show(f.nation, u))
	}
	f.units, f.spare, f.shown = now, before, shown
	if !same || f.list == nil {
		f.list = inOrder(slices.Clone(shown))
	}
	return f.list
}

// equal reports whether a unit looks exactly like another one or like itself before.
func (u *visibleUnit) equal(o *visibleUnit) bool {
	return u.unit == o.unit && u.serial == o.serial && u.index == o.index && u.seenUnit == o.seenUnit && u.leg == o.leg &&
		u.force == o.force && u.aboard == o.aboard && u.task.stance == o.task.stance && u.task.routed == o.task.routed &&
		slices.Equal(u.route, o.route) && u.task.equal(&o.task)
}
