package military

import (
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is what a nation may know of its own recruitment and supply. It is made for package vision, which
// decides what players get.

// RecruitReport describes an entry of a recruitment queue for the nation that ordered it.
type RecruitReport struct {
	Recruits
	Paid    bool
	Wait    economy.Wait
	Missing []economy.Amount // What the nation lacks, if Wait is WaitForGoods.
}

// Terms is what a new unit takes and is, with what the technologies of a nation change.
type Terms struct {
	Unit     string
	Cost     []economy.Amount
	Time     int64 // Economy ticks.
	People   kernel.Quantity
	Strength int64
	Locked   bool // The nation lacks a technology for it.
}

// Revision changes whenever a recruitment queue does, or what units cost a nation. It is not part of the state.
func (m *Military) Revision() uint64 { return m.revision }

// ReportRecruits returns the recruitment queue of a province of a nation, and why its entries wait. The orders of an
// owner before it are not among them.
func (m *Military) ReportRecruits(
	e *economy.Economy, l *economy.Ledger, nation world.NationID, at world.Province,
) []RecruitReport {
	p := m.province(at.ID)
	if p == nil || p.recruiter != nation || at.Owner != nation {
		return nil
	}
	var list []RecruitReport
	for i, entry := range m.Queue(at.ID) {
		r := RecruitReport{Recruits: entry, Paid: p.queue[i].escrow != 0}
		rule := &m.rulesOf(nation).units[p.queue[i].kind]
		switch {
		case i > 0:
			r.Wait = economy.WaitForTurn
		case at.Occupier != 0:
			r.Wait = economy.WaitForLiberation
		case e.Finances(l, nation).Stage >= economy.Insolvent:
			r.Wait = economy.WaitForCredit
		case r.Paid:
		default:
			for _, c := range rule.priced(rule.price) {
				if short := c.amount - l.Balance(economy.NationAccount(nation), c.asset); short > 0 {
					r.Missing = append(r.Missing, economy.Amount{Asset: c.asset, Amount: short})
				}
			}
			if len(r.Missing) == 0 && p.queue[i].ruled { // Only the reserves stand in the way.
				r.Missing = e.Short(l, nation, listed(rule.priced(rule.price)))
			}
			if len(r.Missing) > 0 {
				r.Wait = economy.WaitForGoods
			} else if !e.CanEnlist(at.ID, rule.people) {
				r.Wait = economy.WaitForWorkers
			}
		}
		list = append(list, r)
	}
	return list
}

func listed(cost []amount) []economy.Amount {
	list := make([]economy.Amount, 0, len(cost))
	for _, c := range cost {
		list = append(list, economy.Amount{Asset: c.asset, Amount: c.amount})
	}
	return list
}

// Harbour reports whether ships can be recruited in a province.
func (m *Military) Harbour(id world.ProvinceID) bool {
	return m.province(id) != nil && m.rules.harbours[id-1].exists
}

// Terms returns what every military unit takes that a nation would recruit now, by key.
func (m *Military) Terms(nation world.NationID) []Terms {
	units := m.rulesOf(nation).units
	list := make([]Terms, 0, len(units))
	for i := range units {
		u := &units[i]
		list = append(list, Terms{
			Unit: u.key, Cost: listed(u.priced(u.price)), Time: u.time, People: u.people, Strength: u.strength, Locked: u.locked,
		})
	}
	return list
}

// Reach is how far the supply of a nation reaches, as a bit for each hex, row by row. The lists are valid until the
// next call for the nation and must not be changed.
type Reach struct {
	Land, Sea []uint64
	// Whole are the provinces of the nation in which land units draw supply everywhere.
	Whole []world.ProvinceID
}

// Reach returns where units of a nation draw supply now. It answers as the next economy tick would.
func (m *Military) Reach(w *world.World, e *economy.Economy, sight Sight, nation world.NationID) Reach {
	s := &supplier{Military: m, w: w, sight: sight, bases: e.SupplyBases(w)}
	r := Reach{
		Land: s.reaching(nation, byLand).reached,
		Sea:  s.reaching(nation, bySea).reached,
	}
	for p := range w.Provinces() {
		if p.Owner == nation && s.bases[p.ID-1].Connected {
			r.Whole = append(r.Whole, p.ID)
		}
	}
	return r
}
