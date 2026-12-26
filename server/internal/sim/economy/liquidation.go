package economy

import (
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The rules of this file are in the Solvency section of docs/design/gameplay.md.

// Bankrupts returns the nations that are bankrupt now, in the order of their IDs.
func (e *Economy) Bankrupts() []world.NationID {
	var list []world.NationID
	for i := range e.nations {
		if e.nations[i].bankrupt && !e.nations[i].gone {
			list = append(list, e.nations[i].id)
		}
	}
	return list
}

// Liquidate sells the goods of a bankrupt nation until its debt is paid, and reports whether that was enough. Then the
// nation is as solvent as any without a debt. If not, all its goods are gone and it stays bankrupt.
//
// The goods leave the match at a price in thousandths of a ducat per unit, which may be 0 for what nobody wants. They go
// in whole units, those that nobody eats first and otherwise in the order of their keys. The nation gets no more than
// it owes, so that no price can make it rich. Take back its offers before, so that it has all that it can sell.
func (e *Economy) Liquidate(l *Ledger, id world.NationID, price func(Asset) int64) (bool, error) {
	n := e.nation(id)
	if n == nil || !n.bankrupt {
		return false, fmt.Errorf("liquidate nation %d: %w", id, ErrState)
	}
	e.revision++
	if err := n.repay(l); err != nil {
		return false, err
	}
	for _, edible := range []bool{false, true} {
		for _, good := range l.assets[1:] { // Money is the first.
			if slices.Contains(e.rules.food, good) != edible {
				continue
			}
			if err := n.sellOff(l, good, price(good)); err != nil {
				return false, fmt.Errorf("liquidate %s of nation %d: %w", good, id, err)
			}
		}
	}
	if n.debt > 0 {
		return false, nil
	}
	n.bankrupt, n.insolventSince = false, 0
	return true, nil
}

// repay pays back as much of the debt as there is money for.
func (n *nation) repay(l *Ledger) error {
	account := NationAccount(n.id)
	back := min(n.debt, l.Balance(account, Money))
	if back == 0 {
		return nil
	}
	n.debt -= back
	return l.Move(Transfer{account, Outside, Money, back, Repayment})
}

// sellOff sells as many whole units of a good as the debt needs, or all of them.
func (n *nation) sellOff(l *Ledger, good Asset, price int64) error {
	account := NationAccount(n.id)
	units := int64(l.Balance(account, good) / kernel.One)
	if price <= 0 || units == 0 || n.debt == 0 {
		return nil
	}
	units = min(units, (int64(n.debt)-1)/price+1)
	money := n.debt
	if value, err := kernel.Quantity(units).Scale(price, 1); err == nil { // Otherwise it is more than any debt.
		money = min(money, value)
	}
	if err := l.Move(
		Transfer{account, Outside, good, kernel.Quantity(units) * kernel.One, Liquidated},
		Transfer{Outside, account, Money, money, Liquidation},
	); err != nil {
		return err
	}
	return n.repay(l)
}

// Has reports whether a nation has an economy, which minor nations and those that have lost do not.
func (e *Economy) Has(id world.NationID) bool { return e.nation(id) != nil }

// Close ends the economy of a nation that has lost the game. Nobody owes its debt any more. Its money and goods stay in
// the ledger, and what is under way in its provinces has to be handed over before, see [Economy.HandOver].
func (e *Economy) Close(id world.NationID) error {
	n := e.nation(id)
	if n == nil {
		return fmt.Errorf("close the economy of nation %d: %w", id, ErrState)
	}
	written, err := e.writtenOff.Add(n.debt)
	if err != nil {
		return fmt.Errorf("write off the debt of nation %d: %w", id, err)
	}
	e.writtenOff = written
	*n = nation{id: n.id, rules: n.rules, gone: true}
	e.revision++
	return nil
}

// StateClosed codes which nations have no economy any more and what they owed, which version 14 of snapshots added.
func (e *Economy) StateClosed(c *kernel.Coder) {
	for i := range e.nations {
		c.Bool(&e.nations[i].gone)
	}
	kernel.CodeInt(c, &e.writtenOff)
}
