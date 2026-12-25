package state

import (
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is what the rules that trade and build do in a match, and how their commands are read.

func (w *standingWorld) Stage(nation world.NationID) economy.Stage {
	return w.s.Economy.Finances(w.s.Ledger, nation).Stage
}

func (w *standingWorld) Arriving(nation world.NationID) []economy.Amount {
	return w.s.Market.Arriving(nation)
}

func (w *standingWorld) FreeOffers(nation world.NationID) int { return w.s.Market.FreeOffers(nation) }

func (w *standingWorld) Offered(nation world.NationID, offer uint64) (kernel.Quantity, bool) {
	return w.s.Market.Left(nation, offer)
}

// Post goes the way of the command PostOffer.
func (w *standingWorld) Post(
	nation world.NationID, buy bool, good economy.Asset, quantity kernel.Quantity, price int64,
) (uint64, kernel.Result, error) {
	side := trade.Sell
	if buy {
		side = trade.Buy
	}
	command := postOffer{terms: trade.Terms{Side: side, Good: good, Quantity: quantity, Price: price}}
	result, err := command.apply(w.s, w.tick, nil, nation)
	if err != nil || result != kernel.Accepted {
		return 0, result, err
	}
	return w.s.Market.Issued(nation), result, nil
}

// Withdraw does what the command CancelOffer does. An offer that is gone already is no error.
func (w *standingWorld) Withdraw(nation world.NationID, offer uint64) error {
	_, err := w.s.Market.Cancel(w.s.Ledger, nation, offer)
	return err
}

func (w *standingWorld) Backlog(nation world.NationID, province world.ProvinceID) economy.Backlog {
	return w.s.Economy.Backlog(nation, province)
}

func (w *standingWorld) Prospect(
	nation world.NationID, province world.ProvinceID, building string, good economy.Asset,
) economy.Prospect {
	if w.deposits == nil {
		w.deposits = map[world.ProvinceID][]world.Deposit{}
		for d := range w.s.World.Deposits() {
			at := w.s.World.Tile(d.Hex).Province
			w.deposits[at] = append(w.deposits[at], d)
		}
	}
	return w.s.Economy.Prospect(nation, province, building, good, w.deposits[province])
}

// Build goes the way of the command QueueBuilding, and then says that a rule asked for it.
func (w *standingWorld) Build(
	nation world.NationID, province world.ProvinceID, building string, good economy.Asset,
) (kernel.Result, error) {
	p, _ := w.s.World.Province(province)
	command := queueBuilding{p.Key, building, good}
	if !command.owns(w.s, nation) {
		return kernel.InvalidTarget, nil
	}
	result, err := command.apply(w.s, w.tick, nil, nation)
	if err == nil && result == kernel.Accepted {
		w.s.Economy.BindWork(province)
	}
	return result, err
}

// tradeRule reads a rule that trades. What the market does not allow is refused with the rule, see
// [orders.Fits].
func tradeRule(m *pb.TradeRule, buy bool) (ruleMaker, error) {
	rule := orders.Trade{
		Buy: buy, Good: economy.Asset(m.GetGood()), Quantity: kernel.Quantity(m.GetQuantity()), Price: m.GetPrice(),
		Stock: kernel.Quantity(m.GetStock()),
	}
	if !rule.Valid() {
		return nil, errOffer
	}
	return func(world.ProvinceID) orders.Rule { return &rule }, nil
}

func buildRule(m *pb.BuildRule) (ruleMaker, error) {
	if len(m.GetSteps()) > orders.MaxSteps {
		return nil, errTooMany
	}
	rule := orders.Build{Province: 1} // Until it is known. Valid asks for one.
	for i, s := range m.GetSteps() {
		if s.GetCount() == 0 {
			return nil, errMissing
		}
		if s.GetCount() > orders.MaxCount {
			return nil, errTooMany
		}
		rule.Steps[i] = orders.Step{Building: s.GetBuilding(), Good: economy.Asset(s.GetGood()), Count: uint8(s.GetCount())} //nolint:gosec // See above.
	}
	if m.GetProvince() == "" || !rule.Valid() {
		return nil, errMissing
	}
	return func(id world.ProvinceID) orders.Rule {
		placed := rule
		placed.Province = id
		return &placed
	}, nil
}
