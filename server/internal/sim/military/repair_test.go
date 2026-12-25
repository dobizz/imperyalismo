package military

import (
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// dock is the start of a match, seen by a nation with a port, with the water next to it.
type dock struct {
	*game
	nation, england world.NationID
	port            world.ProvinceID
	town, sea       world.Hex
}

func newDock(t *testing.T) *dock {
	t.Helper()
	d := &dock{game: newGame(t)}
	d.england, _ = d.home("england")
	bases := d.e.SupplyBases(d.w)
	for p := range d.w.Provinces() {
		if p.Owner != 0 && p.Owner != d.england && bases[p.ID-1].Port {
			d.nation, d.port, d.town, d.sea = p.Owner, p.ID, d.game.town(p.ID), d.m.rules.harbours[p.ID-1].hex
			d.spend(d.nation)
			return d
		}
	}
	t.Fatal("no nation starts with a port")
	return nil
}

// spend leaves a nation without money.
func (d *dock) spend(nation world.NationID) {
	d.Helper()
	if has := d.has(nation, economy.Money); has > 0 {
		d.move(economy.Transfer{
			From: economy.NationAccount(nation), To: economy.Outside, Asset: economy.Money, Amount: has, Reason: economy.Upkeep,
		})
	}
}

func (d *dock) stored(kind string, at world.Hex) world.UnitID {
	d.Helper()
	id, err := d.m.AddUnit(d.w, d.nation, kind, at)
	if err != nil {
		d.Fatal(err)
	}
	return id
}

func (d *dock) sight() Sight { return Sight{Known: d.all} }

// mend repairs the ships once.
func (d *dock) mend(sight Sight, insolvent map[world.NationID]bool) {
	d.Helper()
	if err := d.m.repair(d.w, d.e, d.l, sight, insolvent); err != nil {
		d.Fatal(err)
	}
	d.check()
}

// damaged adds a ship of France with half of its strength.
func (d *dock) damaged(kind string, at world.Hex) world.UnitID {
	d.Helper()
	id := d.stored(kind, at)
	if err := d.w.SetStrength(id, d.unit(id).FullStrength/2); err != nil {
		d.Fatal(err)
	}
	return id
}

func (d *dock) strength(id world.UnitID) kernel.Quantity { return d.unit(id).Strength }

func TestRepair(t *testing.T) {
	t.Parallel()
	d := newDock(t)
	// Galleys of 10 strength cost 200 ducats: each economy tick gives 0.1 strength for 1 ducat.
	ship := d.damaged("galleys", d.sea)
	merchant := d.damaged("merchant_ships", d.sea)
	man := d.damaged("pikemen", d.town)
	d.give(d.nation, economy.Money, 1_000_000)
	before := d.l.Flow(economy.Upkeep, economy.Money)
	d.mend(d.sight(), nil)
	if d.strength(ship) != 5100 || d.strength(merchant) != 2040 || d.strength(man) != 5000 {
		t.Errorf("strength %d, %d and %d", d.strength(ship), d.strength(merchant), d.strength(man))
	}
	// 1 ducat for the galleys, and 0.75 for the merchant ship.
	spent := 1_000_000 - d.has(d.nation, economy.Money)
	if sunk := d.l.Flow(economy.Upkeep, economy.Money) - before; spent != 1750 || sunk != 1750 {
		t.Errorf("spent %d, and %d of upkeep", spent, sunk)
	}
	if err := d.w.SetStrength(ship, 9990); err != nil {
		t.Fatal(err)
	}
	d.mend(d.sight(), nil)
	if d.strength(ship) != 10_000 {
		t.Errorf("strength %d", d.strength(ship))
	}
	// The economy tick of the military does it too.
	if err := d.w.SetStrength(ship, 5000); err != nil {
		t.Fatal(err)
	}
	d.train()
	if d.strength(ship) != 5100 {
		t.Errorf("strength %d", d.strength(ship))
	}
}

// Money that does not cover all ships is shared out by what each would cost, whatever their order.
func TestRepairWithTooLittle(t *testing.T) {
	t.Parallel()
	for _, kinds := range [][]string{{"galleys", "merchant_ships"}, {"merchant_ships", "galleys"}} {
		d := newDock(t)
		ships := map[string]world.UnitID{}
		for _, kind := range kinds {
			ships[kind] = d.damaged(kind, d.sea)
		}
		d.give(d.nation, economy.Money, 875) // Half of what both cost.
		d.mend(d.sight(), nil)
		got := [2]kernel.Quantity{d.strength(ships["galleys"]), d.strength(ships["merchant_ships"])}
		if got != [2]kernel.Quantity{5050, 2020} {
			t.Errorf("%v: strength %v", kinds, got)
		}
		if money := d.has(d.nation, economy.Money); money != 0 {
			t.Errorf("%v: %d left", kinds, money)
		}
	}
}

func TestNoRepair(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(d *dock, ship world.UnitID) map[world.NationID]bool{
		"no money": func(d *dock, _ world.UnitID) map[world.NationID]bool {
			d.spend(d.nation)
			return nil
		},
		"an insolvent nation": func(d *dock, _ world.UnitID) map[world.NationID]bool {
			return map[world.NationID]bool{d.nation: true}
		},
		"an order": func(d *dock, ship world.UnitID) map[world.NationID]bool {
			d.m.give(d.unit(ship), world.OrderGuard)
			return nil
		},
		"hit a short while ago": func(d *dock, ship world.UnitID) map[world.NationID]bool {
			d.m.obtain(d.unit(ship)).unrest = d.m.rules.unrest
			return nil
		},
		"a blockade": func(d *dock, _ world.UnitID) map[world.NationID]bool {
			if !d.e.SetBlockade(d.w, d.port, true) {
				d.Fatal("no blockade")
			}
			return nil
		},
		"the port of another": func(d *dock, _ world.UnitID) map[world.NationID]bool {
			d.conquer(d.port, d.england)
			return nil
		},
		"out at sea": func(d *dock, ship world.UnitID) map[world.NationID]bool {
			far := d.find(func(h world.Hex) bool { return d.w.Tile(h).Terrain.IsSea() && h.Distance(d.town) > 20 })
			if err := d.w.MoveUnit(ship, far); err != nil {
				d.Fatal(err)
			}
			return nil
		},
	} {
		d := newDock(t)
		ship := d.damaged("galleys", d.sea)
		d.give(d.nation, economy.Money, 1_000_000)
		insolvent := prepare(d, ship)
		money := d.has(d.nation, economy.Money)
		d.mend(d.sight(), insolvent)
		if d.strength(ship) != 5000 || d.has(d.nation, economy.Money) != money {
			t.Errorf("%s: strength %d", name, d.strength(ship))
		}
	}
}

// An ally's port serves too.
func TestRepairInAnAlliedPort(t *testing.T) {
	t.Parallel()
	d := newDock(t)
	ship, err := d.m.AddUnit(d.w, d.england, "galleys", d.sea)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.w.SetStrength(ship, 5000); err != nil {
		t.Fatal(err)
	}
	d.give(d.england, economy.Money, 1_000_000)
	sight := d.sight()
	sight.Allied = func(a, b world.NationID) bool { return a == d.england && b == d.nation }
	sight.Owner = func(_ world.NationID, id world.ProvinceID) (world.NationID, bool) {
		p, _ := d.w.Province(id)
		return p.Owner, true
	}
	d.mend(sight, nil)
	if d.strength(ship) != 5100 {
		t.Errorf("strength %d", d.strength(ship))
	}
	// Nor does the repair tell that the port is closed, which the nation may not know.
	d.e.SetBlockade(d.w, d.port, true)
	if d.e.SupplyBases(d.w)[d.port-1].Port {
		t.Fatal("the port is open")
	}
	d.mend(sight, nil)
	if d.strength(ship) != 5200 {
		t.Errorf("strength %d beside a closed port", d.strength(ship))
	}
}
