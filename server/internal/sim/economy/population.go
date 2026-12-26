package economy

import (
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Hunger is how badly the people of a province are off.
type Hunger uint8

// The stages of hunger. A province goes through them while its people lack food. When they are fed again,
// it goes back through them, several times as fast.
const (
	Fed Hunger = iota
	// Hungry people work less, in proportion to the food that is missing. So do those of the later stages.
	Hungry
	// Rioting people also pay less tax.
	Rioting
	// Starving people die, in proportion to the food that is missing.
	Starving
)

func (r *rules) hunger(p *province) Hunger {
	switch ticks := int64(p.hunger); {
	case ticks == 0:
		return Fed
	case ticks < r.balance.riotTicks:
		return Hungry
	case ticks < r.balance.starveTicks:
		return Rioting
	}
	return Starving
}

// People describes the population of a province, in thousandths of a unit.
type People struct {
	Laborers, Artisans, Masters kernel.Quantity
	Hunger                      Hunger
	// Unfed is the share of the people that got no food in the last economy tick, and Wanting the share of
	// the luxuries that artisans and masters lacked. Both are from 0 to 1.
	Unfed, Wanting kernel.Quantity
	// TrainArtisans and TrainMasters are how many workers are still to be trained, in whole units.
	TrainArtisans, TrainMasters int
}

// People returns the people of a province. There are none at sea.
func (e *Economy) People(id world.ProvinceID) People {
	p := e.province(id)
	if p == nil {
		return People{}
	}
	return e.describe(p)
}

func (e *Economy) describe(p *province) People {
	return People{
		Laborers: p.laborers, Artisans: p.artisans, Masters: p.masters, Hunger: e.rules.hunger(p),
		Unfed: p.unfed, Wanting: p.wanting, TrainArtisans: int(p.newArtisans), TrainMasters: int(p.newMasters),
	}
}

// Population returns the number of people in a province, in thousandths of a unit.
func (e *Economy) Population(id world.ProvinceID) kernel.Quantity {
	if p := e.province(id); p != nil {
		return p.population()
	}
	return 0
}

// population needs no check for overflow, because Validate and grow keep the total in range.
func (p *province) population() kernel.Quantity { return p.laborers + p.artisans + p.masters }

// labour returns what the people of a province can do in one economy tick. Artisans and masters without
// their luxuries do no more than laborers.
func (e *Economy) labour(p *province) (kernel.Quantity, error) {
	b := &e.rules.balance
	var labour sum
	labour.add(p.laborers.Mul(b.labourPerLaborer))
	pleased := kernel.One - p.wanting
	labour.add(p.artisans.Mul(b.labourPerLaborer + part(b.labourPerArtisan-b.labourPerLaborer, pleased)))
	labour.add(p.masters.Mul(b.labourPerLaborer + part(b.labourPerMaster-b.labourPerLaborer, pleased)))
	lost := b.hungryLabourLoss
	if e.rules.hunger(p) >= Rioting {
		lost = b.riotLabourLoss
	}
	return part(labour.total, kernel.One-partUp(lost, p.unfed)), labour.err
}

// providers returns the nation whose stock feeds each province, by position, and 0 for none. The people of an occupied
// province get nothing from the stock of the owner, and stay as they are.
func (e *Economy) providers(w *world.World) []world.NationID {
	owners := e.owners(w)
	for i, occupied := range e.occupied(w) {
		if occupied {
			owners[i] = 0
		}
	}
	return owners
}

// needs returns the food and the luxuries that the people of each nation want in an economy tick, by what
// providers returns.
func (e *Economy) needs(owners []world.NationID) (food, luxuries []sum) {
	b := &e.rules.balance
	food, luxuries = make([]sum, len(e.nations)), make([]sum, len(e.nations))
	for i := range e.provinces {
		n, ok := e.position(owners[i])
		if !ok {
			continue
		}
		p := &e.provinces[i]
		food[n].add(p.population().Mul(b.foodPerPopulation))
		luxuries[n].add(p.artisans.Mul(b.luxuriesPerArtisan))
		luxuries[n].add(p.masters.Mul(b.luxuriesPerMaster))
	}
	return food, luxuries
}

// eat feeds the people of every nation from its stockpile, any food for anybody. If there is not enough,
// all provinces get the same share of what they need. Luxuries work alike.
func (e *Economy) eat(w *world.World, l *Ledger) error {
	owners := e.providers(w)
	food, luxuries := e.needs(owners)
	unfed, wanting := make([]kernel.Quantity, len(e.nations)), make([]kernel.Quantity, len(e.nations))
	for i := range e.nations {
		account := NationAccount(e.nations[i].id)
		var err error
		if unfed[i], err = consume(l, account, e.rules.food, food[i], Consumption); err != nil {
			return fmt.Errorf("nation %d: %w", e.nations[i].id, err)
		}
		if wanting[i], err = consume(l, account, e.rules.luxuries, luxuries[i], Consumption); err != nil {
			return fmt.Errorf("nation %d: %w", e.nations[i].id, err)
		}
	}
	for i := range e.provinces {
		if n, ok := e.position(owners[i]); ok {
			p := &e.provinces[i]
			p.unfed, p.wanting = unfed[n], wanting[n]
			if hunger := int64(p.hunger); p.unfed > 0 {
				p.hunger = uint16(min(hunger+1, e.rules.balance.starveTicks)) //nolint:gosec // The rules limit starveTicks.
			} else {
				p.hunger = uint16(max(hunger-e.rules.balance.recovery, 0)) //nolint:gosec // At most what it was.
			}
		}
	}
	return nil
}

// consume destroys goods, taking them in the order given until the need is met, and returns the share of
// the need that is not met, rounded up. The reason says who used them up.
func consume(l *Ledger, account Account, goods []Asset, need sum, reason Reason) (kernel.Quantity, error) {
	if need.err != nil {
		return 0, need.err
	}
	missing := need.total
	var transfers []Transfer
	for _, good := range goods {
		eaten := min(missing, l.Balance(account, good))
		if eaten == 0 {
			continue
		}
		transfers = append(transfers, Transfer{account, Outside, good, eaten, reason})
		missing -= eaten
	}
	return kernel.One - share(need.total-missing, need.total), l.Move(transfers...)
}

// MaxTraining is the most workers of a kind that can wait for training in a province.
const MaxTraining = 1000

// Train sets how many laborers of a province are to become artisans, and how many artisans masters, for
// its owner. It replaces what was ordered before, so 0 stops it. Neither may be more than MaxTraining.
func (e *Economy) Train(l *Ledger, owner world.NationID, id world.ProvinceID, artisans, masters uint16) error {
	e.revision++
	p := e.province(id)
	if err := e.dropForeignOrders(l, p, owner); err != nil {
		return err
	}
	p.newArtisans, p.newMasters = artisans, masters
	p.ruledArtisans, p.ruledMasters = 0, 0 // The owner orders them now.
	return nil
}

// train turns at most one laborer into an artisan and one artisan into a master in every province. It
// waits while the nation cannot pay or is insolvent, while there is nobody to train, and while the people
// are hungry.
func (e *Economy) train(w *world.World, l *Ledger) error {
	occupied := e.occupied(w)
	for i, owner := range e.owners(w) {
		p := &e.provinces[i]
		if occupied[i] || p.newArtisans+p.newMasters == 0 || p.hunger > 0 || e.nation(owner).stage() >= Insolvent {
			continue
		}
		rules := e.nation(owner).rules
		for _, course := range []struct {
			waiting, ruled *uint16
			from, to       *kernel.Quantity
			cost           []amount
		}{
			{&p.newArtisans, &p.ruledArtisans, &p.laborers, &p.artisans, rules.artisanCost},
			{&p.newMasters, &p.ruledMasters, &p.artisans, &p.masters, rules.masterCost},
		} {
			if *course.waiting == 0 || *course.from < kernel.One || !affordable(l, owner, course.cost) {
				continue
			}
			// The workers that the owner asked for itself come first. What a rule asked for leaves the reserves.
			if *course.ruled >= *course.waiting && len(e.short(l, owner, course.cost)) > 0 {
				continue
			}
			var spent []Transfer
			for _, c := range course.cost {
				if c.amount > 0 {
					spent = append(spent, Transfer{NationAccount(owner), Outside, c.asset, c.amount, Training})
				}
			}
			if err := l.Move(spent...); err != nil {
				return err
			}
			*course.waiting--
			*course.ruled = min(*course.ruled, *course.waiting)
			*course.from -= kernel.One
			*course.to += kernel.One
		}
	}
	return nil
}

// grow does the births and deaths of an hour.
//
// A province grows by a share of its people if they are calm, which for now means fed and past any hunger.
// The births of a nation are limited to what its surplus of food can feed: what its stock of food gained in
// the last hour. So a nation grows until its farms are used up, and not beyond.
func (e *Economy) grow(w *world.World, l *Ledger) error {
	b := &e.rules.balance
	owners, occupied := e.owners(w), e.occupied(w)
	for i := range owners {
		if occupied[i] { // Nobody is born or starves while a province is occupied.
			owners[i] = 0
		}
	}
	births := make([]kernel.Quantity, len(e.provinces))
	wanted := make([]sum, len(e.nations))
	for i := range e.provinces {
		n, ok := e.position(owners[i])
		if !ok {
			continue
		}
		p := &e.provinces[i]
		if e.rules.hunger(p) == Starving {
			b.bury(p)
		}
		if p.hunger == 0 {
			var err error
			births[i], err = p.population().Scale(b.growthPercent*int64(kernel.Governance), 100*e.ticksPerYear)
			wanted[n].add(births[i], err)
		}
	}
	room := make([]kernel.Quantity, len(e.nations))
	for i := range e.nations {
		stock := sum{err: wanted[i].err}
		for _, good := range e.rules.food {
			stock.add(l.Balance(NationAccount(e.nations[i].id), good), nil)
		}
		if stock.err == nil {
			// The surplus is spread over the ticks of the hour. Neither stock is negative, so it fits.
			surplus := max(0, stock.total-e.nations[i].foodBefore)
			room[i], stock.err = surplus.Scale(int64(kernel.One), ticksPerHour*int64(b.foodPerPopulation))
		}
		if stock.err != nil {
			return fmt.Errorf("nation %d: %w", e.nations[i].id, stock.err)
		}
		e.nations[i].foodBefore = stock.total
	}
	for i := range e.provinces {
		if births[i] == 0 {
			continue
		}
		n, _ := e.position(owners[i])
		if room[n] < wanted[n].total {
			births[i], _ = births[i].Scale(int64(room[n]), int64(wanted[n].total)) // Less than before.
		}
		p := &e.provinces[i]
		if _, err := p.population().Add(births[i]); err != nil {
			return err
		}
		p.laborers += births[i]
	}
	return nil
}

// bury removes those who starved in an hour, the same share of each kind of worker. A few always find
// enough to live on.
func (b *balance) bury(p *province) {
	people := p.population()
	dead := min(part(part(people, p.unfed), b.starvePercent), people-b.leastPopulation)
	if dead <= 0 {
		return
	}
	for _, kind := range []*kernel.Quantity{&p.laborers, &p.artisans, &p.masters} {
		lost, _ := kind.Scale(int64(dead), int64(people)) // Less than there are.
		*kind -= lost
	}
}
