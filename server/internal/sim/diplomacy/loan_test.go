package diplomacy

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// debts is a Bank in which the test says who is in debt and how solvent everybody is.
type debts struct {
	debt  map[world.NationID]kernel.Quantity
	stage map[world.NationID]economy.Stage
}

func newDebts(b *table) *debts {
	d := &debts{map[world.NationID]kernel.Quantity{}, map[world.NationID]economy.Stage{}}
	b.UseBank(d)
	return d
}

func (d *debts) Finances(l *economy.Ledger, n world.NationID) economy.Finances {
	f := noBank{}.Finances(l, n)
	f.Treasury -= d.debt[n]
	f.Stage = d.stage[n]
	return f
}

// hourly runs every governance tick after one up to and including another.
func (b *table) hourly(after, last kernel.Tick) {
	b.Helper()
	for tick := (after/hour + 1) * hour; tick <= last; tick += hour {
		b.run(tick)
	}
}

func (b *table) money(n world.NationID) kernel.Quantity {
	return b.ledger.Balance(economy.NationAccount(n), economy.Money)
}

// spend takes all money of a nation but some away.
func (b *table) spend(n world.NationID, keep kernel.Quantity) {
	b.Helper()
	if has := b.money(n); has > keep {
		b.must(b.ledger.Move(economy.Transfer{
			From: economy.NationAccount(n), To: economy.Outside, Asset: economy.Money, Amount: has - keep,
			Reason: economy.Upkeep,
		}))
	}
}

func (b *table) earn(n world.NationID, amount kernel.Quantity) {
	b.Helper()
	b.must(b.ledger.Move(economy.Transfer{
		From: economy.Outside, To: economy.NationAccount(n), Asset: economy.Money, Amount: amount,
		Reason: economy.Taxation,
	}))
}

func (b *table) standing(a, c world.NationID) (relation, reputation int64) {
	relation, _ = b.relations.Relation(a, c)
	reputation, _ = b.relations.Reputation(a)
	return relation, reputation
}

func (b *table) contract(n world.NationID) Contract {
	b.Helper()
	list := b.Contracts(n)
	if len(list) != 1 {
		b.Fatalf("nation %d has the contracts %v", n, list)
	}
	return list[0]
}

func TestLoanIsRepaidInInstalments(t *testing.T) {
	b := newTable(t)
	b.signed(10, alice, bruno, NewLoan(Proposer, 100, 101, 8, 3))
	if b.money(alice) != 900 || b.money(bruno) != 1100 {
		t.Fatal("the loan is not paid at the signature")
	}
	want := Contract{
		Other: alice, Number: 1, Loan: true, Pays: true, Asset: economy.Money, Left: 101, Instalments: 3,
		Due: 9 * hour, // Counted from the first whole hour.
	}
	if got := b.contract(bruno); got != want {
		t.Errorf("the borrower has %+v", got)
	}
	want.Other, want.Pays = bruno, false
	if got := b.contract(alice); got != want {
		t.Errorf("the lender has %+v", got)
	}
	if len(b.Contracts(clara)) != 0 {
		t.Error("a third nation knows of the loan")
	}
	b.hourly(10, 8*hour)
	if b.money(alice) != 900 {
		t.Error("paid before it is due")
	}
	b.run(9 * hour)
	if got := b.contract(bruno); b.money(alice) != 933 || got.Left != 68 || got.Instalments != 2 || got.Due != 17*hour {
		t.Errorf("after one instalment: %d and %+v", b.money(alice), got)
	}
	b.hourly(9*hour, 25*hour)
	// The last instalment takes what rounding left.
	if b.money(alice) != 1001 || b.money(bruno) != 999 || len(b.Of(alice)) != 0 || len(b.Contracts(alice)) != 0 {
		t.Errorf("at the end: %d, %d and %v", b.money(alice), b.money(bruno), b.Of(alice))
	}
	if _, reputation := b.standing(bruno, alice); reputation != 72 {
		t.Errorf("reputation of the borrower = %d, want 72 for a day kept", reputation)
	}
	if _, reputation := b.standing(alice, bruno); reputation != 70 {
		t.Errorf("reputation of the lender = %d", reputation)
	}
}

// The Verify line: a loan is followed to its default.
func TestLoanDefaults(t *testing.T) {
	b := newTable(t)
	number := b.signed(0, alice, bruno,
		NewLoan(Proposer, 300, 400, 4, 4), NewEmbassy(100), &Payment{Payer: Proposer, Asset: "grain", Amount: 7, Hours: 168})
	b.hourly(0, 4*hour) // The first instalment is paid.
	b.spend(bruno, 30)
	b.hourly(4*hour, 8*hour)
	if got := b.contract(alice); got.LateSince != 8*hour || got.Left != 300 || got.Defaulted || b.money(bruno) != 30 {
		t.Fatalf("late: %+v", got)
	}
	b.hourly(8*hour, 31*hour)
	relation, reputation := b.standing(bruno, alice)
	if got := b.contract(alice); got.Defaulted || got.LateSince != 8*hour {
		t.Fatalf("a tick before the default: %+v", got)
	}
	b.run(32*hour - kernel.Tick(kernel.Economy))
	if b.contract(alice).Defaulted {
		t.Fatal("in default before 24 hours")
	}

	b.run(32 * hour)
	afterRelation, afterReputation := b.standing(bruno, alice)
	if afterRelation >= relation || afterReputation != reputation-10 {
		t.Errorf("relation %d to %d and reputation %d to %d", relation, afterRelation, reputation, afterReputation)
	}
	if relation-afterRelation != 30 {
		t.Errorf("relation fell by %d", relation-afterRelation)
	}
	want := Contract{
		Other: bruno, Number: number, Loan: true, Asset: economy.Money, Left: 300, Instalments: 1,
		Due: 8 * hour, LateSince: 8 * hour, Defaulted: true,
	}
	if got := b.contract(alice); got != want {
		t.Errorf("in default: %+v", got)
	}
	// The rest of the treaty has ended.
	if b.Embassy(alice, bruno) || b.ledger.Balance(economy.NationAccount(alice), "grain") != 500 {
		t.Error("the other terms go on")
	}
	b.unchanged(ErrNoTreaty, func() error { return b.Break(32*hour, b.ledger, b.relations, bruno, alice, number) })
	b.unchanged(ErrNoTreaty, func() error { return b.Break(32*hour, b.ledger, b.relations, alice, bruno, number) })

	// Whatever comes in is taken on the hour, until all is paid. There is no second penalty.
	has := b.money(alice)
	b.earn(bruno, 100)
	b.run(33 * hour)
	if got := b.contract(alice); b.money(alice) != has+130 || b.money(bruno) != 0 || got.Left != 170 {
		t.Errorf("collected: %d, %+v", b.money(alice)-has, got)
	}
	b.hourly(33*hour, 80*hour)
	b.earn(bruno, 500)
	b.run(81 * hour)
	if b.money(bruno) != 330 || b.money(alice) != has+300 || len(b.Of(alice)) != 0 {
		t.Errorf("after all is paid: %d, %v", b.money(bruno), b.Of(alice))
	}
	if _, r := b.standing(bruno, alice); r != afterReputation {
		t.Errorf("reputation = %d after payment", r)
	}
}

// While a loan is in default its borrower can neither promise money nor borrow, so all it has goes to the lender.
func TestNoCreditInDefault(t *testing.T) {
	b := newTable(t)
	money := func(payer Side) Term { return &Payment{Payer: payer, Asset: economy.Money, Amount: 10, Hours: 168} }
	grain := &Payment{Payer: Proposer, Asset: "grain", Amount: 5}
	b.signed(0, alice, bruno, NewLoan(Proposer, 300, 400, 1, 1))
	b.spend(bruno, 100)
	last := kernel.Tick(0) // When it has fallen into default.
	var promise, borrow, gift uint32
	for tick := hour; !b.InDefault(bruno); tick += hour {
		if tick > 30*hour {
			t.Fatal("no default")
		}
		b.run(tick)
		if tick == 24*hour { // Until the default it can still do all of that.
			if b.InDefault(bruno) {
				t.Fatal("in default too early")
			}
			promise = b.propose(tick, bruno, clara, money(Proposer))
			borrow = b.propose(tick, bruno, clara, NewLoan(Recipient, 10, 10, 1, 1))
			gift = b.propose(tick, bruno, clara, grain)
		}
		last = tick
	}
	for name, number := range map[string]uint32{"a promise of money": promise, "a loan": borrow} {
		if _, ok := b.Get(bruno, clara, number); ok || number == 0 {
			t.Errorf("%s is still proposed", name)
		}
	}
	if _, ok := b.Get(bruno, clara, gift); !ok || b.money(bruno) != 100 {
		t.Errorf("grain is not proposed any more, or the money %d is not back", b.money(bruno))
	}
	if b.InDefault(alice) || b.InDefault(clara) {
		t.Error("others are in default as well")
	}

	for name, term := range map[string]Term{
		"money": money(Proposer), "instalments": NewSubsidy(Proposer, economy.Money, 1, 1, 1),
		"lending": NewLoan(Proposer, 10, 10, 1, 1), "borrowing": NewLoan(Recipient, 10, 10, 1, 1),
	} {
		b.Log(name)
		b.refused(ErrCredit, bruno, clara, term)
	}
	b.unchanged(ErrCredit, func() error {
		return b.PayForPeace(b.ledger, Settlement{Enemy: bruno, Awards: []Award{award(clara, 10)}})
	})
	b.must(b.PayForPeace(b.ledger, Settlement{Enemy: bruno, Awards: []Award{award(clara, 0)}}))
	for _, term := range []Term{money(Recipient), grain, NewSubsidy(Proposer, "grain", 1, 1, 1), NewSubsidy(Recipient, economy.Money, 1, 1, 1)} {
		b.propose(last, bruno, clara, term)
	}
	// Others may ask, and only bruno learns why it cannot agree.
	asked := b.propose(last, clara, bruno, money(Recipient))
	lent := b.propose(last, clara, bruno, NewLoan(Proposer, 10, 10, 1, 1))
	for _, number := range []uint32{asked, lent} {
		b.unchanged(ErrCredit, func() error { return b.Accept(last, b.ledger, b.relations, bruno, clara, number) })
	}
	given := b.propose(last, clara, bruno, &Payment{Payer: Proposer, Asset: economy.Money, Amount: 500})
	b.must(b.Accept(last, b.ledger, b.relations, bruno, clara, given))
	b.run(last + hour) // The gift pays the loan.
	if b.InDefault(bruno) || b.money(alice) != 1100 {
		t.Errorf("still in default, or the lender has %d", b.money(alice))
	}
	b.propose(last+hour, bruno, clara, money(Proposer))
}

func TestSubsidy(t *testing.T) {
	b := newTable(t)
	number := b.signed(0, alice, bruno, NewSubsidy(Recipient, "grain", 200, 10, 4))
	grain := func(n world.NationID) kernel.Quantity { return b.ledger.Balance(economy.NationAccount(n), "grain") }
	b.wantHeld(bruno, 1000, 500) // Nothing is set aside.
	b.hourly(0, 20*hour)
	if grain(bruno) != 100 || grain(alice) != 900 {
		t.Fatalf("after two: %d and %d", grain(bruno), grain(alice))
	}
	b.hourly(20*hour, 30*hour)
	if got := b.contract(alice); got.LateSince != 30*hour || got.Left != 400 || got.Instalments != 2 || got.Loan {
		t.Fatalf("late: %+v", got)
	}
	b.hourly(30*hour, 45*hour)
	b.must(b.ledger.Move(economy.Transfer{
		From: economy.Outside, To: economy.NationAccount(bruno), Asset: "grain", Amount: 120, Reason: economy.Endowment,
	}))
	b.run(46 * hour) // The one of hour 30 is paid, and the one of hour 40 is late from then.
	if got := b.contract(alice); got.LateSince != 40*hour || got.Left != 200 || grain(bruno) != 20 {
		t.Fatalf("catching up: %+v", got)
	}
	relation, reputation := b.standing(bruno, alice)
	b.hourly(46*hour, 63*hour)
	if len(b.Of(alice)) != 1 {
		t.Fatal("broken too early")
	}
	b.run(64 * hour)
	after, trust := b.standing(bruno, alice)
	if len(b.Of(alice)) != 0 || after != relation-60 || trust != reputation-20 {
		t.Errorf("broken: %v, relation %d to %d, reputation %d to %d", b.Of(alice), relation, after, reputation, trust)
	}
	if err := b.Break(64*hour, b.ledger, b.relations, alice, bruno, number); !errors.Is(err, ErrNoTreaty) {
		t.Errorf("err = %v", err)
	}
}

// Instalments are paid in the order in which they became due, then that of the proposals and terms. What one
// brings in can pay a later one in the same hour.
func TestOrderOfInstalments(t *testing.T) {
	b := newTable(t)
	b.signed(0, alice, bruno, NewSubsidy(Proposer, economy.Money, 700, 2, 1))
	b.signed(0, alice, clara, NewSubsidy(Proposer, economy.Money, 600, 1, 1))
	b.signed(0, clara, bruno, NewSubsidy(Proposer, economy.Money, 1500, 2, 1))
	b.run(2 * hour)
	// The older one first, although it was proposed second. Then alice lacks 300 for the next, and clara pays.
	if b.money(alice) != 400 || b.money(clara) != 100 || b.money(bruno) != 2500 {
		t.Errorf("money: %d, %d, %d", b.money(alice), b.money(bruno), b.money(clara))
	}
}

func TestBreakingWithLoans(t *testing.T) {
	t.Run("the lender forgives", func(t *testing.T) {
		b := newTable(t)
		number := b.signed(0, alice, bruno, NewLoan(Proposer, 100, 200, 1, 2), NewEmbassy(100))
		b.must(b.Break(10, b.ledger, b.relations, alice, bruno, number))
		b.hourly(10, 30*hour)
		if len(b.Of(alice)) != 0 || len(b.Contracts(bruno)) != 0 || b.money(bruno) != 1100 {
			t.Errorf("not forgiven: %v", b.Of(alice))
		}
	})
	t.Run("the borrower must pay at once", func(t *testing.T) {
		b := newTable(t)
		number := b.signed(0, alice, bruno, NewLoan(Proposer, 100, 200, 10, 2), NewSubsidy(Proposer, "grain", 1, 1, 5))
		b.spend(bruno, 50)
		at := 3*hour + 5
		b.hourly(0, 3*hour)
		b.must(b.Break(at, b.ledger, b.relations, bruno, alice, number))
		if got := b.contract(bruno); got.Due != at || got.Instalments != 1 || got.LateSince != 0 {
			t.Fatalf("called: %+v", got)
		}
		b.unchanged(ErrNoTreaty, func() error { return b.Break(at, b.ledger, b.relations, bruno, alice, number) })
		b.unchanged(ErrNoTreaty, func() error { return b.Break(at, b.ledger, b.relations, alice, bruno, number) })
		b.run(4 * hour)
		if got := b.contract(bruno); got.Left != 150 || got.LateSince != at {
			t.Fatalf("part is taken: %+v", got)
		}
		_, reputation := b.standing(bruno, alice)
		b.hourly(4*hour, 27*hour)
		if b.contract(bruno).Defaulted {
			t.Fatal("in default before 24 hours")
		}
		b.run(28 * hour)
		if _, after := b.standing(bruno, alice); !b.contract(bruno).Defaulted || after != reputation-10 {
			t.Errorf("no default: %d to %d", reputation, after)
		}
	})
	t.Run("an instalment that is late keeps its tick", func(t *testing.T) {
		b := newTable(t)
		number := b.signed(0, alice, bruno, NewLoan(Proposer, 100, 200, 1, 2))
		b.spend(bruno, 0)
		b.hourly(0, 5*hour)
		b.must(b.Break(5*hour+1, b.ledger, b.relations, bruno, alice, number))
		b.hourly(5*hour, 24*hour)
		if b.contract(bruno).Defaulted {
			t.Fatal("in default early")
		}
		b.run(25 * hour)
		if !b.contract(bruno).Defaulted {
			t.Error("breaking started the 24 hours again")
		}
	})
	t.Run("both ways", func(t *testing.T) {
		b := newTable(t)
		number := b.signed(0, alice, bruno, NewLoan(Proposer, 100, 100, 9, 1), NewLoan(Recipient, 50, 50, 9, 1))
		b.must(b.Break(1, b.ledger, b.relations, alice, bruno, number))
		if got := b.contract(alice); !got.Pays || got.Due != 1 {
			t.Errorf("what the breaker lent is forgiven, and what it owes is due: %+v", got)
		}
		b.run(hour)
		if len(b.Of(alice)) != 0 || b.money(alice) != 900-50+50 {
			t.Errorf("after payment: %d %v", b.money(alice), b.Of(alice))
		}
	})
}

// A default ends the other terms, but not another loan.
func TestDefaultLeavesOtherLoans(t *testing.T) {
	b := newTable(t)
	number := b.signed(0, alice, bruno,
		NewLoan(Proposer, 100, 100, 1, 1), NewLoan(Recipient, 100, 100, 100, 1), NewSubsidy(Proposer, "grain", 1, 1, 48))
	b.spend(bruno, 0)
	b.hourly(0, 25*hour)
	list := b.Contracts(alice)
	if len(list) != 2 || !list[0].Defaulted || list[1].Defaulted || list[1].Due != 100*hour {
		t.Fatalf("contracts: %+v", list)
	}
	if !b.breakable(&b.list[0]) {
		t.Error("the other loan is still a promise")
	}
	b.must(b.Break(26*hour, b.ledger, b.relations, bruno, alice, number))
	if list := b.Contracts(alice); len(list) != 1 || !list[0].Defaulted {
		t.Errorf("the breaker lent the other loan: %+v", list)
	}
}

// Two loans of one treaty can be in default in the same hour, and a subsidy that breaks it ends the others.
func TestManyFailuresAtOnce(t *testing.T) {
	b := newTable(t)
	b.signed(0, alice, bruno, NewLoan(Proposer, 100, 100, 1, 1), NewLoan(Proposer, 100, 100, 1, 1))
	b.signed(0, clara, bruno,
		NewSubsidy(Recipient, economy.Money, 100, 1, 2), NewSubsidy(Recipient, economy.Money, 100, 1, 2))
	b.spend(bruno, 0)
	b.hourly(0, 25*hour)
	if len(b.Contracts(alice)) != 2 || len(b.Contracts(clara)) != 0 || len(b.Of(clara)) != 0 {
		t.Errorf("%+v and %+v", b.Contracts(alice), b.Contracts(clara))
	}
	if _, reputation := b.standing(bruno, alice); reputation != 70-20-20 {
		t.Errorf("reputation = %d, want two defaults and one broken treaty", reputation)
	}
}

func TestLimitOfLoans(t *testing.T) {
	b := newTable(t)
	borrow := func(side Side) Term { return NewLoan(side.Opposite(), 1, 1, 100, 1) }
	for range 3 {
		b.signed(0, alice, bruno, borrow(Proposer))
	}
	first := b.propose(0, alice, clara, borrow(Proposer))
	lend := b.propose(0, clara, alice, borrow(Recipient))
	b.signed(0, clara, alice, borrow(Recipient))
	// Three owed, one asked for and one more: five. Neither asking nor taking another works.
	b.unchanged(ErrLimit, func() error {
		_, err := b.Propose(0, b.ledger, alice, clara, []Term{borrow(Proposer)})
		return err
	})
	b.unchanged(ErrLimit, func() error { return b.Accept(0, b.ledger, b.relations, alice, clara, lend) })
	// The lender is never refused for what the borrower asked.
	b.must(b.Accept(0, b.ledger, b.relations, clara, alice, first))
	// A nation can offer to lend to one that is full. Only that one learns of it.
	offer := b.propose(0, bruno, alice, borrow(Recipient))
	b.unchanged(ErrLimit, func() error { return b.Accept(0, b.ledger, b.relations, alice, bruno, offer) })
	b.hourly(0, 101*hour)
	b.propose(101*hour, alice, clara, borrow(Proposer))
}

func TestTrustFromContracts(t *testing.T) {
	reputation := func(b *table, n world.NationID) int64 {
		r, _ := b.relations.Reputation(n)
		return r
	}
	t.Run("not in circles", func(t *testing.T) {
		b := newTable(t)
		b.signed(0, alice, bruno, NewLoan(Proposer, 100, 100, 24, 1))
		b.signed(0, bruno, alice, NewLoan(Proposer, 100, 100, 24, 1))
		b.signed(0, alice, clara, NewSubsidy(Proposer, economy.Money, 1, 24, 1), NewSubsidy(Recipient, economy.Money, 1, 24, 1))
		b.hourly(0, 24*hour)
		for _, n := range []world.NationID{alice, bruno, clara} {
			if got := reputation(b, n); got != 70 || len(b.Of(n)) != 0 {
				t.Errorf("nation %d has reputation %d", n, got)
			}
		}
	})
	t.Run("once a day", func(t *testing.T) {
		b := newTable(t)
		b.signed(0, alice, bruno, NewSubsidy(Proposer, economy.Money, 1, 24, 1))
		b.signed(0, alice, clara, NewSubsidy(Proposer, economy.Money, 1, 24, 1))
		b.signed(0, alice, clara, NewSubsidy(Proposer, economy.Money, 1, 30, 1))
		b.signed(0, alice, clara, NewSubsidy(Proposer, economy.Money, 1, 48, 1))
		b.signed(0, alice, clara, NewSubsidy(Proposer, economy.Money, 1, 12, 1)) // Too short.
		b.hourly(0, 30*hour)
		if got := reputation(b, alice); got != 72 {
			t.Errorf("reputation = %d after two in a day, want 72", got)
		}
		b.hourly(30*hour, 48*hour)
		if got := reputation(b, alice); got != 74 {
			t.Errorf("reputation = %d a day later, want 74", got)
		}
	})
}

func TestDebtorsAndTheBankrupt(t *testing.T) {
	b := newTable(t)
	bank := newDebts(b)
	b.signed(0, alice, bruno, NewSubsidy(Proposer, economy.Money, 100, 1, 3), NewSubsidy(Proposer, "grain", 100, 1, 3))
	bank.debt[alice] = 950
	b.run(hour)
	// A nation in debt has no money to give, but its goods.
	if list := b.Contracts(alice); list[0].LateSince != hour || list[1].LateSince != 0 || b.money(alice) != 1000 {
		t.Fatalf("in debt: %+v", list)
	}
	bank.debt[alice] = 900
	b.run(2 * hour)
	if b.money(alice) != 900 {
		t.Errorf("only what is above the debt: %d", b.money(alice))
	}

	b.signed(2*hour, bruno, clara, NewLoan(Proposer, 100, 100, 5, 1), NewEmbassy(100))
	b.signed(2*hour, clara, alice, NewLoan(Proposer, 100, 100, 5, 1))
	asked := b.propose(2*hour, alice, clara, &Payment{Payer: Proposer, Asset: "grain", Amount: 5})
	to := b.propose(2*hour, clara, bruno, &Payment{Payer: Proposer, Asset: "grain", Amount: 5})
	bank.stage[bruno] = economy.Bankrupt
	b.unchanged(ErrCannotPay, func() error { return b.Accept(2*hour, b.ledger, b.relations, bruno, clara, to) })
	b.unchanged(ErrCannotPay, func() error {
		_, err := b.Propose(2*hour, b.ledger, bruno, alice, []Term{NewEmbassy(100)})
		return err
	})
	before := slices.Clone(b.relations.trust)
	b.run(2*hour + 60)
	// The treaties of bruno are gone, without blame. The proposal to it lapses like any other.
	if len(b.Contracts(bruno)) != 0 || len(b.Embassies(bruno)) != 0 || len(b.Contracts(clara)) != 1 {
		t.Errorf("contracts: %+v and %+v", b.Contracts(bruno), b.Contracts(clara))
	}
	if _, ok := b.Get(clara, bruno, to); !ok || !slices.EqualFunc(before, b.relations.trust, slices.Equal) {
		t.Error("the proposal is gone, or somebody is blamed")
	}
	bank.stage[alice] = economy.Bankrupt
	b.run(2*hour + 120)
	if _, ok := b.Get(clara, alice, asked); ok || len(b.Contracts(clara)) != 0 {
		t.Error("the proposal and treaties of a bankrupt proposer stay")
	}
}

// Embassies returns the nations with which a nation has an embassy, for the test above.
func (t *Treaties) Embassies(n world.NationID) []world.NationID {
	var list []world.NationID
	for _, other := range []world.NationID{alice, bruno, clara} {
		if t.Embassy(n, other) {
			list = append(list, other)
		}
	}
	return list
}

func TestInvalidContractTerms(t *testing.T) {
	b := newTable(t)
	for name, term := range map[string]Term{
		"no payer":             NewSubsidy(noSide, economy.Money, 1, 1, 1),
		"no asset":             NewSubsidy(Proposer, "gold_dust", 1, 1, 1),
		"nothing":              NewSubsidy(Proposer, economy.Money, 0, 1, 1),
		"too much in all":      NewSubsidy(Proposer, economy.Money, math.MaxInt64/2, 1, 3),
		"no interval":          NewSubsidy(Proposer, economy.Money, 1, 0, 1),
		"a long interval":      NewSubsidy(Proposer, economy.Money, 1, 169, 1),
		"never":                NewSubsidy(Proposer, economy.Money, 1, 1, 0),
		"too often":            NewSubsidy(Proposer, economy.Money, 1, 1, 49),
		"too long in all":      NewSubsidy(Proposer, economy.Money, 1, 168, 5),
		"no lender":            NewLoan(noSide, 1, 1, 1, 1),
		"no loan":              NewLoan(Proposer, 0, 1, 1, 1),
		"less back":            NewLoan(Proposer, 10, 9, 1, 1),
		"more than double":     NewLoan(Proposer, 10, 21, 1, 1),
		"instalments of zero":  NewLoan(Proposer, 2, 2, 1, 3),
		"a loan too long":      NewLoan(Proposer, 10, 10, 100, 8),
		"no instalments":       NewLoan(Proposer, 10, 10, 1, 0),
		"a negative interval":  NewLoan(Proposer, 10, 10, -1, 1),
		"an overflowing times": NewLoan(Proposer, 10, 10, 1, math.MaxInt64),
	} {
		if _, err := b.Propose(0, b.ledger, alice, bruno, []Term{term}); !errors.Is(err, ErrTerms) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	for _, term := range []Term{
		NewLoan(Proposer, 10, 20, 168, 4), NewLoan(Proposer, math.MaxInt64, math.MaxInt64, 1, 1),
	} {
		if !term.valid(&b.rules) {
			t.Errorf("%+v is refused", term)
		}
	}
	// The lender must have the money, and only it learns that.
	b.unchanged(ErrCannotPay, func() error {
		_, err := b.Propose(0, b.ledger, alice, bruno, []Term{NewLoan(Proposer, 1001, 1001, 1, 1)})
		return err
	})
	offer := b.propose(0, alice, bruno, NewLoan(Recipient, 1001, 1001, 1, 1))
	b.unchanged(ErrCannotPay, func() error { return b.Accept(0, b.ledger, b.relations, bruno, alice, offer) })
	// A proposal of a loan holds what is lent, and gives it back.
	number := b.propose(0, alice, clara, NewLoan(Proposer, 400, 500, 1, 1), NewSubsidy(Proposer, "grain", 9, 1, 1))
	b.wantHeld(alice, 600, 500)
	b.must(b.Close(0, b.ledger, clara, alice, number))
	b.wantHeld(alice, 1000, 500)
}

// Many contracts, and nations that pay, earn, break and go bankrupt: money and goods only move.
func TestContractsConserveEverything(t *testing.T) {
	b := newTable(t)
	bank := newDebts(b)
	rng := rand.New(rand.NewPCG(7, 1)) //nolint:gosec // A repeatable test.
	nations := []world.NationID{alice, bruno, clara}
	side := func() Side { return []Side{Proposer, Recipient}[rng.IntN(2)] }
	term := func() Term {
		amount, every, times := kernel.Quantity(1+rng.IntN(300)), int64(1+rng.IntN(30)), int64(1+rng.IntN(5))
		switch rng.IntN(5) {
		case 0:
			return NewSubsidy(side(), economy.Money, amount, every, times)
		case 1:
			return NewSubsidy(side(), "grain", amount, every, times)
		case 2:
			return &Payment{Payer: side(), Asset: "grain", Amount: amount, Hours: int64(rng.IntN(40))}
		default:
			return NewLoan(side(), amount+5, amount+5+kernel.Quantity(rng.IntN(int(amount))), every, times)
		}
	}
	held := func() (money, grain kernel.Quantity) {
		for _, a := range b.ledger.Accounts() {
			money += b.ledger.Balance(a, economy.Money)
			grain += b.ledger.Balance(a, "grain")
		}
		return money, grain
	}
	signed, defaults := 0, 0
	for tick := hour; tick <= 3000*hour; tick += hour {
		a, c := nations[rng.IntN(3)], nations[rng.IntN(3)]
		if a != c {
			switch rng.IntN(8) {
			case 0, 1, 2, 3:
				number, err := b.Propose(tick, b.ledger, a, c, []Term{term(), term()})
				if err == nil && b.Accept(tick, b.ledger, b.relations, c, a, number) == nil {
					signed++
				}
			case 4:
				for _, treaty := range b.Of(a) {
					if treaty.Side(c) != noSide && rng.IntN(2) == 0 {
						_ = b.Break(tick+1, b.ledger, b.relations, a, c, treaty.Number)
						break
					}
				}
			case 5:
				b.spend(a, kernel.Quantity(rng.IntN(100)))
			case 6:
				bank.debt[a] = kernel.Quantity(rng.IntN(3) * 200)
			case 7:
				bank.stage[a] = economy.Solvent
				if rng.IntN(20) == 0 {
					bank.stage[a] = economy.Bankrupt
				}
			}
		}
		// What is spent above is destroyed, so count again after it.
		wantMoney, wantGrain := held()
		b.run(tick)
		if money, grain := held(); money != wantMoney || grain != wantGrain {
			t.Fatalf("tick %d: %d money and %d grain, want %d and %d", tick, money, grain, wantMoney, wantGrain)
		}
		for _, x := range b.contracts {
			if x.defaulted {
				defaults++
				break
			}
		}
		if tick%(100*hour) == 0 {
			b.spend(alice, 0)
			b.earn(alice, 1000)
			b.roundTrip()
		}
	}
	if signed < 100 || defaults == 0 {
		t.Errorf("only %d treaties and %d hours with a default, so this proves little", signed, defaults)
	}
}

// saved is all that the snapshot holds of treaties.
type saved struct{ t *Treaties }

func (s saved) State(c *kernel.Coder) {
	s.t.State(c)
	s.t.StateEmbassies(c)
	s.t.StateContracts(c)
}

func encodeAll(t *testing.T, treaties *Treaties) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), saved{treaties})
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decodeAll(t *testing.T, data []byte) (*Treaties, error) {
	t.Helper()
	set, err := gameContent()
	if err != nil {
		t.Fatal(err)
	}
	treaties, err := NewTreaties(set)
	if err != nil {
		t.Fatal(err)
	}
	_, err = kernel.DecodeState(data, saved{treaties})
	return treaties, err
}

// roundTrip saves and reads the treaties, and goes on with what was read.
func (b *table) roundTrip() {
	b.Helper()
	data := encodeAll(b.T, b.Treaties)
	read, err := decodeAll(b.T, data)
	b.must(err)
	read.bank = b.bank
	b.must(read.Check(b.ledger, b.relations))
	if string(encodeAll(b.T, read)) != string(data) {
		b.Fatal("the treaties changed in saving")
	}
	b.Treaties = read
}

func TestInvalidSavedContracts(t *testing.T) {
	fresh := func() *table {
		b := newTable(t)
		b.signed(0, alice, bruno, NewLoan(Proposer, 100, 100, 1, 2), NewEmbassy(100))
		b.signed(0, alice, clara, NewSubsidy(Proposer, "grain", 1, 48, 1))
		b.trusted = []trusted{{alice, 1}, {bruno, 1}}
		return b
	}
	for name, spoil := range map[string]func(*Treaties){
		"out of order":        func(x *Treaties) { slices.Reverse(x.contracts) },
		"a negative start":    func(x *Treaties) { x.contracts[0].start = -1 },
		"a negative call":     func(x *Treaties) { x.contracts[0].called = -1 },
		"trust out of order":  func(x *Treaties) { slices.Reverse(x.trusted) },
		"trust in nobody":     func(x *Treaties) { x.trusted[0].nation = 0 },
		"trust before tick 0": func(x *Treaties) { x.trusted[0].tick = -1 },
	} {
		b := fresh()
		spoil(b.Treaties)
		if _, err := decodeAll(t, encodeAll(t, b.Treaties)); err == nil {
			t.Errorf("%s: read", name)
		}
	}
	for name, spoil := range map[string]func(*Treaties){
		"no treaty":            func(x *Treaties) { x.contracts[0].treaty = 99 },
		"no term":              func(x *Treaties) { x.contracts[0].clause = 9 },
		"a term of no plan":    func(x *Treaties) { x.contracts[0].clause = 1 },
		"paid too much":        func(x *Treaties) { x.contracts[0].paid = 101 },
		"paid less than 0":     func(x *Treaties) { x.contracts[0].paid = -1 },
		"paid but open":        func(x *Treaties) { x.contracts[0].paid = 100 },
		"a subsidy in default": func(x *Treaties) { x.contracts[1].defaulted, x.contracts[1].called = true, 1 },
		"a default not called": func(x *Treaties) { x.contracts[0].defaulted = true },
		"a term left out":      func(x *Treaties) { x.contracts = x.contracts[1:] },
		"an unsigned treaty":   func(x *Treaties) { x.list[0].Signed = false },
	} {
		b := fresh()
		spoil(b.Treaties)
		if err := b.Check(b.ledger, b.relations); !errors.Is(err, ErrTreaties) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// If this fails, a field of a contract or of a term of one is not saved.
func TestContractsAreEncoded(t *testing.T) {
	b := newTable(t)
	b.signed(3, alice, bruno, NewLoan(Proposer, 100, 100, 1, 2), NewSubsidy(Proposer, "grain", 1, 1, 2))
	b.trusted = []trusted{{alice, 1}}
	encode := func() []byte { return encodeAll(t, b.Treaties) }
	skip := []string{
		"Treaties.rules", "Treaties.knowledge", "Treaties.revision", "Treaties.drafts", "Treaties.reports", "Treaties.bank", "Treaties.wars", "Treaties.realm", "Treaties.partings",
		"Treaties.pacts", "Clause.Term",
	}
	for _, path := range kerneltest.Unencoded(b.Treaties, encode, skip...) {
		t.Errorf("%s is not encoded", path)
	}
	for _, c := range b.list[0].Clauses {
		for _, path := range kerneltest.Unencoded(c.Term, encode) {
			t.Errorf("%T: %s is not encoded", c.Term, path)
		}
	}
}
