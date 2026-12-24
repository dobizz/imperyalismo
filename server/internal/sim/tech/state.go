package tech

import (
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrState reports a state that breaks the rules of this package, such as knowledge without its
// prerequisites.
var ErrState = errors.New("invalid technology state")

// State implements [kernel.Stateful]. Read into a value from [New] for the same world and calendar, and then
// call [Tech.Validate] and, once the tick is known, [Tech.ValidateYears].
func (t *Tech) State(c *kernel.Coder) {
	for i := range t.nations {
		n := &t.nations[i]
		id := n.id
		kernel.CodeInt(c, &n.id)
		if n.id != id {
			c.Fail("the technology has nation %d in place of %d", n.id, id)
		}
		kernel.CodeList(c, &n.known, kernel.CodeInt[techID])
		kernel.CodeList(c, &n.queue, kernel.CodeInt[techID])
		kernel.CodeList(c, &n.begun, func(c *kernel.Coder, p *progress) {
			kernel.CodeInt(c, &p.tech)
			kernel.CodeInt(c, &p.done)
		})
		kernel.CodeList(c, &n.discounts, kernel.CodeInt[uint8])
	}
}

// Validate checks everything that the rules rely on but the years, for a state that was read. The error wraps
// ErrState.
func (t *Tech) Validate(w *world.World) error {
	for i := range t.nations {
		at, _ := w.Nation(t.nations[i].id)
		if err := t.validate(&t.nations[i], at.Key); err != nil {
			return fmt.Errorf("%w: nation %d: %w", ErrState, t.nations[i].id, err)
		}
	}
	return nil
}

func (t *Tech) validate(n *nation, key string) error {
	missing := func(id techID) bool { return int(id) >= len(t.rules.techs) }
	open := func(id techID) bool { return !missing(id) && !n.knows(id) }
	for i, id := range n.known {
		if missing(id) || i > 0 && n.known[i-1] >= id {
			return errors.New("the known technologies are not a sorted list")
		}
	}
	for _, id := range n.known {
		if !n.ready(&t.rules.techs[id]) {
			return errors.New("a known technology without its prerequisite")
		}
	}
	for _, id := range t.rules.starting(key) {
		if !n.knows(id) {
			return errors.New("a technology of the start is forgotten")
		}
	}
	if len(n.queue) > t.rules.queueLimit {
		return errors.New("too much in the queue")
	}
	for i, id := range n.queue {
		if !open(id) || slices.Index(n.queue, id) != i {
			return errors.New("a queue has what cannot be there")
		}
	}
	for i, p := range n.begun {
		if !open(p.tech) || i > 0 && n.begun[i-1].tech >= p.tech || p.done <= 0 || p.done >= t.rules.work {
			return errors.New("impossible progress")
		}
	}
	if len(n.discounts) != len(t.rules.techs) {
		return errors.New("not one discount for each technology")
	}
	for i, d := range n.discounts {
		if int(d) > t.rules.mostDiscount || d > 0 && n.knows(techID(i)) { //nolint:gosec // See above.
			return errors.New("an impossible discount")
		}
	}
	return nil
}

// ValidateYears checks that no nation knows something, or has worked on it, before its year. The error wraps
// ErrState.
func (t *Tech) ValidateYears(tick kernel.Tick) error {
	year := t.Year(tick)
	early := func(id techID) bool { return t.rules.techs[id].from > year }
	for i := range t.nations {
		n := &t.nations[i]
		if slices.ContainsFunc(n.known, early) || slices.ContainsFunc(n.begun, func(p progress) bool { return early(p.tech) }) {
			return fmt.Errorf("%w: nation %d is ahead of its time", ErrState, n.id)
		}
	}
	return nil
}
