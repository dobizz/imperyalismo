package military

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// overhaul is what a ship in port could get back in an economy tick, and what that costs.
type overhaul struct {
	ship          world.Unit
	strength, fee kernel.Quantity
}

// repair gives ships that rest next to a port of their nation, or the coast of an ally, some of their strength back,
// for money. As with supply, whether the ally has a port there does not count: the nation may not know it.
// A ship rests if it has no order, was not hit a short while ago, and its nation can pay its upkeep. The money is
// never borrowed: if a nation has too little for all of its ships, each gets the same share of what it would have.
func (m *Military) repair(
	w *world.World, e *economy.Economy, l *economy.Ledger, sight Sight, insolvent map[world.NationID]bool,
) error {
	var jobs []overhaul
	var bases []economy.SupplyBase // Worked out when a ship needs it.
	fees := make([]kernel.Quantity, len(m.ready))
	for u := range w.Units() {
		if u.Strength >= u.FullStrength || !m.rules.movers[u.Type].naval || insolvent[u.Owner] || !m.resting(u.ID) {
			continue
		}
		if bases == nil {
			bases = e.SupplyBases(w)
		}
		if !slices.ContainsFunc(u.Hex.Neighbours(), func(h world.Hex) bool {
			p, _ := w.Province(w.Tile(h).Province) // Every hex has one.
			if p.Owner == u.Owner {
				return !p.Sea && bases[p.ID-1].Port
			}
			return !p.Sea && sight.allyHolds(u.Owner, p.ID)
		}) {
			continue
		}
		job, ok := m.overhaul(u)
		if !ok {
			continue
		}
		jobs = append(jobs, job)
		fees[u.Owner-1] += job.fee // Far too few ships to overflow.
	}
	// What each nation has to pay with, before the first ship takes some of it.
	money := make([]kernel.Quantity, len(fees))
	for i := range money {
		money[i] = max(0, l.Balance(economy.NationAccount(world.NationID(i+1)), economy.Money)) //nolint:gosec // At most the number of nations.
	}
	for _, job := range jobs {
		n := job.ship.Owner - 1
		if money[n] < fees[n] {
			fee, err := job.fee.Scale(int64(money[n]), int64(fees[n]))
			if err != nil {
				return err
			}
			if job.strength, err = job.strength.Scale(int64(fee), int64(job.fee)); err != nil {
				return err
			}
			job.fee = fee
		}
		if job.fee == 0 || job.strength == 0 {
			continue
		}
		if err := l.Move(economy.Transfer{
			From: economy.NationAccount(job.ship.Owner), To: economy.Outside,
			Asset: economy.Money, Amount: job.fee, Reason: economy.Upkeep,
		}); err != nil {
			return err
		}
		if err := w.SetStrength(job.ship.ID, job.ship.Strength+job.strength); err != nil {
			return err
		}
	}
	return nil
}

// resting reports whether a unit has no order, is not on a way and was not hit a short while ago.
func (m *Military) resting(unit world.UnitID) bool {
	x := m.find(unit)
	return x == nil || x.kind == world.NoOrder && !x.going() && x.enemy == 0 && !x.routed && x.unrest == 0
}

// overhaul returns what a ship gets back in an economy tick, and the money that this costs, which is at least a
// thousandth of a ducat.
func (m *Military) overhaul(u world.Unit) (overhaul, bool) {
	kind, ok := m.rules.find(u.Type)
	if !ok {
		return overhaul{}, false
	}
	rules := m.rulesOf(u.Owner)
	cost := rules.units[kind].priced(rules.units[kind].price)
	at := slices.IndexFunc(cost, func(c amount) bool { return c.asset == economy.Money })
	if at < 0 {
		return overhaul{}, false
	}
	full := int64(u.FullStrength)
	gain := min(max(1, full*m.rules.repairRate/1000), full-int64(u.Strength))
	// At most 10^9 money, 10^3 percent and 10^6 strength, which fits.
	fee := (int64(cost[at].amount)*m.rules.repairPrice*gain + 100*full - 1) / (100 * full)
	return overhaul{u, kernel.Quantity(gain), kernel.Quantity(fee)}, fee > 0 && m.rules.repairRate > 0
}
