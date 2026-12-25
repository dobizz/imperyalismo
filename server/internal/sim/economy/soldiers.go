package economy

import (
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Enlist takes laborers out of a province, for a unit, and reports whether there were enough. If not, it
// changes nothing. Artisans and masters are never taken, and as many people stay as never starve.
//
// Whoever takes people must hold them until [Economy.Discharge], so that nobody vanishes.
func (e *Economy) Enlist(id world.ProvinceID, people kernel.Quantity) bool {
	if !e.CanEnlist(id, people) {
		return false
	}
	e.revision++
	e.province(id).laborers -= people
	return true
}

// CanEnlist reports whether [Economy.Enlist] would take so many people.
func (e *Economy) CanEnlist(id world.ProvinceID, people kernel.Quantity) bool {
	p := e.province(id)
	return p != nil && people >= 0 && people <= p.laborers && p.population()-people >= e.rules.balance.leastPopulation
}

// Discharge makes people laborers of a land province, such as those that Enlist took.
func (e *Economy) Discharge(id world.ProvinceID, people kernel.Quantity) error {
	p := e.province(id)
	if _, err := p.population().Add(people); err != nil {
		return err
	}
	e.revision++
	p.laborers += people
	return nil
}
