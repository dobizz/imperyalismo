package vision

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/events"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

type fakeEvents struct {
	questions map[world.NationID][]events.Question
	happened  map[world.NationID][]events.Occurrence
	revision  uint64
}

func (f *fakeEvents) Questions(n world.NationID) []events.Question  { return f.questions[n] }
func (f *fakeEvents) Happened(n world.NationID) []events.Occurrence { return f.happened[n] }
func (f *fakeEvents) Revision() uint64                              { return f.revision }

// Each nation sees its own events, in snapshots and in deltas, and only the keys of the content.
func TestHistoricalEventsInViews(t *testing.T) {
	t.Parallel()
	v := start(worldtest.New(), ranges(1))
	event := func(key string) content.Event {
		return content.Event{Header: content.Header{Key: key}, Default: "no", Choices: []content.Choice{{Key: "yes"}, {Key: "no"}}}
	}
	book := &fakeEvents{questions: map[world.NationID][]events.Question{}, happened: map[world.NationID][]events.Occurrence{}}
	v.books.Events = book
	clients := map[world.NationID]*connection{1: connect(t, v, 1), 2: connect(t, v, 2), 3: connect(t, v, 3)}
	tick := kernel.Tick(0)
	next := func(want map[world.NationID]*pb.HistoricalEvents) {
		t.Helper()
		tick++
		book.revision++
		v.Update(tick)
		for n, c := range clients {
			c.receive(t)
			if now := snapshot(t, v, n).GetHistoricalEvents(); !proto.Equal(now, want[n]) || !proto.Equal(c.events, want[n]) {
				t.Fatalf("nation %d has %v and in a snapshot %v, want %v", n, c.events, now, want[n])
			}
		}
	}
	next(nil)
	// The view has the oldest event first, and the question with the least time left.
	book.happened[1] = []events.Occurrence{
		{Event: event("a"), Tick: 9}, {Event: event("b"), Tick: 5}, {Event: event("c"), Tick: 9}, {Event: event("d"), Tick: 5, Answer: "no", ByDefault: true},
	}
	book.questions[1] = []events.Question{
		{Event: event("a"), Asked: 9, Deadline: 30}, {Event: event("b"), Asked: 5, Deadline: 20}, {Event: event("c"), Asked: 9, Deadline: 20},
	}
	book.happened[2] = []events.Occurrence{{Event: event("b"), Tick: 6}}
	question := func(key string, asked, deadline uint32) *pb.EventQuestion {
		return &pb.EventQuestion{Event: key, Choices: []string{"yes", "no"}, DefaultChoice: "no", AskedTick: asked, DeadlineTick: deadline}
	}
	want := map[world.NationID]*pb.HistoricalEvents{
		1: {
			Questions: []*pb.EventQuestion{question("b", 5, 20), question("c", 9, 20), question("a", 9, 30)},
			Happened: []*pb.HistoricalEvent{
				{Event: "b", Tick: 5}, {Event: "d", Tick: 5, Choice: "no", ByDefault: true}, {Event: "a", Tick: 9}, {Event: "c", Tick: 9},
			},
		},
		2: {Happened: []*pb.HistoricalEvent{{Event: "b", Tick: 6}}},
	}
	next(want)
	next(want) // Nothing has changed, so receive wants nothing about events.
	book.questions[1], book.happened[1] = nil, []events.Occurrence{{Event: event("b"), Tick: 5, Answer: "yes"}}
	want[1] = &pb.HistoricalEvents{Happened: []*pb.HistoricalEvent{{Event: "b", Tick: 5, Choice: "yes"}}}
	next(want)
}
