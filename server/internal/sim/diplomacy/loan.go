package diplomacy

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is about subsidies and loans: terms that are paid in instalments on whole hours, from what the
// payer has at the time. Nothing of an instalment is set aside before it is due.
//
// The instalments that are due at a governance tick are paid in the order of the ticks at which they became
// due, the oldest first. Those of the same tick are paid in the order in which their treaties were proposed,
// and then in that of their terms. What one instalment brings in can pay a later one in the same tick.

// Bank says how the money of the nations stands. It is the economy of the match.
type Bank interface {
	Finances(ledger *economy.Ledger, nation world.NationID) economy.Finances
}

// noBank is the Bank before [Treaties.UseBank]: no nation has a debt.
type noBank struct{}

func (noBank) Finances(l *economy.Ledger, n world.NationID) economy.Finances {
	return economy.Finances{Treasury: l.Balance(economy.NationAccount(n), economy.Money)}
}

// UseBank sets where debts are kept. Without it no nation has one.
func (t *Treaties) UseBank(b Bank) { t.bank = b }

// scheduled is a term that is paid in instalments.
type scheduled interface {
	Term
	// debtor is the side that pays the instalments.
	debtor() Side
	owed() (economy.Asset, kernel.Quantity)
	plan() schedule
}

// schedule is when the instalments of a term are due.
type schedule struct {
	// Every is the hours between two instalments, and Times how many there are.
	Every, Times int64
}

func (s *schedule) code(c *kernel.Coder) {
	kernel.CodeInt(c, &s.Every)
	kernel.CodeInt(c, &s.Times)
}

func (s *schedule) plan() schedule      { return *s }
func (s *schedule) length() kernel.Tick { return hours(s.Every * s.Times) }

func (s *schedule) fits(r *treatyRules) bool {
	return s.Every >= 1 && s.Every <= r.interval && s.Times >= 1 && s.Times <= r.instalments &&
		s.Every*s.Times <= r.scheduleHours // Both are small, see NewTreaties.
}

// Subsidy gives an amount of money or of one good every some hours, some times.
type Subsidy struct {
	Payer Side
	Asset economy.Asset
	// Amount is that of one instalment.
	Amount kernel.Quantity
	schedule
}

// NewSubsidy returns a subsidy of an amount every some hours, some times.
func NewSubsidy(payer Side, asset economy.Asset, amount kernel.Quantity, every, times int64) *Subsidy {
	return &Subsidy{payer, asset, amount, schedule{every, times}}
}

func (*Subsidy) kind() termKind { return kindSubsidy }

func (t *Subsidy) code(c *kernel.Coder) {
	kernel.CodeInt(c, &t.Payer)
	c.Text((*string)(&t.Asset))
	kernel.CodeInt(c, &t.Amount)
	t.schedule.code(c)
}

func (t *Subsidy) valid(r *treatyRules) bool {
	return t.Payer.valid() && slices.Contains(r.assets, t.Asset) && t.fits(r) &&
		t.Amount > 0 && int64(t.Amount) <= math.MaxInt64/t.Times
}

func (t *Subsidy) binds(side Side) bool                 { return side == t.Payer }
func (t *Subsidy) debtor() Side                         { return t.Payer }
func (*Subsidy) hold(*parties, Side) []economy.Transfer { return nil }
func (*Subsidy) giveBack(*parties, Side) []economy.Transfer {
	return nil
}
func (*Subsidy) fulfil(*parties) []economy.Transfer { return nil }

func (t *Subsidy) owed() (economy.Asset, kernel.Quantity) {
	return t.Asset, t.Amount * kernel.Quantity(t.Times)
}

// Loan lends money with the signature. The other side pays back a total that the term names, in equal
// instalments, of which the last takes what rounding leaves. There is no other interest.
type Loan struct {
	Lender Side
	// Amount is what is lent, and Repayment what is paid back in all.
	Amount, Repayment kernel.Quantity
	schedule
}

// NewLoan returns a loan that is paid back every some hours, some times.
func NewLoan(lender Side, amount, repayment kernel.Quantity, every, times int64) *Loan {
	return &Loan{lender, amount, repayment, schedule{every, times}}
}

func (*Loan) kind() termKind { return kindLoan }

func (t *Loan) code(c *kernel.Coder) {
	kernel.CodeInt(c, &t.Lender)
	kernel.CodeInt(c, &t.Amount)
	kernel.CodeInt(c, &t.Repayment)
	t.schedule.code(c)
}

func (t *Loan) valid(r *treatyRules) bool {
	if !t.Lender.valid() || !t.fits(r) || t.Amount <= 0 || t.Repayment < t.Amount ||
		int64(t.Repayment) < t.Times { // Each instalment is something.
		return false
	}
	most, err := t.Amount.Scale(r.repaymentPercent, 100)
	return err != nil || t.Repayment <= most // A limit that does not fit in a number limits nothing.
}

func (t *Loan) binds(side Side) bool { return side == t.debtor() }
func (t *Loan) debtor() Side         { return t.Lender.Opposite() }

func (t *Loan) owed() (economy.Asset, kernel.Quantity) { return economy.Money, t.Repayment }

// hold, giveBack and fulfil move what is lent, like a payment.
func (t *Loan) principal() *Payment {
	return &Payment{Payer: t.Lender, Asset: economy.Money, Amount: t.Amount}
}

func (t *Loan) hold(p *parties, side Side) []economy.Transfer { return t.principal().hold(p, side) }
func (t *Loan) giveBack(p *parties, side Side) []economy.Transfer {
	return t.principal().giveBack(p, side)
}
func (t *Loan) fulfil(p *parties) []economy.Transfer { return t.principal().fulfil(p) }

// contract is how far a subsidy or a loan of a signed treaty has got. It stays as long as the treaty, unless
// the term ends before it is paid.
type contract struct {
	treaty uint32 // The id.
	clause uint32 // The position of the term.
	paid   kernel.Quantity
	// start is the hour from which the instalments are counted.
	start kernel.Tick
	// called is when all that is left became due, because the borrower broke the treaty or did not pay in time.
	// It is 0 before.
	called kernel.Tick
	// late says that an instalment that is due could not be paid.
	late      bool
	defaulted bool
	// trustless marks a contract that earns no trust, because the two nations had one the other way round.
	trustless bool
}

func (k contract) compare(l contract) int {
	return cmp.Or(cmp.Compare(k.treaty, l.treaty), cmp.Compare(k.clause, l.clause))
}

// trusted is when a nation last earned trust with a subsidy or a loan.
type trusted struct {
	nation world.NationID
	tick   kernel.Tick
}

func compareTrusted(x trusted, n world.NationID) int { return cmp.Compare(x.nation, n) }

// instalment returns the size of all instalments but the last, and how many are paid in full.
func instalment(term scheduled, paid kernel.Quantity) (size kernel.Quantity, done int64) {
	_, total := term.owed()
	times := term.plan().Times
	size = total / kernel.Quantity(times)
	if paid == total {
		return size, times
	}
	return size, min(int64(paid/size), times-1)
}

// left returns what is still owed.
func (k *contract) left(term scheduled) kernel.Quantity {
	_, total := term.owed()
	return total - k.paid
}

// due returns the tick at which the oldest instalment that is not paid is due.
func (k *contract) due(term scheduled) kernel.Tick {
	if k.called != 0 {
		return k.called
	}
	_, done := instalment(term, k.paid)
	return k.start + hours(term.plan().Every*(done+1))
}

// next returns what the oldest instalment that is not paid comes to.
func (k *contract) next(term scheduled) kernel.Quantity {
	size, done := instalment(term, k.paid)
	if k.called != 0 || done >= term.plan().Times-1 {
		return k.left(term)
	}
	return size
}

// term returns the treaty and the term of a contract. It is nil if there is none, which [Treaties.Check] refuses.
func (t *Treaties) term(k contract) (*Treaty, scheduled) {
	i, ok := slices.BinarySearchFunc(t.list, k.treaty, func(x Treaty, id uint32) int { return cmp.Compare(x.id, id) })
	if !ok || int(k.clause) >= len(t.list[i].Clauses) {
		return nil, nil
	}
	term, _ := t.list[i].Clauses[k.clause].Term.(scheduled)
	return &t.list[i], term
}

func (t *Treaties) contractAt(treaty, clause uint32) (int, bool) {
	return slices.BinarySearchFunc(t.contracts, contract{treaty: treaty, clause: clause}, contract.compare)
}

// begin pays out what a signed treaty lends, and starts its contracts.
func (t *Treaties) begin(tick kernel.Tick, ledger *economy.Ledger, treaty *Treaty) error {
	const hour = kernel.Tick(kernel.Governance)
	for i, c := range treaty.Clauses {
		term, ok := c.Term.(scheduled)
		if !ok {
			continue
		}
		if err := ledger.Move(term.fulfil(treaty.parties())...); err != nil {
			return fmt.Errorf("%w: a loan is not covered: %w", ErrTreaties, err)
		}
		k := contract{treaty: treaty.id, clause: uint32(i), start: (tick + hour - 1) / hour * hour} //nolint:gosec // Few.
		payer := treaty.nation(term.debtor())
		for j := range t.contracts {
			other := &t.contracts[j]
			between, its := t.term(*other)
			if its != nil && other.left(its) > 0 && between.Side(payer) != noSide &&
				between.Side(treaty.nation(term.debtor().Opposite())) != noSide && between.nation(its.debtor()) != payer {
				other.trustless, k.trustless = true, true
			}
		}
		place, _ := t.contractAt(k.treaty, k.clause)
		t.contracts = slices.Insert(t.contracts, place, k)
	}
	return nil
}

// borrowed counts the loans that a nation has not paid back, with those that it has asked for.
func (t *Treaties) borrowed(nation world.NationID) int {
	n := 0
	for _, treaty := range t.list {
		if treaty.Signed || treaty.Proposer != nation {
			continue
		}
		n += loansTo(&treaty, Proposer)
	}
	for _, k := range t.contracts {
		treaty, term := t.term(k)
		if _, loan := term.(*Loan); loan && treaty.nation(term.debtor()) == nation && k.left(term) > 0 {
			n++
		}
	}
	return n
}

// loansTo counts the loans in a treaty that lend to a side.
func loansTo(treaty *Treaty, side Side) int {
	n := 0
	for _, c := range treaty.Clauses {
		if loan, ok := c.Term.(*Loan); ok && loan.debtor() == side {
			n++
		}
	}
	return n
}

// mayBorrow checks the limit on loans for the side of a treaty that is about to agree. Only that side may
// learn the answer.
func (t *Treaties) mayBorrow(treaty *Treaty, side Side) error {
	n := loansTo(treaty, side)
	if n > 0 && t.borrowed(treaty.nation(side))+n > t.rules.loans {
		return ErrLimit
	}
	return nil
}

// InDefault reports whether a nation owes a loan that is in default. Until all of it is paid, the nation has no
// credit: whatever money it could set aside elsewhere would be out of reach of its lender.
func (t *Treaties) InDefault(nation world.NationID) bool {
	return slices.ContainsFunc(t.contracts, func(k contract) bool {
		if !k.defaulted {
			return false
		}
		treaty, term := t.term(k)
		return treaty.nation(term.debtor()) == nation && k.left(term) > 0
	})
}

// discredited reports whether a side is in default and would promise money or borrow with a treaty. Only that
// side may learn the answer.
func (t *Treaties) discredited(treaty *Treaty, side Side) bool {
	return slices.ContainsFunc(treaty.Clauses, func(c Clause) bool {
		switch term := c.Term.(type) {
		case *Payment:
			return term.Payer == side && term.Asset == economy.Money
		case *Subsidy:
			return term.Payer == side && term.Asset == economy.Money
		case *Loan:
			return true // It would lend, or borrow.
		}
		return false
	}) && t.InDefault(treaty.nation(side))
}

func (t *Treaties) bankrupt(ledger *economy.Ledger, nation world.NationID) bool {
	return t.bank.Finances(ledger, nation).Stage == economy.Bankrupt
}

// dropBankrupt ends the treaties of bankrupt nations, which neither pay nor receive: what is set aside goes
// back, loans are forgiven, and nobody is blamed. Proposals to a bankrupt nation stay until they lapse, so
// that the proposer learns nothing.
func (t *Treaties) dropBankrupt(ledger *economy.Ledger) error {
	for i := 0; i < len(t.list); {
		treaty := &t.list[i]
		if t.bankrupt(ledger, treaty.Proposer) || treaty.Signed && t.bankrupt(ledger, treaty.Recipient) {
			if err := t.drop(ledger, treaty); err != nil {
				return err
			}
			continue
		}
		i++
	}
	return nil
}

// available returns what a nation can pay an instalment from. A nation in debt has no money to give.
func (t *Treaties) available(ledger *economy.Ledger, nation world.NationID, asset economy.Asset) kernel.Quantity {
	if asset == economy.Money {
		return max(0, t.bank.Finances(ledger, nation).Treasury)
	}
	return ledger.Balance(economy.NationAccount(nation), asset)
}

// collect pays what is due, and then deals with what has been late for too long. See the top of this file for
// the order.
func (t *Treaties) collect(tick kernel.Tick, ledger *economy.Ledger, relations *Relations) error {
	failed := make([]bool, len(t.contracts))
	for {
		best, oldest := -1, kernel.Tick(0)
		for i, k := range t.contracts {
			_, term := t.term(k)
			if due := k.due(term); !failed[i] && k.left(term) > 0 && due <= tick && (best < 0 || due < oldest) {
				best, oldest = i, due
			}
		}
		if best < 0 {
			break
		}
		paid, err := t.payInstalment(ledger, &t.contracts[best])
		if err != nil {
			return err
		}
		failed[best] = !paid
	}
	// Ending a treaty changes the list, so first note which contracts are overdue.
	var overdue []contract
	for _, k := range t.contracts {
		_, term := t.term(k)
		if k.late && !k.defaulted && tick-k.due(term) >= t.rules.late {
			overdue = append(overdue, k)
		}
	}
	for _, k := range overdue {
		if err := t.fail(tick, ledger, relations, k); err != nil {
			return err
		}
	}
	return nil
}

// payInstalment pays the oldest instalment of a contract, and reports whether nothing that is due is left of it.
// Once all is due at once, whatever the payer has is taken.
func (t *Treaties) payInstalment(ledger *economy.Ledger, k *contract) (bool, error) {
	treaty, term := t.term(*k)
	asset, _ := term.owed()
	payer, payee := treaty.nation(term.debtor()), treaty.nation(term.debtor().Opposite())
	amount := k.next(term)
	if has := t.available(ledger, payer, asset); k.called != 0 {
		amount = min(amount, has)
	} else if has < amount {
		amount = 0
	}
	if amount > 0 {
		err := ledger.Move(economy.Transfer{
			From: economy.NationAccount(payer), To: economy.NationAccount(payee),
			Asset: asset, Amount: amount, Reason: economy.Agreement,
		})
		if err != nil {
			return false, fmt.Errorf("%w: an instalment: %w", ErrTreaties, err)
		}
		k.paid += amount
		t.revision++
	}
	// An instalment that is taken whole leaves the contract on time until the next one fails.
	if amount > 0 && (k.called == 0 || k.left(term) == 0) {
		k.late = false
		treaty.Clauses[k.clause].Done = k.left(term) == 0
		return true, nil
	}
	if !k.late {
		k.late = true
		t.revision++
	}
	return false, nil
}

// fail deals with a contract that has been late for too long. A loan is in default: all that is left is due, and
// the rest of the treaty ends. A subsidy breaks the treaty, in the name of its payer.
func (t *Treaties) fail(tick kernel.Tick, ledger *economy.Ledger, relations *Relations, k contract) error {
	i, ok := t.contractAt(k.treaty, k.clause)
	if !ok {
		return nil // Another one of this tick has ended it.
	}
	treaty, term := t.term(t.contracts[i])
	payer, payee := treaty.nation(term.debtor()), treaty.nation(term.debtor().Opposite())
	if _, loan := term.(*Loan); !loan {
		if err := relations.Record(TreatyBroken, payer, payee); err != nil {
			return err
		}
		t.wars.Wronged(tick, payer, payee)
		return t.end(tick, ledger, treaty, term.debtor())
	}
	if err := relations.Record(LoanDefault, payer, payee); err != nil {
		return err
	}
	t.wars.Wronged(tick, payer, payee)
	t.contracts[i].called = t.contracts[i].due(term)
	t.contracts[i].defaulted = true
	return t.end(tick, ledger, treaty, noSide)
}

// end ends a signed treaty. What is not yet paid goes back to the payer. With a breaker, the loans that it
// lent are forgiven and those that it borrowed are due at once. Without one, which is after a default, the
// loans go on. The treaty stays while a loan is open.
func (t *Treaties) end(tick kernel.Tick, ledger *economy.Ledger, treaty *Treaty, breaker Side) error {
	var transfers []economy.Transfer
	open := false
	if _, level := treaty.pact(); level != NoPact && breaker != noSide {
		t.part(tick, treaty.nation(breaker), treaty.nation(breaker.Opposite()))
	}
	for i := range treaty.Clauses {
		c := &treaty.Clauses[i]
		if c.Done {
			continue
		}
		term, paidLater := c.Term.(scheduled)
		if !paidLater {
			transfers = append(transfers, c.Term.giveBack(treaty.parties(), Proposer)...)
			transfers = append(transfers, c.Term.giveBack(treaty.parties(), Recipient)...)
			c.Done = true
			continue
		}
		j, _ := t.contractAt(treaty.id, uint32(i)) //nolint:gosec // Few terms.
		if _, loan := term.(*Loan); loan && (breaker == noSide || term.debtor() == breaker) {
			if k := &t.contracts[j]; breaker != noSide && k.called == 0 {
				k.called = min(k.due(term), tick)
			}
			open = true
			continue
		}
		t.contracts = slices.Delete(t.contracts, j, j+1)
		c.Done = true
	}
	if err := ledger.Move(transfers...); err != nil {
		return fmt.Errorf("%w: a promise is not covered: %w", ErrTreaties, err)
	}
	if !open {
		t.remove(treaty.id)
	}
	t.revision++
	t.forget()
	return nil
}

// breakable reports whether anything is left of a treaty that a side could break. A debt that is all due is not.
func (t *Treaties) breakable(treaty *Treaty) bool {
	for i, c := range treaty.Clauses {
		if c.Done {
			continue
		}
		j, ok := t.contractAt(treaty.id, uint32(i)) //nolint:gosec // Few terms.
		if !ok || t.contracts[j].called == 0 {
			return true
		}
	}
	return false
}

// failed reports whether a loan of the treaty was ever due at once. Such a treaty earns nobody trust.
func (t *Treaties) failed(treaty *Treaty) bool {
	return slices.ContainsFunc(t.contracts, func(k contract) bool { return k.treaty == treaty.id && k.called != 0 })
}

// trustContract records that a nation earns trust with a subsidy or a loan, and reports whether it may: not
// with one that had a counterpart, and not twice within some hours. So paying each other in circles, or many
// coins that come back, does not build a reputation.
func (t *Treaties) trustContract(tick kernel.Tick, treaty *Treaty, side Side) bool {
	if !slices.ContainsFunc(t.contracts, func(k contract) bool {
		if k.treaty != treaty.id || k.trustless {
			return false
		}
		term := treaty.Clauses[k.clause].Term
		return term.binds(side) && term.length() >= t.rules.kept
	}) {
		return false
	}
	nation := treaty.nation(side)
	i, found := slices.BinarySearchFunc(t.trusted, nation, compareTrusted)
	if found && tick-t.trusted[i].tick < t.rules.trustEvery {
		return false
	}
	if !found {
		t.trusted = slices.Insert(t.trusted, i, trusted{nation: nation})
	}
	t.trusted[i].tick = tick
	return true
}

// Contract is what a nation knows of one of its subsidies or loans.
type Contract struct {
	Other world.NationID
	// Number is that of the treaty between the two, and Term the position of the term in it.
	Number, Term uint32
	// Loan says that it is a loan and not a subsidy, and Pays that the nation is the one that pays.
	Loan, Pays bool
	Asset      economy.Asset
	// Left is what is still to be paid, in Instalments parts.
	Left        kernel.Quantity
	Instalments int64
	// Due is when the oldest instalment that is not paid is due. LateSince is the same if it could not be paid,
	// and 0 otherwise.
	Due, LateSince kernel.Tick
	Defaulted      bool
}

// Contracts returns what a nation knows of its subsidies and loans that are not paid, in the order of the
// other nation, the treaty number and the term.
func (t *Treaties) Contracts(nation world.NationID) []Contract {
	var list []Contract
	for _, k := range t.contracts {
		treaty, term := t.term(k)
		side := treaty.Side(nation)
		if side == noSide || k.left(term) == 0 {
			continue
		}
		asset, _ := term.owed()
		_, loan := term.(*Loan)
		_, done := instalment(term, k.paid)
		c := Contract{
			Other: treaty.nation(side.Opposite()), Number: treaty.Number, Term: k.clause, Loan: loan,
			Pays: term.debtor() == side, Asset: asset, Left: k.left(term), Instalments: term.plan().Times - done,
			Due: k.due(term), Defaulted: k.defaulted,
		}
		if k.called != 0 {
			c.Instalments = 1
		}
		if k.late {
			c.LateSince = c.Due
		}
		list = append(list, c)
	}
	slices.SortFunc(list, func(a, b Contract) int {
		return cmp.Or(cmp.Compare(a.Other, b.Other), cmp.Compare(a.Number, b.Number), cmp.Compare(a.Term, b.Term))
	})
	return list
}

// checkContracts checks that each subsidy and loan that is not paid has a contract, and each contract its term.
func (t *Treaties) checkContracts() error {
	for _, k := range t.contracts {
		treaty, term := t.term(k)
		if term == nil || !treaty.Signed {
			return fmt.Errorf("%w: a contract without a term", ErrTreaties)
		}
		_, total := term.owed()
		_, loan := term.(*Loan)
		if k.paid < 0 || k.paid > total || (k.paid == total) != treaty.Clauses[k.clause].Done ||
			k.defaulted && (!loan || k.called == 0) {
			return fmt.Errorf("%w: a contract that cannot be", ErrTreaties)
		}
	}
	for _, treaty := range t.list {
		for i, c := range treaty.Clauses {
			_, paidLater := c.Term.(scheduled)
			if _, ok := t.contractAt(treaty.id, uint32(i)); treaty.Signed && paidLater && !c.Done && !ok { //nolint:gosec // Few.
				return fmt.Errorf("%w: a term without its contract", ErrTreaties)
			}
		}
	}
	return nil
}

// StateContracts codes how far the subsidies and loans are. It is apart from [Treaties.State] because version 8
// of snapshots added it, and must be coded after that.
func (t *Treaties) StateContracts(c *kernel.Coder) {
	kernel.CodeList(c, &t.contracts, func(c *kernel.Coder, k *contract) {
		kernel.CodeInt(c, &k.treaty)
		kernel.CodeInt(c, &k.clause)
		kernel.CodeInt(c, &k.paid)
		kernel.CodeInt(c, &k.start)
		kernel.CodeInt(c, &k.called)
		c.Bool(&k.late)
		c.Bool(&k.defaulted)
		c.Bool(&k.trustless)
	})
	kernel.CodeList(c, &t.trusted, func(c *kernel.Coder, x *trusted) {
		kernel.CodeInt(c, &x.nation)
		kernel.CodeInt(c, &x.tick)
	})
	if !c.Reading() || c.Err() != nil {
		return
	}
	for i, k := range t.contracts {
		if k.start < 0 || k.called < 0 || i > 0 && t.contracts[i-1].compare(k) >= 0 {
			c.Fail("the contracts are not valid")
			return
		}
	}
	for i, x := range t.trusted {
		if x.nation == 0 || x.tick < 0 || i > 0 && t.trusted[i-1].nation >= x.nation {
			c.Fail("the trust in nations is not valid")
			return
		}
	}
}
