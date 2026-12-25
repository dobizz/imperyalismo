package economy

import (
	"cmp"
	"errors"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// A standing order of a nation must leave its reserves in the national stock. An order is often paid later than
// it is given, so the economy remembers which workers and buildings a rule ordered, and pays for them only while
// the reserves stay. What a player orders itself, and food, upkeep, debts and treaties, take no notice of reserves. See
// "Standing orders" in docs/design/gameplay.md.

// Level is a kind of worker that is trained.
type Level uint8

// The levels.
const (
	Artisans Level = iota + 1 // Trained from laborers.
	Masters                   // Trained from artisans.
)

// Keep tells the economy what a nation keeps of an asset from what was ordered for it by a rule. The function
// must depend only on the state of the match. Without it nothing is kept.
func (e *Economy) Keep(reserve func(world.NationID, Asset) kernel.Quantity) { e.reserve = reserve }

// Reconsider tells readers that the reserves have changed, and with them perhaps why something waits.
func (e *Economy) Reconsider() { e.revision++ }

// short returns what a nation lacks to pay a cost and keep its reserves.
func (e *Economy) short(l *Ledger, nation world.NationID, cost []amount) []Amount {
	var list []Amount
	for _, c := range cost {
		spare := l.Balance(NationAccount(nation), c.asset)
		if e.reserve != nil {
			spare = max(0, spare-e.reserve(nation, c.asset))
		}
		if spare < c.amount {
			list = append(list, Amount{c.asset, c.amount - spare})
		}
	}
	return list
}

// Short returns what a nation lacks to pay a cost and keep its reserves, in the order of the cost. It is for what a
// rule ordered and another package pays.
func (e *Economy) Short(l *Ledger, nation world.NationID, cost []Amount) []Amount {
	own := make([]amount, 0, len(cost))
	for _, c := range cost {
		own = append(own, amount{c.Asset, c.Amount})
	}
	return e.short(l, nation, own)
}

// AddTo adds an amount to a list in the order of the assets, and returns the list. Nothing is not added.
func AddTo(list []Amount, asset Asset, q kernel.Quantity) []Amount {
	if q == 0 {
		return list
	}
	at, ok := slices.BinarySearchFunc(list, asset, func(a Amount, asset Asset) int { return cmp.Compare(a.Asset, asset) })
	if !ok {
		list = slices.Insert(list, at, Amount{Asset: asset})
	}
	list[at].Amount += q
	return list
}

// Staff is what a province has of one level of workers, for the owner of the province.
type Staff struct {
	// Have is the number of workers of the level, and Source of those that can be trained to it, both in
	// thousandths.
	Have, Source kernel.Quantity
	// Waiting is how many workers still wait to be trained, and Ruled how many of those a rule ordered. The
	// others are trained first.
	Waiting, Ruled int
	// Hungry provinces and Insolvent nations train nobody.
	Hungry, Insolvent bool
	// Cost is what training one worker takes. The caller must not change it.
	Cost []Amount
}

// Staff returns the workers of a level in a province, as its owner has them.
func (e *Economy) Staff(owner world.NationID, id world.ProvinceID, level Level) Staff {
	p, n := e.province(id), e.nation(owner)
	if p == nil || n == nil {
		return Staff{}
	}
	s := Staff{Have: p.artisans, Source: p.laborers, Hungry: p.hunger > 0, Insolvent: n.stage() >= Insolvent}
	cost, waiting, ruled := n.rules.artisanCost, p.newArtisans, p.ruledArtisans
	if level == Masters {
		s.Have, s.Source = p.masters, p.artisans
		cost, waiting, ruled = n.rules.masterCost, p.newMasters, p.ruledMasters
	}
	if p.builder == owner { // Otherwise an earlier owner ordered it.
		s.Waiting, s.Ruled = int(waiting), int(ruled)
	}
	for _, c := range cost {
		if c.amount > 0 {
			s.Cost = append(s.Cost, Amount{c.asset, c.amount})
		}
	}
	return s
}

// Bind says how many of the workers that wait in a province a rule ordered. [Economy.Train] sets both numbers
// to 0, so call it afterwards. A number above that of the workers that wait counts as all of them.
func (e *Economy) Bind(id world.ProvinceID, artisans, masters int) {
	p := e.province(id)
	e.revision++
	p.ruledArtisans = uint16(min(max(artisans, 0), int(p.newArtisans))) //nolint:gosec // At most what waits.
	p.ruledMasters = uint16(min(max(masters, 0), int(p.newMasters)))    //nolint:gosec // The same.
}

// Committed returns what the training that a nation has ordered in its provinces will take, whoever ordered
// it, and the buildings that rules ordered and that are next in their queues. It is what stock is spoken for
// before it is paid. The order is that of the assets.
func (e *Economy) Committed(w *world.World, nation world.NationID) []Amount {
	n := e.nation(nation)
	if n == nil {
		return nil
	}
	var list []Amount
	add := func(asset Asset, q kernel.Quantity) { list = AddTo(list, asset, q) }
	var artisans, masters kernel.Quantity
	for i, owner := range e.owners(w) {
		if p := &e.provinces[i]; owner == nation && p.builder == nation {
			artisans += kernel.Quantity(p.newArtisans)
			masters += kernel.Quantity(p.newMasters)
			if len(p.queue) > 0 && p.queue[0].ruled && p.queue[0].escrow == 0 {
				for _, c := range e.rules.buildings[p.queue[0].building.kind].cost {
					add(c.asset, c.amount)
				}
			}
		}
	}
	for _, course := range []struct {
		workers kernel.Quantity
		cost    []amount
	}{{artisans, n.rules.artisanCost}, {masters, n.rules.masterCost}} {
		for _, c := range course.cost {
			// Far from overflow: the rules limit the cost of a worker, and MaxTraining the workers of a province.
			add(c.asset, course.workers*c.amount)
		}
	}
	return list
}

// StateRuled codes how many of the waiting workers rules ordered, which version 9 of the state added. It is
// apart from [Economy.State] because it comes after what version 8 added.
func (e *Economy) StateRuled(c *kernel.Coder) {
	for i := range e.provinces {
		p := &e.provinces[i]
		kernel.CodeInt(c, &p.ruledArtisans)
		kernel.CodeInt(c, &p.ruledMasters)
		if c.Reading() && c.Err() == nil {
			if err := validateRuled(p); err != nil {
				c.Fail("province %d: %v", i+1, err)
			}
		}
	}
}

func validateRuled(p *province) error {
	if p.ruledArtisans > p.newArtisans || p.ruledMasters > p.newMasters {
		return errors.New("rules ordered more workers than wait")
	}
	return nil
}
