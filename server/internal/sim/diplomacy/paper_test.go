package diplomacy

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func TestStandings(t *testing.T) {
	t.Parallel()
	b := newTable(t)
	before := b.relations.Revision()
	b.must(b.relations.Record(TreatyBroken, bruno, clara))
	b.must(b.relations.Record(Gift, alice, bruno))
	if b.relations.Revision() == before {
		t.Error("the revision did not change with a cause")
	}
	list := b.relations.Standings(alice)
	if len(list) != 3 || list[0].Nation != alice || list[0].Relation != 0 || len(list[0].Causes) != 0 || list[0].Reputation != 70 {
		t.Fatalf("standings = %+v", list)
	}
	if got := list[1]; got.Relation != 10 || !slices.Equal(got.Causes, []Points{{Gift, 10}}) ||
		got.Reputation != 50 || !slices.Equal(got.ReputationCauses, []Points{{TreatyBroken, -20}}) {
		t.Errorf("bruno = %+v", got)
	}
	// Alice must not learn how Bruno and Clara stand.
	if got := list[2]; got.Relation != 0 || len(got.Causes) != 0 || got.Reputation != 70 {
		t.Errorf("clara = %+v", got)
	}
	before = b.relations.Revision()
	b.relations.Drift(1)
	if b.relations.Revision() != before {
		t.Error("the revision changed though nothing is due")
	}
	b.relations.Drift(kernel.Tick(kernel.Governance))
	if b.relations.Revision() == before {
		t.Error("the revision did not change when causes faded")
	}
}

func TestPapers(t *testing.T) {
	t.Parallel()
	b := newTable(t)
	paper := func(n world.NationID, number uint32) Paper {
		t.Helper()
		list := b.Papers(n)
		i := slices.IndexFunc(list, func(p Paper) bool { return p.Number == number })
		if i < 0 {
			t.Fatalf("nation %d has no paper %d: %+v", n, number, list)
		}
		return list[i]
	}
	changed := func(what string, act func()) {
		t.Helper()
		before := b.PaperRevision()
		act()
		if b.PaperRevision() == before {
			t.Errorf("the revision did not change with %s", what)
		}
	}
	const day = 24 * kernel.Tick(kernel.Governance)
	changed("a proposal", func() {
		_, err := b.Propose(5, b.ledger, alice, bruno, []Term{
			&Payment{Payer: Proposer, Asset: "grain", Amount: 5}, &Payment{Payer: Recipient, Asset: "grain", Amount: 5, Hours: 24},
			NewLoan(Proposer, 10, 10, 1, 1),
		})
		b.must(err)
	})
	if got := paper(alice, 1); got.Other != bruno || got.Own != Proposer || got.Signed || got.Breakable ||
		got.Lapse != 5+day || got.Clauses[1].Due != 0 {
		t.Errorf("the proposal = %+v", got)
	}
	if got := paper(bruno, 1); got.Other != alice || got.Own != Recipient {
		t.Errorf("the other side has %+v", got)
	}
	if got := b.Papers(clara); got != nil {
		t.Errorf("a stranger has %+v", got)
	}
	changed("a signature", func() { b.must(b.Accept(7, b.ledger, b.relations, bruno, alice, 1)) })
	got := paper(bruno, 1)
	if !got.Signed || !got.Breakable || got.Lapse != 0 || !got.Clauses[0].Done || got.Clauses[0].Due != 0 ||
		got.Clauses[1].Done || got.Clauses[1].Due != 7+day || got.Clauses[2].Due != 0 {
		t.Errorf("the treaty = %+v", got)
	}
	// Whoever breaks it owes the rest at once, and that cannot be broken again.
	changed("a break", func() { b.must(b.Break(8, b.ledger, b.relations, bruno, alice, 1)) })
	if got := paper(alice, 1); got.Breakable || !got.Clauses[1].Done {
		t.Errorf("only the debt is left: %+v", got)
	}
	_, err := b.Propose(9, b.ledger, clara, alice, []Term{NewEmbassy(24)})
	b.must(err)
	_, err = b.Propose(9, b.ledger, alice, bruno, []Term{NewEmbassy(24)})
	b.must(err)
	list := b.Papers(alice)
	if len(list) != 3 || list[0].Number != 1 || list[1].Number != 2 || list[2].Other != clara {
		t.Errorf("not by nation and number: %+v", list)
	}
	changed("a refusal", func() { b.must(b.Close(10, b.ledger, alice, clara, 1)) })
}
