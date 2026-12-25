package economy

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This is what the standing orders that build need. Like the training that they order, a building that one of
// them ordered is paid only while the reserves stay, see reserves.go.

// Backlog describes the construction queue of a province for its owner.
type Backlog struct {
	Length int
	// The rest is about the first entry. Paid is set once its cost is set aside, and Ruled if a standing order
	// ordered it.
	Paid, Ruled bool
	Cost        []Amount
}

// Backlog returns the queue of a province as its owner has it. What an earlier owner ordered does not count.
func (e *Economy) Backlog(owner world.NationID, id world.ProvinceID) Backlog {
	p := e.province(id)
	if p == nil || p.builder != owner || len(p.queue) == 0 {
		return Backlog{}
	}
	first := p.queue[0]
	return Backlog{
		Length: len(p.queue), Paid: first.escrow != 0, Ruled: first.ruled,
		Cost: exported(e.rules.buildings[first.building.kind].cost),
	}
}

func exported(cost []amount) []Amount {
	list := make([]Amount, 0, len(cost))
	for _, c := range cost {
		list = append(list, Amount{c.asset, c.amount})
	}
	return list
}

// Prospect says how a province stands with a kind of building.
type Prospect struct {
	Have int // How many are finished.
	Cost []Amount
	// Possible is set if there is a free slot and a place, and the nation has the technology. A deposit that the
	// nation does not know of counts as none.
	Possible bool
}

// Prospect looks at a building as [Economy.QueueBuilding] names it, for the owner of a province whose queue is
// empty. The deposits are those of the province.
func (e *Economy) Prospect(
	owner world.NationID, id world.ProvinceID, key string, good Asset, deposits []world.Deposit,
) Prospect {
	b, ok := e.rules.find(key, good)
	p, n := e.province(id), e.nation(owner)
	if !ok || p == nil || n == nil {
		return Prospect{}
	}
	rule := &e.rules.buildings[b.kind]
	r := Prospect{Cost: exported(rule.cost)}
	for _, x := range p.buildings {
		if x.kind == b.kind && x.option == b.option {
			r.Have++
		}
	}
	place := e.rules.suits(int(id)-1, rule)
	if rule.extracts {
		o := &rule.options[b.option]
		place = place && !o.deposit ||
			slices.ContainsFunc(deposits, func(d world.Deposit) bool { return p.free(owner, d, o) })
	}
	r.Possible = place && !n.rules.buildings[b.kind].locked && len(p.buildings) < e.rules.balance.slots
	return r
}

// BindWork says that a standing order asked for the newest entry in the queue of a province, so that the
// reserves bind it. Call it directly after [Economy.QueueBuilding] has accepted the entry.
func (e *Economy) BindWork(id world.ProvinceID) {
	e.revision++
	p := e.province(id)
	p.queue[len(p.queue)-1].ruled = true
}

// StateRuledWork codes which entries of the construction queues standing orders asked for, which version 10 of
// the state added.
func (e *Economy) StateRuledWork(c *kernel.Coder) {
	for i := range e.provinces {
		for j := range e.provinces[i].queue {
			c.Bool(&e.provinces[i].queue[j].ruled)
		}
	}
}
