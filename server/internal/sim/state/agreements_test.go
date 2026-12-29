package state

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

func embassyTerm(hours uint32) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Embassy{Embassy: &pb.TreatyEmbassy{Hours: hours}}}
}

func tradeTerm(hours uint32) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_TradeAgreement{TradeAgreement: &pb.TreatyTradeAgreement{Hours: hours}}}
}

func embargoTerm(bySender, byOther bool, nation string, hours uint32) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Embargo{Embargo: &pb.TreatyEmbargo{
		Sender: bySender, Other: byOther, Nation: nation, Hours: hours,
	}}}
}

// signDuel makes England and France of a duel sign terms that England proposes.
func signDuel(t *testing.T, m *Match, terms ...*pb.TreatyTerm) {
	t.Helper()
	if got := send(t, m, 1, proposeTo("france", terms...)); got != kernel.Accepted {
		t.Fatalf("proposal: %d", got)
	}
	england, _ := m.State().Nation(1)
	france, _ := m.State().Nation(2)
	list := m.State().Treaties.Of(england)
	number := list[len(list)-1].Number
	if _, ok := m.State().Treaties.Get(england, france, number); !ok {
		t.Fatal("no proposal")
	}
	if got := send(t, m, 2, acceptFrom("england", number)); got != kernel.Accepted {
		t.Fatalf("acceptance: %d", got)
	}
}

// endTreaties runs the treaties as at a tick that is a number of hours after now.
func endTreaties(t *testing.T, m *Match, hours int) {
	t.Helper()
	s := m.State()
	tick := m.Tick() + kernel.Tick(hours)*kernel.Tick(kernel.Governance)
	if err := s.Treaties.Run(tick, s.Ledger, s.Relations); err != nil {
		t.Fatal(err)
	}
}

func partnerOf(t *testing.T, m *Match, seat kernel.Seat, nation string) *pb.TradePartner {
	t.Helper()
	if err := m.Step(); err != nil { // The view follows at the end of a tick.
		t.Fatal(err)
	}
	for _, p := range marketOf(t, m, seat).GetPartners() {
		if p.GetNation() == nation {
			return p
		}
	}
	t.Fatalf("seat %d has no partner %s", seat, nation)
	return nil
}

func runMarket(t *testing.T, m *Match) {
	t.Helper()
	s := m.State()
	tick := (m.Tick()/kernel.Tick(kernel.Economy) + 1) * kernel.Tick(kernel.Economy)
	if err := s.Market.Run(s.tradeMatch(), tick); err != nil {
		t.Fatal(err)
	}
}

// A trade agreement limits the tariff, which changes the price and what each gets, and the tariff that was set
// counts again when the agreement ends.
func TestTradeAgreementChangesTariffPriceAndMoney(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	s := m.State()
	england, _ := s.Nation(1)
	france, _ := s.Nation(2)
	if got := s.Economy.TariffIncomePercent(france); got != 100 {
		t.Fatalf("France gets %d%% of its tariffs, so the sums below are wrong", got)
	}
	money := func(n world.NationID) kernel.Quantity {
		return s.Ledger.Balance(economy.NationAccount(n), economy.Money)
	}
	// England sells 10 units of wool for at least 760 each, and France bids 1500.
	sale := func(tariff uint32, seller, buyer kernel.Quantity) {
		t.Helper()
		if got := partnerOf(t, m, 2, "england").GetTariff(); got != tariff {
			t.Errorf("France sees a tariff of %d, want %d", got, tariff)
		}
		if got := partnerOf(t, m, 1, "france").GetTariffAbroad(); got != tariff {
			t.Errorf("England sees a tariff of %d, want %d", got, tariff)
		}
		if got := sendAll(t, m, 1, postCommand(sells, "wool", 10, 760, "france")); got[0] != kernel.Accepted {
			t.Fatal(got)
		}
		if got := sendAll(t, m, 2, postCommand(buys, "wool", 10, 1500, "england")); got[0] != kernel.Accepted {
			t.Fatal(got)
		}
		// The money of the offer is set aside already, so the buyer gets back what it did not need.
		before, paid := money(england), money(france)+15_000
		runMarket(t, m)
		if got := money(england) - before; got != seller {
			t.Errorf("tariff %d: the seller gets %d, want %d", tariff, got, seller)
		}
		if got := paid - money(france); got != buyer {
			t.Errorf("tariff %d: the buyer pays %d, want %d", tariff, got, buyer)
		}
	}
	if got := sendAll(t, m, 2, tariffCommand("england", 20)); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	// With 20% the seller needs 950, and halfway to 1500 is 1225. The buyer keeps the tariff of 2450.
	sale(20, 9800, 9800)
	signDuel(t, m, embassyTerm(48), tradeTerm(24))
	// With 5% the seller needs 800, and the price is 1150. The tariff is 575.
	sale(5, 10_925, 10_925)
	endTreaties(t, m, 24)
	sale(20, 9800, 9800)
}

// An embargo term stops matching with the third nation for as long as it lasts, and leaves the own setting.
func TestEmbargoTermStopsMatching(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	s := m.State()
	france, _ := s.Nation(2)
	venice, _ := s.Nation(3)
	wool := func() kernel.Quantity { return s.Ledger.Balance(economy.NationAccount(venice), economy.Money) }
	signDuel(t, m, embassyTerm(24), embargoTerm(false, true, "venice", 48))
	if points, _ := s.Relations.Relation(france, venice); points != -25 {
		t.Errorf("relation %d, want -25", points)
	}
	if p := partnerOf(t, m, 2, "venice"); !p.GetEmbargo() || p.GetEmbargoAbroad() || p.GetEmbargoChangeTick() != 0 {
		t.Errorf("France sees %v", p)
	}
	if p := partnerOf(t, m, 3, "france"); p.GetEmbargo() || !p.GetEmbargoAbroad() {
		t.Errorf("Venice sees %v", p)
	}
	if p := partnerOf(t, m, 1, "venice"); p.GetEmbargo() {
		t.Errorf("England, which promised nothing, sees %v", p)
	}
	// Opening trade changes nothing, as the own setting is open already.
	if got := sendAll(t, m, 2, embargoCommand("venice", false)); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	if got := sendAll(t, m, 3, postCommand(sells, "wool", 10, 900, "france")); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	if got := sendAll(t, m, 2, postCommand(buys, "wool", 10, 1000, "venice")); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	before := wool()
	runMarket(t, m)
	if wool() != before {
		t.Error("trade in spite of the term")
	}
	endTreaties(t, m, 48)
	runMarket(t, m)
	if wool() == before {
		t.Error("no trade after the term")
	}
	if p := partnerOf(t, m, 2, "venice"); p.GetEmbargo() {
		t.Errorf("France sees %v", p)
	}
	// An embargo of its own outlasts a term.
	if got := sendAll(t, m, 2, embargoCommand("venice", true)); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	signDuel(t, m, embassyTerm(24), embargoTerm(false, true, "venice", 24))
	endTreaties(t, m, 24)
	if p := partnerOf(t, m, 2, "venice"); !p.GetEmbargo() {
		t.Errorf("the own embargo is gone: %v", p)
	}
}

func TestAgreementCommands(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	for name, c := range map[string]struct {
		term []*pb.TreatyTerm
		want kernel.Result
	}{
		"no embassy":            {[]*pb.TreatyTerm{tradeTerm(24)}, kernel.NotAble},
		"no hours":              {[]*pb.TreatyTerm{embassyTerm(0)}, kernel.Malformed},
		"too many hours":        {[]*pb.TreatyTerm{embassyTerm(721)}, kernel.Malformed},
		"nobody promises":       {[]*pb.TreatyTerm{embassyTerm(24), embargoTerm(false, false, "venice", 24)}, kernel.Malformed},
		"on no nation":          {[]*pb.TreatyTerm{embassyTerm(24), embargoTerm(true, false, "", 24)}, kernel.Malformed},
		"on a party":            {[]*pb.TreatyTerm{embassyTerm(24), embargoTerm(true, false, "france", 24)}, kernel.Malformed},
		"on the sender":         {[]*pb.TreatyTerm{embassyTerm(24), embargoTerm(true, false, "england", 24)}, kernel.Malformed},
		"on a nation elsewhere": {[]*pb.TreatyTerm{embassyTerm(24), embargoTerm(true, false, "japan", 24)}, kernel.InvalidTarget},
		"on no such nation":     {[]*pb.TreatyTerm{embassyTerm(24), embargoTerm(true, false, "atlantis", 24)}, kernel.InvalidTarget},
		"too many": {
			slices.Repeat([]*pb.TreatyTerm{embargoTerm(true, false, "venice", 24)}, kernel.MaxSeats+1), kernel.Malformed,
		},
	} {
		if got := send(t, m, 1, proposeTo("france", c.term...)); got != c.want {
			t.Errorf("%s: result %d, want %d", name, got, c.want)
		}
	}
	// A counter-offer names third nations too.
	if got := send(t, m, 2, proposeTo("england", embassyTerm(24))); got != kernel.Accepted {
		t.Fatal(got)
	}
	if got := send(t, m, 1, counterTo("france", 1, embassyTerm(24), embargoTerm(true, false, "japan", 24))); got != kernel.InvalidTarget {
		t.Errorf("counter: %d", got)
	}
	if got := send(t, m, 1, counterTo("france", 1, embassyTerm(24), embargoTerm(true, true, "venice", 24))); got != kernel.Accepted {
		t.Errorf("counter: %d", got)
	}
	if got := send(t, m, 2, acceptFrom("england", 2)); got != kernel.Accepted {
		t.Errorf("acceptance: %d", got)
	}
	if got := send(t, m, 1, proposeTo("france", embassyTerm(48))); got != kernel.NotAble {
		t.Errorf("a second embassy: %d", got)
	}
	england, _ := m.State().Nation(1)
	venice, _ := m.State().Nation(3)
	if !m.State().Treaties.Bound(england, venice) {
		t.Error("England is not bound")
	}
}

// Nothing of an order that waits changes when it is carried out, so that it gives the same again.
func TestSentTermsAreNotChanged(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	terms, err := decodeTerms([]*pb.TreatyTerm{embargoTerm(true, false, "venice", 24)})
	if err != nil {
		t.Fatal(err)
	}
	before := terms.list[0]
	if resolved := terms.in(m.State()); resolved[0] == before {
		t.Error("the same term")
	}
}

func embassiesOf(t *testing.T, m *Match, seat kernel.Seat) []*pb.Embassy {
	t.Helper()
	view, ok := m.View(seat)
	if !ok {
		t.Fatal("no view")
	}
	return view.GetEmbassies()
}

// govern takes the figures of the embassies, as at a governance tick, and lets the views follow.
func govern(t *testing.T, m *Match) {
	t.Helper()
	if err := runDiplomacy(m.State(), m.Tick()+kernel.Tick(kernel.Governance), nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Step(); err != nil {
		t.Fatal(err)
	}
}

func TestEmbassyShowsRoundedFigures(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	feed, _ := m.Feed(1)
	feed.Next()
	signDuel(t, m, embassyTerm(24))
	if got := embassiesOf(t, m, 1); len(got) != 0 {
		t.Errorf("figures before the hour: %v", got)
	}
	s := m.State()
	france, _ := s.Nation(2)
	for range 3 {
		u, _ := s.World.Nation(france)
		town, _ := s.World.Province(u.Capital)
		hex, _ := s.World.Town(town.Town)
		for _, kind := range []string{"pikemen", "carracks", "merchant_ships"} {
			if _, err := s.World.AddUnit(france, kind, hex.Hex); err != nil {
				t.Fatal(err)
			}
		}
	}
	setMoney(t, m, france, 1_234_567)
	govern(t, m)
	exact := s.figures(france)
	got := embassiesOf(t, m, 1)
	if len(got) != 1 || got[0].GetNation() != "france" || got[0].GetMoney() != 1_000_000 || got[0].GetTick() == 0 ||
		int64(got[0].GetSoldiers()) != diplomacy.Round(exact.Soldiers) || int64(got[0].GetWarships()) != diplomacy.Round(exact.Warships) ||
		got[0].GetPopulation() != diplomacy.Round(exact.Population) || got[0].GetProvinces() == 0 {
		t.Errorf("England sees %v of %+v", got, exact)
	}
	if exact.Warships < 3 || exact.Soldiers < 3 {
		t.Errorf("the figures %+v leave out the new units", exact)
	}
	if other := embassiesOf(t, m, 2); len(other) != 1 || other[0].GetNation() != "england" {
		t.Errorf("France sees %v", other)
	}
	if third := embassiesOf(t, m, 3); len(third) != 0 {
		t.Errorf("Venice sees %v", third)
	}
	delta := feed.Next().GetViewDelta()
	if added := delta.GetEmbassies().GetEmbassies(); len(added) != 1 || !proto.Equal(added[0], got[0]) {
		t.Errorf("delta %v", delta.GetEmbassies())
	}

	// Within an hour nothing changes, not even when the economy and the treaties have their turn, and after it only what
	// rounds to another number.
	seen := mustMarshal(t, got[0])
	setMoney(t, m, france, 9_999_999)
	steps(t, m, m.Tick()+kernel.Tick(kernel.Economy))
	if now := mustMarshal(t, embassiesOf(t, m, 1)[0]); !slices.Equal(seen, now) {
		t.Error("the figures changed before the hour was over")
	}
	if d := feed.Next().GetViewDelta(); d.GetEmbassies() != nil {
		t.Errorf("delta %v", d.GetEmbassies())
	}
	setMoney(t, m, france, 1_499_999) // Rounds to what it was.
	govern(t, m)
	same := embassiesOf(t, m, 1)[0]
	same.Tick = got[0].GetTick()
	if !proto.Equal(same, got[0]) {
		t.Errorf("figures that round alike show as %v, not %v", same, got[0])
	}
	setMoney(t, m, france, 1_500_000)
	govern(t, m)
	if now := embassiesOf(t, m, 1)[0]; now.GetMoney() != 2_000_000 {
		t.Errorf("money %d", now.GetMoney())
	}
	feed.Next()

	// A restart keeps them.
	restored := mustRestore(t, snapshot(t, m))
	if hash(t, restored) != hash(t, m) || !proto.Equal(embassiesOf(t, restored, 1)[0], embassiesOf(t, m, 1)[0]) {
		t.Error("the restored match differs")
	}

	// A debt shows as no money, and nothing says that it is one.
	setMoney(t, m, france, 0)
	if err := s.Ledger.Move(economy.Transfer{
		From: economy.Outside, To: economy.NationAccount(france), Asset: economy.Money, Amount: 1, Reason: economy.Endowment,
	}); err != nil {
		t.Fatal(err)
	}
	govern(t, m)

	endTreaties(t, m, 24)
	if err := m.Step(); err != nil {
		t.Fatal(err)
	}
	if got := embassiesOf(t, m, 1); len(got) != 0 {
		t.Errorf("after the end: %v", got)
	}
	gone := feed.Next().GetViewDelta().GetEmbassies()
	if !slices.Equal(gone.GetRemoved(), []string{"france"}) || len(gone.GetEmbassies()) != 0 {
		t.Errorf("delta %v", gone)
	}
}
