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
	// price and time are what was agreed when the cost was set aside: the percentage of the cost in the content,
	// and the economy ticks of training. A technology that the nation learns later changes neither. Both are 0
	// before that.
	price, time int64
	// ruled is set if a standing order asked for it, so that the reserves bind it. See [Military.BindRecruit].
	ruled bool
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
	units := m.rulesOf(p.recruiter).units
	list := make([]Recruits, 0, len(p.queue))
	for _, r := range p.queue {
		rule := &units[r.kind]
		entry := Recruits{ID: r.id, Unit: rule.key, Done: r.done, Time: rule.time}
		if r.escrow != 0 {
			entry.People, entry.Time = rule.people, r.time
		}
		list = append(list, entry)
	}
	return list
}

// Recruit adds a unit to the end of the queue of a land province, for its owner. Nothing is paid before
// its training starts.
//
// The result is Malformed if there is no such military unit, InvalidTarget for a ship in a province
// without a coast, and NotAble if the nation lacks a technology for the unit or the queue is full.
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
	switch rule := &m.rulesOf(owner).units[kind]; {
	case rule.naval && !m.rules.harbours[id-1].exists:
		return kernel.InvalidTarget, nil
	case rule.locked:
		return kernel.NotAble, nil
	case len(p.queue) >= m.rules.queueLimit:
		return kernel.NotAble, nil
	}
	p.recruiter = owner
	p.last++
	p.queue = append(p.queue, recruits{kind: kind, id: p.last})
	m.revision++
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
	m.revision++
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
	m.revision++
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
	for _, c := range rule.priced(r.price) {
		back, _ := c.amount.Scale(r.time-r.done, r.time) // At most the cost, so it cannot overflow.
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
	m.revision++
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
		// Training rests while the province is occupied, and nothing is lost.
		if len(p.queue) == 0 || at.Occupier != 0 || insolvent[at.Owner] {
			continue
		}
		first := &p.queue[0]
		m.revision++
		rule := &m.rulesOf(at.Owner).units[first.kind]
		if first.escrow == 0 {
			cost := rule.priced(rule.price)
			if !affordable(l, at.Owner, cost) || first.ruled && len(e.Short(l, at.Owner, listed(cost))) > 0 ||
				!e.Enlist(at.ID, rule.people) {
				continue
			}
			if err := m.setAside(l, at.Owner, first, rule); err != nil {
				return err
			}
		}
		if first.done++; first.done < first.time {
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

func (m *Military) setAside(l *economy.Ledger, nation world.NationID, r *recruits, rule *unitRule) error {
	m.lastEscrow++ // One for each unit ever paid for, so 32 bits are plenty.
	r.escrow, r.price, r.time = m.lastEscrow, rule.price, rule.time
	var transfers []economy.Transfer
	for _, c := range rule.priced(r.price) {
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
	for _, c := range rule.priced(r.price) {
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
	_, err := m.AddUnit(w, at.Owner, rule.key, hex)
	return err
}

// Training returns the nation that recruits in a province, and the accounts with what it has paid for units that are not
// ready.
func (m *Military) Training(id world.ProvinceID) (world.NationID, []economy.Account) {
	p := m.province(id)
	if p == nil {
		return 0, nil
	}
	var accounts []economy.Account
	for _, r := range p.queue {
		if r.escrow != 0 {
			accounts = append(accounts, economy.RecruitmentAccount(r.escrow))
		}
	}
	return p.recruiter, accounts
}
