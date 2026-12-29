package economy

import (
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file tells what the score of a nation needs to know of its economy.

// Supply is what a nation has in its stock to feed and please its people, and how much of it they want in an economy tick.
type Supply struct {
	Nation                 world.NationID
	Food, FoodWanted       kernel.Quantity
	Luxuries, LuxuryWanted kernel.Quantity
}

// Supplies returns the supply of each nation with an economy, by ID. The people of occupied provinces get nothing, so they
// want nothing here.
func (e *Economy) Supplies(w *world.World, l *Ledger) ([]Supply, error) {
	food, luxuries := e.needs(e.providers(w))
	list := make([]Supply, 0, len(e.nations))
	for i := range e.nations {
		id := e.nations[i].id
		var eatable, pleasing sum
		for _, good := range e.rules.food {
			eatable.add(l.Balance(NationAccount(id), good), nil)
		}
		for _, good := range e.rules.luxuries {
			pleasing.add(l.Balance(NationAccount(id), good), nil)
		}
		for _, s := range []sum{food[i], luxuries[i], eatable, pleasing} {
			if s.err != nil {
				return nil, s.err
			}
		}
		list = append(list, Supply{id, eatable.total, food[i].total, pleasing.total, luxuries[i].total})
	}
	return list, nil
}

// Built calls visit with what the finished buildings of a province cost, as the content says.
func (e *Economy) Built(id world.ProvinceID, visit func(Asset, kernel.Quantity)) {
	p := e.province(id)
	if p == nil {
		return
	}
	for _, b := range p.buildings {
		for _, c := range e.rules.buildings[b.kind].cost {
			visit(c.asset, c.amount)
		}
	}
}

// Unfinished returns the nation that has ordered work in a province, and the accounts with what it has paid for that: for
// buildings and for a survey. What the owner has paid to move its capital there is in [Economy.CapitalFund].
func (e *Economy) Unfinished(id world.ProvinceID) (world.NationID, []Account) {
	p := e.province(id)
	if p == nil {
		return 0, nil
	}
	var accounts []Account
	for _, w := range p.queue {
		if w.escrow != 0 {
			accounts = append(accounts, ConstructionAccount(w.escrow))
		}
	}
	if p.survey.escrow != 0 {
		accounts = append(accounts, ConstructionAccount(p.survey.escrow))
	}
	return p.builder, accounts
}

// CapitalFund returns the account with what a nation has paid for the move of its capital, and whether there is one.
func (e *Economy) CapitalFund(id world.NationID) (Account, bool) {
	n := e.nation(id)
	if n == nil || n.move.escrow == 0 {
		return Account{}, false
	}
	return ConstructionAccount(n.move.escrow), true
}

// Coastal reports whether the land of a province touches water that ships can sail on.
func (e *Economy) Coastal(id world.ProvinceID) bool {
	return e.province(id) != nil && len(e.rules.routes.shores[id-1]) > 0
}
