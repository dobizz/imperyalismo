package vision

import (
	"cmp"
	"iter"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
)

// Vassals says who is whose vassal and who was annexed by whom. All of it is public.
type Vassals interface {
	Vassals() []diplomacy.Vassal
	Annexed() iter.Seq[diplomacy.Annexed]
	// Revision changes whenever one of these does.
	Revision() uint64
}

// readVassals makes the part about vassals and annexed nations, if one of them may have changed. All views share it. No
// minor nation has a part in it, so there is no name in it that a player may not know.
func (v *Vision) readVassals() {
	if v.books.Vassals == nil || v.vassalRevision == v.books.Vassals.Revision()+1 {
		return
	}
	v.vassalRevision = v.books.Vassals.Revision() + 1
	if now := v.viewVassals(); !proto.Equal(v.vassalages, now) {
		v.vassalages = now
	}
}

// viewVassals returns nil if there is nothing to tell.
//
//nolint:gosec // Ticks have 32 bits for 27 years.
func (v *Vision) viewVassals() *pb.Vassalages {
	list := &pb.Vassalages{}
	for _, x := range v.books.Vassals.Vassals() {
		list.Vassals = append(list.Vassals, &pb.Vassal{
			Nation: v.nationKey(x.Nation), Overlord: v.nationKey(x.Overlord),
			SinceTick: uint32(x.Since), AnnexableTick: uint32(x.Annexable),
		})
	}
	for x := range v.books.Vassals.Annexed() {
		list.Annexed = append(list.Annexed, &pb.AnnexedNation{
			Nation: v.nationKey(x.Nation), By: v.nationKey(x.By), Tick: uint32(x.Tick), VassalSinceTick: uint32(x.Since),
		})
	}
	if len(list.Vassals)+len(list.Annexed) == 0 {
		return nil
	}
	slices.SortFunc(list.Vassals, func(a, b *pb.Vassal) int { return cmp.Compare(a.GetNation(), b.GetNation()) })
	slices.SortFunc(list.Annexed, func(a, b *pb.AnnexedNation) int { return cmp.Compare(a.GetNation(), b.GetNation()) })
	return list
}

// vassalDelta returns what a delta says: nothing if it is the same, and otherwise all of it.
func vassalDelta(before, now *pb.Vassalages) *pb.Vassalages {
	switch {
	case before == now:
		return nil
	case now == nil:
		return &pb.Vassalages{}
	}
	return now
}
