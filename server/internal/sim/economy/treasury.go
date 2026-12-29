package economy

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// nation is what the economy knows of a nation besides its account in the ledger.
//
// The ledger holds no balance below zero, so a treasury below zero is an empty account and a debt. Lending
// creates the money for the reason Borrowing, and paying back destroys it for the reason Repayment. The
// debts of all nations are therefore always what was borrowed less what was paid back and what was written off.
type nation struct {
	id world.NationID // It never changes.
	// rules are those of the economy with what the technologies of the nation change. They are not part of
	// the state, because they follow from what it knows. See [Economy.SetEffects].
	rules *rules
	debt  kernel.Quantity
	// earned is the income since the last governance tick, and income the average per hour.
	earned, income kernel.Quantity
	// taxed is what the nation took in taxes since the last governance tick, of which a vassal pays its tribute.
	taxed kernel.Quantity
	limit kernel.Quantity // The largest debt before the nation is insolvent.
	// insolventSince is the economy tick at which the nation became insolvent, or 0 if it is not.
	insolventSince kernel.Tick
	bankrupt       bool // Until the end of the tick, see [Economy.Liquidate].
	// gone says that the nation has lost the game, for good. It has no economy any more, like a minor nation.
	gone bool
	// foodBefore is the stock of food at the last governance tick.
	foodBefore kernel.Quantity
	// transport is what the nation could carry in the last economy tick, and what it did.
	transport Transport
	move      relocation // Of its capital, see capital.go.
}

// Stage says how solvent a nation is.
type Stage uint8

// The stages, from best to worst. The effects are in the Solvency section of docs/design/gameplay.md.
const (
	Solvent Stage = iota
	InDebt
	// Insolvent nations cannot build, recruit or train.
	Insolvent
	// Bankrupt nations lose the game at the end of the tick, if [Economy.Liquidate] does not save them. Until then
	// they neither earn nor pay.
	Bankrupt
)

func (n *nation) stage() Stage {
	switch {
	case n.bankrupt:
		return Bankrupt
	case n.insolventSince != 0:
		return Insolvent
	case n.debt > 0:
		return InDebt
	}
	return Solvent
}

// nation returns the state of a nation, or nil if there is none with this ID.
func (e *Economy) nation(id world.NationID) *nation {
	i, ok := e.position(id)
	if !ok {
		return nil
	}
	return &e.nations[i]
}

// nationAt returns the place in nations of one that exists.
func (e *Economy) nationAt(id world.NationID) int {
	i, _ := e.position(id)
	return i
}

// position returns the place of a nation in nations, and whether it has an economy.
func (e *Economy) position(id world.NationID) (int, bool) {
	if i := int(id) - 1; i >= 0 && i < len(e.nations) && e.nations[i].id == id { // So it is as long as players come first.
		return i, !e.nations[i].gone
	}
	i, ok := slices.BinarySearchFunc(e.nations, id, func(n nation, id world.NationID) int { return cmp.Compare(n.id, id) })
	return i, ok && !e.nations[i].gone
}

// Finances describes the money of a nation, in thousandths of a ducat.
type Finances struct {
	// Treasury is the money that the nation has, less its debt.
	Treasury kernel.Quantity
	// CreditLimit is how far the treasury can go below zero before the nation is insolvent.
	CreditLimit kernel.Quantity
	// Income is the average per hour.
	Income kernel.Quantity
	Stage  Stage
	// InsolventSince is the tick at which the nation became insolvent, or 0 if it is not.
	InsolventSince kernel.Tick
}

// Finances returns the finances of a nation. They are zero if there is no such nation.
func (e *Economy) Finances(l *Ledger, id world.NationID) Finances {
	n := e.nation(id)
	if n == nil {
		return Finances{}
	}
	return Finances{
		Treasury: l.Balance(NationAccount(id), Money) - n.debt, CreditLimit: n.limit, Income: n.income,
		Stage: n.stage(), InsolventSince: n.insolventSince,
	}
}

// Taxed returns what a nation has taken in taxes since the last governance tick, and 0 if there is no such nation.
func (e *Economy) Taxed(id world.NationID) kernel.Quantity {
	n := e.nation(id)
	if n == nil {
		return 0
	}
	return n.taxed
}

// Inherit gives the debt of a nation that is gone to its heir, with the income and the credit limit that go with it.
// The money itself is in the ledger.
func (e *Economy) Inherit(id, heir world.NationID) error {
	from, to := e.nation(id), e.nation(heir)
	if from == nil || to == nil || from == to {
		return fmt.Errorf("nation %d inherits from %d: %w", heir, id, ErrState)
	}
	for _, p := range [][2]*kernel.Quantity{
		{&to.debt, &from.debt},
		{&to.earned, &from.earned},
		{&to.income, &from.income},
		{&to.limit, &from.limit},
		{&to.foodBefore, &from.foodBefore},
	} {
		both, err := p[0].Add(*p[1])
		if err != nil {
			return fmt.Errorf("nation %d inherits from %d: %w", heir, id, err)
		}
		*p[0], *p[1] = both, 0
	}
	from.insolventSince, from.taxed = 0, 0 // The heir did not take these taxes, so it owes no tribute of them.
	e.revision++
	return nil
}

// sum adds up amounts and keeps the first error.
type sum struct {
	total kernel.Quantity
	err   error
}

func (s *sum) add(q kernel.Quantity, err error) {
	if s.err == nil {
		s.err = err
	}
	if s.err == nil {
		s.total, s.err = s.total.Add(q)
	}
}

// settle does the money of one economy tick: income, then upkeep, then debt. Income is taxes and coins,
// and upkeep is for buildings and units. What a nation cannot pay it borrows, and money that it has left
// goes to its debt first. An overextended nation collects less of its taxes and pays more for its army.
func (e *Economy) settle(w *world.World, l *Ledger, tick kernel.Tick) error {
	taxes, costs := make([]sum, len(e.nations)), make([]sum, len(e.nations))
	army := make([]sum, len(e.nations))
	governance, _ := e.administration(w)
	occupied := e.occupied(w)
	for i, owner := range e.owners(w) {
		n, ok := e.position(owner)
		if !ok {
			continue
		}
		if !occupied[i] {
			taxes[n].add(e.nations[n].rules.tax(&e.provinces[i]))
		}
		for _, b := range e.provinces[i].buildings {
			costs[n].add(e.rules.buildings[b.kind].upkeep, nil)
		}
	}
	for u := range w.Units() {
		n, ok := e.position(u.Owner)
		if !ok { // Nobody pays for the garrisons of minor nations.
			continue
		}
		to := &costs[n]
		if e.rules.soldiers[u.Type] {
			to = &army[n]
		}
		to.add(e.nations[n].rules.unitUpkeep[u.Type], nil)
	}
	for i := range e.nations {
		n := &e.nations[i]
		if n.bankrupt || n.gone {
			continue
		}
		if err := cmp.Or(army[i].err, taxes[i].err); err != nil {
			return fmt.Errorf("nation %d: %w", n.id, err)
		}
		taxes[i].total = part(taxes[i].total, kernel.Quantity(governance[i].TaxEfficiency)*kernel.One/100)
		costs[i].add(scaleUp(army[i].total, governance[i].ArmyUpkeep))
		if err := e.settleNation(l, n, taxes[i], costs[i]); err != nil {
			return fmt.Errorf("nation %d: %w", n.id, err)
		}
		n.rate(tick, e.rules.balance.bankruptcy)
	}
	return e.checkDebts(l)
}

// tax returns what a province pays per economy tick, rounded down.
func (r *rules) tax(p *province) (kernel.Quantity, error) {
	tax, err := p.population().Mul(r.balance.taxPerPopulation)
	if r.hunger(p) >= Rioting {
		tax = part(tax, r.balance.riotTax)
	}
	return tax, err
}

func (e *Economy) settleNation(l *Ledger, n *nation, taxes, costs sum) error {
	account := NationAccount(n.id)
	var transfers []Transfer
	earned := taxes
	if taxes.total > 0 {
		transfers = append(transfers, Transfer{Outside, account, Money, taxes.total, Taxation})
	}
	taxed := taxes
	taxed.add(n.taxed, nil)
	for _, metal := range e.rules.coins {
		stock := l.Balance(account, metal.asset)
		coins, err := stock.Mul(metal.amount)
		earned.add(coins, err)
		if coins > 0 {
			transfers = append(transfers,
				Transfer{account, Outside, metal.asset, stock, MintedMetal}, Transfer{Outside, account, Money, coins, Coinage})
		}
	}
	earned.add(n.earned, nil)
	for _, s := range []sum{earned, taxed, costs} {
		if s.err != nil {
			return s.err
		}
	}
	n.earned, n.taxed = earned.total, taxed.total
	if err := l.Move(transfers...); err != nil {
		return err
	}
	if err := n.pay(l, costs.total, Upkeep); err != nil {
		return err
	}
	return n.repay(l)
}

// pay destroys money for a reason that the nation cannot avoid, and borrows what is missing. There is no
// limit, because the limit decides only what stage the nation is in.
func (n *nation) pay(l *Ledger, cost kernel.Quantity, reason Reason) error {
	if cost == 0 {
		return nil
	}
	account := NationAccount(n.id)
	transfers := []Transfer{{account, Outside, Money, cost, reason}}
	if missing := cost - l.Balance(account, Money); missing > 0 {
		debt, err := n.debt.Add(missing)
		if err != nil {
			return err
		}
		n.debt = debt
		transfers = append([]Transfer{{Outside, account, Money, missing, Borrowing}}, transfers...)
	}
	return l.Move(transfers...)
}

// rate decides whether the nation is insolvent or bankrupt.
func (n *nation) rate(tick, bankruptcy kernel.Tick) {
	switch {
	case n.debt <= n.limit:
		n.insolventSince = 0
	case n.insolventSince == 0:
		n.insolventSince = tick
	default:
		n.bankrupt = tick-n.insolventSince >= bankruptcy
	}
}

// Govern is the governance tick: births and deaths, then interest and the credit limits for the next hour.
// The function returns the reputation of a nation.
func (e *Economy) Govern(w *world.World, l *Ledger, reputation func(world.NationID) int64) error {
	e.revision++
	if err := e.grow(w, l); err != nil {
		return fmt.Errorf("population: %w", err)
	}
	for i := range e.nations {
		n := &e.nations[i]
		n.taxed = 0
		if n.bankrupt || n.gone {
			continue
		}
		if err := e.governNation(l, n, reputation(n.id)); err != nil {
			return fmt.Errorf("credit of nation %d: %w", n.id, err)
		}
	}
	return e.checkDebts(l)
}

func (e *Economy) governNation(l *Ledger, n *nation, reputation int64) error {
	balance := &n.rules.balance
	// Each hour moves the average a little towards the newest income. Neither is negative, so the
	// difference fits.
	step, _ := (n.earned - n.income).Scale(1, balance.incomeHours)
	n.income += step
	n.earned = 0
	interest, _ := (-n.debt).Scale(balance.interestPercent, 100) // At most the debt. Rounded against the debtor.
	if err := n.pay(l, -interest, Interest); err != nil {
		return err
	}
	percent := max(0, 100+(reputation-balance.evenReputation)*balance.creditPerReputation)
	var err error
	n.limit, err = n.income.Scale(balance.creditHours*percent, 100)
	return err
}

// checkDebts proves that the debts are what was lent and neither paid back nor written off.
func (e *Economy) checkDebts(l *Ledger) error {
	var debts sum
	for _, n := range e.nations {
		debts.add(n.debt, nil)
	}
	debts.add(e.writtenOff, nil)
	if debts.err != nil {
		return debts.err
	}
	if debts.total != l.Flow(Borrowing, Money)-l.Flow(Repayment, Money) {
		return fmt.Errorf("%w: debts", ErrNotConserved)
	}
	return nil
}
