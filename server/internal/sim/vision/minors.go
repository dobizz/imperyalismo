package vision

import (
	"cmp"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Minors says which minor nations each nation knows of and how they stand to it.
type Minors interface {
	// Suits returns only the minor nations that the nation knows, and what each thinks of that nation itself.
	Suits(nation world.NationID) []diplomacy.Suit
	Met(nation, minor world.NationID) bool
	// Revision changes whenever one of these does.
	Revision() uint64
}

// hides reports whether a nation is a minor one that the viewer does not know of.
func (v *Vision) hides(viewer, nation world.NationID) bool {
	return v.world.IsMinor(nation) && (v.books.Minors == nil || !v.books.Minors.Met(viewer, nation))
}

// readMinors makes the part about minor nations of every view, if anything about one has changed. The part about
// relations is made again too, because it leaves out those that a nation does not know.
func (v *Vision) readMinors() {
	if v.books.Minors == nil || v.minorRevision == v.books.Minors.Revision()+1 {
		return
	}
	v.minorRevision, v.relationRevision = v.books.Minors.Revision()+1, 0
	for id, s := range v.nations {
		if s == nil || s.minor {
			continue
		}
		now := v.viewMinors(v.books.Minors.Suits(world.NationID(id))) //nolint:gosec // An index.
		if minorsDelta(s.minors, now) != nil {
			s.minors = now
		}
	}
}

var viewRanks = [...]pb.SuitorRank{
	diplomacy.Behind: pb.SuitorRank_SUITOR_RANK_BEHIND,
	diplomacy.Equal:  pb.SuitorRank_SUITOR_RANK_EQUAL,
	diplomacy.Ahead:  pb.SuitorRank_SUITOR_RANK_AHEAD,
}

//nolint:gosec // Favour and subsidies are at most a few thousand.
func (v *Vision) viewMinors(suits []diplomacy.Suit) []*pb.MinorNation {
	var list []*pb.MinorNation
	for _, s := range suits {
		list = append(list, &pb.MinorNation{
			Nation: v.nationKey(s.Minor), Fate: viewFate(s), Courted: s.Courted, Favour: uint32(s.Favour),
			Change: int32(s.Change), Subsidy: uint32(s.Subsidy), Unpaid: s.Unpaid, Rank: viewRanks[s.Rank],
		})
	}
	slices.SortFunc(list, compareMinors)
	return list
}

// viewFate tells that a minor nation joined another one only to those that courted it. For others it is gone.
func viewFate(s diplomacy.Suit) pb.MinorFate {
	switch {
	case s.Fate == diplomacy.Free:
		return pb.MinorFate_MINOR_FATE_UNSPECIFIED
	case s.Mine:
		return pb.MinorFate_MINOR_FATE_JOINED_VIEWER
	case s.Courted:
		return pb.MinorFate_MINOR_FATE_JOINED_OTHER
	}
	return pb.MinorFate_MINOR_FATE_GONE
}

func compareMinors(a, b *pb.MinorNation) int { return cmp.Compare(a.GetNation(), b.GetNation()) }

func equalMinors(a, b *pb.MinorNation) bool { return proto.Equal(a, b) } // There are few.

// minorsDelta returns the entries that changed, or nil. No entry ever goes.
func minorsDelta(before, now []*pb.MinorNation) []*pb.MinorNation {
	changed, _ := changes(before, now, compareMinors, equalMinors)
	return changed
}
