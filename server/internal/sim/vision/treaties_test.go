package vision

import (
	"testing"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

type fakeRelations struct {
	list     map[world.NationID][]diplomacy.Standing
	revision uint64
	asked    int
}

func (f *fakeRelations) Standings(n world.NationID) []diplomacy.Standing {
	f.asked++
	return f.list[n]
}
func (f *fakeRelations) Revision() uint64 { return f.revision }

type fakeTreaties struct {
	list     map[world.NationID][]diplomacy.Paper
	revision uint64
	asked    int
}

func (f *fakeTreaties) Papers(n world.NationID) []diplomacy.Paper {
	f.asked++
	return f.list[n]
}
func (f *fakeTreaties) PaperRevision() uint64 { return f.revision }

func TestEveryCauseHasItsPlace(t *testing.T) {
	seen := map[pb.DiplomaticCause]bool{}
	for _, cause := range diplomacy.AllCauses() {
		sent := viewCauses[cause]
		if sent == pb.DiplomaticCause_DIPLOMATIC_CAUSE_UNSPECIFIED || seen[sent] {
			t.Errorf("%s is sent as %s", cause, sent)
		}
		seen[sent] = true
	}
	if len(seen) != len(pb.DiplomaticCause_name)-1 {
		t.Error("a cause of the view belongs to none of the game")
	}
}

// A delta names only the nations whose entry changed.
func TestRelationsInViews(t *testing.T) {
	v := start(worldtest.New(), ranges(1))
	relations := &fakeRelations{list: map[world.NationID][]diplomacy.Standing{1: {
		{Nation: 2, Relation: -7, Causes: []diplomacy.Points{{Cause: diplomacy.Gift, Points: 3}, {Cause: diplomacy.CauseEmbargo, Points: -10}}, Reputation: 60},
		{Nation: 1, Reputation: 75, ReputationCauses: []diplomacy.Points{{Cause: diplomacy.TreatyKept, Points: 5}}},
	}}}
	v.books.Relations = relations
	c := connect(t, v, 1)
	tick := kernel.Tick(0)
	next := func() *pb.ViewDelta {
		t.Helper()
		tick++
		v.Update(tick)
		return c.receive(t)
	}
	next()
	want := []*pb.Relation{
		{Nation: "nation_a", Reputation: 75, ReputationCauses: []*pb.CausePoints{{Cause: pb.DiplomaticCause_DIPLOMATIC_CAUSE_TREATY_KEPT, Points: 5}}},
		{Nation: "nation_b", Relation: -7, Reputation: 60, Causes: []*pb.CausePoints{
			{Cause: pb.DiplomaticCause_DIPLOMATIC_CAUSE_GIFT, Points: 3}, {Cause: pb.DiplomaticCause_DIPLOMATIC_CAUSE_EMBARGO, Points: -10},
		}},
	}
	for i, r := range snapshot(t, v, 1).GetRelations() {
		if !proto.Equal(r, want[i]) {
			t.Errorf("entry %d = %v", i, r)
		}
	}
	asked := relations.asked
	if d := next(); len(d.GetRelations()) != 0 || relations.asked != asked {
		t.Errorf("without a change: %v, asked %d times", d.GetRelations(), relations.asked-asked)
	}
	relations.revision++ // Something of others changed.
	if d := next(); len(d.GetRelations()) != 0 {
		t.Errorf("the relations of others: %v", d.GetRelations())
	}
	relations.list[1][0].Reputation = 61
	relations.revision++
	if d := next(); len(d.GetRelations()) != 1 || d.GetRelations()[0].GetReputation() != 61 {
		t.Errorf("one of two changed: %v", d.GetRelations())
	}
}

// Each of the two nations gets a treaty as it would send it, and nobody else gets it.
func TestTreatiesInViews(t *testing.T) {
	v := start(worldtest.New(), ranges(1))
	terms := []diplomacy.Term{
		&diplomacy.Payment{Payer: diplomacy.Proposer, Asset: economy.Money, Amount: 5, Hours: 2},
		&diplomacy.Payment{Payer: diplomacy.Recipient, Asset: "grain", Amount: 6},
		&diplomacy.Technology{Giver: diplomacy.Proposer, Tech: "gunpowder"},
		diplomacy.NewEmbassy(24), diplomacy.NewTrade(25), diplomacy.NewEmbargo(true, false, 4, 26),
		diplomacy.NewSubsidy(diplomacy.Recipient, economy.Money, 7, 3, 4), diplomacy.NewSubsidy(diplomacy.Proposer, "grain", 8, 1, 2),
		diplomacy.NewLoan(diplomacy.Recipient, 100, 110, 5, 6), diplomacy.NewPeace(),
		diplomacy.NewPact(diplomacy.PactNonAggression, 27), diplomacy.NewPact(diplomacy.PactDefensive, 28), diplomacy.NewPact(diplomacy.PactAlliance, 29),
		&diplomacy.Vassalage{Vassal: diplomacy.Recipient, Tribute: 12}, &diplomacy.Annexation{Vassal: diplomacy.Proposer},
	}
	paper := func(other world.NationID, own diplomacy.Side) diplomacy.Paper {
		p := diplomacy.Paper{Other: other, Number: 3, Own: own, Signed: true, Breakable: true}
		for _, term := range terms {
			p.Clauses = append(p.Clauses, diplomacy.PaperClause{Term: term, Due: 77})
		}
		p.Clauses[1].Done = true
		return p
	}
	treaties := &fakeTreaties{list: map[world.NationID][]diplomacy.Paper{
		1: {paper(2, diplomacy.Proposer), {Other: 2, Number: 2, Own: diplomacy.Recipient, Lapse: 90}},
		2: {paper(1, diplomacy.Recipient)},
	}}
	v.books.Treaties = treaties
	clients := map[world.NationID]*connection{1: connect(t, v, 1), 2: connect(t, v, 2), 3: connect(t, v, 3)}
	tick := kernel.Tick(0)
	next := func() {
		t.Helper()
		tick++
		v.Update(tick)
		for _, c := range clients {
			c.receive(t)
		}
	}
	next()
	list := clients[1].treaties.GetTreaties()
	if len(list) != 2 || list[0].GetNumber() != 2 || list[0].GetProposed() || list[0].GetSigned() || list[0].GetLapseTick() != 90 ||
		!list[1].GetProposed() || !list[1].GetSigned() || !list[1].GetBreakable() || list[1].GetNation() != "nation_b" ||
		!list[1].GetClauses()[1].GetDone() || list[1].GetClauses()[0].GetDueTick() != 77 {
		t.Fatalf("nation 1 has %v", list)
	}
	const mine, theirs = "TREATY_SIDE_SENDER", "TREATY_SIDE_OTHER"
	say := func(own, other string) []string {
		embargo := `embargo { sender: true nation: "nation_d" hours: 26 }`
		if own != mine {
			embargo = `embargo { other: true nation: "nation_d" hours: 26 }`
		}
		return []string{
			`payment { payer: ` + own + ` money: 5 after_hours: 2 }`,
			`payment { payer: ` + other + ` good { good: "grain" amount: 6 } }`,
			`technology { giver: ` + own + ` technology: "gunpowder" }`,
			`embassy { hours: 24 }`, `trade_agreement { hours: 25 }`, embargo,
			`subsidy { payer: ` + other + ` money: 7 every_hours: 3 times: 4 }`,
			`subsidy { payer: ` + own + ` good { good: "grain" amount: 8 } every_hours: 1 times: 2 }`,
			`loan { lender: ` + other + ` amount: 100 repayment: 110 every_hours: 5 instalments: 6 }`,
			`peace {}`, `non_aggression_pact { hours: 27 }`, `defensive_pact { hours: 28 }`, `alliance { hours: 29 }`,
			`vassalage { vassal: ` + other + ` tribute_percent: 12 }`, `annexation { vassal: ` + own + ` }`,
		}
	}
	wantTerms := func(treaty *pb.Treaty, texts []string) {
		t.Helper()
		if len(treaty.GetClauses()) != len(texts) {
			t.Fatalf("%d terms", len(treaty.GetClauses()))
		}
		for i, text := range texts {
			want := &pb.TreatyTerm{}
			if err := prototext.Unmarshal([]byte(text), want); err != nil {
				t.Fatal(err)
			}
			if got := treaty.GetClauses()[i].GetTerm(); !proto.Equal(got, want) {
				t.Errorf("term %d = %v, want %s", i, got, text)
			}
		}
	}
	wantTerms(list[1], say(mine, theirs))
	second := clients[2].treaties.GetTreaties()
	if len(second) != 1 || second[0].GetProposed() || second[0].GetNation() != "nation_a" {
		t.Fatalf("nation 2 has %v", second)
	}
	wantTerms(second[0], say(theirs, mine))
	if clients[3].treaties != nil {
		t.Errorf("a stranger has %v", clients[3].treaties)
	}

	asked := treaties.asked
	next()
	if treaties.asked != asked {
		t.Error("it looks again though nothing changed")
	}
	treaties.revision++ // Something of others changed: the clients would complain about a message.
	next()
	treaties.list = nil
	treaties.revision++
	next()
	if clients[1].treaties != nil {
		t.Errorf("in the end: %v", clients[1].treaties)
	}
}
