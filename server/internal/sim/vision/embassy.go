package vision

import (
	"cmp"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Embassies says what each nation may know of others through its embassies.
type Embassies interface {
	Sightings(nation world.NationID) []diplomacy.Sighting
	// Revision changes whenever a sighting does.
	Revision() uint64
}

// updateEmbassies looks at the embassies again if anything about them has changed.
func (v *Vision) updateEmbassies() {
	if v.books.Embassies != nil && v.books.Embassies.Revision() != v.embassyRevision {
		v.readEmbassies()
	}
}

// readEmbassies makes this part of every view, once for all connections of a nation. What did not change stays the
// same list.
func (v *Vision) readEmbassies() {
	if v.books.Embassies == nil {
		return
	}
	v.embassyRevision = v.books.Embassies.Revision()
	for id, s := range v.nations {
		if s != nil && !s.minor {
			now := v.viewEmbassies(v.books.Embassies.Sightings(world.NationID(id))) //nolint:gosec // An index.
			if embassyDelta(s.embassies, now) != nil {
				s.embassies = now
			}
		}
	}
}

// viewEmbassies is an allow-list too. The figures are rounded already, see [diplomacy.Round].
//
//nolint:gosec // Ticks have 32 bits for 27 years, and counts of provinces and units are small.
func (v *Vision) viewEmbassies(sightings []diplomacy.Sighting) []*pb.Embassy {
	list := make([]*pb.Embassy, 0, len(sightings))
	for _, s := range sightings {
		f := s.Figures
		list = append(list, &pb.Embassy{
			Nation: v.nationKey(s.Host), Tick: uint32(s.Tick), Provinces: uint32(f.Provinces), Population: f.Population,
			Money: f.Money, Income: f.Income, Soldiers: uint32(f.Soldiers), Warships: uint32(f.Warships),
		})
	}
	slices.SortFunc(list, compareEmbassies)
	return list
}

func compareEmbassies(a, b *pb.Embassy) int { return cmp.Compare(a.GetNation(), b.GetNation()) }

func equalEmbassies(a, b *pb.Embassy) bool { return proto.Equal(a, b) } // There are few.

// embassyDelta returns what turns one list of embassies into another, or nil if they are the same.
func embassyDelta(before, now []*pb.Embassy) *pb.EmbassyDelta {
	d := &pb.EmbassyDelta{}
	var gone []*pb.Embassy
	d.Embassies, gone = changes(before, now, compareEmbassies, equalEmbassies)
	for _, e := range gone {
		d.Removed = append(d.Removed, e.GetNation())
	}
	if len(d.Embassies)+len(d.Removed) == 0 {
		return nil
	}
	return d
}

// onlyGoneEmbassies returns the part of a delta that is not in a snapshot: what is gone, and the message around
// the lists.
func onlyGoneEmbassies(d *pb.EmbassyDelta) *pb.EmbassyDelta {
	if d == nil {
		return nil
	}
	return &pb.EmbassyDelta{Removed: d.Removed}
}
