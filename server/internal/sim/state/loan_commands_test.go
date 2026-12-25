package state

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func loanTerm(lender pb.TreatySide, amount, repayment int64, every, instalments uint32) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Loan{Loan: &pb.TreatyLoan{
		Lender: lender, Amount: amount, Repayment: repayment, EveryHours: every, Instalments: instalments,
	}}}
}

func subsidyTerm(subsidy *pb.TreatySubsidy) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Subsidy{Subsidy: subsidy}}
}

func TestSubsidyAndLoanCommands(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		term *pb.TreatyTerm
		want diplomacy.Term
	}{
		"money": {
			subsidyTerm(&pb.TreatySubsidy{
				Payer: sender, Asset: &pb.TreatySubsidy_Money{Money: 5}, EveryHours: 2, Times: 3,
			}),
			diplomacy.NewSubsidy(diplomacy.Proposer, economy.Money, 5, 2, 3),
		},
		"a good": {
			subsidyTerm(&pb.TreatySubsidy{
				Payer: other, Asset: &pb.TreatySubsidy_Good{Good: &pb.GoodAmount{Good: "grain", Amount: 7}},
				EveryHours: 1, Times: 1,
			}),
			diplomacy.NewSubsidy(diplomacy.Recipient, "grain", 7, 1, 1),
		},
		"a loan":    {loanTerm(other, 10, 20, 3, 4), diplomacy.NewLoan(diplomacy.Recipient, 10, 20, 3, 4)},
		"no payer":  {term: subsidyTerm(&pb.TreatySubsidy{Asset: &pb.TreatySubsidy_Money{Money: 5}})},
		"no asset":  {term: subsidyTerm(&pb.TreatySubsidy{Payer: sender})},
		"no lender": {term: loanTerm(pb.TreatySide_TREATY_SIDE_UNSPECIFIED, 1, 1, 1, 1)},
		"money as a good": {term: subsidyTerm(&pb.TreatySubsidy{
			Payer: sender, Asset: &pb.TreatySubsidy_Good{Good: &pb.GoodAmount{Good: string(economy.Money), Amount: 1}},
		})},
	} {
		got, err := decodeTerms([]*pb.TreatyTerm{c.term})
		if c.want == nil {
			if err == nil {
				t.Errorf("%s: decoded as %+v", name, got.list)
			}
			continue
		}
		if err != nil || len(got.list) != 1 || !equalTerms(got.list[0], c.want) {
			t.Errorf("%s: %+v, %v", name, got.list, err)
		}
	}
}

func equalTerms(a, b diplomacy.Term) bool {
	switch a := a.(type) {
	case *diplomacy.Subsidy:
		b, ok := b.(*diplomacy.Subsidy)
		return ok && *a == *b
	case *diplomacy.Loan:
		b, ok := b.(*diplomacy.Loan)
		return ok && *a == *b
	}
	return false
}

// client is what a connected player knows, from the messages of a feed.
type client struct {
	t         *testing.T
	feed      *vision.Feed
	contracts []*pb.Contract
}

// read applies the next message.
func (c *client) read() {
	c.t.Helper()
	switch m := c.feed.Next().GetMessage().(type) {
	case *pb.ServerMessage_ViewSnapshot:
		c.contracts = m.ViewSnapshot.GetContracts()
	case *pb.ServerMessage_ViewDelta:
		d := m.ViewDelta.GetContracts()
		for _, key := range d.GetRemoved() {
			c.contracts = slices.DeleteFunc(c.contracts, func(x *pb.Contract) bool {
				return x.GetNation() == key.GetNation() && x.GetNumber() == key.GetNumber() && x.GetTerm() == key.GetTerm()
			})
		}
		for _, x := range d.GetContracts() {
			c.contracts = slices.DeleteFunc(c.contracts, func(y *pb.Contract) bool {
				return x.GetNation() == y.GetNation() && x.GetNumber() == y.GetNumber() && x.GetTerm() == y.GetTerm()
			})
			c.contracts = append(c.contracts, x)
		}
	}
}

// A nation in default on a loan cannot put money out of reach of its lender, in the market or in a treaty.
func TestDefaultEndsCredit(t *testing.T) {
	t.Parallel()
	m := duel(t)
	england := nationAt(t, m, 1)
	setMoney(t, m, england, 10_000)
	give(t, m, nationAt(t, m, 2), economy.Money, 10_000)
	signDuel(t, m, loanTerm(other, 10_000, 20_000, 1, 1))
	buy := postCommand(pb.OfferSide_OFFER_SIDE_BUY, "tea", 1, 5_000)
	if got := send(t, m, 1, buy); got != kernel.Accepted {
		t.Fatalf("an offer before the default: %v", got)
	}
	setMoney(t, m, england, 0)
	// Instalments are due on whole hours only.
	if err := m.State().Treaties.Run(27*kernel.Tick(kernel.Governance), m.State().Ledger, m.State().Relations); err != nil {
		t.Fatal(err)
	}
	if !m.State().Treaties.InDefault(england) {
		t.Fatal("not in default")
	}
	steps(t, m, m.Tick()+kernel.Tick(kernel.Economy))
	if own := marketOf(t, m, 1).GetOwnOffers(); len(own) != 0 {
		t.Errorf("open offers: %v", own)
	}
	setMoney(t, m, england, 10_000)
	for name, command := range map[string]*pb.Command{
		"an offer to buy": buy, "a promise": proposeTo("france", pays(sender, 5, 1)),
		"another loan": proposeTo("france", loanTerm(other, 10, 10, 1, 1)),
	} {
		if got := send(t, m, 1, command); got != kernel.NotAble {
			t.Errorf("%s: %v", name, got)
		}
	}
	// A standing order cannot either, and says why.
	put := &pb.Command{Intention: &pb.Command_PutRule{PutRule: &pb.PutRule{On: true, Kind: &pb.PutRule_Buy{
		Buy: &pb.TradeRule{Good: "tea", Quantity: 1000, Price: 1_000, Stock: 1_000_000},
	}}}}
	if got := send(t, m, 1, put); got != kernel.Accepted {
		t.Fatalf("a rule to buy: %v", got)
	}
	steps(t, m, m.Tick()+kernel.Tick(kernel.Economy))
	view, _ := m.View(1)
	if rules := view.GetStandingOrders().GetRules(); len(rules) != 1 || rules[0].GetOutcome() != pb.RuleOutcome_RULE_OUTCOME_IN_DEBT {
		t.Errorf("the rule: %v", rules)
	}
}

// Money from a payment or a loan takes a nation out of insolvency, and it goes on as before. Its lender is told
// of the insolvency, and nothing else of its treasury.
func TestBailout(t *testing.T) {
	t.Parallel()
	const minute = kernel.Tick(kernel.Economy)
	for name, c := range map[string]struct {
		rescue *pb.TreatyTerm
		loan   bool
	}{
		"a payment": {pays(sender, 20_000_000, 0), false},
		"a loan":    {loanTerm(sender, 20_000_000, 20_000_000, 100, 1), true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := duel(t)
			england, france := nationAt(t, m, 1), nationAt(t, m, 2)
			finances := func() economy.Finances { return m.State().Economy.Finances(m.State().Ledger, england) }
			// England lent France something before, so that France is its debtor, and owes France a little, so that
			// France is told how England stands.
			for i, term := range []*pb.TreatyTerm{loanTerm(sender, 10, 10, 100, 1), loanTerm(other, 10, 10, 100, 1)} {
				sendAll(t, m, 1, proposeTo("france", term))
				if got := send(t, m, 2, acceptFrom("england", uint32(i+1))); got != kernel.Accepted {
					t.Fatal(got)
				}
			}
			give(t, m, france, economy.Money, 30_000_000)

			// An army that England cannot pay for one minute, and then does not have.
			overspend := func() {
				before := slices.Collect(m.State().World.Units())
				setMoney(t, m, england, 0)
				addUnits(t, m, england, "field_guns", townOf(t, m, england), 3400)
				for range 20 {
					if finances().Stage < economy.Insolvent {
						steps(t, m, (m.Tick()/minute+1)*minute)
					}
				}
				for u := range m.State().World.Units() {
					if u.Owner == england && !slices.ContainsFunc(before, func(x world.Unit) bool { return x.ID == u.ID }) {
						defer func() {
							if err := m.State().World.RemoveUnit(u.ID); err != nil {
								t.Fatal(err)
							}
						}()
					}
				}
			}
			overspend()
			if finances().Stage != economy.Insolvent {
				t.Fatalf("finances = %+v", finances())
			}
			first := finances().InsolventSince
			give(t, m, england, "lumber", 100_000)
			feed, _ := m.Feed(2)
			lender := &client{t: t, feed: feed}
			steps(t, m, m.Tick()+1)
			lender.read()
			told := func() bool {
				return slices.ContainsFunc(lender.contracts, func(x *pb.Contract) bool { return x.GetDebtorInsolvent() })
			}
			if len(lender.contracts) != 2 || !told() {
				t.Fatalf("the lender has %v", lender.contracts)
			}
			// The borrower is told the same facts of its own contracts, and nothing of its lender.
			view, _ := m.View(1)
			for _, x := range view.GetContracts() {
				if x.GetDebtorInsolvent() || x.GetNation() != "france" {
					t.Errorf("England has %v", x)
				}
			}

			// An insolvent nation can propose and accept.
			var got kernel.Result
			if c.loan {
				sendAll(t, m, 1, proposeTo("france", loanTerm(other, 20_000_000, 20_000_000, 100, 1)))
				got = send(t, m, 2, acceptFrom("england", 3))
			} else {
				sendAll(t, m, 2, proposeTo("england", c.rescue))
				got = send(t, m, 1, acceptFrom("france", 3))
			}
			if got != kernel.Accepted {
				t.Fatal(got)
			}
			income := finances().Income
			steps(t, m, (m.Tick()/minute+1)*minute)
			now := finances()
			if now.Stage != economy.Solvent || now.InsolventSince != 0 || now.Treasury <= 0 || now.Income != income {
				t.Errorf("finances = %+v", now)
			}
			lender.read()
			want := 2
			if c.loan {
				want = 3
			}
			if len(lender.contracts) != want || told() {
				t.Errorf("the lender has %v", lender.contracts)
			}
			// Work goes on.
			if got := send(t, m, 1, recruitCommand("york", "archers")); got != kernel.Accepted {
				t.Errorf("recruiting: %v", got)
			}
			// The time to bankruptcy starts anew.
			overspend()
			if again := finances(); again.Stage != economy.Insolvent || again.InsolventSince <= first {
				t.Errorf("finances = %+v, first at %d", again, first)
			}
		})
	}
}

// A state with subsidies and loans is restored as it was, and goes on the same.
func TestContractsInSnapshot(t *testing.T) {
	t.Parallel()
	m := duel(t)
	sendAll(t, m, 1, proposeTo("france", loanTerm(sender, 100, 200, 1, 2), subsidyTerm(&pb.TreatySubsidy{
		Payer: other, Asset: &pb.TreatySubsidy_Money{Money: 3}, EveryHours: 1, Times: 2,
	})))
	if got := send(t, m, 2, acceptFrom("england", 1)); got != kernel.Accepted {
		t.Fatal(got)
	}
	restored, err := Restore(snapshot(t, m), realContent())
	if err != nil {
		t.Fatal(err)
	}
	steps(t, m, kernel.Tick(kernel.Governance)*2+5)
	steps(t, restored, kernel.Tick(kernel.Governance)*2+5)
	if hash(t, m) != hash(t, restored) {
		t.Error("the restored match went differently")
	}
	a, _ := m.View(1)
	b, _ := restored.View(1)
	if len(a.GetContracts()) == 0 || !proto.Equal(&pb.ViewSnapshot{Contracts: a.GetContracts()}, &pb.ViewSnapshot{Contracts: b.GetContracts()}) {
		t.Errorf("views: %v and %v", a.GetContracts(), b.GetContracts())
	}
}
