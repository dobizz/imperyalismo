package diplomacy

import (
	"bytes"
	"errors"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const (
	alice world.NationID = 1
	bruno world.NationID = 2
	clara world.NationID = 3
)

// gameContent has the real goods and balance. Everyone shares it.
var gameContent = sync.OnceValues(func() (*content.Set, error) {
	return content.Load(os.DirFS("../../../../content"))
})

// table is everything that treaties work on. Each of three nations starts with 1,000 ducats and 500
// grain.
type table struct {
	*testing.T
	*Treaties
	ledger    *economy.Ledger
	relations *Relations
}

func newTable(t *testing.T) *table {
	t.Helper()
	set, err := gameContent()
	if err != nil {
		t.Fatal(err)
	}
	treaties, err := NewTreaties(set)
	if err != nil {
		t.Fatal(err)
	}
	b := &table{t, treaties, economy.NewLedger(set), newRelations(t, set, alice, bruno, clara)}
	for _, n := range []world.NationID{alice, bruno, clara} {
		for asset, amount := range map[economy.Asset]kernel.Quantity{economy.Money: 1000, "grain": 500} {
			b.must(b.ledger.Move(economy.Transfer{
				From: economy.Outside, To: economy.NationAccount(n), Asset: asset, Amount: amount, Reason: economy.Endowment,
			}))
		}
	}
	return b
}

func (b *table) must(err error) {
	b.Helper()
	if err != nil {
		b.Fatal(err)
	}
}

func (b *table) propose(tick kernel.Tick, from, to world.NationID, terms ...Term) uint32 {
	b.Helper()
	number, err := b.Propose(tick, b.ledger, from, to, terms)
	b.must(err)
	return number
}

func (b *table) run(tick kernel.Tick) {
	b.Helper()
	b.must(b.Treaties.Run(tick, b.ledger, b.relations))
	b.must(b.ledger.Check())
}

// wantHeld checks the money and grain that a nation can spend.
func (b *table) wantHeld(n world.NationID, money, grain kernel.Quantity) {
	b.Helper()
	account := economy.NationAccount(n)
	if m, g := b.ledger.Balance(account, economy.Money), b.ledger.Balance(account, "grain"); m != money || g != grain {
		b.Errorf("nation %d has %d money and %d grain, want %d and %d", n, m, g, money, grain)
	}
}

// unchanged runs something that must be refused and checks that it changed nothing at all.
func (b *table) unchanged(want error, do func() error) {
	b.Helper()
	before := b.bytes()
	if err := do(); !errors.Is(err, want) {
		b.Errorf("err = %v, want %v", err, want)
	}
	if !bytes.Equal(before, b.bytes()) {
		b.Error("a refusal changed something")
	}
}

func (b *table) bytes() []byte {
	b.Helper()
	ledger, err := b.ledger.MarshalBinary()
	b.must(err)
	return slices.Concat(ledger, encode(b.T, b.relations), save(b.T, b.Treaties))
}

func save(t *testing.T, treaties *Treaties) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), treaties)
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func restore(t *testing.T, data []byte) (*Treaties, error) {
	t.Helper()
	fresh := newTable(t).Treaties
	_, err := kernel.DecodeState(data, fresh)
	return fresh, err
}

func money(payer Side, amount kernel.Quantity, hours int64) *Payment {
	return &Payment{Payer: payer, Asset: economy.Money, Amount: amount, Hours: hours}
}

func grain(payer Side, amount kernel.Quantity, hours int64) *Payment {
	return &Payment{Payer: payer, Asset: "grain", Amount: amount, Hours: hours}
}

func TestExchange(t *testing.T) {
	b := newTable(t)
	number := b.propose(10, alice, bruno, money(Proposer, 300, 0), grain(Recipient, 200, 0))
	b.wantHeld(alice, 700, 500) // Set aside at once.
	b.wantHeld(bruno, 1000, 500)
	b.must(b.Accept(20, b.ledger, b.relations, bruno, alice, number))
	b.wantHeld(alice, 700, 700)
	b.wantHeld(bruno, 1300, 300)
	b.run(300)
	if len(b.list) != 0 {
		t.Errorf("a treaty that is fulfilled is still there: %+v", b.list)
	}
	b.unchanged(ErrNoTreaty, func() error { return b.Accept(20, b.ledger, b.relations, bruno, alice, number) })
}

// This is the check of task P6-02: if one term cannot be met, nothing changes.
func TestAllTermsOrNone(t *testing.T) {
	b := newTable(t)
	number := b.propose(0, alice, bruno,
		money(Proposer, 300, 0), grain(Recipient, 100, 0), money(Recipient, 1000, 0), grain(Recipient, 401, 5))
	b.unchanged(ErrCannotPay, func() error { return b.Accept(1, b.ledger, b.relations, bruno, alice, number) })

	b.unchanged(ErrCannotPay, func() error {
		_, err := b.Propose(1, b.ledger, clara, alice, []Term{grain(Proposer, 1, 0), money(Proposer, 1001, 0)})
		return err
	})
	// What the other side gives cannot pay for what it gets.
	number = b.propose(0, clara, bruno, money(Proposer, 1000, 0), money(Recipient, 1001, 0))
	b.unchanged(ErrCannotPay, func() error { return b.Accept(1, b.ledger, b.relations, bruno, clara, number) })
}

func TestPromisesCannotBeSpentTwice(t *testing.T) {
	b := newTable(t)
	b.propose(0, alice, bruno, money(Proposer, 600, 0))
	b.unchanged(ErrCannotPay, func() error {
		_, err := b.Propose(0, b.ledger, alice, clara, []Term{money(Proposer, 600, 0)})
		return err
	})
	// The same holds for a payment that is due later.
	number := b.propose(0, clara, bruno, grain(Recipient, 300, 9))
	b.must(b.Accept(0, b.ledger, b.relations, bruno, clara, number))
	b.wantHeld(bruno, 1000, 200)
}

// A proposer must not learn what the other nation has: neither the answer nor the treaty depends on it.
func TestProposerLearnsNothing(t *testing.T) {
	rich, poor := newTable(t), newTable(t)
	poor.must(poor.ledger.Move(economy.Transfer{
		From: economy.NationAccount(bruno), To: economy.NationAccount(clara), Asset: "grain", Amount: 500, Reason: economy.Trade,
	}))
	for _, b := range []*table{rich, poor} {
		b.propose(0, alice, bruno, money(Proposer, 1, 0), grain(Recipient, 500, 0))
	}
	poor.unchanged(ErrCannotPay, func() error { return poor.Accept(1, poor.ledger, poor.relations, bruno, alice, 1) })
	if !reflect.DeepEqual(rich.Of(alice), poor.Of(alice)) {
		t.Error("the proposer sees what the other nation has")
	}
	err := poor.Accept(1, poor.ledger, poor.relations, bruno, alice, 1)
	if err == nil || strings.Contains(err.Error(), "grain") {
		t.Errorf("err = %v", err)
	}
}

func TestCounter(t *testing.T) {
	b := newTable(t)
	first := b.propose(0, alice, bruno, money(Proposer, 1000, 0))
	b.unchanged(ErrNoTreaty, func() error { // Not to its own proposal.
		_, err := b.Counter(1, b.ledger, alice, bruno, first, []Term{money(Proposer, 1, 0)})
		return err
	})
	b.unchanged(ErrCannotPay, func() error {
		_, err := b.Counter(1, b.ledger, bruno, alice, first, []Term{grain(Proposer, 501, 0)})
		return err
	})
	second, err := b.Counter(1, b.ledger, bruno, alice, first, []Term{grain(Proposer, 500, 0), money(Recipient, 1000, 0)})
	b.must(err)
	if second != first+1 {
		t.Errorf("number = %d", second)
	}
	b.wantHeld(alice, 1000, 500)
	b.wantHeld(bruno, 1000, 0)
	b.unchanged(ErrNoTreaty, func() error { return b.Accept(2, b.ledger, b.relations, bruno, alice, first) })
	b.must(b.Accept(2, b.ledger, b.relations, alice, bruno, second))
	b.wantHeld(alice, 0, 1000)
	b.wantHeld(bruno, 2000, 0)
}

func TestCloseAndExpire(t *testing.T) {
	b := newTable(t)
	withdrawn := b.propose(0, alice, bruno, money(Proposer, 100, 0))
	declined := b.propose(0, alice, bruno, money(Proposer, 200, 0))
	b.unchanged(ErrNoTreaty, func() error { return b.Close(1, b.ledger, clara, bruno, withdrawn) })
	b.must(b.Close(1, b.ledger, alice, bruno, withdrawn))
	b.must(b.Close(1, b.ledger, bruno, alice, declined))
	b.wantHeld(alice, 1000, 500)

	last := b.propose(100, alice, bruno, money(Proposer, 300, 0))
	end := 100 + 24*hour
	b.run(end - 100)
	b.wantHeld(alice, 700, 500)
	// It is over on time, even before the next run.
	b.unchanged(ErrNoTreaty, func() error { return b.Accept(end, b.ledger, b.relations, bruno, alice, last) })
	b.run(end + 200)
	b.wantHeld(alice, 1000, 500)
	if len(b.list) != 0 || last != 3 {
		t.Errorf("%d treaties, last number %d", len(b.list), last)
	}
	wantValues(t, b.relations, alice, bruno, 0, 70) // Saying no costs nothing.
}

func TestDelayedPayments(t *testing.T) {
	b := newTable(t)
	number := b.propose(0, alice, bruno, money(Proposer, 100, 0), money(Proposer, 200, 30), grain(Recipient, 50, 2))
	b.must(b.Accept(0, b.ledger, b.relations, bruno, alice, number))
	b.wantHeld(alice, 700, 500)
	b.wantHeld(bruno, 1100, 450)
	b.run(2*hour - 300)
	b.wantHeld(alice, 700, 500)
	b.run(2 * hour)
	b.wantHeld(alice, 700, 550)
	b.wantHeld(bruno, 1100, 450)
	b.unchanged(ErrNoTreaty, func() error { return b.Close(2*hour, b.ledger, alice, bruno, number) })
	b.run(30 * hour)
	b.wantHeld(alice, 700, 550)
	b.wantHeld(bruno, 1300, 450)
	// Only the nation that was bound for a day has earned trust.
	wantValues(t, b.relations, alice, bruno, 5, 72)
	wantValues(t, b.relations, bruno, alice, 5, 70)
	if len(b.Of(alice)) != 0 {
		t.Error("the treaty is still in force")
	}
	// A recipient can earn it too.
	number = b.propose(0, clara, bruno, money(Recipient, 1, 24))
	b.must(b.Accept(0, b.ledger, b.relations, bruno, clara, number))
	b.run(24 * hour)
	wantValues(t, b.relations, bruno, clara, 5, 72)
}

func TestBreak(t *testing.T) {
	b := newTable(t)
	number := b.propose(0, alice, bruno, money(Proposer, 100, 0), money(Proposer, 200, 48), grain(Recipient, 50, 48))
	breakIt := func(nation, other world.NationID) error {
		return b.Break(0, b.ledger, b.relations, nation, other, number)
	}
	b.unchanged(ErrNoTreaty, func() error { return breakIt(alice, bruno) }) // Only a proposal.
	b.must(b.Accept(0, b.ledger, b.relations, bruno, alice, number))
	b.unchanged(ErrNoTreaty, func() error { return breakIt(clara, bruno) })
	b.must(breakIt(bruno, alice))
	b.wantHeld(alice, 900, 500) // What was paid stays paid.
	b.wantHeld(bruno, 1100, 500)
	wantValues(t, b.relations, bruno, alice, -60, 50)
	wantValues(t, b.relations, alice, bruno, -60, 70)
	b.unchanged(ErrNoTreaty, func() error { return breakIt(bruno, alice) })
}

func TestRefusedProposals(t *testing.T) {
	b := newTable(t)
	coin := money(Proposer, 1, 0)
	tests := map[string]struct {
		from, to world.NationID
		terms    []Term
		want     error
	}{
		"itself":           {alice, alice, []Term{coin}, ErrNation},
		"from nobody":      {0, alice, []Term{coin}, ErrNation},
		"to nobody":        {alice, 0, []Term{coin}, ErrNation},
		"no terms":         {alice, bruno, nil, ErrTerms},
		"too many terms":   {alice, bruno, slices.Repeat([]Term{coin}, 9), ErrTerms},
		"nil term":         {alice, bruno, []Term{coin, nil}, ErrTerms},
		"nobody pays":      {alice, bruno, []Term{money(0, 1, 0)}, ErrTerms},
		"unknown side":     {alice, bruno, []Term{money(3, 1, 0)}, ErrTerms},
		"nothing":          {alice, bruno, []Term{money(Proposer, 0, 0)}, ErrTerms},
		"negative":         {alice, bruno, []Term{money(Recipient, -5, 0)}, ErrTerms},
		"in the past":      {alice, bruno, []Term{money(Proposer, 1, -1)}, ErrTerms},
		"too far off":      {alice, bruno, []Term{money(Proposer, 1, 169)}, ErrTerms},
		"unknown good":     {alice, bruno, []Term{&Payment{Payer: Proposer, Asset: "magic", Amount: 1}}, ErrTerms},
		"more than exists": {alice, bruno, []Term{money(Proposer, math.MaxInt64, 0), money(Proposer, math.MaxInt64, 0)}, ErrCannotPay},
	}
	for name, tt := range tests {
		t.Run(name, func(*testing.T) {
			b.unchanged(tt.want, func() error {
				_, err := b.Propose(5, b.ledger, tt.from, tt.to, tt.terms)
				return err
			})
		})
	}
}

func TestTreatyLimits(t *testing.T) {
	b := newTable(t)
	coin := money(Proposer, 1, 1)
	for range 10 {
		b.propose(0, alice, bruno, coin)
	}
	b.unchanged(ErrLimit, func() error {
		_, err := b.Propose(0, b.ledger, alice, clara, []Term{coin})
		return err
	})
	b.propose(0, bruno, alice, coin) // The limit is that of the proposer.
	for number := range uint32(10) {
		b.must(b.Accept(0, b.ledger, b.relations, bruno, alice, number+1))
	}
	b.unchanged(ErrLimit, func() error { return b.Accept(0, b.ledger, b.relations, alice, bruno, 11) })
	quick := b.propose(0, alice, bruno, money(Proposer, 1, 0))
	b.must(b.Accept(0, b.ledger, b.relations, bruno, alice, quick)) // It leaves no treaty behind.

	b.list[len(b.list)-1].id = firstEscrow - 1
	b.last = firstEscrow - 1
	if _, err := b.Propose(0, b.ledger, clara, alice, []Term{coin}); !errors.Is(err, ErrLimit) {
		t.Errorf("without IDs left: %v", err)
	}
}

func TestLookup(t *testing.T) {
	b := newTable(t)
	number := b.propose(0, bruno, alice, money(Proposer, 1, 0))
	other := b.propose(0, clara, alice, money(Proposer, 1, 0))
	if number != 1 || other != 1 {
		t.Errorf("numbers %d and %d: each pair must count for itself", number, other)
	}
	if treaty, ok := b.Get(alice, bruno, 1); !ok || treaty.Side(bruno) != Proposer || treaty.Side(alice) != Recipient || treaty.Side(clara) != 0 {
		t.Errorf("Get() = %+v, %v", treaty, ok)
	}
	for _, pair := range [][2]world.NationID{{bruno, clara}, {alice, alice}, {alice, 9}} {
		if _, ok := b.Get(pair[0], pair[1], 1); ok {
			t.Errorf("a treaty between %v", pair)
		}
	}
	if len(b.Of(alice)) != 2 || len(b.Of(bruno)) != 1 {
		t.Error("Of() is wrong")
	}
	if Side(9).Opposite() != 0 || Proposer.Opposite() != Recipient || Recipient.Opposite() != Proposer {
		t.Error("Opposite() is wrong")
	}
}

func TestNewTreatiesErrors(t *testing.T) {
	numbers := map[string]int64{
		"treaty_proposal_hours": 1, "treaty_kept_hours": 1, "treaty_payment_hours_maximum": 1,
		"treaty_proposals_maximum": 1, "treaty_pair_maximum": 1, "treaty_terms_maximum": 1,
		"treaty_agreement_hours_minimum": 2, "treaty_agreement_hours_maximum": 2,
		"treaty_schedule_interval_hours_maximum": 1, "treaty_schedule_instalments_maximum": 1,
		"treaty_schedule_hours_maximum": 1, "treaty_loan_repayment_percent_maximum": 100, "treaty_loans_maximum": 1,
		"treaty_late_hours": 1, "treaty_contract_trust_hours": 1,
		"war_notice_hours": 1, "vassal_tribute_percent_maximum": 1, "vassal_annexation_hours": 1,
	}
	if _, err := NewTreaties(testRules(t, numbers)); err != nil {
		t.Error(err)
	}
	for key := range numbers {
		for _, value := range []int64{missing, 0, 1 << 30} {
			changed := map[string]int64{}
			for k, v := range numbers {
				changed[k] = v
			}
			changed[key] = value
			if _, err := NewTreaties(testRules(t, changed)); !errors.Is(err, ErrBalance) || !strings.Contains(err.Error(), key) {
				t.Errorf("%s = %d: %v", key, value, err)
			}
		}
	}
	numbers["treaty_agreement_hours_minimum"] = 3
	if _, err := NewTreaties(testRules(t, numbers)); !errors.Is(err, ErrBalance) {
		t.Errorf("a minimum above the maximum: %v", err)
	}
}

// If this fails, a field of a treaty or of a term is not saved.
func TestTreatyFieldsAreEncoded(t *testing.T) {
	b := newTable(t)
	b.propose(3, alice, bruno, grain(Recipient, 1, 2))
	for _, path := range kerneltest.Unencoded(b.Treaties, func() []byte { return save(t, b.Treaties) }, "Treaties.rules", "Treaties.knowledge", "Treaties.revision", "Treaties.drafts", "Treaties.reports", "Treaties.contracts", "Treaties.trusted",
		"Treaties.bank", "Treaties.wars", "Treaties.realm", "Treaties.partings", "Treaties.pacts", "Clause.Term") {
		t.Errorf("%s is not encoded", path)
	}
	term := b.list[0].Clauses[0].Term.(*Payment)
	for _, path := range kerneltest.Unencoded(term, func() []byte { return save(t, b.Treaties) }) {
		t.Errorf("%s is not encoded", path)
	}
}

func TestRestoreTreaties(t *testing.T) {
	b := newTable(t)
	b.must(b.Accept(4, b.ledger, b.relations, bruno, alice, b.propose(3, alice, bruno, grain(Recipient, 1, 2), money(Proposer, 5, 0))))
	b.propose(3, clara, bruno, money(Proposer, 5, 0))
	data := save(t, b.Treaties)
	restored, err := restore(t, data)
	if err != nil {
		t.Fatal(err)
	}
	restored.revision, restored.drafts = b.revision, b.drafts // Not part of the state.
	if !reflect.DeepEqual(restored, b.Treaties) {
		t.Errorf("restored %+v\nwant %+v", restored, b.Treaties)
	}
	for size := range data {
		if _, err := restore(t, data[:size]); !errors.Is(err, kernel.ErrEncoding) {
			t.Fatalf("%d of %d bytes: %v", size, len(data), err)
		}
	}
	for name, damage := range map[string]func(x *Treaties){
		"unknown kind":        func(x *Treaties) { x.list[0].Clauses[0].Term = nil },
		"invalid term":        func(x *Treaties) { x.list[0].Clauses[0].Term = money(Proposer, 0, 0) },
		"no terms":            func(x *Treaties) { x.list[1].Clauses = nil },
		"all done":            func(x *Treaties) { x.list[0].Clauses[0].Done = true },
		"done and unsigned":   func(x *Treaties) { x.list[0].Signed = false },
		"before the match":    func(x *Treaties) { x.list[0].Since = -1 },
		"no ID":               func(x *Treaties) { x.list[0].id = 0 },
		"ID twice":            func(x *Treaties) { x.list[1].id = 1 },
		"ID after the last":   func(x *Treaties) { x.last = 1 },
		"last out of range":   func(x *Treaties) { x.last = firstEscrow },
		"no number":           func(x *Treaties) { x.list[0].Number = 0 },
		"number too high":     func(x *Treaties) { x.list[0].Number = 2 },
		"number twice":        func(x *Treaties) { x.list[1].Proposer = alice },
		"with itself":         func(x *Treaties) { x.list[0].Proposer = bruno },
		"without a counter":   func(x *Treaties) { x.numbers = x.numbers[:1] },
		"counters in reverse": func(x *Treaties) { slices.Reverse(x.numbers) },
		"counter of nobody":   func(x *Treaties) { x.numbers[0].low = 0 },
		"counter at zero":     func(x *Treaties) { x.numbers[0].last = 0 },
		"counter for one":     func(x *Treaties) { x.numbers[0].high = 1 },
	} {
		x, err := restore(t, data)
		if err != nil {
			t.Fatal(err)
		}
		damage(x)
		if _, err := restore(t, save(t, x)); !errors.Is(err, kernel.ErrEncoding) {
			t.Errorf("%s: %v, want ErrEncoding", name, err)
		}
	}
}

func TestCheckFindsMistakes(t *testing.T) {
	escrow := economy.EscrowAccount(firstEscrow + 1)
	for name, damage := range map[string]func(b *table){
		"promise is not covered": func(b *table) { b.list[0].Clauses[0].Term = money(Proposer, 99, 30) },
		"promises overflow": func(b *table) {
			huge := Clause{Term: money(Proposer, math.MaxInt64, 30)}
			b.list[0].Clauses = []Clause{huge, huge}
		},
		"more in escrow": func(b *table) {
			b.must(b.ledger.Move(economy.Transfer{
				From: economy.NationAccount(clara), To: escrow, Asset: "grain", Amount: 1, Reason: economy.Escrow,
			}))
		},
		"escrow without a treaty": func(b *table) { b.list = nil },
		"missing nation":          func(b *table) { b.list[0].Proposer = 77 },
	} {
		b := newTable(t)
		b.must(b.Accept(0, b.ledger, b.relations, bruno, alice, b.propose(0, alice, bruno, money(Proposer, 100, 30))))
		b.must(b.Check(b.ledger, b.relations))
		damage(b)
		if err := b.Treaties.Run(300, b.ledger, b.relations); !errors.Is(err, ErrTreaties) {
			t.Errorf("%s: %v, want ErrTreaties", name, err)
		}
	}
}

// Without its escrow, no treaty can go on in silence.
func TestLostEscrowIsAnError(t *testing.T) {
	coin := money(Proposer, 1, 30)
	lost := func(signed bool) *table {
		b := newTable(t)
		number := b.propose(0, alice, bruno, coin)
		if signed {
			b.must(b.Accept(0, b.ledger, b.relations, bruno, alice, number))
		}
		b.must(b.ledger.Move(economy.Transfer{
			From: economy.EscrowAccount(firstEscrow + 1), To: economy.NationAccount(clara), Asset: economy.Money, Amount: 1, Reason: economy.Release,
		}))
		return b
	}
	b := lost(false)
	if err := b.Treaties.Run(24*hour, b.ledger, b.relations); !errors.Is(err, ErrTreaties) {
		t.Errorf("expiry: %v", err)
	}
	b = lost(true)
	if err := b.Treaties.Run(30*hour, b.ledger, b.relations); !errors.Is(err, ErrTreaties) {
		t.Errorf("payment: %v", err)
	}
	b = lost(false)
	b.list[0].Clauses[0].Term = money(Proposer, 1, 0)
	if err := b.Accept(1, b.ledger, b.relations, bruno, alice, 1); !errors.Is(err, ErrTreaties) {
		t.Errorf("acceptance: %v", err)
	}
	// Nor can one between nations that have no relation.
	b = newTable(t)
	b.must(b.Accept(0, b.ledger, b.relations, bruno, alice, b.propose(0, alice, bruno, coin)))
	strangers := newRelations(t, testRules(t, nil), clara)
	if err := b.Treaties.Run(30*hour, b.ledger, strangers); !errors.Is(err, ErrNation) {
		t.Errorf("reward: %v", err)
	}
	b = newTable(t)
	b.must(b.Accept(0, b.ledger, b.relations, bruno, alice, b.propose(0, alice, bruno, coin)))
	b.unchanged(ErrNation, func() error { return b.Break(0, b.ledger, strangers, alice, bruno, 1) })
}

// TestRandomTreaties makes random treaties, valid or not. Goods and money are never made or lost, every
// promise stays covered, and a refusal changes nothing.
func TestRandomTreaties(t *testing.T) {
	b := newTable(t)
	random, err := kernel.NewStream([]byte("a seed that is long enough for a match"), "test/treaties")
	b.must(err)
	draw := func(n int64) int64 {
		i, err := random.Int64N(n)
		b.must(err)
		return i
	}
	nations := []world.NationID{alice, bruno, clara}
	terms := func() []Term {
		var list []Term
		for range 1 + draw(3) {
			asset := []economy.Asset{economy.Money, "grain"}[draw(2)]
			list = append(list, &Payment{[]Side{Proposer, Recipient}[draw(2)], asset, kernel.Quantity(draw(400)), max(0, draw(60)-20)})
		}
		return list
	}
	held := func(asset economy.Asset) (sum kernel.Quantity) {
		for _, account := range b.ledger.Accounts() {
			sum += b.ledger.Balance(account, asset)
		}
		return sum
	}
	counts := map[string]int{}
	tick := kernel.Tick(0)
	for range 6000 {
		tick += kernel.Tick(draw(4000))
		nation, other := nations[draw(3)], nations[draw(3)]
		_, pair := b.lastNumber(nation, other)
		number := uint32(max(0, int64(pair.last)-draw(6))) //nolint:gosec // Small.
		before := b.bytes()
		var name string
		var err error
		switch draw(7) {
		case 0, 1:
			name = "propose"
			_, err = b.Propose(tick, b.ledger, nation, other, terms())
		case 2:
			name = "counter"
			_, err = b.Counter(tick, b.ledger, nation, other, number, terms())
		case 3, 4:
			name = "accept"
			err = b.Accept(tick, b.ledger, b.relations, nation, other, number)
		case 5:
			name = "close"
			err = b.Close(tick, b.ledger, nation, other, number)
		case 6:
			name = "break"
			err = b.Break(0, b.ledger, b.relations, nation, other, number)
		}
		if err == nil {
			counts[name]++
		} else if !bytes.Equal(before, b.bytes()) {
			t.Fatalf("tick %d: %s was refused (%v) and changed something", tick, name, err)
		}
		if draw(5) == 0 {
			tick = (tick/300 + 1) * 300
			b.run(tick)
		}
		b.must(b.ledger.Check())
		b.must(b.Check(b.ledger, b.relations))
		if m, g := held(economy.Money), held("grain"); m != 3000 || g != 1500 {
			t.Fatalf("tick %d: %d money and %d grain after %s", tick, m, g, name)
		}
	}
	for _, name := range []string{"propose", "counter", "accept", "close", "break"} {
		if counts[name] < 30 {
			t.Errorf("only %d times %s: the test proves little", counts[name], name)
		}
	}
	// In the end everything comes back or is paid.
	b.run(tick + 200*hour)
	if len(b.list) != 0 {
		t.Errorf("%d treaties are left", len(b.list))
	}
	for _, account := range b.ledger.Accounts() {
		if account.Kind() != economy.KindNation {
			t.Errorf("%v still holds something", account)
		}
	}
}

// The proposals to a nation come in the order in which they lapse, and those that have lapsed are not among them.
func TestOpenTo(t *testing.T) {
	t.Parallel()
	b := newTable(t)
	coin := &Payment{Payer: Proposer, Asset: economy.Money, Amount: 1}
	b.propose(1, clara, alice, coin)
	b.propose(1, bruno, alice, coin)
	b.propose(1, bruno, alice, coin)
	b.propose(0, clara, alice, coin)
	b.propose(0, alice, bruno, coin)
	b.must(b.Accept(1, b.ledger, b.relations, bruno, alice, b.propose(1, alice, bruno, coin)))
	type key struct {
		from   world.NationID
		number uint32
	}
	open := func(tick kernel.Tick) (list []key) {
		for _, x := range b.OpenTo(tick, alice) {
			list = append(list, key{x.Proposer, x.Number})
		}
		return list
	}
	all := []key{{clara, 2}, {bruno, 1}, {bruno, 2}, {clara, 1}}
	if got := open(b.rules.proposal - 1); !slices.Equal(got, all) {
		t.Errorf("open %v", got)
	}
	if got := open(b.rules.proposal); !slices.Equal(got, all[1:]) {
		t.Errorf("open later %v", got)
	}
}
