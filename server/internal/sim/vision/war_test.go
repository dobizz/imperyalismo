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

// fakeWars holds the wars that a test wants, with what each nation has of truces and causes.
type fakeWars struct {
	wars     []diplomacy.War
	truces   map[world.NationID][]diplomacy.Truce
	causes   map[world.NationID]uint64
	revision uint64
}

func (f *fakeWars) All() iter.Seq[diplomacy.War] { return slices.Values(f.wars) }

func (f *fakeWars) Truces(n world.NationID, _ kernel.Tick) []diplomacy.Truce { return f.truces[n] }

func (f *fakeWars) Causes(_ kernel.Tick, n world.NationID, owner diplomacy.KnownOwner) uint64 {
	owner(1) // It may ask what the nation knows.
	return f.causes[n]
}

func (*fakeWars) TransferAfter() kernel.Tick { return 100 }

func (f *fakeWars) Revision() uint64 { return f.revision }

// Everybody is told the wars, and a nation alone its truces, causes and occupations. A feed carries what changes.
func TestWarfareAndOccupations(t *testing.T) {
	w := worldtest.New()
	id := w.Tile(at(0, 22)).Province // Of nation 2.
	addUnit(t, w, 1, at(0, 22))
	v := start(w, ranges(1))
	wars := &fakeWars{truces: map[world.NationID][]diplomacy.Truce{}, causes: map[world.NationID]uint64{}}
	v.books.Wars = wars

	feeds, clients := map[world.NationID]*Feed{}, map[world.NationID]*client{}
	for n := world.NationID(1); n <= 4; n++ {
		feeds[n], clients[n] = newFeed(t, v, n), &client{}
	}
	tick := kernel.Tick(0)
	next := func() {
		t.Helper()
		tick++
		v.Update(tick)
		for n, feed := range feeds {
			if err := clients[n].apply(feed.Next()); err != nil {
				t.Fatalf("nation %d: %v", n, err)
			}
			fresh := &client{}
			view := &pb.ServerMessage{Message: &pb.ServerMessage_ViewSnapshot{ViewSnapshot: snapshot(t, v, n)}}
			if err := fresh.apply(view); err != nil {
				t.Fatalf("nation %d: %v", n, err)
			}
			if !proto.Equal(fresh.warfare, clients[n].warfare) || len(fresh.occupations) != len(clients[n].occupations) {
				t.Fatalf("nation %d has %v and %v, a snapshot %v and %v",
					n, clients[n].warfare, clients[n].occupations, fresh.warfare, fresh.occupations)
			}
		}
	}
	next()
	if clients[1].warfare != nil || len(clients[1].occupations) != 0 {
		t.Fatalf("in peace: %v, %v", clients[1].warfare, clients[1].occupations)
	}

	wars.wars = []diplomacy.War{{Aggressor: 3, Defender: 2, Since: 1, Caused: true}}
	wars.truces[1] = []diplomacy.Truce{{Other: 4, Until: 50}, {Other: 2, Until: 60}}
	wars.causes[1] = 1<<3 | 1<<2
	wars.revision++
	next()
	got := clients[1].warfare
	want := &pb.War{Aggressor: "nation_c", Defender: "nation_b", SinceTick: 1, WithCause: true}
	if len(got.GetWars()) != 1 || !proto.Equal(got.GetWars()[0], want) ||
		!slices.Equal(got.GetCauses(), []string{"nation_b", "nation_c"}) ||
		len(got.GetTruces()) != 2 || got.GetTruces()[0].GetNation() != "nation_b" {
		t.Errorf("nation 1 has %v", got)
	}
	if other := clients[4].warfare; len(other.GetWars()) != 1 || len(other.GetCauses())+len(other.GetTruces()) != 0 {
		t.Errorf("nation 4 has %v", other)
	}
	next() // Nothing changes, so nothing is said.
	wars.revision++
	next() // And nothing is said twice.

	other := w.Tile(at(0, 21)).Province
	for p := range w.Provinces() {
		if !p.Sea && p.Owner == 2 && p.ID != id {
			other = p.ID
		}
	}
	occupy(t, w, id, 3)
	occupy(t, w, other, 3)
	next()
	owned, taken := clients[2].occupations, clients[3].occupations
	if len(owned) != 2 || len(taken) != 2 || len(clients[1].occupations) != 0 {
		t.Fatalf("occupations: %v, %v, %v", owned, taken, clients[1].occupations)
	}
	p, _ := w.Province(id)
	if o := owned[p.Key]; o.GetNation() != "nation_c" || o.GetOccupying() || o.GetTransferTick() != 101 {
		t.Errorf("the owner has %v", o)
	}
	if o := taken[p.Key]; o.GetNation() != "nation_b" || !o.GetOccupying() {
		t.Errorf("the occupier has %v", o)
	}
	occupy(t, w, other, 0)
	next()
	occupy(t, w, id, 0)
	wars.wars, wars.truces, wars.causes = nil, nil, nil
	wars.revision++
	next()
	if clients[2].warfare != nil || len(clients[2].occupations) != 0 {
		t.Errorf("after the war: %v, %v", clients[2].warfare, clients[2].occupations)
	}
}
