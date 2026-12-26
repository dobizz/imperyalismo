package trade

import (
	"errors"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Raid is what a nation is told of one of its shipments that was captured, or of one that it captured. It never says
// where that was, and a captor is not told whose it was.
type Raid struct {
	// Number counts the raids that the nation was told of.
	Number   uint32
	Tick     kernel.Tick
	Good     economy.Asset
	Quantity kernel.Quantity
	// Lost says that the nation had bought the goods. Otherwise it took them.
	Lost bool
	// Raider is who took them, if the nation lost them and knows that, or else 0.
	Raider world.NationID
}

// Capture ends a shipment and gives its goods to the nation that has intercepted it, which keeps the payment of the
// buyer with the seller. Whether that can happen is for the caller to decide, and so is whether the buyer has seen
// the captor. Both read about it in their reports.
func (x *Market) Capture(l *economy.Ledger, tick kernel.Tick, id uint32, captor world.NationID, seen bool) error {
	i, ok := x.shipment(id)
	to, exists := x.position(captor)
	if !ok || !exists || x.shipments[i].buyer == captor {
		return errShipment("capture", id)
	}
	s := x.shipments[i]
	if err := x.finish(l, i, economy.NationAccount(captor), economy.Capture); err != nil {
		return err
	}
	raid := Raid{Tick: tick, Good: s.good, Quantity: quantity(s.units)}
	x.tell(to, raid)
	if raid.Lost = true; seen {
		raid.Raider = captor
	}
	if from, ok := x.position(s.buyer); ok {
		x.tell(from, raid)
	}
	return nil
}

// tell adds a report to those of a nation, and drops the oldest if there are too many.
func (x *Market) tell(at int, r Raid) {
	if n := len(x.raids[at]); n > 0 {
		r.Number = x.raids[at][n-1].Number
	}
	r.Number++
	if x.raids[at] = append(x.raids[at], r); len(x.raids[at]) > x.rules.raids {
		x.raids[at] = slices.Delete(x.raids[at], 0, 1)
	}
	x.revision++
}

// StateRaids codes the raids, which version 16 of the state added. It is not a part of [Market.State], so that the
// parts before it keep their places.
func (x *Market) StateRaids(c *kernel.Coder) {
	for i := range x.raids {
		kernel.CodeList(c, &x.raids[i], func(c *kernel.Coder, r *Raid) {
			kernel.CodeInt(c, &r.Number)
			kernel.CodeInt(c, &r.Tick)
			c.Text((*string)(&r.Good))
			kernel.CodeInt(c, &r.Quantity)
			c.Bool(&r.Lost)
			kernel.CodeInt(c, &r.Raider)
		})
	}
}

func (x *Market) validateRaids() error {
	for i, list := range x.raids {
		if len(list) > x.rules.raids {
			return errors.New("a nation has too many raids")
		}
		for j, r := range list {
			_, exists := x.position(r.Raider)
			switch {
			case r.Number == 0 || j > 0 && r.Number != list[j-1].Number+1:
				return errors.New("raids are out of order")
			case !x.known(r.Good) || r.Quantity <= 0 || r.Tick < 0:
				return errors.New("a raid that took nothing")
			case r.Raider != 0 && (!r.Lost || !exists || r.Raider == x.nations[i]):
				return errors.New("a raid by the wrong nation")
			}
		}
	}
	return nil
}
