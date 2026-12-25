package vision

import (
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// fakePeace answers what a test sets, for one nation at a time.
type fakePeace struct {
	scores   map[world.NationID][]diplomacy.Score
	sheets   map[world.NationID][]diplomacy.Sheet
	revision uint64
	asked    int
}

func (f *fakePeace) Scores(n world.NationID) []diplomacy.Score {
	f.asked++
	return f.scores[n]
}

func (f *fakePeace) OpenFrom(_, enemy world.NationID) kernel.Tick { return kernel.Tick(100 * enemy) }
func (f *fakePeace) Sheets(n world.NationID) []diplomacy.Sheet    { return f.sheets[n] }
func (f *fakePeace) Revision() uint64                             { return f.revision }

// Each side of a war is told its points, and the conferences that the book gives it, in the snapshot and in deltas.
func TestPeaceTalks(t *testing.T) {
	w := worldtest.New()
	v := start(w, ranges(1))
	peace := &fakePeace{}
	v.books.Peace = peace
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
			if now := snapshot(t, v, n).GetPeaceTalks(); !proto.Equal(now, clients[n].peace) {
				t.Fatalf("nation %d has %v, a snapshot %v", n, clients[n].peace, now)
			}
		}
	}
	next()
	if clients[1].peace != nil {
		t.Fatalf("without wars: %v", clients[1].peace)
	}

	var province world.Province
	for p := range w.Provinces() {
		if p.Owner == 1 {
			province = p
		}
	}
	peace.scores = map[world.NationID][]diplomacy.Score{
		1: {{Enemy: 4, Own: 1}, {Enemy: 2, Own: 3, Other: 40}},
		2: {{Enemy: 1, Own: 40, Other: 3}},
	}
	sheet := diplomacy.Sheet{Enemy: 1, End: 90, Revision: 7, Parties: []diplomacy.SheetParty{
		{Nation: 4},
		{
			Nation: 2, Money: diplomacy.SheetMoney{Amount: 5000, Cost: 1, Granted: true},
			Provinces: []diplomacy.SheetProvince{{Province: province.ID, Cost: 20, Granted: true, Silent: true}},
		},
	}}
	// Nation 3 has no war, so nothing goes to it whatever the book says.
	peace.sheets = map[world.NationID][]diplomacy.Sheet{1: {{Enemy: 4, End: 80}, sheet}, 3: {sheet}}
	peace.revision++
	next()
	want := &pb.PeaceTalks{
		Points: []*pb.WarPoints{
			{Nation: "nation_b", Own: 3, Other: 40, OpenTick: 200}, {Nation: "nation_d", Own: 1, OpenTick: 400},
		},
		Conferences: []*pb.PeaceConference{
			{Nation: "nation_a", EndTick: 90, Revision: 7, Parties: []*pb.ConferenceParty{
				{
					Nation: "nation_b", Money: 5000, MoneyCost: 1, MoneyGranted: true,
					Provinces: []*pb.ProvinceDemand{{Province: province.Key, Cost: 20, Granted: true, GrantedBySilence: true}},
				},
				{Nation: "nation_d"},
			}},
			{Nation: "nation_d", EndTick: 80},
		},
	}
	if got := clients[1].peace; !proto.Equal(got, want) {
		t.Errorf("nation 1 has %v, want %v", got, want)
	}
	if got := clients[2].peace; len(got.GetPoints()) != 1 || len(got.GetConferences()) != 0 {
		t.Errorf("nation 2 has %v", got)
	}
	if clients[3].peace != nil {
		t.Errorf("nation 3 has %v", clients[3].peace)
	}
	asked := peace.asked
	next()
	if peace.asked != asked {
		t.Error("it looks again though nothing changed")
	}
	peace.revision++ // Something of others changed: the clients would complain about a message.
	next()
	peace.scores = nil
	peace.revision++
	next()
	if clients[1].peace != nil {
		t.Errorf("in the end: %v", clients[1].peace)
	}
}
