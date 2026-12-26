package vision

import (
	"cmp"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Market says what each nation may know of the world market.
type Market interface {
	Report(nation world.NationID) trade.Report
	// Revision changes whenever a report does.
	Revision() uint64
}

// offerBit is set in the serial number behind the ID of an offer, so that no offer has the ID of a unit.
const offerBit = maxSerial

// Offer returns the number that the market knows an offer by, for an ID from the view of a nation, and whether
// the ID can be one of an offer. Whether there is such an offer is for the market to say. Take the nation from
// the session.
func (v *Vision) Offer(nation world.NationID, id uint64) (uint64, bool) {
	viewer, serial := v.issuer.serial(id)
	if viewer != nation || serial&offerBit == 0 {
		return 0, false
	}
	return serial &^ offerBit, true
}

// updateMarket looks at the market again if anything in it has changed.
func (v *Vision) updateMarket() {
	if v.books.Market != nil && v.books.Market.Revision() != v.marketRevision {
		v.readMarket()
	}
}

// readMarket makes the market part of every view, once for all connections of a nation. What did not change
// stays the same object.
func (v *Vision) readMarket() {
	if v.books.Market == nil {
		return
	}
	v.marketRevision = v.books.Market.Revision()
	for id, s := range v.nations {
		if s != nil && !s.minor {
			nation := world.NationID(id) //nolint:gosec // An index.
			now := v.viewMarket(nation, v.books.Market.Report(nation))
			if s.market == nil || marketDelta(s.market, now) != nil {
				s.market = now
			}
		}
	}
}

// The numbers of the sides in package trade are its own business.
var viewSides = [...]pb.OfferSide{
	trade.Sell: pb.OfferSide_OFFER_SIDE_SELL,
	trade.Buy:  pb.OfferSide_OFFER_SIDE_BUY,
}

// viewMarket turns the report about the market into what a nation sees. Like the rest of the view it is an
// allow-list. Every list is in the order that marketDelta needs, which for offers is that of their random IDs.
//
//nolint:gosec // Ticks have 32 bits for 27 years, and percentages are small.
func (v *Vision) viewMarket(nation world.NationID, r trade.Report) *pb.Market {
	m := &pb.Market{}
	for _, o := range r.Offers {
		id := v.issuer.id(nation, o.Serial|offerBit)
		if o.Nation != nation {
			m.Offers = append(m.Offers, &pb.Offer{
				Id: id, Nation: v.nationKey(o.Nation), Side: viewSides[o.Side], Good: string(o.Good), Quantity: int64(o.Quantity), Price: o.Price,
			})
			continue
		}
		own := &pb.OwnOffer{Id: id, Side: viewSides[o.Side], Good: string(o.Good), Quantity: int64(o.Quantity), Price: o.Price}
		for _, partner := range o.Partners {
			own.Partners = append(own.Partners, v.nationKey(partner))
		}
		m.OwnOffers = append(m.OwnOffers, own)
	}
	for _, a := range r.Arrivals {
		m.Cargo = append(m.Cargo, &pb.Cargo{
			Good: string(a.Good), Amount: int64(a.Quantity), Partner: v.nationKey(a.Seller), ArrivalTick: uint32(a.Due),
		})
	}
	for _, p := range r.Partners {
		m.Partners = append(m.Partners, &pb.TradePartner{
			Nation: v.nationKey(p.Nation), Tariff: uint32(p.Tariff), TariffAbroad: uint32(p.TariffAbroad),
			Embargo: p.Embargo, EmbargoAbroad: p.EmbargoAbroad, EmbargoChangeTick: uint32(p.Free),
		})
	}
	for _, p := range r.Prices {
		m.Prices = append(m.Prices, &pb.MarketPrice{
			Good: string(p.Good), HourTick: uint32(p.Start), Price: p.Average, Quantity: int64(p.Quantity),
		})
	}
	for _, r := range r.Raids {
		raid := &pb.Raid{Number: r.Number, Tick: uint32(r.Tick), Good: string(r.Good), Amount: int64(r.Quantity), Lost: r.Lost}
		if r.Raider != 0 {
			raid.Raider = v.nationKey(r.Raider)
		}
		m.Raids = append(m.Raids, raid)
	}
	slices.SortFunc(m.Offers, compareOffers)
	slices.SortFunc(m.OwnOffers, compareOwnOffers)
	slices.SortFunc(m.Cargo, compareCargo)
	slices.SortFunc(m.Partners, comparePartners)
	slices.SortFunc(m.Prices, comparePrices)
	return m
}

func compareOffers(a, b *pb.Offer) int          { return cmp.Compare(a.GetId(), b.GetId()) }
func compareOwnOffers(a, b *pb.OwnOffer) int    { return cmp.Compare(a.GetId(), b.GetId()) }
func comparePartners(a, b *pb.TradePartner) int { return cmp.Compare(a.GetNation(), b.GetNation()) }

func compareRaids(a, b *pb.Raid) int { return cmp.Compare(a.GetNumber(), b.GetNumber()) }

func compareCargo(a, b *pb.Cargo) int {
	return cmp.Or(
		cmp.Compare(a.GetArrivalTick(), b.GetArrivalTick()), cmp.Compare(a.GetGood(), b.GetGood()),
		cmp.Compare(a.GetPartner(), b.GetPartner()),
	)
}

func comparePrices(a, b *pb.MarketPrice) int {
	return cmp.Or(cmp.Compare(a.GetGood(), b.GetGood()), cmp.Compare(a.GetHourTick(), b.GetHourTick()))
}

// TestEqualLooksAtEveryField finds a field that is missing in these.

func equalOffers(a, b *pb.Offer) bool {
	return compareOffers(a, b) == 0 && a.GetNation() == b.GetNation() && a.GetSide() == b.GetSide() &&
		a.GetGood() == b.GetGood() && a.GetQuantity() == b.GetQuantity() && a.GetPrice() == b.GetPrice()
}

func equalOwnOffers(a, b *pb.OwnOffer) bool {
	return compareOwnOffers(a, b) == 0 && a.GetSide() == b.GetSide() && a.GetGood() == b.GetGood() &&
		a.GetQuantity() == b.GetQuantity() && a.GetPrice() == b.GetPrice() && slices.Equal(a.GetPartners(), b.GetPartners())
}

func equalCargo(a, b *pb.Cargo) bool {
	return compareCargo(a, b) == 0 && a.GetAmount() == b.GetAmount()
}

func equalPartners(a, b *pb.TradePartner) bool {
	return comparePartners(a, b) == 0 && a.GetTariff() == b.GetTariff() && a.GetTariffAbroad() == b.GetTariffAbroad() &&
		a.GetEmbargo() == b.GetEmbargo() && a.GetEmbargoAbroad() == b.GetEmbargoAbroad() &&
		a.GetEmbargoChangeTick() == b.GetEmbargoChangeTick()
}

func equalPrices(a, b *pb.MarketPrice) bool {
	return comparePrices(a, b) == 0 && a.GetPrice() == b.GetPrice() && a.GetQuantity() == b.GetQuantity()
}

func equalRaids(a, b *pb.Raid) bool {
	return compareRaids(a, b) == 0 && a.GetTick() == b.GetTick() && a.GetGood() == b.GetGood() && a.GetAmount() == b.GetAmount() &&
		a.GetLost() == b.GetLost() && a.GetRaider() == b.GetRaider()
}

// marketDelta returns what turns one market into another, or nil if they are the same.
func marketDelta(before, now *pb.Market) *pb.MarketDelta {
	if before == now {
		return nil
	}
	d := &pb.MarketDelta{}
	var offers []*pb.Offer
	d.Offers, offers = changes(before.GetOffers(), now.GetOffers(), compareOffers, equalOffers)
	for _, o := range offers {
		d.RemovedOffers = append(d.RemovedOffers, o.GetId())
	}
	var own []*pb.OwnOffer
	d.OwnOffers, own = changes(before.GetOwnOffers(), now.GetOwnOffers(), compareOwnOffers, equalOwnOffers)
	for _, o := range own {
		d.RemovedOffers = append(d.RemovedOffers, o.GetId())
	}
	var arrived []*pb.Cargo
	d.Cargo, arrived = changes(before.GetCargo(), now.GetCargo(), compareCargo, equalCargo)
	for _, c := range arrived {
		d.Cargo = append(d.Cargo, &pb.Cargo{Good: c.GetGood(), Partner: c.GetPartner(), ArrivalTick: c.GetArrivalTick()})
	}
	d.Partners, _ = changes(before.GetPartners(), now.GetPartners(), comparePartners, equalPartners) // None ever goes.
	var old []*pb.MarketPrice
	d.Prices, old = changes(before.GetPrices(), now.GetPrices(), comparePrices, equalPrices)
	for _, p := range old {
		d.Prices = append(d.Prices, &pb.MarketPrice{Good: p.GetGood(), HourTick: p.GetHourTick()})
	}
	var dropped []*pb.Raid
	d.Raids, dropped = changes(before.GetRaids(), now.GetRaids(), compareRaids, equalRaids)
	for _, r := range dropped {
		d.RemovedRaids = append(d.RemovedRaids, r.GetNumber())
	}
	if proto.Size(d) == 0 {
		return nil
	}
	return d
}

// onlyGoneMarket is onlyGone for the market.
func onlyGoneMarket(d *pb.MarketDelta) *pb.MarketDelta {
	if d == nil {
		return nil
	}
	return &pb.MarketDelta{
		RemovedOffers: d.GetRemovedOffers(), RemovedRaids: d.GetRemovedRaids(),
		Cargo:  slices.DeleteFunc(slices.Clone(d.GetCargo()), func(c *pb.Cargo) bool { return c.GetAmount() != 0 }),
		Prices: slices.DeleteFunc(slices.Clone(d.GetPrices()), func(p *pb.MarketPrice) bool { return p.GetQuantity() != 0 }),
	}
}
