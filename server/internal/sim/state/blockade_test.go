package state

import (
	"regexp"
	"slices"
	"testing"
	"testing/fstest"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// third is the seat of the nation that is at peace in a channel.
const third = kernel.Seat(3)

// channel is a match of England, France and Portugal, in which England is at war with France and has a fleet at the harbour
// of the French capital, where there is a port. France has bought grain from Portugal.
func channel(t *testing.T, edits ...func(fstest.MapFS)) (m *Match, port world.Province) {
	t.Helper()
	config := fullMatch()
	config.Content = eventContent(t, "war_declared", edits...)
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france", third: "portugal"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	s := m.State()
	declare(t, m, 1, 2)
	n, _ := s.World.Nation(nationAt(t, m, 2))
	for p := range s.World.Provinces() { // The nearest port, the capital first.
		if p.Owner == n.ID && s.Economy.HasPort(p.ID) && (port.ID == 0 || p.ID == n.Capital) {
			port = p
		}
	}
	at, ok := harbourAt(s.World, port.ID)
	if !ok || port.ID == 0 {
		t.Fatal("France has no port")
	}
	for range 4 {
		if _, err := s.Military.AddUnit(s.World, nationAt(t, m, 1), "galleons", at); err != nil {
			t.Fatal(err)
		}
	}
	reattach(t, m)
	return m, port
}

// slowLand keeps ships the faster way for cargo in a match of quickFleets.
func slowLand(files fstest.MapFS) {
	file := files["balance/economy.yaml"]
	file.Data = regexp.MustCompile(`(key: cargo_speed_land .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}25000"))
}

func blockadesOf(t *testing.T, m *Match, seat kernel.Seat) []*pb.Blockade {
	t.Helper()
	view, ok := m.View(seat)
	if !ok {
		t.Fatal("no view")
	}
	return view.GetBlockades().GetBlockades()
}

// A fleet closes a port after a minute, both sides are told and nobody else, a restored match carries on alike, and peace
// opens the port.
func TestBlockadeInAMatch(t *testing.T) {
	t.Parallel()
	m, port := channel(t)
	s := m.State()
	steps(t, m, 200)
	if len(blockadesOf(t, m, 1)) != 0 || s.Military.Blockaded(port.ID) {
		t.Error("blockaded before the time is up")
	}
	restored, err := restore(snapshot(t, m), s.World.Content(), decode)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []*Match{m, restored} {
		steps(t, m, 310)
		if got := blockadesOf(t, m, 2); len(got) != 1 || got[0].GetProvince() != port.Key || got[0].GetBlockader() != "england" {
			t.Fatalf("France is told %v", got)
		}
		// The harbour of another province is as near, but France knows that it has no port.
		if got := blockadesOf(t, m, 1); !slices.ContainsFunc(got, func(b *pb.Blockade) bool { return b.GetProvince() == port.Key }) || len(got) < 2 {
			t.Fatalf("England is told %v", got)
		}
		if got := blockadesOf(t, m, third); len(got) != 0 {
			t.Errorf("Portugal is told %v", got)
		}
	}
	if hash(t, m) != hash(t, restored) {
		t.Fatal("the restored match ran otherwise")
	}
	bases := func() (open bool) {
		return s.Economy.SupplyBases(s.World)[port.ID-1].Port
	}
	if bases() {
		t.Error("a blockaded port supplies")
	}
	about := vision.About{Kind: vision.PortBlockaded, Nation: "england", Province: port.Key}
	if e := wantEntry(t, m, 2, about); !e.Going {
		t.Error("the journal says that it is over")
	}
	if len(entriesOf(t, m, 1, vision.PortBlockaded)) != 0 {
		t.Error("the blockader reads that it is blockaded")
	}

	// They make peace.
	proposePeace(t, m, 1, 2)
	if got := send(t, m, 2, acceptFrom("england", 1)); got != kernel.Accepted {
		t.Fatalf("accept: %d", got)
	}
	if len(blockadesOf(t, m, 1))+len(blockadesOf(t, m, 2)) != 0 {
		t.Error("a blockade in peace")
	}
	if wantEntry(t, m, 2, about).Going {
		t.Error("the journal says that it goes on")
	}
	steps(t, m, m.Tick()+5)
	if !bases() {
		t.Error("the port stays closed")
	}
}

// Another owner of the province ends the blockade in the same tick, and it has to begin anew.
func TestCedeEndsBlockades(t *testing.T) {
	t.Parallel()
	m, port := channel(t)
	steps(t, m, 310)
	if err := m.State().Cede(port.ID, nationAt(t, m, third), m.Tick()); err != nil {
		t.Fatal(err)
	}
	if m.State().Military.Blockaded(port.ID) {
		t.Error("it goes on")
	}
	steps(t, m, m.Tick()+5)
	if !m.State().Economy.SupplyBases(m.State().World)[port.ID-1].Port || len(blockadesOf(t, m, third)) != 0 {
		t.Error("the port of the new owner, which is at peace, stays closed")
	}
}

// This is the check of task P5-09: captured goods move to the raider with nothing created or lost. Cargo that a neutral
// nation buys passes the same fleet.
func TestCaptureInAMatch(t *testing.T) {
	t.Parallel()
	m, _ := channel(t, quickFleets, slowLand)
	s := m.State()
	england, france, portugal := nationAt(t, m, 1), nationAt(t, m, 2), nationAt(t, m, third)
	give(t, m, france, economy.Money, 100_000_000)
	give(t, m, france, "coal", 1_000_000)
	give(t, m, portugal, economy.Money, 100_000_000)
	give(t, m, portugal, "timber", 1_000_000)
	total := func(good economy.Asset) (sum kernel.Quantity) {
		for _, a := range s.Ledger.Accounts() {
			sum += s.Ledger.Balance(a, good)
		}
		return sum
	}
	has := func(id world.NationID, good economy.Asset) kernel.Quantity {
		return s.Ledger.Balance(economy.NationAccount(id), good)
	}
	mustAccept(t, m, third, postCommand(pb.OfferSide_OFFER_SIDE_SELL, "timber", 7, 1000))
	mustAccept(t, m, 2, postCommand(pb.OfferSide_OFFER_SIDE_BUY, "timber", 7, 9000))
	mustAccept(t, m, 2, postCommand(pb.OfferSide_OFFER_SIDE_SELL, "coal", 5, 1000))
	mustAccept(t, m, third, postCommand(pb.OfferSide_OFFER_SIDE_BUY, "coal", 5, 9000))
	steps(t, m, 300)
	coal := has(portugal, "coal")
	arrivals := s.Market.Report(s.tradeMatch(), france).Arrivals
	if len(arrivals) != 1 || arrivals[0].Quantity != 7000 {
		t.Fatalf("France expects %+v", arrivals)
	}
	var before, all, paid kernel.Quantity // Just before the raid.
	for len(s.Market.Report(s.tradeMatch(), england).Raids) == 0 {
		if m.Tick() == arrivals[0].Due {
			t.Fatal("the cargo has arrived")
		}
		before, all, paid = has(england, "timber"), total("timber"), has(portugal, economy.Money)
		steps(t, m, m.Tick()+1)
	}
	if got := has(england, "timber"); got != before+7000 {
		t.Fatalf("England has %d, had %d", got, before)
	}
	if total("timber") != all || has(portugal, economy.Money) != paid {
		t.Error("the raid made or lost something, or the seller paid for it")
	}
	if err := s.Ledger.Check(); err != nil {
		t.Error(err)
	}
	// The fleet lies at a coast that France sees.
	lost := wantEntry(t, m, 2, vision.About{Kind: vision.CargoLost, Thing: "timber", Nation: "england"})
	took := wantEntry(t, m, 1, vision.About{Kind: vision.CargoCaptured, Thing: "timber"})
	if lost.Spans[0].Amount != 7000 || took.Spans[0].Amount != 7000 {
		t.Errorf("the journals say %+v and %+v", lost, took)
	}
	view, _ := m.View(2)
	if raids := view.GetMarket().GetRaids(); len(raids) != 1 || !raids[0].GetLost() || len(view.GetMarket().GetCargo()) != 0 {
		t.Errorf("France reads %v", view.GetMarket())
	}
	if view, _ := m.View(third); len(view.GetMarket().GetRaids()) != 0 {
		t.Error("the seller is told")
	}
	restored, err := restore(snapshot(t, m), s.World.Content(), decode)
	if err != nil {
		t.Fatal(err)
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the hash changed in the snapshot")
	}
	steps(t, m, 1800)
	if got := has(portugal, "coal"); got != coal+5000 {
		t.Errorf("the neutral nation got %d of its cargo", got-coal)
	}
}

// A match of version 15 had no blockades. Its fleets begin with them.
func TestReadsVersion15(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	steps(t, m, 300)
	data := encoded(t, m.State())
	old := append(append([]byte(nil), data[:len(data)-chanceSize-addedIn16(t, m.State())]...), data[len(data)-chanceSize:]...)
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(15, old, s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) {
		t.Error("the state differs")
	}
	if _, err := kernel.DecodeState(old, blank(playersOnly())); err == nil {
		t.Error("read as the newest version")
	}
}
