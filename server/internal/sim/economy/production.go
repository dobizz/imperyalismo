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
		p := &e.provinces[i]
		var err error
		if labour[i], err = e.labour(p); err != nil {
			return err
		}
		p.runs, p.worker = p.runs[:0], owners[i]
		if p.worker != 0 {
			p.runs = append(p.runs, make([]run, len(p.buildings))...)
		}
	}
	var transfers []Transfer // Used again for each building.
	for pass := range passCount {
		for i := range e.provinces {
			if owners[i] == 0 {
				continue
			}
			for at, b := range e.provinces[i].buildings {
				rule := &e.rules.buildings[b.kind]
				if len(rule.options) == 0 || rule.pass(b) != pass {
					continue
				}
				account := NationAccount(owners[i])
				r := choose(l, account, rule, b, labour[i])
				o := &rule.options[r.option]
				transfers = o.transfers(transfers[:0], account, r.level, rule.extracts)
				if len(transfers) == 0 {
					r.level = 0
				}
				e.provinces[i].runs[at] = r
				if len(transfers) == 0 {
					continue
				}
				if err := l.Move(transfers...); err != nil {
					return err
				}
				labour[i] -= partUp(o.labour, r.level)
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

// Limit is what kept a building from making more in the last economy tick.
type Limit uint8

// The limits. Saved matches hold these numbers, so add new ones at the end.
const (
	// NoProduct is for a building that has nothing to make, such as a road.
	NoProduct Limit = iota
	// NoLimit is for a building that made as much as it can.
	NoLimit
	// LackOfLabour is for a building that the labour of its province did not suffice for.
	LackOfLabour
	// LackOfInput is for a workshop that the nation had too little of an input for.
	LackOfInput
)

// run is what a building did in an economy tick.
type run struct {
	option uint8           // The position in buildingRule.options.
	level  kernel.Quantity // The share of its full output, from 0 to 1.
	limit  Limit
	input  uint8 // For LackOfInput, the position in option.inputs.
}

// choose returns what a building does this tick, and the share of its full output that labour and inputs
// allow, in whole thousandths. A workshop with several recipes runs the one that it can run most of, or
// the first of them if several are equal.
func choose(l *Ledger, from Account, rule *buildingRule, b building, labour kernel.Quantity) run {
	first, last := 0, len(rule.options)
	if rule.extracts {
		first, last = int(b.option), int(b.option)+1
	}
	best := run{level: -1}
	for i := first; i < last; i++ {
		o := &rule.options[i]
		possible := run{option: uint8(i), level: share(labour, o.labour), limit: LackOfLabour} //nolint:gosec // newRules checks it.
		for at, in := range o.inputs {
			if part := share(l.Balance(from, in.asset), in.amount); part < possible.level {
				possible.level, possible.limit, possible.input = part, LackOfInput, uint8(at) //nolint:gosec // A few.
			}
		}
		if possible.level == kernel.One {
			possible.limit = NoLimit
		}
		if possible.level > best.level {
			best = possible
		}
	}
	return best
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
