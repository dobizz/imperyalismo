package vision

import (
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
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
