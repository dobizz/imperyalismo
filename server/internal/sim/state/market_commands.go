package state

import (
	"errors"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

var errOffer = errors.New("the offer makes no sense")

// tradeMatch is what the market needs of the match. No war has a say in trade yet.
func (s *State) tradeMatch() trade.Match {
	return trade.Match{
		World: s.World, Ledger: s.Ledger, Economy: s.Economy, Relations: s.Relations,
		TariffIncome: s.Economy.TariffIncomePercent,
		Agreement:    s.Treaties.TradeAgreed, Closed: s.tradeClosed, InDefault: s.Treaties.InDefault,
		Met: s.Courts.Met, Traded: s.Courts.Traded,
	}
}

// marketBook shows vision the market.
type marketBook struct{ state *State }

func (b marketBook) Report(nation world.NationID) trade.Report {
	return b.state.Market.Report(b.state.tradeMatch(), nation)
}

// Revision changes with the treaties too, because they have a say in trade. Both only ever go up.
func (b marketBook) Revision() uint64 { return b.state.Market.Revision() + b.state.Treaties.Revision() }

type postOffer struct {
	terms    trade.Terms
	partners []string
}

func decodePostOffer(m *pb.PostOffer) (order, error) {
	o := postOffer{
		trade.Terms{Good: economy.Asset(m.GetGood()), Quantity: kernel.Quantity(m.GetQuantity()), Price: m.GetPrice()}, m.GetPartners(),
	}
	switch m.GetSide() {
	case pb.OfferSide_OFFER_SIDE_SELL:
		o.terms.Side = trade.Sell
	case pb.OfferSide_OFFER_SIDE_BUY:
		o.terms.Side = trade.Buy
	default:
		return nil, errOffer
	}
	if o.terms.Good == "" || o.terms.Quantity <= 0 || o.terms.Price <= 0 || slices.Contains(o.partners, "") {
		return nil, errOffer
	}
	if len(o.partners) > kernel.MaxSeats {
		return nil, errTooMany
	}
	return o, nil
}

// owns gives the same answer for every partner that is not another nation of the match.
func (o postOffer) owns(s *State, nation world.NationID) bool {
	return !slices.ContainsFunc(o.partners, func(key string) bool { return !partnerOrder{key}.owns(s, nation) })
}

func (o postOffer) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	for _, key := range o.partners {
		id, _ := s.nationByKey(nation, key)
		o.terms.Partners = append(o.terms.Partners, id)
	}
	return s.Market.Post(s.tradeMatch(), tick, nation, o.terms)
}

type cancelOffer struct{ id uint64 }

func decodeCancelOffer(m *pb.CancelOffer) (order, error) {
	if m.GetOffer() == 0 {
		return nil, errMissing
	}
	return cancelOffer{m.GetOffer()}, nil
}

// owns gives the same answer for an offer that is gone, one that never was, and one of another nation.
func (o cancelOffer) owns(s *State, nation world.NationID) bool {
	serial, ok := s.vision.Vision().Offer(nation, o.id)
	return ok && s.Market.Owns(nation, serial)
}

func (o cancelOffer) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	serial, _ := s.vision.Vision().Offer(nation, o.id)
	return s.Market.Cancel(s.Ledger, nation, serial)
}

// partnerOrder is a command about trade with another nation, given by its key.
type partnerOrder struct{ partner string }

func (o partnerOrder) owns(s *State, nation world.NationID) bool {
	id, ok := s.nationByKey(nation, o.partner)
	return ok && id != nation
}

type setTariff struct {
	partnerOrder
	percent *uint32
}

func decodeSetTariff(m *pb.SetTariff) (order, error) {
	if m.GetNation() == "" {
		return nil, errMissing
	}
	return setTariff{partnerOrder{m.GetNation()}, m.Percent}, nil
}

func (o setTariff) apply(s *State, _ kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	partner, _ := s.nationByKey(nation, o.partner)
	return s.Market.SetTariff(nation, partner, o.percent), nil
}

type setEmbargo struct {
	partnerOrder
	closed bool
}

func decodeSetEmbargo(m *pb.SetEmbargo) (order, error) {
	if m.GetNation() == "" {
		return nil, errMissing
	}
	return setEmbargo{partnerOrder{m.GetNation()}, m.GetClosed()}, nil
}

func (o setEmbargo) apply(s *State, tick kernel.Tick, _ *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	partner, _ := s.nationByKey(nation, o.partner)
	return s.Market.SetEmbargo(s.Relations, tick, nation, partner, o.closed)
}
