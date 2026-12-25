package economy

import (
	"slices"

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
// What is made outside the capital must be carried there. There is no store in the provinces, so what cannot
// be carried is not made: a building runs only as far as its goods can be carried.
func (e *Economy) produce(w *world.World, l *Ledger) error {
	owners, links := e.owners(w), e.links(w)
	for i, owner := range owners {
		if _, ok := e.position(owner); !ok { // A minor nation makes nothing.
			owners[i] = 0
		}
	}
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
	if err := e.refill(w); err != nil {
		return err
	}
	var transfers []Transfer // Used again for each building.
	for pass := range passCount {
		loads := e.plan(l, pass, owners, links, slices.Clone(labour))
		divided := make([]shares, len(e.nations))
		for i, n := range e.nations {
			t := n.transport
			divided[i] = divide(t.Land-t.LandUsed, t.Sea-t.SeaUsed, loads[i])
		}
		for i := range e.provinces {
			if owners[i] == 0 {
				continue
			}
			nation, account := e.nationAt(owners[i]), NationAccount(owners[i])
			have := func(a Asset) kernel.Quantity { return l.Balance(account, a) }
			for at, b := range e.provinces[i].buildings {
				rule := &e.nations[nation].rules.buildings[b.kind]
				if len(rule.options) == 0 || rule.pass(b) != pass || e.provinces[i].isBroken(at) {
					continue
				}
				r := e.provinces[i].runs[at] // As planned.
				switch links[i] {
				case ByCapital:
					r = choose(have, rule, b, labour[i])
				case NoLink, Blockaded:
					r.level, r.limit, r.input = 0, LackOfTransport, 0
				default:
					r = carried(have, rule, r, labour[i], divided[nation].of(links[i]))
				}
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
				for _, out := range o.outputs {
					e.nations[nation].transport.carry(links[i], part(out.amount, r.level))
				}
			}
		}
	}
	return nil
}

// plan works out what each building of a pass would make if anything could be carried, and writes it to the
// runs. It returns what that would need of the capacity of each nation, by position in Economy.nations. It
// does not change the ledger, and the labour that it is given must be a copy.
func (e *Economy) plan(l *Ledger, pass int, owners []world.NationID, links []Connection, labour []kernel.Quantity) []demand {
	loads := make([]demand, len(e.nations))
	type stock struct {
		nation world.NationID
		asset  Asset
	}
	changed := map[stock]kernel.Quantity{} // What the planned work adds to the ledger. For lookup only.
	var transfers []Transfer
	for i := range e.provinces {
		if owners[i] == 0 {
			continue
		}
		nation, account := e.nationAt(owners[i]), NationAccount(owners[i])
		have := func(a Asset) kernel.Quantity { return l.Balance(account, a) + changed[stock{owners[i], a}] }
		cutOff := links[i] == NoLink || links[i] == Blockaded
		for at, b := range e.provinces[i].buildings {
			rule := &e.nations[nation].rules.buildings[b.kind]
			if len(rule.options) == 0 || rule.pass(b) != pass {
				continue
			}
			if e.provinces[i].isBroken(at) { // It takes no labour, so others can have it.
				e.provinces[i].runs[at] = run{option: b.option, limit: Sabotaged}
				continue
			}
			r := choose(have, rule, b, labour[i])
			e.provinces[i].runs[at] = r
			o := &rule.options[r.option]
			transfers = o.transfers(transfers[:0], account, r.level, rule.extracts)
			if cutOff || len(transfers) == 0 { // It takes nothing.
				continue
			}
			for _, t := range transfers {
				if t.From == account {
					changed[stock{owners[i], t.Asset}] -= t.Amount
				} else {
					changed[stock{owners[i], t.Asset}] += t.Amount
				}
			}
			labour[i] -= partUp(o.labour, r.level)
			for _, out := range o.outputs {
				// Rounded up, so that the shares never add up to more than there is.
				loads[nation].add(links[i], partUp(out.amount, r.level))
			}
		}
	}
	return loads
}

// carried returns what a building does that was planned to make so much, if only a share of that can be
// carried. It keeps to the planned option, so that it never makes more than was counted.
func carried(have func(Asset) kernel.Quantity, rule *buildingRule, planned run, labour, fits kernel.Quantity) run {
	r := assess(have, rule, int(planned.option), labour)
	if most := part(planned.level, fits); r.level >= most {
		if most < planned.level {
			return run{option: planned.option, level: most, limit: LackOfTransport}
		}
		return planned
	}
	return r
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
	// LackOfTransport is for a building whose goods could not all be carried to the capital.
	LackOfTransport
	// Sabotaged is for a building that somebody sabotaged. The owner is not told who.
	Sabotaged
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
func choose(have func(Asset) kernel.Quantity, rule *buildingRule, b building, labour kernel.Quantity) run {
	first, last := 0, len(rule.options)
	if rule.extracts {
		first, last = int(b.option), int(b.option)+1
	}
	best := run{level: -1}
	for i := first; i < last; i++ {
		if possible := assess(have, rule, i, labour); possible.level > best.level {
			best = possible
		}
	}
	return best
}

// assess is choose for one option.
func assess(have func(Asset) kernel.Quantity, rule *buildingRule, i int, labour kernel.Quantity) run {
	o := &rule.options[i]
	possible := run{option: uint8(i), level: share(labour, o.labour), limit: LackOfLabour} //nolint:gosec // newRules checks it.
	for at, in := range o.inputs {
		if part := share(have(in.asset), in.amount); part < possible.level {
			possible.level, possible.limit, possible.input = part, LackOfInput, uint8(at) //nolint:gosec // A few.
		}
	}
	if possible.level == kernel.One {
		possible.limit = NoLimit
	}
	return possible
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
