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

// fakeDuties answers what a test sets, for one nation at a time.
type fakeDuties struct {
	bonds    map[world.NationID][]diplomacy.Bond
	notices  map[world.NationID][]diplomacy.Notice
	calls    map[world.NationID][]diplomacy.Call
	revision uint64
	asked    int
}

func (f *fakeDuties) Bonds(n world.NationID) []diplomacy.Bond {
	f.asked++
	return f.bonds[n]
}
func (f *fakeDuties) Notices(n world.NationID) []diplomacy.Notice { return f.notices[n] }
func (f *fakeDuties) Calls(n world.NationID) []diplomacy.Call     { return f.calls[n] }
func (f *fakeDuties) Revision() uint64                            { return f.revision }

// Each nation is told its own pacts, notices and calls, in the snapshot and in deltas, and the caller not whether the
// call binds.
func TestObligations(t *testing.T) {
	w := worldtest.New()
	v := start(w, ranges(1))
	duties := &fakeDuties{}
	v.books.Duties = duties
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
			if now := snapshot(t, v, n).GetObligations(); !proto.Equal(now, clients[n].obligations) {
				t.Fatalf("nation %d has %v, a snapshot %v", n, clients[n].obligations, now)
			}
		}
	}
	next()
	if clients[1].obligations != nil {
		t.Fatalf("without pacts: %v", clients[1].obligations)
	}

	duties.bonds = map[world.NationID][]diplomacy.Bond{
		1: {{Other: 4, Until: 70}, {Other: 2, Level: diplomacy.PactAlliance, Notice: 50}},
	}
	received, given := diplomacy.Notice{Nation: 3, Other: 1, Start: 60}, diplomacy.Notice{Nation: 1, Other: 3, Start: 65}
	duties.notices = map[world.NationID][]diplomacy.Notice{1: {given, received}, 3: {given, received}}
	call := diplomacy.Call{Caller: 2, Called: 1, Enemy: 4, Until: 80, Binding: true}
	sent := diplomacy.Call{Caller: 1, Called: 2, Enemy: 4, Until: 81, Binding: true}
	third := diplomacy.Call{Caller: 1, Called: 2, Enemy: 3, Until: 82}
	duties.calls = map[world.NationID][]diplomacy.Call{1: {call, sent, third}, 2: {call, sent, third}}
	duties.revision++
	next()
	want := &pb.Obligations{
		Pacts: []*pb.Pact{
			{Nation: "nation_b", Kind: pb.PactKind_PACT_KIND_ALLIANCE, NoticeTicks: 50},
			{Nation: "nation_d", UntilTick: 70},
		},
		Notices: []*pb.WarNotice{{Nation: "nation_c", StartTick: 60}, {Nation: "nation_c", Given: true, StartTick: 65}},
		Calls: []*pb.CallToWar{
			{Nation: "nation_b", Enemy: "nation_c", UntilTick: 82},
			{Nation: "nation_b", Enemy: "nation_d", UntilTick: 81},
			{Nation: "nation_b", Enemy: "nation_d", UntilTick: 80, Received: true, Binding: true},
		},
	}
	if got := clients[1].obligations; !proto.Equal(got, want) {
		t.Errorf("nation 1 has %v, want %v", got, want)
	}
	if got := clients[3].obligations; len(got.GetNotices()) != 2 || len(got.GetPacts())+len(got.GetCalls()) != 0 {
		t.Errorf("nation 3 has %v", got)
	}
	if clients[4].obligations != nil {
		t.Errorf("nation 4 has %v", clients[4].obligations)
	}
	asked := duties.asked
	next()
	if duties.asked != asked {
		t.Error("it looks again though nothing changed")
	}
	duties.revision++ // Something of others changed: the clients would complain about a message.
	next()
	duties.bonds, duties.notices, duties.calls = nil, nil, nil
	duties.revision++
	next()
	if clients[1].obligations != nil {
		t.Errorf("in the end: %v", clients[1].obligations)
	}
}

func TestCompareBools(t *testing.T) {
	if compareBools(false, true) != -1 || compareBools(true, false) != 1 || compareBools(true, true) != 0 {
		t.Error("false does not come first")
	}
}
