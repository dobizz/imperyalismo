package vision

import (
	"cmp"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Peace says how the wars of each nation stand, and which conferences it may know of. All of it is secret to others.
type Peace interface {
	// Scores returns the points of both sides in each war of a nation.
	Scores(nation world.NationID) []diplomacy.Score
	// OpenFrom returns when a nation can open a conference on an enemy, as far as time goes.
	OpenFrom(nation, enemy world.NationID) kernel.Tick
	// Sheets returns the conferences on a nation and on its enemies, as it may know them.
	Sheets(nation world.NationID) []diplomacy.Sheet
	// Revision changes whenever one of these does.
	Revision() uint64
}

// readPeace makes the part about points and conferences of every view, if one of them has changed.
func (v *Vision) readPeace() {
	if v.books.Peace == nil || v.peaceRevision == v.books.Peace.Revision()+1 {
		return
	}
	v.peaceRevision = v.books.Peace.Revision() + 1
	for id, s := range v.nations {
		if s == nil || s.minor {
			continue
		}
		if now := v.viewPeace(world.NationID(id)); !proto.Equal(s.peace, now) { //nolint:gosec // An index.
			s.peace = now
		}
	}
}

// viewPeace returns what a nation may know, or nil if it has no war.
//
//nolint:gosec // Ticks have 32 bits for 27 years, and points and costs are small.
func (v *Vision) viewPeace(nation world.NationID) *pb.PeaceTalks {
	talks := &pb.PeaceTalks{}
	for _, s := range v.books.Peace.Scores(nation) {
		talks.Points = append(talks.Points, &pb.WarPoints{
			Nation: v.nationKey(s.Enemy), Own: uint32(s.Own), Other: uint32(s.Other),
			OpenTick: uint32(v.books.Peace.OpenFrom(nation, s.Enemy)),
		})
	}
	if len(talks.Points) == 0 { // Conferences are only on the sides of a war.
		return nil
	}
	for _, sheet := range v.books.Peace.Sheets(nation) {
		c := &pb.PeaceConference{
			Nation: v.nationKey(sheet.Enemy), EndTick: uint32(sheet.End), Revision: uint32(sheet.Revision),
		}
		for _, p := range sheet.Parties {
			party := &pb.ConferenceParty{
				Nation: v.nationKey(p.Nation), Money: int64(p.Money.Amount), MoneyCost: uint32(p.Money.Cost),
				MoneyGranted: p.Money.Granted,
			}
			for _, d := range p.Provinces {
				at, _ := v.world.Province(d.Province)
				party.Provinces = append(party.Provinces, &pb.ProvinceDemand{
					Province: at.Key, Cost: uint32(d.Cost), Granted: d.Granted, GrantedBySilence: d.Silent,
				})
			}
			c.Parties = append(c.Parties, party)
		}
		slices.SortFunc(c.Parties, func(a, b *pb.ConferenceParty) int { return cmp.Compare(a.GetNation(), b.GetNation()) })
		talks.Conferences = append(talks.Conferences, c)
	}
	slices.SortFunc(talks.Points, func(a, b *pb.WarPoints) int { return cmp.Compare(a.GetNation(), b.GetNation()) })
	slices.SortFunc(talks.Conferences, func(a, b *pb.PeaceConference) int { return cmp.Compare(a.GetNation(), b.GetNation()) })
	return talks
}

// peaceDelta returns what a delta says: nothing if it is the same, and otherwise all of it.
func peaceDelta(before, now *pb.PeaceTalks) *pb.PeaceTalks {
	switch {
	case before == now:
		return nil
	case now == nil:
		return &pb.PeaceTalks{}
	}
	return now
}
