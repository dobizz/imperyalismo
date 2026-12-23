package economy

import (
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The order in which buildings get labour. Food comes first, so that a nation never works itself hungry.
// All extraction runs before the workshops, which can use its goods in the same tick.
const (
	foodFirst = iota
	thenOtherGoods
	thenWorkshops
	passCount = iota
)

func (r *buildingRule) pass(b building) int {
	switch {
	case !r.extracts:
		return thenWorkshops
	case r.options[b.option].food:
		return foodFirst
	default:
		return thenOtherGoods
	}
}

// produce runs every building of the provinces that have an owner. Within a pass they run by province ID,
// and in a province in the order in which they were built, until the labour of the province is used up.
// Everything goes to and comes from the national stockpile.
//
// Task P4-06 decides which goods get there.
func (e *Economy) produce(w *world.World, l *Ledger) error {
	owners := e.owners(w)
	labour := make([]kernel.Quantity, len(e.provinces))
	for i := range e.provinces {
		var err error
		if labour[i], err = e.labour(&e.provinces[i]); err != nil {
			return err
		}
	}
	var transfers []Transfer // Used again for each building.
	for pass := range passCount {
		for i := range e.provinces {
			if owners[i] == 0 {
				continue
			}
			for _, b := range e.provinces[i].buildings {
				rule := &e.rules.buildings[b.kind]
				if len(rule.options) == 0 || rule.pass(b) != pass {
					continue
				}
				account := NationAccount(owners[i])
				o, level := choose(l, account, rule, b, labour[i])
				transfers = o.transfers(transfers[:0], account, level, rule.extracts)
				if len(transfers) == 0 {
					continue
				}
				if err := l.Move(transfers...); err != nil {
					return err
				}
				labour[i] -= partUp(o.labour, level)
			}
		}
	}
	return nil
}

// owners returns the owner of each province, by position, and 0 for none.
func (e *Economy) owners(w *world.World) []world.NationID {
	owners := make([]world.NationID, len(e.provinces))
	for p := range w.Provinces() {
		owners[p.ID-1] = p.Owner
	}
	return owners
}

// labour returns what the people of a province can do in one economy tick.
func (e *Economy) labour(p *province) (kernel.Quantity, error) {
	return p.laborers.Mul(e.rules.balance.labourPerLaborer)
}

// choose returns what a building does this tick, and the share of its full output that labour and inputs
// allow, in whole thousandths. A workshop with several recipes runs the one that it can run most of, or
// the first of them if several are equal.
func choose(l *Ledger, from Account, rule *buildingRule, b building, labour kernel.Quantity) (*option, kernel.Quantity) {
	options := rule.options
	if rule.extracts {
		options = options[b.option:][:1]
	}
	best, level := &options[0], kernel.Quantity(-1)
	for i := range options {
		o := &options[i]
		possible := share(labour, o.labour)
		for _, in := range o.inputs {
			possible = min(possible, share(l.Balance(from, in.asset), in.amount))
		}
		if possible > level {
			best, level = o, possible
		}
	}
	return best, level
}

// transfers appends the moves for a share of the full output. Inputs are rounded up and outputs down, so
// that small runs never gain. If that leaves nothing of an output, it appends none.
func (o *option) transfers(list []Transfer, account Account, level kernel.Quantity, extracts bool) []Transfer {
	source := Production
	if extracts {
		source = Extraction
	}
	for _, out := range o.outputs {
		if part(out.amount, level) == 0 {
			return nil
		}
	}
	for _, in := range o.inputs {
		list = append(list, Transfer{account, Outside, in.asset, partUp(in.amount, level), RecipeInput})
	}
	for _, out := range o.outputs {
		list = append(list, Transfer{Outside, account, out.asset, part(out.amount, level), source})
	}
	return list
}
