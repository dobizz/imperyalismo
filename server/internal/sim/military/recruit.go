package military

import (
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// recruits is one entry of a recruitment queue: a unit in training.
type recruits struct {
	kind int // Position in rules.units.
	// id tells the entries of one province apart. It counts per province, so that it says nothing about
	// what others recruit.
	id uint32
	// done is the number of economy ticks of training so far.
	done int64
	// escrow is the ID of the account that holds the cost, or 0 if it is not paid yet. A paid entry also
	// holds the people of the unit.
	escrow uint32
}

// Recruits describes an entry of a recruitment queue.
type Recruits struct {
	ID uint32
	// Unit is the key of its [content.Unit].
	Unit string
	// Done and Time are economy ticks.
	Done, Time int64
	// People is how many people the entry holds, in thousandths. It is 0 until the cost is set aside.
	People kernel.Quantity
}

// Queue returns the recruitment queue of a province in order.
func (m *Military) Queue(id world.ProvinceID) []Recruits {
	p := m.province(id)
	if p == nil {
		return nil
	}
	list := make([]Recruits, 0, len(p.queue))
	for _, r := range p.queue {
		rule := &m.rules.units[r.kind]
		entry := Recruits{ID: r.id, Unit: rule.key, Done: r.done, Time: rule.time}
		if r.escrow != 0 {
			entry.People = rule.people
		}
		list = append(list, entry)
	}
	return list
}

// Recruit adds a unit to the end of the queue of a land province, for its owner. Nothing is paid before
// its training starts.
//
// The result is Malformed if there is no such military unit, InvalidTarget for a ship in a province
// without a coast, and NotAble if the unit needs a technology or the queue is full.
func (m *Military) Recruit(
	e *economy.Economy, l *economy.Ledger, owner world.NationID, id world.ProvinceID, unit string,
) (kernel.Result, error) {
	kind, ok := m.rules.find(unit)
	if !ok {
		return kernel.Malformed, nil
	}
	p := m.province(id)
	if err := m.dropForeignOrders(e, l, id, owner); err != nil {
		return 0, err
	}
	switch rule := &m.rules.units[kind]; {
	case rule.naval && !m.rules.harbours[id-1].exists:
		return kernel.InvalidTarget, nil
	case rule.locked: // Task P6-12 asks here whether the nation knows the technology.
		return kernel.NotAble, nil
	case len(p.queue) >= m.rules.queueLimit:
		return kernel.NotAble, nil
	}
	p.recruiter = owner
	p.last++
	p.queue = append(p.queue, recruits{kind: kind, id: p.last})
	return kernel.Accepted, nil
}

// Queued reports whether the queue of a province holds the entry, for the nation that ordered it.
func (m *Military) Queued(owner world.NationID, id world.ProvinceID, entry uint32) bool {
	p := m.province(id)
	return p != nil && p.recruiter == owner && p.position(entry) >= 0
}

func (p *province) position(entry uint32) int {
	return slices.IndexFunc(p.queue, func(r recruits) bool { return r.id == entry })
}

// MoveInQueue puts an entry that is [Military.Queued] at a position, where 0 is the front. A position past
// the end means the last. Recruits in training keep their progress, and wait for their turn.
func (m *Military) MoveInQueue(id world.ProvinceID, entry uint32, position int) {
	p := m.province(id)
	i := p.position(entry)
	moved := p.queue[i]
	p.queue = slices.Delete(p.queue, i, i+1)
	p.queue = slices.Insert(p.queue, min(max(position, 0), len(p.queue)), moved)
}

// Cancel takes an entry that is [Military.Queued] out of the queue. Its people go home, and the nation gets
// back the part of the cost for the training that is not done, each amount rounded down.
func (m *Military) Cancel(e *economy.Economy, l *economy.Ledger, id world.ProvinceID, entry uint32) error {
	p := m.province(id)
	i := p.position(entry)
	if err := m.release(e, l, id, p.recruiter, p.queue[i]); err != nil {
		return err
	}
	p.queue = slices.Delete(p.queue, i, i+1)
	return nil
}

// release undoes the training of an entry. The people always go back to the province that they came from,
// even if it has another owner now.
func (m *Military) release(e *economy.Economy, l *economy.Ledger, id world.ProvinceID, to world.NationID, r recruits) error {
	if r.escrow == 0 {
		return nil
	}
	rule := &m.rules.units[r.kind]
	escrow := economy.RecruitmentAccount(r.escrow)
	var transfers []economy.Transfer
	for _, c := range rule.cost {
		back, _ := c.amount.Scale(rule.time-r.done, rule.time) // At most the cost, so it cannot overflow.
		if back > 0 {
			transfers = append(transfers, economy.Transfer{
				From: escrow, To: economy.NationAccount(to), Asset: c.asset, Amount: back, Reason: economy.Release,
			})
		}
		if used := c.amount - back; used > 0 {
			transfers = append(transfers, economy.Transfer{
				From: escrow, To: economy.Outside, Asset: c.asset, Amount: used, Reason: economy.Recruitment,
			})
		}
	}
	if err := l.Move(transfers...); err != nil {
		return err
	}
	return e.Discharge(id, rule.people)
}

// dropForeignOrders cancels everything that another nation ordered in a province before it lost it. That
// nation gets the refund. The numbers start again, because they would tell the new owner how much was ordered.
func (m *Military) dropForeignOrders(e *economy.Economy, l *economy.Ledger, id world.ProvinceID, owner world.NationID) error {
	p := m.province(id)
	if p.recruiter == owner {
		return nil
	}
	for _, r := range p.queue {
		if err := m.release(e, l, id, p.recruiter, r); err != nil {
			return err
		}
	}
	p.queue, p.last, p.recruiter = nil, 0, owner
	return nil
}

// train does one economy tick of training for the first entry of every queue. Before it starts, the whole
// cost is set aside and the people leave their work. It waits until the nation and the province have all
// of it. The provinces take turns by ID. All training rests while the nation is insolvent.
func (m *Military) train(w *world.World, e *economy.Economy, l *economy.Ledger, insolvent map[world.NationID]bool) error {
	for at := range w.Provinces() {
		if err := m.dropForeignOrders(e, l, at.ID, at.Owner); err != nil {
			return err
		}
		p := m.province(at.ID)
		if len(p.queue) == 0 || insolvent[at.Owner] {
			continue
		}
		first := &p.queue[0]
		rule := &m.rules.units[first.kind]
		if first.escrow == 0 {
			if !affordable(l, at.Owner, rule.cost) || !e.Enlist(at.ID, rule.people) {
				continue
			}
			if err := m.setAside(l, at.Owner, first); err != nil {
				return err
			}
		}
		if first.done++; first.done < rule.time {
			continue
		}
		if err := m.finish(w, l, at, first); err != nil {
			return fmt.Errorf("finish %s: %w", rule.key, err)
		}
		p.queue = slices.Delete(p.queue, 0, 1)
	}
	return nil
}

func affordable(l *economy.Ledger, nation world.NationID, cost []amount) bool {
	return !slices.ContainsFunc(cost, func(c amount) bool {
		return l.Balance(economy.NationAccount(nation), c.asset) < c.amount
	})
}

func (m *Military) setAside(l *economy.Ledger, nation world.NationID, r *recruits) error {
	m.lastEscrow++ // One for each unit ever paid for, so 32 bits are plenty.
	r.escrow = m.lastEscrow
	var transfers []economy.Transfer
	for _, c := range m.rules.units[r.kind].cost {
		transfers = append(transfers, economy.Transfer{
			From: economy.NationAccount(nation), To: economy.RecruitmentAccount(r.escrow),
			Asset: c.asset, Amount: c.amount, Reason: economy.Escrow,
		})
	}
	return l.Move(transfers...)
}

// finish uses up the cost and puts the unit in the town, or a ship in the harbour of the province. Nothing
// limits yet how many units stand there: task P5-03 adds that.
func (m *Military) finish(w *world.World, l *economy.Ledger, at world.Province, r *recruits) error {
	rule := &m.rules.units[r.kind]
	var spent []economy.Transfer
	for _, c := range rule.cost {
		spent = append(spent, economy.Transfer{
			From: economy.RecruitmentAccount(r.escrow), To: economy.Outside,
			Asset: c.asset, Amount: c.amount, Reason: economy.Recruitment,
		})
	}
	if err := l.Move(spent...); err != nil {
		return err
	}
	town, _ := w.Town(at.Town)
	hex := town.Hex
	if rule.naval {
		hex = m.rules.harbours[at.ID-1].hex
	}
	_, err := w.AddUnit(at.Owner, rule.key, hex)
	return err
}
