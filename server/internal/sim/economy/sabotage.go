package economy

import (
	"errors"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// broken is a building that does not work because somebody sabotaged it.
type broken struct {
	at   uint8       // The position in province.buildings.
	last kernel.Tick // The last economy tick in which it does not work.
}

// isBroken reports whether the building at a position does not work.
func (p *province) isBroken(at int) bool {
	return slices.ContainsFunc(p.broken, func(b broken) bool { return int(b.at) == at })
}

// working returns the positions of the buildings of a province that do something and could be stopped.
func (e *Economy) working(p *province) []int {
	var list []int
	for at, b := range p.buildings {
		rule := &e.rules.buildings[b.kind]
		if (rule.road || rule.port || len(rule.options) > 0) && !p.isBroken(at) {
			list = append(list, at)
		}
	}
	return list
}

// Working returns how many buildings of a province [Economy.Sabotage] can stop: those that make something, and
// roads and ports. It is a secret of the owner.
func (e *Economy) Working(id world.ProvinceID) int {
	p := e.province(id)
	if p == nil {
		return 0
	}
	return len(e.working(p))
}

// Sabotage stops one of the [Economy.Working] buildings of a province, counted from 0 in the order in which they
// were finished, up to and including an economy tick. It keeps its place and its upkeep.
func (e *Economy) Sabotage(id world.ProvinceID, n int, last kernel.Tick) {
	p := e.province(id)
	at := uint8(e.working(p)[n]) //nolint:gosec // At most the slots of a province.
	i, _ := slices.BinarySearchFunc(p.broken, at, func(b broken, at uint8) int { return int(b.at) - int(at) })
	p.broken = slices.Insert(p.broken, i, broken{at, last})
	e.revision++
}

// repair lets those buildings work again whose time is over. It comes before production.
func (e *Economy) repair(tick kernel.Tick) {
	for i := range e.provinces {
		p := &e.provinces[i]
		p.broken = slices.DeleteFunc(p.broken, func(b broken) bool { return b.last < tick })
	}
}

// StateSabotage codes the buildings that do not work, which version 5 of the state added. It is apart from
// [Economy.State] because it comes after everything else.
func (e *Economy) StateSabotage(c *kernel.Coder) {
	for i := range e.provinces {
		kernel.CodeList(c, &e.provinces[i].broken, func(c *kernel.Coder, b *broken) {
			kernel.CodeInt(c, &b.at)
			kernel.CodeInt(c, &b.last)
		})
	}
}

func (e *Economy) validateSabotage(p *province) error {
	for i, b := range p.broken {
		if int(b.at) >= len(p.buildings) || i > 0 && p.broken[i-1].at >= b.at || b.last <= 0 {
			return errors.New("sabotage of a building that is not there")
		}
	}
	return nil
}
