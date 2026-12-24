package espionage

import (
	"errors"
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrState reports a state that breaks the rules of this package, such as a mission against nobody.
var ErrState = errors.New("invalid espionage state")

// State implements [kernel.Stateful]. Read into a value from [New] for the same world, and then call
// [Espionage.Validate].
func (e *Espionage) State(c *kernel.Coder) {
	for i := range e.nations {
		n := &e.nations[i]
		id := n.id
		kernel.CodeInt(c, &n.id)
		if n.id != id {
			c.Fail("the spies are of nation %d in place of %d", n.id, id)
		}
		kernel.CodeInt(c, &n.last)
		kernel.CodeList(c, &n.spies, func(c *kernel.Coder, s *spy) {
			kernel.CodeInt(c, &s.number)
			kernel.CodeInt(c, &s.skill)
			kernel.CodeInt(c, &s.duty)
			kernel.CodeInt(c, &s.target)
			kernel.CodeInt(c, &s.province)
			codeTech(c, &s.technology)
			kernel.CodeInt(c, &s.until)
		})
		kernel.CodeList(c, &n.sights, func(c *kernel.Coder, s *sight) {
			kernel.CodeInt(c, &s.province)
			kernel.CodeInt(c, &s.until)
		})
		kernel.CodeInt(c, &n.told)
		kernel.CodeList(c, &n.entries, func(c *kernel.Coder, x *Entry) {
			kernel.CodeInt(c, &x.Number)
			kernel.CodeInt(c, &x.Tick)
			kernel.CodeInt(c, &x.Outcome)
			kernel.CodeInt(c, &x.Mission)
			kernel.CodeInt(c, &x.Nation)
			kernel.CodeInt(c, &x.Spy)
			kernel.CodeInt(c, &x.Province)
			codeTech(c, &x.Technology)
			c.Bool(&x.Captured)
			kernel.CodeInt(c, &x.Until)
		})
	}
}

func codeTech(c *kernel.Coder, key *content.TechRef) {
	text := string(*key)
	c.Text(&text)
	*key = content.TechRef(text)
}

// Validate checks everything that the rules rely on, for a state that was read. The error wraps ErrState.
func (e *Espionage) Validate(w *world.World) error {
	for i := range e.nations {
		if err := e.validate(w, &e.nations[i]); err != nil {
			return fmt.Errorf("%w: nation %d: %w", ErrState, e.nations[i].id, err)
		}
	}
	return nil
}

func (e *Espionage) validate(w *world.World, n *nation) error {
	if len(n.spies) > e.rules.mostSpies || len(n.entries) > e.rules.mostEntries {
		return errors.New("too many spies or reports")
	}
	for i, s := range n.spies {
		if s.number == 0 || s.number > n.last || i > 0 && n.spies[i-1].number >= s.number {
			return errors.New("a spy has a wrong number")
		}
		if s.skill < 1 || s.skill > e.rules.mostSkill || s.duty >= missionCount {
			return errors.New("a spy with an impossible skill or duty")
		}
		if !s.duty.away() {
			if s != (spy{number: s.number, skill: s.skill, duty: s.duty}) {
				return errors.New("a spy at home is on a mission")
			}
			continue
		}
		if s.until <= 0 || !e.fits(w, n, s.duty, s.target, s.province, s.technology) {
			return errors.New("a mission that cannot be")
		}
	}
	for i, s := range n.sights {
		if !isLand(w, s.province) || s.until <= 0 || i > 0 && n.sights[i-1].province >= s.province {
			return errors.New("a province that nobody can scout")
		}
	}
	for i, x := range n.entries {
		if x.Number == 0 || x.Number > n.told || i > 0 && n.entries[i-1].Number >= x.Number || x.Tick <= 0 || x.Until < 0 {
			return errors.New("a report with a wrong number or tick")
		}
		if x.Outcome == Caught {
			if x != (Entry{Number: x.Number, Tick: x.Tick, Outcome: Caught, Mission: x.Mission, Nation: x.Nation}) ||
				!x.Mission.away() || !e.isOther(n, x.Nation) {
				return errors.New("a report of a spy that nobody sent")
			}
		} else if x.Outcome > Caught || x.Spy == 0 || x.Spy > n.last || !e.fits(w, n, x.Mission, x.Nation, x.Province, x.Technology) {
			return errors.New("a report of a mission that cannot be")
		}
	}
	return nil
}

// fits reports whether a mission abroad has what it needs, and nothing else.
func (e *Espionage) fits(
	w *world.World, n *nation, m Mission, target world.NationID, province world.ProvinceID, technology content.TechRef,
) bool {
	if !e.isOther(n, target) {
		return false
	}
	switch m {
	case Scout, Sabotage:
		return isLand(w, province) && technology == ""
	case Steal:
		_, ok := w.Content().Techs.Get(string(technology))
		return ok && province == 0
	}
	return false
}

func (e *Espionage) isOther(n *nation, id world.NationID) bool {
	return id != n.id && e.nation(id) != nil
}

func isLand(w *world.World, id world.ProvinceID) bool {
	p, ok := w.Province(id)
	return ok && !p.Sea
}
