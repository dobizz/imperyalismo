package economy

import (
	"errors"
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrYear reports a game year of an impossible length.
var ErrYear = errors.New("invalid game year")

// ticksPerHour is the number of economy ticks between two governance ticks.
const ticksPerHour = int64(kernel.Governance / kernel.Economy)

// Start gives a new match its people, buildings and stockpiles. Call it once, after the deposits are
// placed. The rules are in the Start section of docs/design/gameplay.md and the numbers in
// content/balance/economy.yaml. A game year lasts ticksPerYear, which must be positive.
func (e *Economy) Start(w *world.World, l *Ledger, ticksPerYear int64) error {
	if ticksPerYear < 1 || ticksPerYear > largeNumber {
		return fmt.Errorf("%w: a year of %d ticks", ErrYear, ticksPerYear)
	}
	e.revision++
	e.ticksPerYear = ticksPerYear
	for p := range w.Provinces() {
		if !p.Sea {
			e.provinces[p.ID-1].laborers = e.rules.balance.startProvince
		}
	}
	for n := range w.Nations() {
		e.provinces[n.Capital-1].laborers = e.rules.balance.startCapital
	}
	for n := range w.Nations() {
		if err := e.startNation(w, l, n); err != nil {
			return fmt.Errorf("start of %s: %w", n.Key, err)
		}
	}
	// The seats need the links of every nation, and the first income what the seats leave of the taxes.
	for n := range w.Players() {
		e.startSeats(w, n)
	}
	for n := range w.Players() {
		if err := e.startIncome(w, n); err != nil {
			return fmt.Errorf("start of %s: %w", n.Key, err)
		}
	}
	l.open = nil // What a nation starts with is no income of the first minute.
	return e.refill(w)
}

func (e *Economy) startNation(w *world.World, l *Ledger, n world.Nation) error {
	balance := &e.rules.balance
	own := ownedBy(w, n)
	var food sum // Per economy tick.
	for _, id := range own {
		food.add(e.provinces[id-1].population().Mul(balance.foodPerPopulation))
	}
	if food.err != nil {
		return food.err
	}
	need := food.total
	for _, staple := range e.rules.staples {
		for _, id := range own {
			if e.startExtraction(w, id, func(o *option) bool { return o.outputs[0].asset == staple }) != 0 {
				break
			}
		}
	}
	target, err := need.Scale(balance.startFoodPercent, 100)
	if err != nil {
		return err
	}
	// One building per province in each round, so that the farms spread over the land.
	for output, added := kernel.Quantity(0), true; output < target && added; {
		added = false
		for _, id := range own {
			if output >= target {
				break
			}
			more := e.startExtraction(w, id, func(o *option) bool { return o.food })
			output += more
			added = added || more > 0
		}
	}

	e.startLinks(n, own)
	if n.Minor { // What it owns is not for the economy to say.
		return nil
	}
	state := e.nation(n.ID)
	stored, err := need.Scale(balance.startFoodTicks, 1)
	if err != nil {
		return err
	}
	state.foodBefore = stored
	stock := []amount{{Money, balance.startMoney}, {e.rules.stapleFood, stored}}
	for _, staple := range e.rules.staples {
		stock = append(stock, amount{staple, balance.startStaples})
	}
	paper, err := balance.startPaper.Scale(e.ticksPerYear, int64(kernel.Governance))
	if err != nil {
		return err
	}
	stock = append(stock, amount{"paper", paper})
	for _, a := range stock {
		if a.amount == 0 {
			continue
		}
		if err := l.Move(Transfer{Outside, NationAccount(n.ID), a.asset, a.amount, Endowment}); err != nil {
			return err
		}
	}
	return nil
}

// startExtraction adds the building with the largest output among the accepted ones that the province has
// room and labour for, and returns its output, or 0 if there is none. It leaves out what technologies add to
// outputs, so that a nation that farms better has more food and not fewer farms.
func (e *Economy) startExtraction(w *world.World, id world.ProvinceID, accept func(*option) bool) kernel.Quantity {
	p := &e.provinces[id-1]
	if len(p.buildings) >= min(e.rules.balance.startBuildingsLimit, e.rules.balance.slots) {
		return 0
	}
	labour := p.laborers
	for _, b := range p.buildings {
		labour -= e.rules.buildings[b.kind].options[b.option].labour
	}
	var best building
	var output kernel.Quantity
	for kind := range e.rules.buildings {
		rule := &e.rules.buildings[kind]
		for choice := range rule.options {
			o := &rule.options[choice]
			if !rule.extracts || !accept(o) || o.labour > labour || o.outputs[0].amount <= output {
				continue
			}
			b := building{kind: uint16(kind), option: uint8(choice)} //nolint:gosec // newRules checks both.
			var ok bool
			// No nation has surveyed anything yet, so there is no need to say whose building it is.
			if b.deposit, ok = e.findSite(w, 0, id, b.kind, b.option); ok {
				best, output = b, o.outputs[0].amount
			}
		}
	}
	if output > 0 {
		p.buildings = append(p.buildings, best)
	}
	return output
}

// startIncome lets the first taxes of a nation stand in for an average of income until there is one, and sets
// its credit limit by it.
func (e *Economy) startIncome(w *world.World, n world.Nation) error {
	state := e.nation(n.ID)
	var taxes sum // Per economy tick.
	for _, id := range ownedBy(w, n) {
		taxes.add(state.rules.tax(&e.provinces[id-1]))
	}
	if taxes.err != nil {
		return taxes.err
	}
	collected := part(taxes.total, kernel.Quantity(e.Governance(w, n.ID).TaxEfficiency)*kernel.One/100)
	var err error
	if state.income, err = collected.Scale(ticksPerHour, 1); err != nil {
		return err
	}
	state.limit, err = state.income.Scale(state.rules.balance.creditHours, 1)
	return err
}
