package vision

import (
	"cmp"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/events"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Events says what each nation may know of the historical events of the match. Who may know of one is decided in
// [events.Events.Happened].
type Events interface {
	// Questions returns the events that wait for a choice of the nation. That they do is secret to others.
	Questions(nation world.NationID) []events.Question
	Happened(nation world.NationID) []events.Occurrence
	// Revision changes whenever one of these does.
	Revision() uint64
}

// readEvents makes the part about historical events of every view, if anything about them has changed.
func (v *Vision) readEvents() {
	if v.books.Events == nil || v.eventRevision == v.books.Events.Revision()+1 {
		return
	}
	v.eventRevision = v.books.Events.Revision() + 1
	for id, s := range v.nations {
		if s == nil || s.minor {
			continue
		}
		if now := v.viewEvents(world.NationID(id)); !proto.Equal(s.events, now) { //nolint:gosec // An index.
			s.events = now
		}
	}
}

// viewEvents returns what a nation may know, or nil if there is nothing.
//
//nolint:gosec // Ticks have 32 bits for 27 years.
func (v *Vision) viewEvents(nation world.NationID) *pb.HistoricalEvents {
	view := &pb.HistoricalEvents{}
	for _, x := range v.books.Events.Happened(nation) {
		view.Happened = append(view.Happened, &pb.HistoricalEvent{
			Event: x.Event.Key, Tick: uint32(x.Tick), Choice: x.Answer, ByDefault: x.ByDefault,
		})
	}
	for _, x := range v.books.Events.Questions(nation) {
		q := &pb.EventQuestion{
			Event: x.Event.Key, DefaultChoice: x.Event.Default, AskedTick: uint32(x.Asked), DeadlineTick: uint32(x.Deadline),
		}
		for _, c := range x.Event.Choices {
			q.Choices = append(q.Choices, c.Key)
		}
		view.Questions = append(view.Questions, q)
	}
	if len(view.Happened) == 0 { // Whoever is asked knows that it happened.
		return nil
	}
	slices.SortFunc(view.Happened, func(a, b *pb.HistoricalEvent) int {
		return cmp.Or(cmp.Compare(a.GetTick(), b.GetTick()), cmp.Compare(a.GetEvent(), b.GetEvent()))
	})
	slices.SortFunc(view.Questions, func(a, b *pb.EventQuestion) int {
		return cmp.Or(cmp.Compare(a.GetDeadlineTick(), b.GetDeadlineTick()), cmp.Compare(a.GetEvent(), b.GetEvent()))
	})
	return view
}

// history writes about the historical events that the view shows.
func (c *chronicle) history() {
	old, now := c.old.events, c.now.events
	if old == now {
		return
	}
	asked := func(e *pb.HistoricalEvents, key string) *pb.EventQuestion {
		if i := slices.IndexFunc(e.GetQuestions(), func(q *pb.EventQuestion) bool { return q.GetEvent() == key }); i >= 0 {
			return e.GetQuestions()[i]
		}
		return nil
	}
	for _, x := range now.GetHappened() {
		key := x.GetEvent()
		before, after := asked(old, key), asked(now, key)
		c.last(before != nil, after != nil, About{Kind: HistoryQuestion, Thing: key})
		switch {
		case before != nil && after == nil && x.GetChoice() != "":
			decided := About{Kind: HistoryDecided, Thing: key, Reason: ChosenByUs}
			decided.Topic = uint8(slices.Index(before.GetChoices(), x.GetChoice()) + 1) //nolint:gosec // There are few choices.
			if x.GetByDefault() {
				decided.Reason = ByDefault
			}
			c.note(decided)
		case before == nil && after == nil && !slices.ContainsFunc(old.GetHappened(), func(o *pb.HistoricalEvent) bool {
			return o.GetEvent() == key && o.GetTick() == x.GetTick()
		}):
			c.note(About{Kind: HistoryHappened, Thing: key})
		}
	}
}
