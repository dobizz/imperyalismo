package trade

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// shipment is cargo under way. Its account holds the good and nothing else.
type shipment struct {
	id            uint32 // Across the match, so it is secret. The cargo account is made from it.
	seller, buyer world.NationID
	good          economy.Asset
	units         int64
	// from and to are the provinces with the towns that it goes between. The route follows from them.
	from, to world.ProvinceID
	// It leaves at departed and arrives at due, which are both economy ticks.
	departed, due kernel.Tick
}

func (s *shipment) account() economy.Account { return economy.CargoAccount(s.id) }

// lane is what the goods of one economy tick have in common that travel as one shipment.
type lane struct {
	seller, buyer int
	good          economy.Asset
}

// load returns the cargo account for units that a nation has just bought. Everything of one good that goes
// from one nation to another at the same time is one shipment.
func (s *session) load(buy, sell bid, units int64) (economy.Account, error) {
	key := lane{sell.at, buy.at, sell.good}
	if i, ok := s.loading[key]; ok {
		s.shipments[i].units += units
		return s.shipments[i].account(), nil
	}
	if s.lastShipment == math.MaxUint32 {
		return economy.Account{}, errors.New("no more numbers for shipments")
	}
	s.lastShipment++
	from, to := s.homes[sell.at], s.homes[buy.at]
	cargo := shipment{
		id: s.lastShipment, seller: sell.nation, buyer: buy.nation, good: sell.good, units: units,
		from: from, to: to, departed: s.tick, due: s.tick + s.travel(s.m.World, from, to),
	}
	s.loading[key] = len(s.shipments)
	s.shipments = append(s.shipments, cargo)
	return cargo.account(), nil
}

// unload puts the cargo that has arrived into the stockpiles of the buyers. If a buyer is out of the game, its
// goods are lost.
func (x *Market) unload(m Match, homes []world.ProvinceID, tick kernel.Tick) error {
	for i := 0; i < len(x.shipments); {
		s := &x.shipments[i]
		if s.due > tick {
			i++
			continue
		}
		to, reason := economy.NationAccount(s.buyer), economy.Shipment
		if at, ok := x.position(s.buyer); !ok || homes[at] == 0 {
			to, reason = economy.Outside, economy.Loss
		}
		if err := x.finish(m.Ledger, i, to, reason); err != nil {
			return err
		}
	}
	return nil
}

// finish empties the shipment at a place in the list and removes it.
func (x *Market) finish(l *economy.Ledger, i int, to economy.Account, reason economy.Reason) error {
	s := &x.shipments[i]
	if err := l.Move(economy.Transfer{
		From: s.account(), To: to, Asset: s.good, Amount: quantity(s.units), Reason: reason,
	}); err != nil {
		return err
	}
	x.shipments = slices.Delete(x.shipments, i, i+1)
	x.revision++
	return nil
}

// Inherit gives the cargo on its way to a nation that is gone to its heir, whose land its towns are now. What the heir
// itself had sold to that nation comes back to it at once, for nobody trades with itself.
func (x *Market) Inherit(l *economy.Ledger, nation, heir world.NationID) error {
	for i := 0; i < len(x.shipments); {
		s := &x.shipments[i]
		if s.buyer == nation && s.seller == heir {
			if err := x.finish(l, i, economy.NationAccount(heir), economy.Shipment); err != nil {
				return err
			}
			continue
		}
		if s.buyer == nation {
			s.buyer = heir
		}
		i++
	}
	x.revision++
	return nil
}

// Fall makes a nation that lost the game a minor one: its tariffs and embargoes end, and those of others for it,
// and from now on its offers are those of a minor nation. Take back its open ones before. Cargo on its way arrives.
func (x *Market) Fall(nation world.NationID) {
	at, ok := x.position(nation)
	if !ok {
		return
	}
	x.minor[at] = true
	for i := range x.nations {
		*x.policy(at, i), *x.policy(i, at) = policy{}, policy{}
	}
	for i := range x.offers { // Minor nations do not trade with each other.
		if from, _ := x.position(x.offers[i].nation); x.minor[from] {
			x.offers[i].serials[at] = 0
		}
	}
	x.revision++
}

// Lose ends a shipment whose goods are sunk, burnt or spoilt.
func (x *Market) Lose(l *economy.Ledger, id uint32) error {
	i, ok := x.shipment(id)
	if !ok {
		return errShipment("lose", id)
	}
	return x.finish(l, i, economy.Outside, economy.Loss)
}

func errShipment(what string, id uint32) error {
	return fmt.Errorf("%s: %w: %d", what, ErrShipment, id)
}

func (x *Market) shipment(id uint32) (int, bool) {
	return slices.BinarySearchFunc(x.shipments, id, func(s shipment, id uint32) int { return int(int64(s.id) - int64(id)) })
}

// Cargo describes a shipment for the rules of the server. Players get only what a [Report] has.
type Cargo struct {
	ID            uint32
	Seller, Buyer world.NationID
	Good          economy.Asset
	Quantity      kernel.Quantity
	Departed, Due kernel.Tick
	// Hex is where it is.
	Hex world.Hex
}

// Cargoes returns every shipment that is under way at a tick, oldest first.
func (x *Market) Cargoes(w *world.World, tick kernel.Tick) []Cargo {
	list := make([]Cargo, 0, len(x.shipments))
	for _, s := range x.shipments {
		list = append(list, Cargo{
			ID: s.id, Seller: s.seller, Buyer: s.buyer, Good: s.good, Quantity: quantity(s.units), Departed: s.departed, Due: s.due,
			Hex: x.way(w, s.from, s.to).at(tick - s.departed),
		})
	}
	return list
}

// ways finds and keeps the ways between towns. A way depends only on the terrain, which never changes, so this
// is not part of the state.
type ways struct {
	finder *world.Pathfinder
	known  map[[2]world.ProvinceID]way // For lookup only.
}

// way is the route from one town to another.
type way struct {
	hexes []world.Hex
	// reached holds the ticks from the departure until each hex is reached.
	reached []kernel.Tick
}

// at returns where cargo is so many ticks after its departure.
func (y way) at(elapsed kernel.Tick) world.Hex {
	i, found := slices.BinarySearch(y.reached, elapsed)
	if !found {
		i--
	}
	return y.hexes[max(i, 0)]
}

// travel returns how long cargo takes from one town to another, in whole economy ticks and at least one.
func (x *Market) travel(w *world.World, from, to world.ProvinceID) kernel.Tick {
	reached := x.way(w, from, to).reached
	return max(kernel.Tick(x.rules.period(reached[len(reached)-1])), 1) * x.rules.economyTick
}

// way returns the quickest way between the towns of two land provinces, at the two speeds of cargo over land
// and sea. It takes no notice of units, borders or anything else that a nation could keep secret. The way back
// is the same one, so both take as long.
func (x *Market) way(w *world.World, from, to world.ProvinceID) way {
	key := [2]world.ProvinceID{from, to}
	if y, ok := x.ways.known[key]; ok {
		return y
	}
	if x.ways.finder == nil {
		x.ways = ways{&world.Pathfinder{}, map[[2]world.ProvinceID]way{}}
	}
	hex := func(id world.ProvinceID) world.Hex {
		p, _ := w.Province(id)
		town, _ := w.Town(p.Town)
		return town.Hex
	}
	terrain := func(h world.Hex) (world.Terrain, bool) { return w.Tile(h).Terrain, true }
	// Everything can be entered, so there always is a path.
	path, _ := x.ways.finder.Find(hex(min(from, to)), hex(max(from, to)), terrain, &x.rules.costs)
	if from > to {
		slices.Reverse(path.Hexes)
	}
	y := way{path.Hexes, make([]kernel.Tick, len(path.Hexes))}
	for i, h := range y.hexes[1:] {
		y.reached[i+1] = y.reached[i] + kernel.Tick(x.rules.costs[w.Tile(h).Terrain])
	}
	x.ways.known[key] = y
	return y
}
