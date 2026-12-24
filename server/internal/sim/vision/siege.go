package vision

import (
	"cmp"
	"iter"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Sieges says how far the sieges of towns have got.
type Sieges interface {
	// Sieges iterates over all of them, by province and then besieger. It is secret.
	Sieges() iter.Seq[world.Siege]
}

// readSieges gives each nation the sieges of the towns that it holds, and its own of others. Nobody else is told
// anything. The holder is that of the last update.
func (v *Vision) readSieges() {
	lists := make([][]*pb.Siege, len(v.nations))
	if v.books.Sieges != nil {
		for x := range v.books.Sieges.Sieges() {
			p, ok := v.world.Province(x.Province)
			if !ok || int(x.Province) >= len(v.state.owners) {
				continue
			}
			holder := v.holder(x.Province)
			siege := &pb.Siege{
				Province: p.Key, Besieger: v.nationKey(x.Besieger),
				Progress: uint32(x.Progress), Needed: uint32(x.Needed), //nolint:gosec // Far below 32 bits.
				Pace: uint32(x.Pace), //nolint:gosec // At most 100.
			}
			if v.sightOf(holder) != nil {
				lists[holder] = append(lists[holder], siege)
			}
			if x.Besieger != holder && v.sightOf(x.Besieger) != nil {
				lists[x.Besieger] = append(lists[x.Besieger], siege)
			}
		}
	}
	for id, s := range v.nations {
		if s == nil {
			continue
		}
		slices.SortFunc(lists[id], compareViewSieges)
		if !slices.EqualFunc(s.sieges, lists[id], equalSiege) {
			s.sieges = lists[id]
		}
	}
}

// holder returns who held the town of a province at the last update.
func (v *Vision) holder(id world.ProvinceID) world.NationID {
	if occupier := v.state.occupiers[id]; occupier != 0 {
		return occupier
	}
	return v.state.owners[id]
}

// KnownOccupier returns who occupied the town of a province when the nation last saw its hex, or 0 for nobody or if
// it has never seen it. It says nothing that is not in the view.
func (v *Vision) KnownOccupier(nation world.NationID, province world.ProvinceID) world.NationID {
	s := v.sightOf(nation)
	if s == nil || int(province) >= len(v.townHexes) {
		return 0
	}
	i := v.townHexes[province]
	if i < 0 || s.level(i) == Unexplored {
		return 0
	}
	return v.known(s, i).occupier
}

func compareViewSieges(a, b *pb.Siege) int {
	return cmp.Or(cmp.Compare(a.GetProvince(), b.GetProvince()), cmp.Compare(a.GetBesieger(), b.GetBesieger()))
}

func equalSiege(a, b *pb.Siege) bool {
	return compareViewSieges(a, b) == 0 && a.GetProgress() == b.GetProgress() && a.GetNeeded() == b.GetNeeded() &&
		a.GetPace() == b.GetPace()
}

// siegeDelta returns what turns the sieges of one view into those of another, or nil if they are the same.
func siegeDelta(before, now []*pb.Siege) *pb.SiegeDelta {
	d := &pb.SiegeDelta{}
	var gone []*pb.Siege
	d.Sieges, gone = changes(before, now, compareViewSieges, equalSiege)
	for _, s := range gone {
		d.Removed = append(d.Removed, &pb.Siege{Province: s.GetProvince(), Besieger: s.GetBesieger()})
	}
	if proto.Size(d) == 0 {
		return nil
	}
	return d
}

// onlyGoneSieges returns the part of a delta that says what is no longer there.
func onlyGoneSieges(d *pb.SiegeDelta) *pb.SiegeDelta {
	if d == nil {
		return nil
	}
	return &pb.SiegeDelta{Removed: d.GetRemoved()}
}
