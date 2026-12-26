package diplomacy

import (
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The time in which a nation must have been a vassal, in the balance of the game.
const annexable = 72 * hour

// fakeRealm is a Realm in which the test says what is wrong with a nation.
type fakeRealm struct {
	landless, occupied []world.NationID
	// wars holds who fights, and secret the ones of which only the nation itself knows.
	wars, secret []world.NationID
}

func (r *fakeRealm) Landed(n world.NationID) bool   { return !slices.Contains(r.landless, n) }
func (r *fakeRealm) Occupied(n world.NationID) bool { return slices.Contains(r.occupied, n) }
func (r *fakeRealm) Fights(n, viewer world.NationID) bool {
	return slices.Contains(r.wars, n) || n == viewer && slices.Contains(r.secret, n)
}

func (b *table) land() *fakeRealm {
	r := &fakeRealm{}
	b.UseRealm(r)
	return r
}

func vassalOf(side Side, tribute int64) *Vassalage { return &Vassalage{Vassal: side, Tribute: tribute} }

func (b *table) wantOverlord(vassal, want world.NationID) {
	b.Helper()
	if got := b.Overlord(vassal); got != want {
		b.Errorf("the overlord of %d is %d, want %d", vassal, got, want)
	}
}

func (b *table) checked() {
	b.Helper()
	b.must(b.Check(b.ledger, b.relations))
}

func TestVassalage(t *testing.T) {
	b := newTable(t)
	number := b.signed(5, alice, bruno, vassalOf(Recipient, 20), money(Proposer, 100, 0))
	b.wantOverlord(bruno, alice)
	b.wantOverlord(alice, 0)
	b.wantOverlord(64, 0)
	b.wantHeld(bruno, 1100, 500)
	b.wantPact(PactNonAggression) // So a war between them gives notice.
	want := []Vassal{{Nation: bruno, Overlord: alice, Since: 5, Annexable: 5 + annexable}}
	if got := b.Vassals(); !slices.Equal(got, want) {
		t.Errorf("vassals %v, want %v", got, want)
	}
	for name, terms := range map[string][]Term{
		"a second one":        {vassalOf(Recipient, 20)},
		"the other way round": {vassalOf(Proposer, 20)},
		"a defensive pact":    {NewPact(PactDefensive, 100)},
		"an alliance":         {NewPact(PactAlliance, 100)},
	} {
		t.Run(name, func(*testing.T) { b.refused(ErrVassal, alice, bruno, terms...) })
	}
	b.refused(ErrDuplicate, alice, bruno, NewPact(PactNonAggression, 100))
	b.refused(ErrVassal, clara, bruno, vassalOf(Recipient, 0)) // It has an overlord.
	b.refused(ErrVassal, clara, bruno, vassalOf(Proposer, 0))  // A vassal has no vassals.
	b.refused(ErrVassal, clara, alice, vassalOf(Recipient, 0)) // An overlord has no overlord.
	b.refused(ErrVassal, bruno, clara, NewPact(PactDefensive, 100))
	b.signed(6, bruno, clara, NewPact(PactNonAggression, 100))
	b.signed(7, clara, alice, vassalOf(Proposer, 0)) // Several vassals.
	b.wantOverlord(clara, alice)
	// It never ends by itself, and earns nobody trust.
	_, trust := b.standing(alice, bruno)
	b.run(5000 * hour)
	b.wantOverlord(bruno, alice)
	b.wantReputation(alice, trust)
	papers := b.Papers(bruno)
	i := slices.IndexFunc(papers, func(p Paper) bool { return p.Other == alice && p.Number == number })
	if p := papers[i]; !p.Breakable || p.Clauses[0].Due != 0 || p.Clauses[0].Done || !p.Clauses[1].Done {
		t.Errorf("the paper is %+v", p)
	}
}

func TestVassalageTermsThatMakeNoSense(t *testing.T) {
	b := newTable(t)
	for name, terms := range map[string][]Term{
		"no vassal": {vassalOf(0, 10)}, "a wrong side": {vassalOf(3, 10)},
		"below zero": {vassalOf(Proposer, -1)}, "too much": {vassalOf(Proposer, 31)},
		"two":              {vassalOf(Proposer, 1), vassalOf(Recipient, 1)},
		"with a pact":      {vassalOf(Proposer, 1), NewPact(PactNonAggression, 100)},
		"annex nobody":     {&Annexation{}},
		"annex and pay":    {&Annexation{Vassal: Recipient}, money(Proposer, 1, 0)},
		"annex both":       {&Annexation{Vassal: Recipient}, &Annexation{Vassal: Proposer}},
		"annex and submit": {vassalOf(Recipient, 1), &Annexation{Vassal: Recipient}},
	} {
		if _, err := b.Propose(0, b.ledger, alice, bruno, terms); !errors.Is(err, ErrTerms) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b.signed(0, alice, bruno, vassalOf(Proposer, 30))
}

// The pacts that a vassal may not have end when it becomes one, and nobody pays for that.
func TestVassalLosesItsPacts(t *testing.T) {
	b := newTable(t)
	embassy := b.signed(0, bruno, clara, NewPact(PactAlliance, 100), NewEmbassy(100))
	alone := b.signed(0, bruno, alice, NewPact(PactDefensive, 100))
	before := []int64{}
	for _, n := range []world.NationID{alice, bruno, clara} {
		_, trust := b.standing(n, alice)
		before = append(before, trust)
	}
	b.signed(1, alice, bruno, vassalOf(Recipient, 10))
	b.wantPact(PactNonAggression)
	if b.Pact(bruno, clara) != NoPact || b.AnyAlliance() || !b.Embassy(bruno, clara) {
		t.Error("only the alliance should end")
	}
	if _, ok := b.Get(bruno, clara, embassy); !ok {
		t.Error("the treaty of the embassy is gone")
	}
	if _, ok := b.Get(bruno, alice, alone); ok {
		t.Error("an empty treaty is still there")
	}
	for i, n := range []world.NationID{alice, bruno, clara} {
		b.wantReputation(n, before[i])
	}
	if _, later := b.NoticeUntil(2, bruno, clara); later {
		t.Error("the end of the alliance counts as a breach")
	}
	b.checked()
}

func TestVassalageNeedsLandAndCredit(t *testing.T) {
	b := newTable(t)
	bank, realm := newDebts(b), b.land()
	realm.landless = []world.NationID{alice}
	b.refused(ErrVassal, alice, bruno, vassalOf(Recipient, 1))
	b.refused(ErrVassal, alice, bruno, vassalOf(Proposer, 1))
	// Bruno may not learn that alice has no land, and she is told when she accepts.
	number := b.propose(1, bruno, alice, vassalOf(Recipient, 1))
	b.unchanged(ErrVassal, func() error { return b.Accept(2, b.ledger, b.relations, alice, bruno, number) })
	// If it is the proposer that fails, the proposal is as good as lapsed, and soon it is.
	realm.landless = []world.NationID{bruno}
	b.unchanged(ErrNoTreaty, func() error { return b.Accept(2, b.ledger, b.relations, alice, bruno, number) })
	b.run(300)
	if len(b.list) != 0 {
		t.Error("a proposal that cannot come true is still open")
	}
	realm.landless = nil
	number = b.propose(301, bruno, alice, vassalOf(Recipient, 1))
	bank.stage[alice] = economy.Bankrupt
	b.unchanged(ErrCannotPay, func() error { return b.Accept(302, b.ledger, b.relations, alice, bruno, number) })
	bank.stage[alice], bank.stage[bruno] = economy.Insolvent, economy.Bankrupt
	b.unchanged(ErrNoTreaty, func() error { return b.Accept(302, b.ledger, b.relations, alice, bruno, number) })
	bank.stage[bruno] = economy.Solvent
	b.must(b.Accept(302, b.ledger, b.relations, alice, bruno, number)) // One way out of insolvency.
	b.wantOverlord(alice, bruno)
}

func TestTribute(t *testing.T) {
	b := newTable(t)
	bank := newDebts(b)
	b.signed(0, alice, bruno, vassalOf(Recipient, 15))
	b.signed(0, alice, clara, vassalOf(Recipient, 0))
	taxes := map[world.NationID]kernel.Quantity{alice: 5000, bruno: 199, clara: 5000}
	levy := func() {
		t.Helper()
		b.must(b.Levy(b.ledger, func(n world.NationID) kernel.Quantity { return taxes[n] }))
		b.must(b.ledger.Check())
	}
	levy()
	b.wantHeld(alice, 1029, 500) // 15% of 199, rounded down.
	b.wantHeld(bruno, 971, 500)
	b.wantHeld(clara, 1000, 500)
	b.spend(bruno, 10)
	levy()
	b.wantHeld(alice, 1039, 500)
	b.earn(bruno, 100)
	bank.debt[bruno] = 100 // Its money belongs to its lenders.
	levy()
	b.wantHeld(alice, 1039, 500)
	bank.debt[bruno] = 0
	levy() // What it could not pay is not owed now.
	b.wantHeld(alice, 1068, 500)
}

func TestRelease(t *testing.T) {
	b := newTable(t)
	number := b.signed(0, alice, bruno, vassalOf(Recipient, 15), NewEmbassy(100))
	b.signed(0, alice, clara, vassalOf(Recipient, 15))
	_, trust := b.standing(alice, bruno)
	b.unchanged(ErrNoTreaty, func() error { return b.Release(1, b.relations, bruno, alice) })
	b.unchanged(ErrNoTreaty, func() error { return b.Release(1, b.relations, clara, bruno) })
	b.unchanged(ErrNoTreaty, func() error { return b.Release(1, b.relations, 0, alice) })
	b.must(b.Release(1, b.relations, alice, bruno))
	b.wantOverlord(bruno, 0)
	b.wantOverlord(clara, alice)
	b.wantReputation(alice, trust)
	if _, ok := b.Get(alice, bruno, number); !ok || !b.Embassy(alice, bruno) {
		t.Error("the rest of the treaty has ended too")
	}
	// Releasing is no way to strike at once, and the vassal owes nothing.
	if until, later := b.NoticeUntil(2, alice, bruno); !later || until != 1+noticeTime {
		t.Errorf("notice until %d, %t", until, later)
	}
	if _, later := b.NoticeUntil(2, bruno, alice); later {
		t.Error("the vassal has to give notice")
	}
	b.must(b.Release(1, b.relations, alice, clara))
	if len(b.list) != 1 {
		t.Error("a treaty of which nothing is left is still there")
	}
	b.checked()
}

func TestBreakingAway(t *testing.T) {
	b := newTable(t)
	wars := b.atWar()
	number := b.signed(0, alice, bruno, vassalOf(Recipient, 15), NewEmbassy(100))
	b.must(b.Break(1, b.ledger, b.relations, bruno, alice, number))
	b.wantOverlord(bruno, 0)
	b.wantReputation(bruno, 50)
	if wars.Causes(2, alice, func(world.ProvinceID) (world.NationID, bool) { return 0, false }) != 1<<bruno {
		t.Error("the overlord has no cause for war")
	}
	if _, later := b.NoticeUntil(2, bruno, alice); !later {
		t.Error("the vassal can strike at once")
	}
	// A notice of war breaks it too, for one price.
	b.signed(3, bruno, alice, vassalOf(Proposer, 15))
	_, trust := b.standing(alice, bruno)
	b.must(b.GiveNotice(4, b.ledger, b.relations, alice, bruno))
	b.wantOverlord(bruno, 0)
	b.wantReputation(alice, trust-20)
	b.checked()
}

func TestVassalageEndsWithTheOverlord(t *testing.T) {
	b := newTable(t)
	bank, realm := newDebts(b), b.land()
	b.signed(0, alice, bruno, vassalOf(Recipient, 15), NewEmbassy(100))
	realm.landless = []world.NationID{bruno}
	b.run(60)
	b.wantOverlord(bruno, alice) // Only the land of the overlord counts.
	realm.landless = []world.NationID{alice}
	b.run(120)
	b.wantOverlord(bruno, 0)
	if !b.Embassy(alice, bruno) {
		t.Error("the embassy has ended")
	}
	realm.landless = nil
	b.signed(121, alice, bruno, vassalOf(Recipient, 15))
	bank.stage[alice] = economy.Bankrupt
	b.run(180)
	b.wantOverlord(bruno, 0)
}

func TestAnnexationNeedsConsentAndTime(t *testing.T) {
	b := newTable(t)
	realm := b.land()
	annex := func(side Side) *Annexation { return &Annexation{Vassal: side} }
	b.refused(ErrAnnexation, alice, bruno, annex(Recipient)) // No vassal.
	b.signed(5, alice, bruno, vassalOf(Recipient, 15))
	refused := func(tick kernel.Tick, from, to world.NationID, side Side) {
		t.Helper()
		b.unchanged(ErrAnnexation, func() error {
			_, err := b.Propose(tick, b.ledger, from, to, []Term{annex(side)})
			return err
		})
	}
	last := 5 + annexable
	refused(last-1, alice, bruno, Recipient)
	refused(last-1, bruno, alice, Proposer)
	refused(last, alice, bruno, Proposer) // The overlord cannot end like that.
	refused(last, clara, bruno, Recipient)
	realm.wars = []world.NationID{bruno}
	refused(last, alice, bruno, Recipient)
	refused(last, bruno, alice, Proposer)
	realm.wars = []world.NationID{alice} // Those of the overlord do not matter.

	proposal := func() uint32 { t.Helper(); return b.propose(last, alice, bruno, annex(Recipient)) }
	accept := func(want error, number uint32) {
		t.Helper()
		b.unchanged(want, func() error { return b.Accept(last, b.ledger, b.relations, bruno, alice, number) })
	}
	number := proposal()
	b.unchanged(ErrNoTreaty, func() error { return b.Accept(last, b.ledger, b.relations, alice, bruno, number) })
	b.unchanged(ErrNoTreaty, func() error { return b.Accept(last, b.ledger, b.relations, clara, alice, number) })
	realm.occupied = []world.NationID{bruno}
	accept(ErrAnnexation, number)
	refused(last, bruno, alice, Proposer)
	realm.occupied = nil
	realm.landless = []world.NationID{bruno}
	accept(ErrAnnexation, number)
	realm.landless, realm.secret = nil, []world.NationID{bruno} // A war of which only the vassal knows.
	accept(ErrAnnexation, number)
	realm.secret, realm.wars = nil, []world.NationID{bruno}
	accept(ErrAnnexation, number)
	realm.wars = nil
	loan := b.signed(last, clara, bruno, NewLoan(Proposer, 10, 10, 1, 1))
	accept(ErrAnnexation, number)
	b.must(b.Break(last, b.ledger, b.relations, clara, bruno, loan)) // It is forgiven.
	b.signed(last, alice, bruno, NewLoan(Proposer, 10, 10, 1, 1))    // The overlord may do as it likes.
	bank := newDebts(b)
	bank.stage[alice] = economy.Bankrupt
	accept(ErrNoTreaty, number)
	bank.stage[alice], bank.stage[bruno] = economy.Solvent, economy.Bankrupt
	accept(ErrCannotPay, number)
	bank.stage[bruno] = economy.Solvent

	// The vassal proposes, and then something happens that the overlord must not learn.
	own := b.propose(last, bruno, alice, annex(Proposer))
	realm.occupied = []world.NationID{bruno}
	b.unchanged(ErrNoTreaty, func() error { return b.Accept(last, b.ledger, b.relations, alice, bruno, own) })
	b.run(last + 12 - last%12)
	if _, open := b.Get(alice, bruno, own); open {
		t.Error("the proposal is still open")
	}
	if _, open := b.Get(alice, bruno, number); !open {
		t.Error("the proposal of the overlord told it something")
	}
	realm.occupied = nil
	treaty, _ := b.Get(alice, bruno, number)
	if vassal, heir := treaty.Annexes(); vassal != bruno || heir != alice {
		t.Errorf("%d ends for %d", vassal, heir)
	}
	b.must(b.Accept(last+100, b.ledger, b.relations, bruno, alice, number))
	b.must(b.Dissolve(b.ledger, bruno))
	b.wantOverlord(bruno, 0)
	if len(b.Of(bruno)) != 0 || len(b.Contracts(alice)) != 0 {
		t.Error("the vassal still has treaties")
	}
	b.checked()
}

// The end of a vassalage starts the time anew.
func TestAnnexationNeedsTimeWithoutABreak(t *testing.T) {
	b := newTable(t)
	number := b.signed(0, alice, bruno, vassalOf(Recipient, 15), NewEmbassy(100))
	b.must(b.Release(annexable, b.relations, alice, bruno))
	b.signed(annexable, alice, bruno, vassalOf(Recipient, 15))
	b.unchanged(ErrAnnexation, func() error {
		_, err := b.Propose(2*annexable-1, b.ledger, alice, bruno, []Term{&Annexation{Vassal: Recipient}})
		return err
	})
	b.propose(2*annexable, alice, bruno, &Annexation{Vassal: Recipient})
	treaty, _ := b.Get(alice, bruno, number)
	if vassal, _ := treaty.Annexes(); vassal != 0 {
		t.Error("a vassalage annexes")
	}
}

// What Dissolve gives back goes to who gave it, and others keep their treaties.
func TestDissolve(t *testing.T) {
	b := newTable(t)
	b.propose(0, alice, bruno, money(Proposer, 100, 0))
	b.propose(0, bruno, clara, money(Proposer, 200, 0))
	b.signed(0, bruno, clara, grain(Proposer, 50, 10), money(Recipient, 70, 10))
	b.signed(0, alice, clara, NewEmbassy(100))
	b.must(b.Dissolve(b.ledger, bruno))
	for _, n := range []world.NationID{alice, bruno, clara} {
		b.wantHeld(n, 1000, 500)
	}
	if len(b.list) != 1 {
		t.Errorf("%d treaties are left", len(b.list))
	}
	b.checked()
}

func TestCallsOfVassals(t *testing.T) {
	d := newDesk(t)
	d.signed(0, alice, clara, vassalOf(Recipient, 15))
	if !d.Answers(clara, alice, false) || d.Answers(clara, alice, true) || d.Answers(alice, clara, false) {
		t.Error("the wrong ones are called")
	}
	d.duties.Notify(clara, bruno, 50, 0) // A vassal declares war on nobody.
	d.settle(1)
	if d.duties.Notified(clara, bruno) {
		t.Error("the notice of a vassal stands")
	}
	d.must(d.wars.Declare(1, bruno, clara, true))
	d.duties.Call(1, clara, alice, bruno, true)
	d.settle(1)
	if !d.duties.Called(clara, alice, bruno) {
		t.Fatal("the call has lost its ground")
	}
	d.must(d.duties.Validate(d.wars, d.Treaties))
	d.must(d.Refuse(2, d.relations, alice, clara))
	d.wantOverlord(clara, 0)
	d.settle(2)
	if d.duties.Called(clara, alice, bruno) {
		t.Error("the call outlives the vassalage")
	}
}

func TestVassalTermsAreEncoded(t *testing.T) {
	b := newTable(t)
	b.signed(0, alice, bruno, vassalOf(Recipient, 15))
	b.propose(annexable, bruno, alice, &Annexation{Vassal: Proposer})
	for i := range b.list {
		term := b.list[i].Clauses[0].Term
		for _, path := range kerneltest.Unencoded(term, func() []byte { return save(t, b.Treaties) }) {
			t.Errorf("%T: %s is not encoded", term, path)
		}
	}
	back, err := restore(t, save(t, b.Treaties))
	b.must(err)
	b.must(back.Check(b.ledger, b.relations))
	if back.Overlord(bruno) != alice {
		t.Error("the vassal is lost")
	}
}

func TestCheckVassals(t *testing.T) {
	second := func(b *table, from, to world.NationID, term Term) {
		b.last++
		b.numbers = append(b.numbers, pairNumber{min(from, to), max(from, to), 1})
		b.list = append(b.list, Treaty{
			id: b.last, Number: 1, Proposer: from, Recipient: to, Signed: true, Clauses: []Clause{{Term: term}},
		})
	}
	for name, damage := range map[string]func(b *table){
		"two overlords": func(b *table) { second(b, clara, bruno, vassalOf(Recipient, 1)) },
		"a chain":       func(b *table) { second(b, bruno, clara, vassalOf(Recipient, 1)) },
		"an alliance":   func(b *table) { second(b, bruno, clara, NewPact(PactAlliance, 100)) },
		"a war":         func(b *table) { b.must(b.atWar().Declare(1, alice, bruno, true)) },
	} {
		b := newTable(t)
		b.signed(0, alice, bruno, vassalOf(Recipient, 15))
		b.checked()
		damage(b)
		if err := b.Check(b.ledger, b.relations); !errors.Is(err, ErrTreaties) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
