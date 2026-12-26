package vision

import (
	"cmp"
	"iter"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Blockades says which harbours are blockaded.
type Blockades interface {
	// Blockades iterates over all of them, by province and then blockader. It is secret.
	Blockades() iter.Seq[world.Blockade]
}

// readBlockades gives each nation the blockades of its own ports, and its own of others. Nobody else is told anything.
// The blockader is not told whether there is a port, so it is told of every harbour that it holds. The owner is that of
// the last update.
func (v *Vision) readBlockades() {
	lists := make([][]*pb.Blockade, len(v.nations))
	if v.books.Blockades != nil {
		for x := range v.books.Blockades.Blockades() {
			p, ok := v.world.Province(x.Province)
			if !ok || int(x.Province) >= len(v.state.owners) {
				continue
			}
			owner := v.state.owners[x.Province]
			blockade := &pb.Blockade{Province: p.Key, Blockader: v.nationKey(x.Blockader)}
			if x.Port && v.sightOf(owner) != nil {
				lists[owner] = append(lists[owner], blockade)
			}
			if x.Blockader != owner && v.sightOf(x.Blockader) != nil {
				lists[x.Blockader] = append(lists[x.Blockader], blockade)
			}
		}
	}
	for id, s := range v.nations {
		if s == nil || s.minor {
			continue
		}
		slices.SortFunc(lists[id], compareBlockades)
		if !slices.EqualFunc(s.blockades.GetBlockades(), lists[id], equalBlockades) {
			s.blockades = nil
			if len(lists[id]) > 0 {
				s.blockades = &pb.Blockades{Blockades: lists[id]}
			}
		}
	}
}

// blockadesDelta returns what a delta says: nothing if they are the same, and otherwise all of them.
func blockadesDelta(before, now *pb.Blockades) *pb.Blockades {
	switch {
	case before == now:
		return nil
	case now == nil:
		return &pb.Blockades{}
	}
	return now
}

func compareBlockades(a, b *pb.Blockade) int {
	return cmp.Or(cmp.Compare(a.GetProvince(), b.GetProvince()), cmp.Compare(a.GetBlockader(), b.GetBlockader()))
}

func equalBlockades(a, b *pb.Blockade) bool { return compareBlockades(a, b) == 0 }
