package economy

import (
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrState reports an economy that breaks its own rules, such as a building without a place to stand.
var ErrState = errors.New("invalid economy state")

// State implements [kernel.Stateful]. Read into an economy from [New] for the same world, and call
// [Economy.Validate] afterwards.
func (e *Economy) State(c *kernel.Coder) {
	for i := range e.provinces {
		e.provinces[i].state(c)
	}
	for i := range e.nations {
		e.nations[i].state(c)
	}
	kernel.CodeInt(c, &e.lastEscrow)
	kernel.CodeInt(c, &e.ticksPerYear)
	if !c.Since(2) { // Every building counts as new until it has run.
		return
	}
	for i := range e.provinces {
		p := &e.provinces[i]
		kernel.CodeInt(c, &p.worker)
		kernel.CodeList(c, &p.runs, func(c *kernel.Coder, r *run) {
			kernel.CodeInt(c, &r.option)
			kernel.CodeInt(c, &r.level)
			kernel.CodeInt(c, &r.limit)
			kernel.CodeInt(c, &r.input)
		})
	}
	if c.Since(3) {
		e.surveyState(c)
		e.transportState(c)
	}
}

// StateTaxed codes what the nations took in taxes in this hour, which version 13 of snapshots added. It is apart from
// [Economy.State], so that the parts before it keep their places.
func (e *Economy) StateTaxed(c *kernel.Coder) {
	for i := range e.nations {
		kernel.CodeInt(c, &e.nations[i].taxed)
	}
}

func (n *nation) state(c *kernel.Coder) {
	id := n.id
	kernel.CodeInt(c, &n.id)
	if n.id != id {
		c.Fail("the economy has nation %d in place of %d", n.id, id)
	}
	kernel.CodeInt(c, &n.debt)
	kernel.CodeInt(c, &n.earned)
	kernel.CodeInt(c, &n.income)
	kernel.CodeInt(c, &n.limit)
	kernel.CodeInt(c, &n.insolventSince)
	c.Bool(&n.bankrupt)
	kernel.CodeInt(c, &n.foodBefore)
}

func (p *province) state(c *kernel.Coder) {
	kernel.CodeList(c, &p.buildings, func(c *kernel.Coder, b *building) { b.state(c) })
	kernel.CodeInt(c, &p.laborers)
	kernel.CodeInt(c, &p.artisans)
	kernel.CodeInt(c, &p.masters)
	kernel.CodeInt(c, &p.unfed)
	kernel.CodeInt(c, &p.wanting)
	kernel.CodeInt(c, &p.hunger)
	kernel.CodeInt(c, &p.newArtisans)
	kernel.CodeInt(c, &p.newMasters)
	kernel.CodeList(c, &p.queue, func(c *kernel.Coder, w *work) {
		w.building.state(c)
		kernel.CodeInt(c, &w.id)
		kernel.CodeInt(c, &w.done)
		kernel.CodeInt(c, &w.escrow)
	})
	kernel.CodeInt(c, &p.lastWork)
	kernel.CodeInt(c, &p.builder)
}

func (b *building) state(c *kernel.Coder) {
	kernel.CodeInt(c, &b.kind)
	kernel.CodeInt(c, &b.option)
	kernel.CodeInt(c, &b.deposit)
}

// Validate checks everything that the rules rely on, for an economy that was read. The error wraps
// ErrState.
func (e *Economy) Validate(w *world.World, l *Ledger) error {
	if e.ticksPerYear < 1 || e.ticksPerYear > largeNumber {
		return fmt.Errorf("%w: %w", ErrState, ErrYear)
	}
	paid := map[uint32]bool{} // For lookup only.
	for p := range w.Provinces() {
		if err := e.validateProvince(w, l, p, paid); err != nil {
			return fmt.Errorf("%w: province %d: %w", ErrState, p.ID, err)
		}
		if err := e.validateSurvey(w, l, p, paid); err != nil {
			return fmt.Errorf("%w: province %d: %w", ErrState, p.ID, err)
		}
	}
	for i := range e.nations {
		n := &e.nations[i]
		if err := e.validateMove(w, l, n, paid); err != nil {
			return fmt.Errorf("%w: nation %d: %w", ErrState, n.id, err)
		}
		if !n.transport.valid() {
			return fmt.Errorf("%w: nation %d carried what it cannot", ErrState, n.id)
		}
		if n.gone && (n.bankrupt || max(n.debt, n.earned, n.taxed, n.income, n.limit, kernel.Quantity(n.insolventSince)) != 0) {
			return fmt.Errorf("%w: nation %d has an economy after it lost", ErrState, n.id)
		}
		if min(n.debt, e.writtenOff, n.earned, n.taxed, n.income, n.limit, n.foodBefore, kernel.Quantity(n.insolventSince)) < 0 {
			return fmt.Errorf("%w: nation %d has an amount below zero", ErrState, n.id)
		}
	}
	if err := e.checkDebts(l); err != nil {
		return fmt.Errorf("%w: %w", ErrState, err)
	}
	for _, a := range l.Accounts() {
		if a.Kind() == KindConstruction && !paid[a.ID()] {
			return fmt.Errorf("%w: money for a building that nobody builds", ErrState)
		}
	}
	return nil
}

func (e *Economy) validateProvince(w *world.World, l *Ledger, at world.Province, paid map[uint32]bool) error {
	p := &e.provinces[at.ID-1]
	var people sum
	for _, kind := range []kernel.Quantity{p.laborers, p.artisans, p.masters} {
		if people.add(kind, nil); kind < 0 || people.err != nil {
			return errors.New("an impossible number of people")
		}
	}
	if at.Sea && p.blockaded {
		return errors.New("a sea zone is blockaded")
	}
	if at.Sea && (people.total != 0 || len(p.buildings)+len(p.queue) != 0 || p.newArtisans+p.newMasters != 0) {
		return errors.New("a sea zone has people or buildings")
	}
	if min(p.unfed, p.wanting) < 0 || max(p.unfed, p.wanting) > kernel.One || int64(p.hunger) > e.rules.balance.starveTicks {
		return errors.New("impossible hunger")
	}
	if max(p.newArtisans, p.newMasters) > MaxTraining {
		return errors.New("too many workers to train")
	}
	if len(p.buildings)+len(p.queue) > e.rules.balance.slots {
		return errors.New("more buildings than slots")
	}
	used := map[world.DepositID]bool{0: true} // For lookup only.
	all := slices.Clone(p.buildings)
	for i, q := range p.queue {
		all = append(all, q.building)
		if q.id == 0 || q.id > p.lastWork || p.position(q.id) != i {
			return errors.New("a queue has a wrong ID")
		}
	}
	for _, b := range all {
		if err := e.validateBuilding(w, at.ID, b); err != nil {
			return err
		}
		if b.deposit != 0 && used[b.deposit] {
			return errors.New("two buildings on a deposit")
		}
		used[b.deposit] = true
	}
	for _, q := range p.queue {
		if err := e.validateWork(l, q, paid); err != nil {
			return err
		}
	}
	if _, ok := w.Nation(p.worker); !ok && len(p.runs) > 0 || len(p.runs) > len(p.buildings) {
		return errors.New("work of nobody")
	}
	if err := e.validateGovernance(at, p); err != nil {
		return err
	}
	if err := e.validateSabotage(p); err != nil {
		return err
	}
	for i, r := range p.runs {
		if !e.possible(p.buildings[i], r) {
			return errors.New("a building did what it cannot")
		}
	}
	if _, ok := w.Nation(p.builder); !ok && len(p.queue)+int(p.newArtisans+p.newMasters) > 0 {
		return errors.New("orders of nobody")
	}
	return nil
}

func (e *Economy) validateBuilding(w *world.World, id world.ProvinceID, b building) error {
	if int(b.kind) >= len(e.rules.buildings) {
		return errors.New("unknown building")
	}
	rule := &e.rules.buildings[b.kind]
	switch {
	case !rule.extracts:
		if b.option != 0 || b.deposit != 0 {
			return errors.New("a building extracts what it cannot")
		}
	case int(b.option) >= len(rule.options):
		return errors.New("a building extracts something unknown")
	case b.deposit != 0:
		d, ok := w.Deposit(b.deposit)
		if !ok || Asset(d.Good) != rule.options[b.option].outputs[0].asset || w.Tile(d.Hex).Province != id {
			return errors.New("a building stands on the wrong deposit")
		}
	case rule.options[b.option].deposit:
		return errors.New("a building lacks its deposit")
	}
	return nil
}

// validateWork checks the progress of a construction and that its account holds exactly its cost.
func (e *Economy) validateWork(l *Ledger, w work, paid map[uint32]bool) error {
	rule := &e.rules.buildings[w.building.kind]
	if w.done < 0 || w.done >= rule.time || w.escrow == 0 && w.done != 0 {
		return errors.New("a construction with impossible progress")
	}
	if w.escrow == 0 {
		return nil
	}
	if paid[w.escrow] || w.escrow > e.lastEscrow {
		return errors.New("a construction with a wrong account")
	}
	paid[w.escrow] = true
	return checkHeld(l, w.escrow, rule.cost)
}

// checkHeld checks that a construction account holds exactly a cost.
func checkHeld(l *Ledger, account uint32, cost []amount) error {
	held := 0
	for asset, q := range l.Balances(ConstructionAccount(account)) {
		if !slices.Contains(cost, amount{asset, q}) {
			return errors.New("a construction with the wrong amount set aside")
		}
		held++
	}
	if held != len(cost) {
		return errors.New("a construction that is not paid in full")
	}
	return nil
}

// possible reports whether a building can have done what the run says.
func (e *Economy) possible(b building, r run) bool {
	rule := &e.rules.buildings[b.kind]
	if len(rule.options) == 0 {
		return r == run{}
	}
	if int(r.option) >= len(rule.options) || rule.extracts && r.option != b.option || r.level < 0 || r.level > kernel.One {
		return false
	}
	switch r.limit {
	case NoLimit:
		return r.level == kernel.One && r.input == 0
	case LackOfLabour, LackOfTransport:
		return r.level < kernel.One && r.input == 0
	case LackOfInput:
		return r.level < kernel.One && int(r.input) < len(rule.options[r.option].inputs)
	case Sabotaged:
		return r.level == 0 && r.input == 0
	default:
		return false
	}
}

func (e *Economy) validateGovernance(at world.Province, p *province) error {
	if int64(p.unrest) >= e.rules.balance.rebellion || p.acquired < 0 || at.Owner == 0 && (p.unrest != 0 || p.acquired != 0) {
		return errors.New("impossible unrest")
	}
	return nil
}
