package vision

import (
	"math/rand/v2"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// fakeMarket holds made-up reports of three nations.
type fakeMarket struct {
	random   *rand.Rand
	reports  map[world.NationID]trade.Report
	revision uint64
	serial   uint64
}

func (f *fakeMarket) Report(nation world.NationID) trade.Report { return f.reports[nation] }
func (f *fakeMarket) Revision() uint64                          { return f.revision }

// change changes the report of one nation a bit.
func (f *fakeMarket) change() {
	f.revision++
	nation := 1 + world.NationID(f.random.Uint32N(3))
	other := nation%3 + 1
	r := f.reports[nation]
	drop := func() bool { return f.random.IntN(6) == 0 }
	r.Offers = slices.DeleteFunc(slices.Clone(r.Offers), func(trade.Offer) bool { return drop() })
	r.Arrivals = slices.DeleteFunc(slices.Clone(r.Arrivals), func(trade.Arrival) bool { return drop() })
	r.Prices = slices.DeleteFunc(slices.Clone(r.Prices), func(trade.Price) bool { return drop() })
	if len(r.Offers) > 0 {
		r.Offers[0].Quantity += kernel.One
	}
	f.serial++
	offer := trade.Offer{
		Serial: f.serial, Nation: other, Side: trade.Side(1 + f.random.IntN(2)), Good: "grain", Quantity: kernel.One, Price: 1 + f.random.Int64N(9), //nolint:gosec // 1 or 2.
	}
	if f.random.IntN(2) == 0 {
		offer.Nation, offer.Partners = nation, []world.NationID{other}
	}
	r.Offers = append(r.Offers, offer)
	tick := kernel.Tick(f.serial) //nolint:gosec // Small.
	r.Arrivals = append(r.Arrivals, trade.Arrival{Good: "wool", Quantity: kernel.One, Seller: other, Due: tick})
	r.Prices = append(r.Prices, trade.Price{Good: "wool", Start: tick, Average: 0, Quantity: kernel.One})
	r.Partners = []trade.Partner{
		{Nation: other, Tariff: f.random.Int64N(3), EmbargoAbroad: f.random.IntN(2) == 0},
		{Nation: other%3 + 1, TariffAbroad: f.random.Int64N(3), Embargo: true, Free: 7},
	}
	raid := trade.Raid{Number: uint32(f.serial), Tick: tick, Good: "wool", Quantity: kernel.One, Lost: f.random.IntN(2) == 0} //nolint:gosec // Small.
	if raid.Lost && f.random.IntN(2) == 0 {
		raid.Raider = other
	}
	if r.Raids = append(slices.Clone(r.Raids), raid); len(r.Raids) > 3 {
		r.Raids = r.Raids[1:]
	}
	f.reports[nation] = r
}

func TestMarketInTheView(t *testing.T) {
	fake := &fakeMarket{revision: 1, reports: map[world.NationID]trade.Report{1: {
		Offers: []trade.Offer{
			{Serial: 1, Nation: 2, Side: trade.Sell, Good: "grain", Quantity: 5000, Price: 700},
			{Serial: 2, Nation: 1, Side: trade.Buy, Good: "wool", Quantity: 3000, Price: 900, Partners: []world.NationID{2, 3}},
		},
		Arrivals: []trade.Arrival{{Good: "wool", Quantity: 2000, Seller: 3, Due: 600}, {Good: "coal", Quantity: 1000, Seller: 3, Due: 600}},
		Partners: []trade.Partner{{Nation: 3, Tariff: 10, TariffAbroad: 5, Embargo: true, Free: 99}, {Nation: 2, EmbargoAbroad: true}},
		Prices:   []trade.Price{{Good: "wool", Start: 18_000, Average: 800, Quantity: 4000}, {Good: "wool", Start: 0, Average: 750, Quantity: 1000}},
		Raids: []trade.Raid{
			{Number: 4, Tick: 50, Good: "wool", Quantity: 2000, Lost: true},
			{Number: 5, Tick: 55, Good: "wool", Quantity: 1000, Lost: true, Raider: 2},
			{Number: 6, Tick: 60, Good: "coal", Quantity: 3000},
		},
	}}}
	w := worldtest.New()
	v := start(w, ranges(2))
	if snapshot(t, v, 1).GetMarket() != nil {
		t.Error("a market without one to follow")
	}
	v.books.Market = fake
	v.Update(1)
	m := snapshot(t, v, 1).GetMarket()
	if len(m.GetOffers()) != 1 || len(m.GetOwnOffers()) != 1 {
		t.Fatalf("market %v", m)
	}
	theirs, own := m.GetOffers()[0].GetId(), m.GetOwnOffers()[0].GetId()
	key := func(id world.NationID) string { n, _ := w.Nation(id); return n.Key }
	want := &pb.Market{
		Offers: []*pb.Offer{{
			Id: theirs, Nation: key(2), Side: pb.OfferSide_OFFER_SIDE_SELL, Good: "grain", Quantity: 5000, Price: 700,
		}},
		OwnOffers: []*pb.OwnOffer{{
			Id: own, Side: pb.OfferSide_OFFER_SIDE_BUY, Good: "wool", Quantity: 3000, Price: 900, Partners: []string{key(2), key(3)},
		}},
		Cargo: []*pb.Cargo{
			{Good: "coal", Amount: 1000, Partner: key(3), ArrivalTick: 600}, {Good: "wool", Amount: 2000, Partner: key(3), ArrivalTick: 600},
		},
		Partners: []*pb.TradePartner{
			{Nation: key(2), EmbargoAbroad: true},
			{Nation: key(3), Tariff: 10, TariffAbroad: 5, Embargo: true, EmbargoChangeTick: 99},
		},
		Prices: []*pb.MarketPrice{{Good: "wool", Price: 750, Quantity: 1000}, {Good: "wool", HourTick: 18_000, Price: 800, Quantity: 4000}},
		Raids: []*pb.Raid{
			{Number: 4, Tick: 50, Good: "wool", Amount: 2000, Lost: true},
			{Number: 5, Tick: 55, Good: "wool", Amount: 1000, Lost: true, Raider: key(2)},
			{Number: 6, Tick: 60, Good: "coal", Amount: 3000},
		},
	}
	if !proto.Equal(m, want) {
		t.Errorf("market %v, want %v", m, want)
	}
	// The IDs are those of one nation, and nothing else has them.
	for id, serial := range map[uint64]uint64{theirs: 1, own: 2} {
		if got, ok := v.Offer(1, id); got != serial || !ok {
			t.Errorf("Offer(%x) = %d, %v, want %d", id, got, ok, serial)
		}
		if _, ok := v.Offer(2, id); ok {
			t.Error("the ID of another nation is that of an offer")
		}
		if _, ok := v.Unit(1, id); ok {
			t.Error("the ID of an offer is that of a unit")
		}
	}
	if _, ok := v.Offer(1, v.issuer.id(1, 1)); ok {
		t.Error("the ID of a unit is that of an offer")
	}

	// The same market again is the same object, and is not sent.
	c := connect(t, v, 1)
	c.receive(t)
	before := v.nations[1].market
	fake.revision++
	v.Update(2)
	if v.nations[1].market != before || c.receive(t).GetMarket() != nil {
		t.Error("a market that did not change is sent")
	}
	fake.reports[1] = trade.Report{Partners: fake.reports[1].Partners}
	v.Update(3) // The revision says that nothing changed.
	if v.nations[1].market != before {
		t.Error("vision asks for more than it needs")
	}
	fake.revision++
	v.Update(4)
	got := c.receive(t).GetMarket()
	gone := []uint64{theirs, own}
	if !slices.Equal(got.GetRemovedOffers(), gone) || len(got.GetCargo()) != 2 || len(got.GetPrices()) != 2 || !slices.Equal(got.GetRemovedRaids(), []uint32{4, 5, 6}) || got.GetPartners() != nil {
		t.Errorf("delta %v", got)
	}
	if !proto.Equal(onlyGoneMarket(got), got) || proto.Size(onlyGoneMarket(marketDelta(nil, want))) != 0 {
		t.Error("onlyGoneMarket does not keep just what is gone")
	}
}

func TestSidesMatch(t *testing.T) {
	if len(viewSides) != len(pb.OfferSide_name) || viewSides[0] != pb.OfferSide_OFFER_SIDE_UNSPECIFIED {
		t.Error("a side has no number in the protocol")
	}
}
