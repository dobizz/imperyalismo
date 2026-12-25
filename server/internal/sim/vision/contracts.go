package vision

import (
	"cmp"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Contracts says what each nation may know of its subsidies and loans.
type Contracts interface {
	Contracts(nation world.NationID) []diplomacy.Contract
	// Revision changes whenever a contract does.
	Revision() uint64
}

// contractRevision is what the contracts of the views were made from. The economy says who is insolvent.
type contractRevision struct{ contracts, economy uint64 }

func (v *Vision) contractsNow() contractRevision {
	return contractRevision{v.books.Contracts.Revision(), v.books.Economy.Revision()}
}

// updateContracts looks at the contracts again if anything about them may have changed.
func (v *Vision) updateContracts() {
	if v.books.Contracts != nil && v.contractsNow() != v.contractRevision {
		v.readContracts()
	}
}

// readContracts makes this part of every view, once for all connections of a nation. What did not change stays the
// same list.
func (v *Vision) readContracts() {
	if v.books.Contracts == nil {
		return
	}
	v.contractRevision = v.contractsNow()
	for id, s := range v.nations {
		if s != nil && !s.minor {
			now := v.viewContracts(v.books.Contracts.Contracts(world.NationID(id))) //nolint:gosec // An index.
			if contractDelta(s.contracts, now) != nil {
				s.contracts = now
			}
		}
	}
}

// viewContracts is an allow-list too. Of the other nation a lender learns only whether it is insolvent.
//
//nolint:gosec // Ticks have 32 bits for 27 years, and the terms and instalments of a treaty are few.
func (v *Vision) viewContracts(contracts []diplomacy.Contract) []*pb.Contract {
	list := make([]*pb.Contract, 0, len(contracts))
	for _, c := range contracts {
		sent := &pb.Contract{
			Nation: v.nationKey(c.Other), Number: c.Number, Term: c.Term, Loan: c.Loan, Pays: c.Pays,
			Left: int64(c.Left), Instalments: uint32(c.Instalments), DueTick: uint32(c.Due),
			LateSinceTick: uint32(c.LateSince), Defaulted: c.Defaulted,
		}
		if c.Asset != economy.Money {
			sent.Good = string(c.Asset)
		}
		if c.Loan && !c.Pays {
			sent.DebtorInsolvent = v.books.Economy.Finances(v.books.Ledger, c.Other).Stage >= economy.Insolvent
		}
		list = append(list, sent)
	}
	slices.SortFunc(list, compareContracts)
	return list
}

func compareContracts(a, b *pb.Contract) int {
	return cmp.Or(cmp.Compare(a.GetNation(), b.GetNation()), cmp.Compare(a.GetNumber(), b.GetNumber()),
		cmp.Compare(a.GetTerm(), b.GetTerm()))
}

func equalContracts(a, b *pb.Contract) bool { return proto.Equal(a, b) } // There are few.

// contractDelta returns what turns one list of contracts into another, or nil if they are the same.
func contractDelta(before, now []*pb.Contract) *pb.ContractDelta {
	d := &pb.ContractDelta{}
	var gone []*pb.Contract
	d.Contracts, gone = changes(before, now, compareContracts, equalContracts)
	for _, c := range gone {
		d.Removed = append(d.Removed, &pb.ContractKey{Nation: c.GetNation(), Number: c.GetNumber(), Term: c.GetTerm()})
	}
	if len(d.Contracts)+len(d.Removed) == 0 {
		return nil
	}
	return d
}

// onlyGoneContracts returns the part of a delta that is not in a snapshot: what is gone, and the message around
// the lists.
func onlyGoneContracts(d *pb.ContractDelta) *pb.ContractDelta {
	if d == nil {
		return nil
	}
	return &pb.ContractDelta{Removed: d.Removed}
}
