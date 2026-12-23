package economy

import (
	"errors"
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrState reports an economy that breaks its own rules, such as a building without a place to stand.
var ErrState = errors.New("invalid economy state")

// State implements [kernel.Stateful]. Read into an economy from [New] for the same world, and call
// [Economy.Validate] when the ledger is known too.
func (e *Economy) State(c *kernel.Coder) {
	for i := range e.provinces {
		e.provinces[i].state(c)
	}
}

func (p *province) state(c *kernel.Coder) {
	kernel.CodeList(c, &p.buildings, func(c *kernel.Coder, b *building) { b.state(c) })
	kernel.CodeInt(c, &p.laborers)
}

func (b *building) state(c *kernel.Coder) {
	kernel.CodeInt(c, &b.kind)
	kernel.CodeInt(c, &b.option)
	kernel.CodeInt(c, &b.deposit)
}

// Validate checks everything that the rules rely on, for an economy that was read. The error wraps
// ErrState.
func (e *Economy) Validate(w *world.World) error {
	for p := range w.Provinces() {
		if err := e.validateProvince(w, p); err != nil {
			return fmt.Errorf("%w: province %d: %w", ErrState, p.ID, err)
		}
	}
	return nil
}

func (e *Economy) validateProvince(w *world.World, at world.Province) error {
	p := &e.provinces[at.ID-1]
	if p.laborers < 0 {
		return errors.New("fewer people than none")
	}
	if at.Sea && (p.population() != 0 || len(p.buildings) != 0) {
		return errors.New("a sea zone has people or buildings")
	}
	if len(p.buildings) > e.rules.balance.slots {
		return errors.New("more buildings than slots")
	}
	used := map[world.DepositID]bool{0: true} // For lookup only.
	for _, b := range p.buildings {
		if err := e.validateBuilding(w, at.ID, b); err != nil {
			return err
		}
		if b.deposit != 0 && used[b.deposit] {
			return errors.New("two buildings on a deposit")
		}
		used[b.deposit] = true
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
