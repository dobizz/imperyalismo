package economy

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/effects"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// SetEffects makes the technologies of a nation count, from now on. Call it whenever they change, and for
// every nation of a match that was read. Buildings that exist or are ordered stay, whatever they need.
func (e *Economy) SetEffects(id world.NationID, fx *effects.Effects) {
	if n := e.nation(id); n != nil {
		n.rules = e.rules.with(fx)
		e.revision++
	}
}

// TariffIncomePercent returns how much of the tariffs that a nation collects reaches its treasury.
func (e *Economy) TariffIncomePercent(id world.NationID) int64 {
	n := e.nation(id)
	if n == nil {
		return 0
	}
	return n.rules.balance.tariffIncome
}

// LandNeighbours returns the land provinces next to a province, in ID order. The caller must not modify it.
func (e *Economy) LandNeighbours(id world.ProvinceID) []world.ProvinceID {
	if e.province(id) == nil {
		return nil
	}
	return e.rules.routes.land[id-1]
}

// with returns the rules for a nation with technologies. Whatever they cannot change is shared.
func (r *rules) with(fx *effects.Effects) *rules {
	own := *r
	own.buildings = slices.Clone(r.buildings)
	for i := range own.buildings {
		b := &own.buildings[i]
		b.locked = !fx.Allows(b.requires)
		b.options = slices.Clone(b.options)
		for j := range b.options {
			o := &b.options[j]
			o.outputs = slices.Clone(o.outputs)
			for k := range o.outputs {
				out := &o.outputs[k]
				out.amount = kernel.Quantity(fx.Output(string(out.asset), int64(out.amount)))
			}
		}
	}
	own.unitUpkeep = map[string]kernel.Quantity{}
	for key, u := range r.set.Units.All() {
		own.unitUpkeep[key] = kernel.Quantity(fx.Unit(u.Class, content.StatUpkeep, u.Upkeep))
	}
	change := func(key string, q *kernel.Quantity) { *q = kernel.Quantity(fx.Number(key, int64(*q))) }
	b := &own.balance
	change("tax_per_population", &b.taxPerPopulation)
	change("transport_per_wagon", &b.perWagon)
	change("transport_per_merchant_ship", &b.perShip)
	b.capacityBase = max(1, fx.Number("capacity_base", b.capacityBase))
	b.creditHours = fx.Number("credit_limit_hours", b.creditHours)
	b.tariffIncome = fx.Number("tariff_income_percent", b.tariffIncome)
	own.artisanCost, own.masterCost = slices.Clone(r.artisanCost), slices.Clone(r.masterCost)
	change("training_artisan_money", &own.artisanCost[0].amount) // The first amount is money.
	change("training_master_money", &own.masterCost[0].amount)
	return &own
}
