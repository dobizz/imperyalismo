package vision

import (
	"cmp"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Duties says what the pacts of each nation mean for it. All of it is secret to other nations.
type Duties interface {
	// Bonds returns the pacts of a nation, and what is left of those that it broke itself.
	Bonds(nation world.NationID) []diplomacy.Bond
	// Notices returns the notices of war that a nation has received and given.
	Notices(nation world.NationID) []diplomacy.Notice
	// Calls returns the calls to arms that a nation has received and sent.
	Calls(nation world.NationID) []diplomacy.Call
	// Revision changes whenever one of these does.
	Revision() uint64
}

// The numbers of these in package diplomacy are its own business, so each has its place here.
var viewPacts = [...]pb.PactKind{
	diplomacy.NoPact:            pb.PactKind_PACT_KIND_UNSPECIFIED,
	diplomacy.PactNonAggression: pb.PactKind_PACT_KIND_NON_AGGRESSION,
	diplomacy.PactDefensive:     pb.PactKind_PACT_KIND_DEFENSIVE,
	diplomacy.PactAlliance:      pb.PactKind_PACT_KIND_ALLIANCE,
}

// readObligations makes the part about pacts, notices and calls of every view, if one of them has changed.
func (v *Vision) readObligations() {
	if v.books.Duties == nil || v.dutyRevision == v.books.Duties.Revision()+1 {
		return
	}
	v.dutyRevision = v.books.Duties.Revision() + 1
	for id, s := range v.nations {
		if s == nil || s.minor {
			continue
		}
		if now := v.viewObligations(world.NationID(id)); !proto.Equal(s.obligations, now) { //nolint:gosec // An index.
			s.obligations = now
		}
	}
}

// viewObligations returns what a nation may know, or nil if there is nothing.
//
//nolint:gosec // Ticks have 32 bits for 27 years.
func (v *Vision) viewObligations(nation world.NationID) *pb.Obligations {
	o := &pb.Obligations{}
	for _, b := range v.books.Duties.Bonds(nation) {
		o.Pacts = append(o.Pacts, &pb.Pact{
			Nation: v.nationKey(b.Other), Kind: viewPacts[b.Level], NoticeTicks: uint32(b.Notice), UntilTick: uint32(b.Until),
		})
	}
	for _, n := range v.books.Duties.Notices(nation) {
		notice := &pb.WarNotice{Nation: v.nationKey(n.Nation), StartTick: uint32(n.Start)}
		if n.Nation == nation {
			notice.Nation, notice.Given = v.nationKey(n.Other), true
		}
		o.Notices = append(o.Notices, notice)
	}
	for _, c := range v.books.Duties.Calls(nation) {
		call := &pb.CallToWar{Nation: v.nationKey(c.Called), Enemy: v.nationKey(c.Enemy), UntilTick: uint32(c.Until)}
		if c.Called == nation { // The caller is not told whether the call binds: that would tell of a pact with the enemy.
			call.Nation, call.Received, call.Binding = v.nationKey(c.Caller), true, c.Binding
		}
		o.Calls = append(o.Calls, call)
	}
	if len(o.Pacts)+len(o.Notices)+len(o.Calls) == 0 {
		return nil
	}
	// The order of the IDs would tell nothing, but the keys are what the client has.
	slices.SortFunc(o.Pacts, func(a, b *pb.Pact) int { return cmp.Compare(a.GetNation(), b.GetNation()) })
	slices.SortFunc(o.Notices, func(a, b *pb.WarNotice) int {
		return cmp.Or(cmp.Compare(a.GetNation(), b.GetNation()), compareBools(a.GetGiven(), b.GetGiven()))
	})
	slices.SortFunc(o.Calls, func(a, b *pb.CallToWar) int {
		return cmp.Or(
			cmp.Compare(a.GetNation(), b.GetNation()), cmp.Compare(a.GetEnemy(), b.GetEnemy()),
			compareBools(a.GetReceived(), b.GetReceived()),
		)
	})
	return o
}

// compareBools puts false first.
func compareBools(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}

// obligationsDelta returns what a delta says: nothing if it is the same, and otherwise all of it.
func obligationsDelta(before, now *pb.Obligations) *pb.Obligations {
	switch {
	case before == now:
		return nil
	case now == nil:
		return &pb.Obligations{}
	}
	return now
}
