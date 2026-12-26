package vision

import (
	"iter"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// fakeVassals answers what a test sets.
type fakeVassals struct {
	vassals  []diplomacy.Vassal
	annexed  []diplomacy.Annexed
	revision uint64
	asked    int
}

func (f *fakeVassals) Vassals() []diplomacy.Vassal {
	f.asked++
	return f.vassals
}

func (f *fakeVassals) Annexed() iter.Seq[diplomacy.Annexed] { return slices.Values(f.annexed) }
func (f *fakeVassals) Revision() uint64                     { return f.revision }

// Everybody is told who is whose vassal and who was annexed, in the snapshot and in deltas.
func TestVassalsInViews(t *testing.T) {
	v := start(worldtest.New(), ranges(1))
	book := &fakeVassals{}
	v.books.Vassals = book
	clients := map[world.NationID]*connection{1: connect(t, v, 1), 2: connect(t, v, 2), 4: connect(t, v, 4)}
	tick := kernel.Tick(0)
	next := func(want *pb.Vassalages) {
		t.Helper()
		tick++
		v.Update(tick)
		for n, c := range clients {
			c.receive(t)
			if now := snapshot(t, v, n).GetVassalages(); !proto.Equal(now, want) || !proto.Equal(c.vassalages, want) {
				t.Fatalf("nation %d has %v and in a snapshot %v, want %v", n, c.vassalages, now, want)
			}
		}
	}
	next(nil)
	book.vassals = []diplomacy.Vassal{{Nation: 3, Overlord: 1, Since: 5, Annexable: 105}, {Nation: 2, Overlord: 1, Since: 6, Annexable: 106}}
	book.annexed = []diplomacy.Annexed{{Nation: 5, By: 2, Tick: 90, Since: 7}, {Nation: 4, By: 2, Tick: 91, Since: 8}}
	book.revision++
	want := &pb.Vassalages{
		Vassals: []*pb.Vassal{
			{Nation: "nation_b", Overlord: "nation_a", SinceTick: 6, AnnexableTick: 106},
			{Nation: "nation_c", Overlord: "nation_a", SinceTick: 5, AnnexableTick: 105},
		},
		Annexed: []*pb.AnnexedNation{
			{Nation: "nation_d", By: "nation_b", Tick: 91, VassalSinceTick: 8},
			{Nation: "nation_e", By: "nation_b", Tick: 90, VassalSinceTick: 7},
		},
	}
	next(want)
	asked := book.asked
	next(want)
	if book.asked != asked {
		t.Error("it looks again though nothing changed")
	}
	book.revision++ // Something secret changed: the clients would complain about a message.
	next(want)
	book.vassals, book.annexed = nil, nil
	book.revision++
	next(nil)
}
