package economy

import (
	"math"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// The audit finds what Check finds, and says how much is wrong. Coal is the asset at 1 in these ledgers, money that at 0.
func TestAuditFindsTampering(t *testing.T) {
	t.Parallel()
	const largest = math.MaxInt64
	for name, tt := range map[string]struct {
		tamper func(*Ledger)
		want   []Discrepancy
	}{
		"nothing is tampered": {func(*Ledger) {}, nil},
		"goods from nowhere":  {func(l *Ledger) { l.accounts[0].balances[1]++ }, []Discrepancy{{WrongTotal, "coal", "", 9, 10}}},
		"lost goods":          {func(l *Ledger) { l.accounts[0].balances[1]-- }, []Discrepancy{{WrongTotal, "coal", "", 9, 8}}},
		"lost account":        {func(l *Ledger) { l.accounts = l.accounts[1:] }, []Discrepancy{{WrongTotal, "coal", "", 9, 4}}},
		"money too": {func(l *Ledger) { l.accounts[0].balances[0] = 7; l.accounts[1].balances[1] = 0 }, []Discrepancy{
			{WrongTotal, Money, "", 0, 7}, {WrongTotal, "coal", "", 9, 5},
		}},
		"below zero": {func(l *Ledger) { l.accounts[0].balances[1] -= 20; l.accounts[1].balances[1] += 20 }, []Discrepancy{
			{BelowZero, "coal", "nation 1", 0, -15},
		}},
		"negative flow": {func(l *Ledger) { l.flows[Production][1] = -5; l.accounts[0].balances[1] -= 5 }, []Discrepancy{
			{ImpossibleFlow, "coal", "production", 0, -5}, {WrongTotal, "coal", "", 9, 4},
		}},
		"flow of a transfer": {func(l *Ledger) { l.flows[Trade][1] = 1 }, []Discrepancy{{ImpossibleFlow, "coal", "trade", 0, 1}}},
		"created too much":   {func(l *Ledger) { l.flows[Production][1] = largest }, []Discrepancy{{Overflow, "coal", "", 0, 0}}},
		"destroyed too much": {func(l *Ledger) { l.flows[Loss][1], l.flows[Consumption][1] = largest, 1 }, []Discrepancy{{Overflow, "coal", "", 0, 0}}},
		"balances too large": {func(l *Ledger) { l.accounts[0].balances[1] = largest }, []Discrepancy{{Overflow, "coal", "", 0, 0}}},
	} {
		l := newLedger(t)
		mustMove(t, l,
			Transfer{Outside, alice, "coal", 10, Extraction}, Transfer{alice, Outside, "coal", 1, Loss}, Transfer{alice, bob, "coal", 4, Trade})
		tt.tamper(l)
		got := l.audit()
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: %+v, want %+v", name, got, tt.want)
		}
		if (l.Check() == nil) != (len(got) == 0) {
			t.Errorf("%s: Check() = %v, but the audit found %+v", name, l.Check(), got)
		}
	}
}

func TestAuditOfDebts(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		tamper func(*Economy)
		want   []Discrepancy
	}{
		"honest":              {func(*Economy) {}, nil},
		"a debt from nowhere": {func(e *Economy) { e.nations[1].debt += 5 }, []Discrepancy{{WrongDebt, Money, "", 100, 105}}},
		"a forgotten debt":    {func(e *Economy) { e.nations[0].debt = 0 }, []Discrepancy{{WrongDebt, Money, "", 100, 0}}},
		"written off":         {func(e *Economy) { e.nations[0].debt, e.writtenOff = 60, 40 }, nil},
		"too large": {func(e *Economy) { e.nations[0].debt, e.nations[1].debt = math.MaxInt64, 1 }, []Discrepancy{
			{Overflow, Money, "debts", 0, 0},
		}},
	} {
		g := newLab(t)
		n := &g.e.nations[0]
		if err := n.pay(g.l, g.l.Balance(NationAccount(n.id), Money)+100, Upkeep); err != nil {
			t.Fatal(err)
		}
		tt.tamper(g.e)
		if got := g.e.Audit(g.l); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %+v, want %+v", name, got, tt.want)
		}
	}
}

// Whoever looks into a discrepancy has to know which account it is.
func TestEveryKindOfAccountHasAName(t *testing.T) {
	t.Parallel()
	for kind, name := range accountNames {
		if name == "" {
			t.Errorf("kind %d has no name", kind)
		}
	}
}

// BenchmarkAudit has the accounts of a very late match: more of every kind than bots ever had open.
func BenchmarkAudit(b *testing.B) {
	w := newWorld(b, someSeed)
	l := NewLedger(realContent())
	e, err := New(w)
	if err != nil {
		b.Fatal(err)
	}
	if err := e.Start(w, l, weekYear); err != nil {
		b.Fatal(err)
	}
	fill(b, w, l, e)
	for id := range uint32(1000) {
		for _, a := range []Account{EscrowAccount(id + 1), CargoAccount(id + 1), ConstructionAccount(id + 1), RecruitmentAccount(id + 1)} {
			if err := l.Move(Transfer{Outside, a, Money, kernel.One, Endowment}); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		if found := e.Audit(l); len(found) != 0 {
			b.Fatal(found)
		}
	}
}
