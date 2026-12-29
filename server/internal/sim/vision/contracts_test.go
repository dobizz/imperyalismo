package vision

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func TestContractDelta(t *testing.T) {
	t.Parallel()
	first := &pb.Contract{Nation: "england", Number: 1, Left: 5}
	second := &pb.Contract{Nation: "england", Number: 1, Term: 1, Left: 5}
	third := &pb.Contract{Nation: "france", Number: 2, Left: 5}
	if d := contractDelta([]*pb.Contract{first, third}, []*pb.Contract{first, third}); d != nil {
		t.Errorf("no change gives %v", d)
	}
	paid := &pb.Contract{Nation: "england", Number: 1, Term: 1, Left: 4}
	got := contractDelta([]*pb.Contract{first, second, third}, []*pb.Contract{first, paid})
	want := &pb.ContractDelta{
		Contracts: []*pb.Contract{paid}, Removed: []*pb.ContractKey{{Nation: "france", Number: 2}},
	}
	if !proto.Equal(got, want) {
		t.Errorf("delta = %v", got)
	}
	if gone := onlyGoneContracts(got); len(gone.GetContracts()) != 0 || len(gone.GetRemoved()) != 1 {
		t.Errorf("only what is gone: %v", gone)
	}
	if onlyGoneContracts(nil) != nil {
		t.Error("nothing is something")
	}
}

// book is a Contracts in which the test says what there is.
type book struct {
	list     map[world.NationID][]diplomacy.Contract
	revision uint64
}

func (b *book) Contracts(n world.NationID) []diplomacy.Contract { return b.list[n] }
func (b *book) Revision() uint64                                { return b.revision }

// Each nation gets its own contracts, by nation, number and term, and they change only when the book says so.
func TestContractsInViews(t *testing.T) {
	t.Parallel()
	m := newMarket(t)
	var ids []world.NationID
	for n := range m.w.Nations() {
		ids = append(ids, n.ID)
	}
	a, b := ids[0], ids[1]
	books := &book{list: map[world.NationID][]diplomacy.Contract{
		a: {
			{Other: b, Number: 2, Loan: true, Asset: economy.Money, Left: 9, Instalments: 3, Due: 7},
			{Other: b, Number: 1, Term: 1, Pays: true, Asset: "grain", LateSince: 3, Due: 3, Defaulted: true},
		},
	}}
	m.books.Contracts = books
	m.v.Follow(m.books)
	view, _ := m.v.Snapshot(a)
	got := view.GetContracts()
	if len(got) != 2 || got[0].GetNumber() != 1 || got[0].GetGood() != "grain" || !got[0].GetDefaulted() ||
		got[0].GetLateSinceTick() != 3 || got[1].GetGood() != "" || got[1].GetDueTick() != 7 ||
		got[1].GetInstalments() != 3 || got[1].GetDebtorInsolvent() {
		t.Fatalf("contracts = %v", got)
	}
	if other, _ := m.v.Snapshot(b); len(other.GetContracts()) != 0 {
		t.Errorf("another nation has %v", other.GetContracts())
	}
	books.list[a] = books.list[a][:1]
	m.v.updateContracts()
	if again, _ := m.v.Snapshot(a); len(again.GetContracts()) != 2 {
		t.Error("the contracts were read again without a change")
	}
	books.revision++
	m.v.updateContracts()
	if again, _ := m.v.Snapshot(a); len(again.GetContracts()) != 1 {
		t.Error("the change is not there")
	}
}

// The treasury of the other nation shows in no contract, except that a lender is told while its borrower is insolvent. A
// debt within the limit is told to nobody.
func TestContractsHideTheTreasury(t *testing.T) {
	t.Parallel()
	m := newMarket(t)
	const nation, other = world.NationID(1), world.NationID(2)
	m.books.Contracts = &book{list: map[world.NationID][]diplomacy.Contract{nation: {
		{Other: other, Number: 1, Loan: true, Asset: economy.Money, Left: 9, Instalments: 3, Due: 7},             // It lent.
		{Other: other, Number: 2, Loan: true, Pays: true, Asset: economy.Money, Left: 9, Instalments: 3, Due: 7}, // It borrowed.
		{Other: other, Number: 3, Asset: economy.Money, Left: 9, Instalments: 3, Due: 7},                         // It gets a subsidy.
		{Other: other, Number: 4, Pays: true, Asset: economy.Money, Left: 9, Instalments: 3, Due: 7},             // It pays one.
	}}}
	n, _ := m.w.Nation(other)
	home, _ := m.w.Province(n.Capital)
	town, _ := m.w.Town(home.Town)
	stage := func() economy.Stage { return m.books.Economy.Finances(m.books.Ledger, other).Stage }
	told := func() (numbers []uint32) {
		for _, c := range m.v.viewContracts(m.books.Contracts.Contracts(nation)) {
			if c.GetDebtorInsolvent() {
				numbers = append(numbers, c.GetNumber())
			}
		}
		return numbers
	}
	// reach adds guns that the nation cannot pay for until it is at a stage of insolvency.
	reach := func(want economy.Stage, guns int) {
		t.Helper()
		for range guns {
			if _, err := m.w.AddUnit(other, "field_guns", town.Hex); err != nil {
				t.Fatal(err)
			}
		}
		account := economy.NationAccount(other)
		if money := m.books.Ledger.Balance(account, economy.Money); money > 0 {
			if err := m.books.Ledger.Move(economy.Transfer{
				From: account, To: economy.Outside, Asset: economy.Money, Amount: money, Reason: economy.Upkeep,
			}); err != nil {
				t.Fatal(err)
			}
		}
		for minutes := 0; stage() != want; minutes++ {
			if minutes == 60 || stage() > want {
				t.Fatalf("stage %d after %d minutes, want %d", stage(), minutes, want)
			}
			for range int(kernel.Economy) {
				m.step(func() {})
			}
		}
	}
	if got := told(); got != nil {
		t.Errorf("contracts %v call a solvent nation insolvent", got)
	}
	reach(economy.InDebt, 100)
	if got := told(); got != nil {
		t.Errorf("contracts %v tell of a debt within the limit", got)
	}
	reach(economy.Insolvent, 3000)
	if got := told(); !slices.Equal(got, []uint32{1}) {
		t.Errorf("contracts %v tell of the insolvency, want only the loan to that nation", got)
	}
}
