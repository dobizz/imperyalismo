package economy

import (
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// Problem is what a [Discrepancy] is about.
type Problem string

// The problems.
const (
	// WrongTotal is an asset of which the accounts together hold more or less than was created and not destroyed.
	WrongTotal Problem = "total"
	// BelowZero is an account that holds less than nothing. Nothing is expected of it but zero or more.
	BelowZero Problem = "below zero"
	// ImpossibleFlow is a total below zero for a reason, or one for a reason that neither creates nor destroys.
	ImpossibleFlow Problem = "impossible flow"
	// WrongDebt is a sum of all debts that is not what was lent and neither paid back nor written off.
	WrongDebt Problem = "debt"
	// Overflow is a total that is too large to add up, so nobody can say what it is.
	Overflow Problem = "overflow"
)

// Discrepancy is one thing that does not add up. It is secret, because it comes from the whole state.
type Discrepancy struct {
	Problem Problem `json:"problem"`
	Asset   Asset   `json:"asset"`
	// Where names the account or the reason, if the problem is about a single one.
	Where string `json:"where,omitempty"`
	// Expected and Actual are in thousandths. Both are 0 for an Overflow.
	Expected kernel.Quantity `json:"expected"`
	Actual   kernel.Quantity `json:"actual"`
}

// accountNames are for people who look into a discrepancy.
var accountNames = [accountKindCount]string{
	KindOutside: "outside", KindNation: "nation", KindEscrow: "escrow", KindCargo: "cargo",
	KindConstruction: "construction", KindRecruitment: "recruitment",
}

// Audit returns everything that does not add up in the ledger and in the debts, or nothing if goods and money are conserved. It
// finds what [Ledger.Check] finds, but goes on to the end and has the amounts. It changes nothing. The rules check themselves
// with Check. This is for the host of a match, which must not rely on that.
func (e *Economy) Audit(l *Ledger) []Discrepancy { return append(l.audit(), e.auditDebts(l)...) }

func (l *Ledger) audit() (list []Discrepancy) {
	for column, asset := range l.assets {
		var created, destroyed, held sum
		for reason := range Reason(reasonCount) {
			amount := l.flows[reason][column]
			switch {
			case amount < 0 || amount > 0 && !reason.IsSource() && !reason.IsSink():
				list = append(list, Discrepancy{Problem: ImpossibleFlow, Asset: asset, Where: reason.String(), Actual: amount})
			case reason.IsSource():
				created.add(amount, nil)
			case reason.IsSink():
				destroyed.add(amount, nil)
			}
		}
		for _, r := range l.accounts {
			amount := r.balances[column]
			if amount < 0 {
				where := fmt.Sprintf("%s %d", accountNames[r.account.kind], r.account.id)
				list = append(list, Discrepancy{Problem: BelowZero, Asset: asset, Where: where, Actual: amount})
			}
			held.add(amount, nil)
		}
		// Neither is below zero, so their difference fits.
		expected := created.total - destroyed.total
		switch {
		case created.err != nil || destroyed.err != nil || held.err != nil:
			list = append(list, Discrepancy{Problem: Overflow, Asset: asset})
		case expected != held.total:
			list = append(list, Discrepancy{Problem: WrongTotal, Asset: asset, Expected: expected, Actual: held.total})
		}
	}
	return list
}

func (e *Economy) auditDebts(l *Ledger) []Discrepancy {
	var debts sum
	for _, n := range e.nations {
		debts.add(n.debt, nil)
	}
	debts.add(e.writtenOff, nil)
	expected, err := l.Flow(Borrowing, Money).Sub(l.Flow(Repayment, Money))
	switch {
	case debts.err != nil || err != nil:
		return []Discrepancy{{Problem: Overflow, Asset: Money, Where: "debts"}}
	case debts.total != expected:
		return []Discrepancy{{Problem: WrongDebt, Asset: Money, Expected: expected, Actual: debts.total}}
	}
	return nil
}
