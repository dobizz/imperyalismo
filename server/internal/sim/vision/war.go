package vision

import (
	"cmp"
	"iter"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Wars says who is at war, and what each nation may know of its own truces and causes.
type Wars interface {
	// All iterates over the wars, which are public.
	All() iter.Seq[diplomacy.War]
	Truces(nation world.NationID, tick kernel.Tick) []diplomacy.Truce
	// Causes returns a bit for each nation against which the nation has a cause, from what owner says that it
	// knows.
	Causes(tick kernel.Tick, nation world.NationID, owner diplomacy.KnownOwner) uint64
	// TransferAfter is how long an occupation lasts until the province changes hands.
	TransferAfter() kernel.Tick
	// Revision changes whenever a war or a truce does.
	Revision() uint64
}

// warStamp is what the warfare of one view was made from.
type warStamp struct {
	revision, causes, minors uint64
}

// readWarfare makes the part about wars of every view. It is made again only when the wars, the truces or the
// causes of the nation changed.
func (v *Vision) readWarfare() {
	if v.books.Wars == nil {
		return
	}
	var wars []*pb.War // Made once for all nations, when one needs it.
	for id, s := range v.nations {
		if s == nil || s.minor {
			continue
		}
		nation := world.NationID(id) //nolint:gosec // An index.
		stamp := warStamp{v.books.Wars.Revision(), v.books.Wars.Causes(v.tick, nation, func(p world.ProvinceID) (world.NationID, bool) {
			return v.KnownOwner(nation, p)
		}), v.minorRevision}
		if s.warStamp == stamp && s.warfareRead {
			continue
		}
		s.warStamp, s.warfareRead = stamp, true
		if wars == nil {
			wars = v.viewWars()
		}
		now := &pb.Warfare{Wars: v.knownWars(nation, wars)}
		for _, t := range v.books.Wars.Truces(nation, v.tick) {
			//nolint:gosec // Ticks have 32 bits for 27 years.
			now.Truces = append(now.Truces, &pb.Truce{Nation: v.nationKey(t.Other), UntilTick: uint32(t.Until)})
		}
		slices.SortFunc(now.Truces, func(a, b *pb.Truce) int { return cmp.Compare(a.GetNation(), b.GetNation()) })
		for other := range v.nations {
			if stamp.causes&(1<<other) != 0 {
				now.Causes = append(now.Causes, v.nationKey(world.NationID(other))) //nolint:gosec // An index.
			}
		}
		slices.SortFunc(now.Causes, strings.Compare)
		if len(now.Wars)+len(now.Truces)+len(now.Causes) == 0 {
			now = nil
		}
		if !proto.Equal(s.warfare, now) {
			s.warfare = now
		}
	}
}

// knownWars leaves out the wars with minor nations that a nation does not know of. The wars are those of viewWars, so
// their order is that of the book.
func (v *Vision) knownWars(nation world.NationID, wars []*pb.War) []*pb.War {
	var hidden []int
	i := 0
	for w := range v.books.Wars.All() {
		if v.hides(nation, w.Aggressor) || v.hides(nation, w.Defender) {
			hidden = append(hidden, i)
		}
		i++
	}
	if len(hidden) == 0 {
		return wars
	}
	known := []*pb.War{}
	for i, w := range wars {
		if !slices.Contains(hidden, i) {
			known = append(known, w)
		}
	}
	return known
}

func (v *Vision) viewWars() []*pb.War {
	list := []*pb.War{}
	for w := range v.books.Wars.All() {
		list = append(list, &pb.War{
			Aggressor: v.nationKey(w.Aggressor), Defender: v.nationKey(w.Defender),
			SinceTick: uint32(w.Since), WithCause: w.Caused, //nolint:gosec // Ticks have 32 bits for 27 years.
		})
	}
	return list
}

// warfareDelta returns what a delta says about wars: nothing if it is the same, and otherwise all of it.
func warfareDelta(before, now *pb.Warfare) *pb.Warfare {
	switch {
	case before == now:
		return nil
	case now == nil:
		return &pb.Warfare{}
	}
	return now
}

// readOccupations gives each nation the occupations in which it is the owner or the occupier. Nobody else is told,
// though whoever sees the town sees its occupier.
func (v *Vision) readOccupations() {
	if v.books.Wars == nil {
		return
	}
	lists := make([][]*pb.Occupation, len(v.nations))
	for _, id := range v.world.Occupied() {
		p, _ := v.world.Province(id)
		transfer := uint32(p.Since + v.books.Wars.TransferAfter()) //nolint:gosec // Ticks have 32 bits for 27 years.
		if v.sightOf(p.Owner) != nil {
			lists[p.Owner] = append(lists[p.Owner], &pb.Occupation{
				Province: p.Key, Nation: v.nationKey(p.Occupier), TransferTick: transfer,
			})
		}
		if v.sightOf(p.Occupier) != nil {
			lists[p.Occupier] = append(lists[p.Occupier], &pb.Occupation{
				Province: p.Key, Nation: v.nationKey(p.Owner), Occupying: true, TransferTick: transfer,
			})
		}
	}
	for id, s := range v.nations {
		if s == nil || s.minor {
			continue
		}
		slices.SortFunc(lists[id], compareOccupations)
		if !slices.EqualFunc(s.occupations, lists[id], equalOccupations) {
			s.occupations = lists[id]
		}
	}
}

func compareOccupations(a, b *pb.Occupation) int {
	return cmp.Compare(a.GetProvince(), b.GetProvince())
}

func equalOccupations(a, b *pb.Occupation) bool { return proto.Equal(a, b) } // There are few.

// occupationDelta returns what turns one list of occupations into another, or nil if they are the same.
func occupationDelta(before, now []*pb.Occupation) *pb.OccupationDelta {
	d := &pb.OccupationDelta{}
	var gone []*pb.Occupation
	d.Occupations, gone = changes(before, now, compareOccupations, equalOccupations)
	for _, o := range gone {
		d.Removed = append(d.Removed, o.GetProvince())
	}
	if len(d.Occupations)+len(d.Removed) == 0 {
		return nil
	}
	return d
}

// onlyGoneOccupations returns the part of a delta that is not in a snapshot: what is gone, and the message around
// the lists.
func onlyGoneOccupations(d *pb.OccupationDelta) *pb.OccupationDelta {
	if d == nil {
		return nil
	}
	return &pb.OccupationDelta{Removed: d.Removed}
}
