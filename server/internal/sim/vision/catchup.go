package vision

import (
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
// Both hold only what [Vision.Snapshot] would tell the nation, and the view must be treated like its result.
// A feed is used either with Catch or with [Feed.Next], never with both.
func (f *Feed) Catch() (view *pb.ViewSnapshot, hexes *pb.ViewDelta) {
	list := (*sight).knownHexes
	if f.based && f.position >= f.sight.log.dropped {
		delta := &pb.ViewDelta{}
		f.addHexes(delta)
		hexes = &pb.ViewDelta{NewHexes: delta.NewHexes, ChangedHexes: delta.ChangedHexes}
		list = func(*sight) []int32 { return nil }
	}
	f.based, f.position = true, f.sight.log.end()
	view, _ = f.vision.snapshot(f.nation, list) // The nation exists.
	return view, hexes
}
