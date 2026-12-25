package economy

import (
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// work is one entry of a construction queue.
type work struct {
	building building
	// id tells the entries of one province apart. It counts per province, so that it says nothing about
	// what others build.
	id uint32
	// done is the number of economy ticks of work so far.
	done int64
	// escrow is the ID of the account that holds the cost, or 0 if it is not paid yet.
	escrow uint32
	// ruled is set if a standing order asked for it. See [Economy.BindWork].
	ruled bool
}

// Work describes an entry of a construction queue.
type Work struct {
	ID       uint32
	Building Building
	// Done and Time are economy ticks.
	Done, Time int64
	// Paid is set once the cost is set aside.
	Paid bool
}

// Queue returns the construction queue of a province in order.
func (e *Economy) Queue(id world.ProvinceID) []Work {
	p := e.province(id)
	if p == nil {
		return nil
	}
	list := make([]Work, 0, len(p.queue))
	for _, w := range p.queue {
		list = append(list, e.rules.describeWork(w))
	}
	return list
}

func (r *rules) describeWork(w work) Work {
	return Work{
		ID: w.id, Building: r.describe(w.building), Done: w.done,
		Time: r.buildings[w.building.kind].time, Paid: w.escrow != 0,
	}
}

// QueueBuilding adds a building to the end of the queue of a land province, for its owner. The good says
// what to extract, for a building that can extract several.
//
// The result is Malformed if there is no such building or it does not extract the good, NotAble if the nation
// lacks a technology for it, and InvalidTarget
// if the province has no free slot or no place for it. A deposit that the nation does not know of gives
// the same answer as none.
func (e *Economy) QueueBuilding(
	w *world.World, l *Ledger, owner world.NationID, id world.ProvinceID, key string, good Asset,
) (kernel.Result, error) {
	b, ok := e.rules.find(key, good)
	if !ok {
		return kernel.Malformed, nil
	}
	if e.nation(owner).rules.buildings[b.kind].locked {
		return kernel.NotAble, nil
	}
	e.revision++
	p := e.province(id)
	if err := e.dropForeignOrders(l, p, owner); err != nil {
		return 0, err
	}
	if len(p.buildings)+len(p.queue) >= e.rules.balance.slots {
		return kernel.InvalidTarget, nil
	}
	if b.deposit, ok = e.findSite(w, owner, id, b.kind, b.option); !ok {
		return kernel.InvalidTarget, nil
	}
	p.builder = owner
	p.lastWork++
	p.queue = append(p.queue, work{building: b, id: p.lastWork})
	return kernel.Accepted, nil
}

// find returns the building with a key that extracts a good, or no good.
func (r *rules) find(key string, good Asset) (building, bool) {
	for kind := range r.buildings {
		rule := &r.buildings[kind]
		if rule.key != key {
			continue
		}
		b := building{kind: uint16(kind)} //nolint:gosec // newRules checks it.
		if !rule.extracts || good == "" {
			return b, good == "" && (!rule.extracts || len(rule.options) == 1)
		}
		for choice, o := range rule.options {
			if o.outputs[0].asset == good {
				b.option = uint8(choice) //nolint:gosec // newRules checks it.
				return b, true
			}
		}
	}
	return building{}, false
}

// Queued reports whether the queue of a province holds the entry, for the nation that ordered it.
func (e *Economy) Queued(owner world.NationID, id world.ProvinceID, entry uint32) bool {
	p := e.province(id)
	return p != nil && p.builder == owner && p.position(entry) >= 0
}

func (p *province) position(entry uint32) int {
	return slices.IndexFunc(p.queue, func(w work) bool { return w.id == entry })
}

// MoveInQueue puts an entry that is [Economy.Queued] at a position, where 0 is the front. A position past
// the end means the last. Work that has begun keeps its progress and its cost, and waits for its turn.
func (e *Economy) MoveInQueue(id world.ProvinceID, entry uint32, position int) {
	e.revision++
	p := e.province(id)
	i := p.position(entry)
	moved := p.queue[i]
	p.queue = slices.Delete(p.queue, i, i+1)
	p.queue = slices.Insert(p.queue, min(max(position, 0), len(p.queue)), moved)
}

// CancelBuilding takes an entry that is [Economy.Queued] out of the queue. The nation gets back the part
// of the cost for the work that is not done, each amount rounded down.
func (e *Economy) CancelBuilding(l *Ledger, id world.ProvinceID, entry uint32) error {
	e.revision++
	p := e.province(id)
	i := p.position(entry)
	if err := e.refund(l, p.builder, p.queue[i]); err != nil {
		return err
	}
	p.queue = slices.Delete(p.queue, i, i+1)
	return nil
}

func (e *Economy) refund(l *Ledger, to world.NationID, w work) error {
	if w.escrow == 0 {
		return nil
	}
	rule := &e.rules.buildings[w.building.kind]
	return refundPart(l, to, w.escrow, rule.cost, w.done, rule.time)
}

// refundPart empties a construction account: the nation gets the part of the cost for the work that is not
// done, each amount rounded down, and the rest is spent.
func refundPart(l *Ledger, to world.NationID, account uint32, cost []amount, done, time int64) error {
	escrow := ConstructionAccount(account)
	var transfers []Transfer
	for _, c := range cost {
		back, _ := c.amount.Scale(time-done, time) // At most the cost, so it cannot overflow.
		if back > 0 {
			transfers = append(transfers, Transfer{escrow, NationAccount(to), c.asset, back, Release})
		}
		if used := c.amount - back; used > 0 {
			transfers = append(transfers, Transfer{escrow, Outside, c.asset, used, Construction})
		}
	}
	return l.Move(transfers...)
}

// dropForeignOrders cancels everything that another nation ordered in a province before it lost it. That
// nation gets the refund. The numbers start again, because they would tell the new owner how much was ordered.
func (e *Economy) dropForeignOrders(l *Ledger, p *province, owner world.NationID) error {
	if p.builder == owner {
		return nil
	}
	if err := e.cancelOrders(l, p); err != nil {
		return err
	}
	p.builder = owner
	return nil
}

// cancelOrders cancels everything that is ordered in a province, and gives the nation that ordered it the refund.
func (e *Economy) cancelOrders(l *Ledger, p *province) error {
	for _, w := range p.queue {
		if err := e.refund(l, p.builder, w); err != nil {
			return err
		}
	}
	if err := e.refundSurvey(l, p.builder, p.survey); err != nil {
		return err
	}
	p.queue, p.newArtisans, p.newMasters, p.lastWork = nil, 0, 0, 0
	p.ruledArtisans, p.ruledMasters = 0, 0
	p.survey = survey{}
	return nil
}

// construct does one economy tick of work on the first entry of every queue. It sets the whole cost aside
// before the work starts, and waits until the nation has it, and above its reserves if a standing order asked
// for the building. The provinces take turns by ID.
// All work rests while the nation is insolvent.
func (e *Economy) construct(w *world.World, l *Ledger) error {
	occupied := e.occupied(w)
	for i, owner := range e.owners(w) {
		p := &e.provinces[i]
		if err := e.dropForeignOrders(l, p, owner); err != nil {
			return err
		}
		if occupied[i] || len(p.queue) == 0 || e.nation(owner).stage() >= Insolvent {
			continue
		}
		first := &p.queue[0]
		rule := &e.rules.buildings[first.building.kind]
		if first.escrow == 0 {
			if !affordable(l, owner, rule.cost) || first.ruled && len(e.short(l, owner, rule.cost)) > 0 {
				continue
			}
			if err := e.setAside(l, owner, first); err != nil {
				return err
			}
		}
		if first.done++; first.done < rule.time {
			continue
		}
		var spent []Transfer
		for _, c := range rule.cost {
			spent = append(spent, Transfer{ConstructionAccount(first.escrow), Outside, c.asset, c.amount, Construction})
		}
		if err := l.Move(spent...); err != nil {
			return fmt.Errorf("finish %s: %w", rule.key, err)
		}
		p.buildings = append(p.buildings, first.building)
		p.queue = slices.Delete(p.queue, 0, 1)
	}
	return nil
}

func affordable(l *Ledger, nation world.NationID, cost []amount) bool {
	return !slices.ContainsFunc(cost, func(c amount) bool { return l.Balance(NationAccount(nation), c.asset) < c.amount })
}

func (e *Economy) setAside(l *Ledger, nation world.NationID, w *work) error {
	e.lastEscrow++ // One for each building ever paid for, so 32 bits are plenty.
	w.escrow = e.lastEscrow
	var transfers []Transfer
	for _, c := range e.rules.buildings[w.building.kind].cost {
		transfers = append(transfers, Transfer{NationAccount(nation), ConstructionAccount(w.escrow), c.asset, c.amount, Escrow})
	}
	return l.Move(transfers...)
}
