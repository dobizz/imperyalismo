package state

import (
	"errors"
	"slices"
	"strings"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const (
	sells = pb.OfferSide_OFFER_SIDE_SELL
	buys  = pb.OfferSide_OFFER_SIDE_BUY
)

// postCommand offers whole units.
func postCommand(side pb.OfferSide, good string, units, price int64, partners ...string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_PostOffer{PostOffer: &pb.PostOffer{
		Side: side, Good: good, Quantity: units * int64(kernel.One), Price: price, Partners: partners,
	}}}
}

func cancelOfferCommand(id uint64) *pb.Command {
	return &pb.Command{Intention: &pb.Command_CancelOffer{CancelOffer: &pb.CancelOffer{Offer: id}}}
}

func tariffCommand(nation string, percent uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_SetTariff{SetTariff: &pb.SetTariff{Nation: nation, Percent: &percent}}}
}

func embargoCommand(nation string, closed bool) *pb.Command {
	return &pb.Command{Intention: &pb.Command_SetEmbargo{SetEmbargo: &pb.SetEmbargo{Nation: nation, Closed: closed}}}
}

// marketOf returns the market as a seat sees it.
func marketOf(t *testing.T, m *Match, seat kernel.Seat) *pb.Market {
	t.Helper()
	view, ok := m.View(seat)
	if !ok || view.GetMarket() == nil {
		t.Fatalf("seat %d sees no market", seat)
	}
	return view.GetMarket()
}

func newDuel(t *testing.T) *Match {
	t.Helper()
	config := fullMatch()
	config.Content = playersOnly()
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france", 3: "venice"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	for seat := range kernel.Seat(3) {
		nation, _ := m.State().Nation(seat + 1)
		give(t, m, nation, economy.Money, 1_000_000)
		give(t, m, nation, "wool", 100_000)
	}
	return m
}

func TestMarketCommands(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	expect := func(seat kernel.Seat, commands []*pb.Command, want ...kernel.Result) {
		t.Helper()
		if got := sendAll(t, m, seat, commands...); !slices.Equal(got, want) {
			t.Fatalf("results = %v, want %v", got, want)
		}
	}
	const refused, malformed = kernel.InvalidTarget, kernel.Malformed
	expect(1, []*pb.Command{
		postCommand(sells, "wool", 10, 500, "france"), postCommand(sells, "wool", 5, 500),
		postCommand(sells, "wool", 1, 500, "atlantis"), postCommand(sells, "wool", 1, 500, "england"),
		postCommand(sells, "wool", 1, 500, "france", "japan"), // Not in this match.
		postCommand(sells, "wool", 90, 500), postCommand(sells, "sand", 1, 500),
		tariffCommand("france", 0), tariffCommand("france", 51), tariffCommand("england", 1), tariffCommand("atlantis", 1),
		embargoCommand("england", true), embargoCommand("atlantis", true), embargoCommand("venice", true),
		embargoCommand("venice", false),
	}, kernel.Accepted, kernel.Accepted, refused, refused, refused, kernel.NotAble, malformed,
		kernel.Accepted, malformed, refused, refused, refused, refused, kernel.Accepted, kernel.NotAble)

	england, france, venice := marketOf(t, m, 1), marketOf(t, m, 2), marketOf(t, m, 3)
	if len(england.GetOwnOffers()) != 2 || len(france.GetOffers()) != 2 || len(venice.GetOffers()) != 0 {
		t.Fatalf("England sees %v, France %v, Venice %v", england, france, venice)
	}
	if !venice.GetPartners()[0].GetEmbargoAbroad() || france.GetPartners()[0].GetTariffAbroad() != 0 {
		t.Errorf("partners of Venice %v and of France %v", venice.GetPartners(), france.GetPartners())
	}
	// An offer of another nation, as either knows it, an offer that never was and a unit look the same.
	own := england.GetOwnOffers()[0].GetId()
	expect(2, []*pb.Command{
		cancelOfferCommand(own), cancelOfferCommand(france.GetOffers()[0].GetId()), cancelOfferCommand(12345), cancelOfferCommand(0),
	}, refused, refused, refused, malformed)
	expect(1, []*pb.Command{cancelOfferCommand(own), cancelOfferCommand(own)}, kernel.Accepted, refused)
	expect(1, []*pb.Command{
		postCommand(0, "wool", 1, 1), postCommand(sells, "", 1, 1), postCommand(sells, "wool", 0, 1), postCommand(buys, "wool", 1, 0),
		postCommand(sells, "wool", 1, 1, ""), postCommand(sells, "wool", 1, 1, strings.Split(strings.Repeat("france ", 17), " ")[:17]...),
		tariffCommand("", 1), embargoCommand("", true),
		{Intention: &pb.Command_PostOffer{}},
		{Intention: &pb.Command_CancelOffer{}},
		{Intention: &pb.Command_SetTariff{}},
		{Intention: &pb.Command_SetEmbargo{}},
		{Intention: &pb.Command_SetTariff{SetTariff: &pb.SetTariff{Nation: "france"}}}, // Back to the usual tariff.
	}, append(slices.Repeat([]kernel.Result{malformed}, 12), kernel.Accepted)...)
}

// The seller pays a tariff of 10%, and a technology of the buyer adds new money to that.
func TestTechnologyAddsToTariffs(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	venice, _ := m.State().Nation(3)
	if got := m.State().Economy.TariffIncomePercent(venice); got != 105 { // Double-entry banking.
		t.Fatalf("Venice gets %d%% of its tariffs", got)
	}
	if got := sendAll(t, m, 1, postCommand(sells, "wool", 10, 900)); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	if got := sendAll(t, m, 3, postCommand(buys, "wool", 10, 1000)); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	s := m.State()
	before := s.Ledger.Flow(economy.Taxation, economy.Money)
	if err := s.Market.Run(s.tradeMatch(), 300); err != nil {
		t.Fatal(err)
	}
	if extra := s.Ledger.Flow(economy.Taxation, economy.Money) - before; extra != 50 { // 5% of 10% of 10 ducats.
		t.Errorf("the technology made %d, want 50", extra)
	}
}

func TestTradeOutlivesARestart(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	if got := sendAll(t, m, 1, postCommand(sells, "wool", 6, 500)); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	if got := sendAll(t, m, 2, postCommand(buys, "wool", 4, 1000)); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	steps(t, m, 300)
	france := marketOf(t, m, 2)
	if len(france.GetCargo()) != 1 || len(france.GetPrices()) != 1 || len(marketOf(t, m, 1).GetCargo()) != 0 {
		t.Fatalf("France sees %v", france)
	}
	restored, err := Restore(snapshot(t, m), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	nation, _ := m.State().Nation(2)
	wool := func(m *Match) kernel.Quantity { return m.State().Ledger.Balance(economy.NationAccount(nation), "wool") }
	before, due := wool(m), kernel.Tick(france.GetCargo()[0].GetArrivalTick())
	for _, m := range []*Match{m, restored} {
		steps(t, m, due-1)
		early := wool(m)
		steps(t, m, due)
		if wool(m)-early < 4000 || early >= before+4000 {
			t.Errorf("wool %d, then %d and %d", before, early, wool(m))
		}
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the matches differ")
	}
}

// chanceSize is the size of the secret of combat, which is at the end of the state since version 5.
const chanceSize = 32

func chanceOf(t *testing.T, state []byte) (chance kernel.Hash) {
	t.Helper()
	copy(chance[:], state[len(state)-chanceSize:])
	return chance
}

type nothing struct{}

func (nothing) State(*kernel.Coder) {}

func encoded[W kernel.Stateful](t *testing.T, w W) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), w)
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// sabotage codes the part of the economy that version 5 added.
type sabotage struct{ e *economy.Economy }

func (s sabotage) State(c *kernel.Coder) { s.e.StateSabotage(c) }

// governance codes what version 6 added.
type governance struct{ e *economy.Economy }

func (g governance) State(c *kernel.Coder) { g.e.StateGovernance(c) }

// embassies codes the part of the treaties that version 7 added.
type embassies struct{ t *diplomacy.Treaties }

func (e embassies) State(c *kernel.Coder) { e.t.StateEmbassies(c) }

// shortages codes the supply of units, which version 7 added too.
type shortages struct{ m *military.Military }

func (s shortages) State(c *kernel.Coder) { s.m.StateSupply(c) }

// contracts codes how far subsidies and loans are, which version 8 added.
type contracts struct{ t *diplomacy.Treaties }

func (x contracts) State(c *kernel.Coder) { x.t.StateContracts(c) }

// aboard codes who is aboard which ship, which version 8 added.
type aboard struct{ w *world.World }

func (a aboard) State(c *kernel.Coder) { a.w.StateAboard(c) }

// ruledWork codes the offers of rules and which buildings they asked for, which version 10 added.
type ruledWork struct{ s *State }

func (x ruledWork) State(c *kernel.Coder) {
	x.s.Standing.StateOffers(c)
	x.s.Economy.StateRuledWork(c)
}

// bonds codes who broke a pact, the notices and calls, and which recruits rules asked for, which version 11 added.
type bonds struct{ s *State }

func (x bonds) State(c *kernel.Coder) {
	x.s.Treaties.StatePacts(c)
	x.s.Duties.State(c)
	x.s.Military.StateRuled(c)
}

// addedIn11 returns how many bytes of the state came with version 11 and after it.
func addedIn11(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, bonds{s})) - len(encoded(t, nothing{})) + addedIn12(t, s)
}

// peaces codes the points of wars, the conferences and the minor nations, which version 12 added.
type peaces struct{ s *State }

func (x peaces) State(c *kernel.Coder) {
	x.s.Wars.StatePoints(c)
	x.s.Conferences.State(c)
	x.s.Courts.State(c)
}

// addedIn12 returns how many bytes of the state came with version 12 and after it.
func addedIn12(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, peaces{s})) - len(encoded(t, nothing{})) + addedIn13(t, s)
}

// vassals codes the taxes of the hour and the annexed nations, which version 13 added.
type vassals struct{ s *State }

func (x vassals) State(c *kernel.Coder) {
	x.s.Economy.StateTaxed(c)
	x.s.Annals.State(c)
}

// forgetTaxes makes a match know as little of the taxes of the hour as one that was saved before version 13.
func forgetTaxes(t *testing.T, m *Match) {
	t.Helper()
	if _, err := kernel.DecodeState(encoded(t, vassals{newDuel(t).State()}), vassals{m.State()}); err != nil {
		t.Fatal(err)
	}
}

// addedIn13 returns how many bytes of the state came with version 13.
func addedIn13(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, vassals{s})) - len(encoded(t, nothing{})) + addedIn14(t, s)
}

// losses codes who has lost, the closed economies and the land that nations had when they fell, which version 14 added.
type losses struct{ s *State }

func (x losses) State(c *kernel.Coder) {
	x.s.Roll.State(c)
	x.s.Economy.StateClosed(c)
	x.s.Courts.StateLands(c)
}

// addedIn14 returns how many bytes of the state came with version 14.
func addedIn14(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, losses{s})) - len(encoded(t, nothing{})) + addedIn15(t, s)
}

// addedIn15 returns how many bytes of the state came with version 15.
func addedIn15(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, s.Congress)) - len(encoded(t, nothing{})) + addedIn16(t, s)
}

// blockades codes what version 16 added.
type blockades struct{ s *State }

func (x blockades) State(c *kernel.Coder) {
	x.s.Military.StateBlockades(c)
	x.s.Market.StateRaids(c)
}

// addedIn16 returns how many bytes of the state came with version 16.
func addedIn16(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, blockades{s})) - len(encoded(t, nothing{})) + addedIn17(t, s)
}

// scoring codes what version 17 added.
type scoring struct{ s *State }

func (x scoring) State(c *kernel.Coder) {
	x.s.Wars.StateEarned(c)
	x.s.Board.State(c)
}

// addedIn17 returns how many bytes of the state came with version 17.
func addedIn17(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, scoring{s})) - len(encoded(t, nothing{})) + addedIn18(t, s)
}

// addedIn18 returns how many bytes of the state came with version 18.
func addedIn18(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, s.Archive)) - len(encoded(t, nothing{})) + addedIn19(t, s)
}

// seasons codes what version 19 added.
type seasons struct{ s *State }

func (x seasons) State(c *kernel.Coder) { x.s.Board.StateSeasons(c) }

// addedIn19 returns how many bytes of the state came with version 19.
func addedIn19(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, seasons{s})) - len(encoded(t, nothing{})) + addedIn20(t, s)
}

// capitalMoves codes what version 20 added.
type capitalMoves struct{ s *State }

func (x capitalMoves) State(c *kernel.Coder) { x.s.Economy.StateMoves(c) }

// addedIn20 returns how many bytes of the state came with version 20.
func addedIn20(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, capitalMoves{s})) - len(encoded(t, nothing{}))
}

// addedIn10 returns how many bytes of the state came with version 10.
func addedIn10(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, ruledWork{s})) - len(encoded(t, nothing{})) + addedIn11(t, s)
}

// addedIn9 returns how many bytes of the state came with version 9 and after it.
func addedIn9(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, s.Wars)) + len(encoded(t, standing{s})) - 2*len(encoded(t, nothing{})) + addedIn10(t, s)
}

// addedIn8 returns how many bytes of the state came with version 8 and after it.
func addedIn8(t *testing.T, s *State) int {
	t.Helper()
	n := addedIn9(t, s) // It comes after what version 8 added, and every older version lacks it too.
	for _, part := range []interface{ State(c *kernel.Coder) }{contracts{s.Treaties}, aboard{s.World}, sieges{s}} {
		n += len(encoded(t, part)) - len(encoded(t, nothing{}))
	}
	return n
}

// sieges codes the occupations and sieges, which version 8 added.
type sieges struct{ s *State }

func (x sieges) State(c *kernel.Coder) {
	x.s.World.StateOccupation(c)
	x.s.Military.StateSieges(c)
}

// addedSince returns how many bytes at the end of the state came after version 3 or 4.
func addedSince(t *testing.T, m *Match, version byte) int {
	t.Helper()
	s, rest := m.State(), len(encoded(t, nothing{}))
	added := len(encoded(t, sabotage{s.Economy})) + len(encoded(t, s.Espionage)) +
		len(encoded(t, governance{s.Economy})) + len(encoded(t, embassies{s.Treaties})) +
		len(encoded(t, shortages{s.Military})) + addedIn8(t, s) - 5*rest + chanceSize
	if version == 3 {
		added += len(encoded(t, s.Market)) + len(encoded(t, s.Tech)) - 2*rest
	}
	return added
}

// Version 3 ended before the market and technology. A match from then gets an empty market, and the technologies
// of the start.
func TestReadsVersion3(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	data := encoded(t, m.State())
	old := data[:len(data)-addedSince(t, m, 3)]
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(3, beforeMinors(m.State(), old), s); err != nil {
		t.Fatal(err)
	}
	s.Military.SetChanceFrom(chanceOf(t, data))
	if string(encoded(t, s)) != string(data) {
		t.Error("the state differs")
	}
	if _, err := kernel.DecodeState(old, blank(playersOnly())); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("read as the newest version: %v", err)
	}
}

// What the market owes and does not have must stop the match.
func TestBrokenMarketStopsTheMatch(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	if got := sendAll(t, m, 1, postCommand(sells, "wool", 6, 500)); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	if err := m.State().Ledger.Move(economy.Transfer{
		From: economy.EscrowAccount(1), To: economy.NationAccount(1), Asset: "wool", Amount: 1000, Reason: economy.Release,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(snapshot(t, m), playersOnly()); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("Restore() = %v, want ErrEncoding", err)
	}
	if err := runEconomy(m.State(), 300, nil); err == nil || !strings.Contains(err.Error(), "market") {
		t.Errorf("runEconomy() = %v", err)
	}
}

// Sales tells of trades between seats, and not of those with a minor nation.
func TestSalesBetweenSeats(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	if got := sendAll(t, m, 1, postCommand(sells, "wool", 10, 1000)); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	if got := sendAll(t, m, 3, postCommand(buys, "wool", 10, 2000)); got[0] != kernel.Accepted {
		t.Fatal(got)
	}
	for m.Tick() < kernel.Tick(kernel.Economy) {
		if len(m.Sales()) != 0 {
			t.Fatal("a sale before the market has opened")
		}
		if err := m.Step(); err != nil {
			t.Fatal(err)
		}
	}
	got := m.Sales()
	if len(got) != 1 || got[0].Buyer != 3 || got[0].Seller != 1 || got[0].Paid < 10_000 || got[0].Worth != 2500 {
		t.Errorf("sales = %+v", got)
	}
	m.State().seats[0] = 0 // As if nobody had that nation.
	if got := m.Sales(); len(got) != 0 {
		t.Errorf("sales without a seat = %+v", got)
	}
}
