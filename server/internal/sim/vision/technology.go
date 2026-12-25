package vision

import (
	"cmp"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/tech"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// technologySource says what the technology part of the views was made from.
type technologySource struct {
	tech, economy, ledger uint64 // Revisions.
	year                  int64
}

// updateTechnology looks at the technology again if anything that it depends on has changed. Money and paper
// decide whether research goes on.
func (v *Vision) updateTechnology() {
	t := v.books.Tech
	if t == nil {
		return
	}
	source := technologySource{t.Revision(), v.books.Economy.Revision(), v.books.Ledger.Revision(), t.Year(v.tick)}
	if source == v.technologySource {
		return
	}
	v.technologySource = source
	for id, s := range v.nations {
		if s != nil && !s.minor {
			//nolint:gosec // An index.
			report := t.Report(v.books.Economy, v.books.Ledger, v.tick, world.NationID(id))
			// What is the same stays the same object, as in readBooks.
			if now := viewTechnology(report); !equalTechnology(s.technology, now) {
				s.technology = now
			}
		}
	}
}

var viewResearchWaits = [...]pb.WaitReason{
	tech.NoWait:              pb.WaitReason_WAIT_REASON_UNSPECIFIED,
	tech.WaitForTurn:         pb.WaitReason_WAIT_REASON_TURN,
	tech.WaitForYear:         pb.WaitReason_WAIT_REASON_YEAR,
	tech.WaitForPrerequisite: pb.WaitReason_WAIT_REASON_PREREQUISITE,
	tech.WaitForGoods:        pb.WaitReason_WAIT_REASON_RESOURCES,
	tech.WaitForCredit:       pb.WaitReason_WAIT_REASON_INSOLVENT,
}

// viewTechnology turns the report about a nation into what that nation sees. It is an allow-list too. The
// discount is all that it says about what others know.
//
//nolint:gosec // Ticks of work and percentages are small and never negative.
func viewTechnology(r tech.Report) *pb.Technology {
	t := &pb.Technology{Known: r.Known, Needed: uint32(r.Needed)}
	for _, q := range r.Queue {
		t.Queue = append(t.Queue, &pb.Research{
			Technology: q.Key, Done: uint32(q.Done), Wait: viewResearchWaits[q.Wait],
			MoneyLeft: int64(q.Left.Money), PaperLeft: int64(q.Left.Paper),
		})
	}
	for _, u := range r.Unknown {
		t.Unknown = append(t.Unknown, &pb.UnknownTechnology{
			Technology: u.Key, DiscountPercent: uint32(u.Discount), Done: uint32(u.Done),
			Money: int64(u.Price.Money), Paper: int64(u.Price.Paper),
		})
	}
	return t
}

func equalTechnology(a, b *pb.Technology) bool {
	return (a == nil) == (b == nil) && a.GetNeeded() == b.GetNeeded() && slices.Equal(a.GetKnown(), b.GetKnown()) &&
		slices.EqualFunc(a.GetQueue(), b.GetQueue(), equalResearch) &&
		slices.EqualFunc(a.GetUnknown(), b.GetUnknown(), equalUnknown)
}

func equalResearch(a, b *pb.Research) bool {
	return a.GetTechnology() == b.GetTechnology() && a.GetDone() == b.GetDone() && a.GetWait() == b.GetWait() &&
		a.GetMoneyLeft() == b.GetMoneyLeft() && a.GetPaperLeft() == b.GetPaperLeft()
}

func compareUnknown(a, b *pb.UnknownTechnology) int {
	return cmp.Compare(a.GetTechnology(), b.GetTechnology())
}

func equalUnknown(a, b *pb.UnknownTechnology) bool {
	return compareUnknown(a, b) == 0 && a.GetDiscountPercent() == b.GetDiscountPercent() && a.GetDone() == b.GetDone() &&
		a.GetMoney() == b.GetMoney() && a.GetPaper() == b.GetPaper()
}

// technologyDelta returns what turns one technology of a nation into another, or nil if they are the same.
// Nothing is ever forgotten, and how long research takes never changes.
func technologyDelta(before, now *pb.Technology) *pb.TechnologyDelta {
	if before == now {
		return nil
	}
	d := &pb.TechnologyDelta{}
	d.Learned, _ = changes(before.GetKnown(), now.GetKnown(), cmp.Compare[string], func(a, b string) bool { return a == b })
	if !slices.EqualFunc(before.GetQueue(), now.GetQueue(), equalResearch) {
		d.Queue = &pb.ResearchQueue{Entries: now.GetQueue()}
	}
	d.Unknown, _ = changes(before.GetUnknown(), now.GetUnknown(), compareUnknown, equalUnknown)
	if len(d.Learned) == 0 && d.Queue == nil && len(d.Unknown) == 0 { // It changed and changed back.
		return nil
	}
	return d
}

// onlyWrapped returns the part of a delta that is not in a snapshot: the queue has a message around it.
func onlyWrapped(d *pb.TechnologyDelta) *pb.TechnologyDelta {
	if d.GetQueue() == nil {
		return nil
	}
	return &pb.TechnologyDelta{Queue: &pb.ResearchQueue{}}
}
