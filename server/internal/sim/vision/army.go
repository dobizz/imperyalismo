package vision

import (
	"math/bits"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Armies says what each nation recruits and where its supply reaches.
type Armies interface {
	// Recruits returns the recruitment queue of a province of a nation.
	Recruits(nation world.NationID, at world.Province) []military.RecruitReport
	Harbour(province world.ProvinceID) bool
	// Terms returns what each unit takes that a nation would recruit now, by key.
	Terms(nation world.NationID) []military.Terms
	// Revision changes whenever one of these may, apart from what the economy and the ledger count.
	Revision() uint64
	// Allies has a bit for each ally of a nation.
	Allies(nation world.NationID) uint64
	// Reach returns where the units of a nation draw supply. It may depend only on what the nation has, which the
	// economy and the owners of provinces count, on what it has explored, on its allies, and on what it knows of the
	// holders of provinces.
	Reach(nation world.NationID) military.Reach
}

// viewRecruits adds what a nation recruits to its own economy.
//
//nolint:gosec // Ticks of training and strength are small and never negative.
func (v *Vision) viewRecruits(e *pb.Economy, nation world.NationID) {
	armies := v.books.Armies
	if armies == nil {
		return
	}
	for _, t := range armies.Terms(nation) {
		e.UnitTerms = append(e.UnitTerms, &pb.UnitTerms{
			Unit: t.Unit, Cost: viewAmounts(t.Cost), Minutes: uint32(t.Time), People: int64(t.People),
			Strength: uint32(t.Strength), Locked: t.Locked,
		})
	}
	for at := range v.world.Provinces() {
		if at.Owner != nation {
			continue
		}
		i, ok := slices.BinarySearchFunc(e.Provinces, &pb.ProvinceEconomy{Province: at.Key}, compareProvinces)
		if !ok {
			continue
		}
		p := e.Provinces[i]
		p.Harbour = armies.Harbour(at.ID)
		for _, r := range armies.Recruits(nation, at) {
			p.Recruitment = append(p.Recruitment, &pb.Recruitment{
				Id: r.ID, Unit: r.Unit, Done: uint32(r.Done), Needed: uint32(r.Time), Paid: r.Paid,
				Wait: viewWaits[r.Wait], Missing: viewAmounts(r.Missing),
			})
		}
	}
}

func equalRecruitments(a, b *pb.Recruitment) bool {
	return a.GetId() == b.GetId() && a.GetUnit() == b.GetUnit() && a.GetDone() == b.GetDone() &&
		a.GetNeeded() == b.GetNeeded() && a.GetPaid() == b.GetPaid() && a.GetWait() == b.GetWait() &&
		slices.EqualFunc(a.GetMissing(), b.GetMissing(), equalStock)
}

func equalTerms(a, b *pb.UnitTerms) bool {
	return a.GetUnit() == b.GetUnit() && a.GetMinutes() == b.GetMinutes() && a.GetPeople() == b.GetPeople() &&
		a.GetStrength() == b.GetStrength() && a.GetLocked() == b.GetLocked() &&
		slices.EqualFunc(a.GetCost(), b.GetCost(), equalStock)
}

// reachStamp is what the reach of the supply of a nation was worked out from. What is explored is never forgotten, so
// the number of known hexes says whether there are others. The towns of allies count as the nation last saw them, so
// lands says how often that has changed. It stays 0 for a nation without allies.
type reachStamp struct {
	economy, owners uint64
	known           int
	allies, lands   uint64
}

// reach returns where the supply of a nation reaches. It is worked out when a view asks and something has changed since
// the last one, so nations that nobody plays cost nothing. As long as it is the same, so is the message.
func (v *Vision) reach(nation world.NationID, s *sight) *pb.SupplyReach {
	if v.books.Armies == nil {
		return nil
	}
	stamp := reachStamp{
		economy: v.books.Economy.Revision(), owners: v.ownersRevision, known: s.known, allies: v.books.Armies.Allies(nation),
	}
	if stamp.allies != 0 {
		v.refresh(s)
		stamp.lands = s.lands
	}
	if s.reach != nil && s.reachStamp == stamp {
		return s.reach
	}
	s.reachStamp = stamp
	r := v.books.Armies.Reach(nation)
	land := slices.Clone(r.Land)
	for _, p := range r.Whole {
		for _, i := range v.tiles[p] {
			land[i/64] |= 1 << (i % 64)
		}
	}
	now := &pb.SupplyReach{Land: stretchesOf(land), Sea: stretchesOf(r.Sea)}
	if s.reach == nil || !slices.Equal(s.reach.Land, now.Land) || !slices.Equal(s.reach.Sea, now.Sea) {
		s.reach = now
	}
	return s.reach
}

// stretchesOf returns the bits that are 1 as pairs of numbers: how many are 0 since the last stretch, and how many are
// 1 in this one.
func stretchesOf(set []uint64) []uint32 {
	var list []uint32
	end := 0 // Of the last stretch.
	for w, word := range set {
		for word != 0 {
			first := bits.TrailingZeros64(word)
			count := bits.TrailingZeros64(^(word >> first))
			at := 64*w + first
			if len(list) > 0 && at == end { // It goes on from the word before.
				list[len(list)-1] += uint32(count) //nolint:gosec // At most 64.
			} else {
				list = append(list, uint32(at-end), uint32(count)) //nolint:gosec // Never negative.
			}
			end = at + count
			if first+count == 64 {
				break
			}
			word &^= 1<<(first+count) - 1
		}
	}
	return list
}
