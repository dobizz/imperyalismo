package world

import "github.com/dobizz/imperyalismo/server/internal/sim/kernel"

// State passes the whole state to a coder, which hashes, saves or loads it. A new field of World
// gets a line here, and a new field of an entity a line in the function for that entity. A test
// fails until it does. Changing the lines changes the snapshot format: see SnapshotVersion.
func (w *World) State(c *kernel.Coder) {
	w.codeContent(c)
	for i := range w.tiles {
		codeTile(c, &w.tiles[i])
	}
	codeTable(c, &w.nations, codeNation)
	codeTable(c, &w.provinces, codeProvince)
	codeTable(c, &w.towns, codeTown)
	codeTable(c, &w.units, w.codeUnit)
	codeTable(c, &w.deposits, codeDeposit)
	if c.Reading() && c.Err() == nil {
		w.check(c)
	}
}

// StateAboard codes who is aboard which ship, which version 8 added. It is not a part of [World.State], so that
// the parts after it keep their places.
func (w *World) StateAboard(c *kernel.Coder) {
	type berth struct{ unit, ship UnitID }
	var aboard []berth
	for _, u := range w.units.rows {
		if u.Carrier != 0 {
			aboard = append(aboard, berth{u.ID, u.Carrier})
		}
	}
	kernel.CodeList(c, &aboard, func(c *kernel.Coder, b *berth) {
		kernel.CodeInt(c, &b.unit)
		kernel.CodeInt(c, &b.ship)
	})
	if !c.Reading() || c.Err() != nil {
		return
	}
	var previous UnitID
	for _, b := range aboard {
		i, ok := w.units.find(b.unit)
		ship, found := w.units.get(b.ship)
		if !ok || !found || b.unit <= previous || b.unit == b.ship ||
			w.units.rows[i].Owner != ship.Owner || w.units.rows[i].Hex != ship.Hex {
			c.Fail("unit %d cannot be aboard unit %d", b.unit, b.ship)
			return
		}
		previous = b.unit
		w.units.rows[i].Carrier = b.ship
	}
	for _, b := range aboard { // Once all are aboard, so that the order does not matter.
		if ship, _ := w.units.get(b.ship); ship.Carrier != 0 {
			c.Fail("unit %d is aboard a ship that is aboard", b.unit)
			return
		}
	}
}

func codeTile(c *kernel.Coder, t *Tile) {
	kernel.CodeInt(c, &t.Terrain)
	kernel.CodeInt(c, &t.Province)
}

func codeNation(c *kernel.Coder, n *Nation) {
	kernel.CodeInt(c, &n.ID)
	c.Text(&n.Key)
	kernel.CodeInt(c, &n.Capital)
	if c.Since(12) {
		c.Bool(&n.Minor)
	}
	if c.Since(14) {
		c.Bool(&n.Fallen)
	}
}

func codeProvince(c *kernel.Coder, p *Province) {
	kernel.CodeInt(c, &p.ID)
	c.Text(&p.Key)
	c.Bool(&p.Sea)
	kernel.CodeInt(c, &p.Owner)
	kernel.CodeInt(c, &p.Town)
}

func codeTown(c *kernel.Coder, t *Town) {
	kernel.CodeInt(c, &t.ID)
	kernel.CodeInt(c, &t.Province)
	codeHex(c, &t.Hex)
}

func (w *World) codeUnit(c *kernel.Coder, u *Unit) {
	kernel.CodeInt(c, &u.ID)
	kernel.CodeInt(c, &u.Owner)
	c.Text(&u.Type)
	codeHex(c, &u.Hex)
	if c.Since(2) {
		kernel.CodeInt(c, &u.Morale)
	} else {
		u.Morale = FullMorale
	}
	if c.Since(5) {
		kernel.CodeInt(c, &u.Strength)
		kernel.CodeInt(c, &u.FullStrength)
	} else {
		kind, _ := w.content.Units.Get(u.Type) // check refuses a unit of no type.
		u.FullStrength = fullStrength(kind)
		u.Strength = u.FullStrength
	}
}

func codeDeposit(c *kernel.Coder, d *Deposit) {
	kernel.CodeInt(c, &d.ID)
	c.Text(&d.Good)
	codeHex(c, &d.Hex)
	c.Bool(&d.Hidden)
}

func codeHex(c *kernel.Coder, h *Hex) {
	kernel.CodeInt(c, &h.col)
	kernel.CodeInt(c, &h.row)
	if c.Reading() && (h.col < 0 || h.col >= Width || h.row < 0 || h.row >= Height) {
		c.Fail("a hex is off the map")
	}
}

// codeContent codes which content the world was built from. The content itself is loaded separately.
func (w *World) codeContent(c *kernel.Coder) {
	hash := w.content.Hash
	c.Fixed(hash[:])
	if hash != w.content.Hash {
		c.Fail("the world was built from other content")
	}
}

func codeTable[K ~uint16 | ~uint32, E entity[K]](c *kernel.Coder, t *table[K, E], row func(*kernel.Coder, *E)) {
	kernel.CodeInt(c, &t.last)
	kernel.CodeList(c, &t.rows, row)
	if !c.Reading() {
		return
	}
	var previous K
	for _, e := range t.rows {
		if e.entityID() <= previous || e.entityID() > t.last {
			c.Fail("ID %d comes after %d in a table that ends at %d", e.entityID(), previous, t.last)
		}
		previous = e.entityID()
	}
}

// check looks for what other code relies on in a world that was read: every reference leads
// somewhere, so that no rule meets a missing entity.
func (w *World) check(c *kernel.Coder) {
	for i, t := range w.tiles {
		if _, ok := w.provinces.get(t.Province); !ok || t.Terrain == UnknownTerrain || t.Terrain >= TerrainCount {
			c.Fail("tile %d is not valid", i)
			return
		}
	}
	for _, n := range w.nations.rows {
		kind, known := w.content.Nations.Get(n.Key)
		if _, ok := w.provinces.get(n.Capital); !known || !ok || kind.Minor != n.Minor || n.Minor && n.Fallen {
			c.Fail("nation %d is not valid", n.ID)
		}
	}
	for _, p := range w.provinces.rows {
		_, known := w.content.Map.Get(p.Key)
		_, owned := w.nations.get(p.Owner)
		_, settled := w.towns.get(p.Town)
		if !known || !owned && p.Owner != 0 || settled == p.Sea {
			c.Fail("province %d is not valid", p.ID)
		}
	}
	for _, t := range w.towns.rows {
		if _, ok := w.provinces.get(t.Province); !ok {
			c.Fail("town %d is not valid", t.ID)
		}
	}
	for _, u := range w.units.rows {
		kind, known := w.content.Units.Get(u.Type)
		least := kernel.Quantity(0)
		if kind.Class != "" {
			least = 1
		}
		if _, ok := w.nations.get(u.Owner); !ok || !known || u.Morale < 0 || u.Morale > FullMorale ||
			u.Strength < least || u.Strength > u.FullStrength || u.FullStrength > least*MaxStrength {
			c.Fail("unit %d is not valid", u.ID)
		}
	}
	for _, d := range w.deposits.rows {
		if _, known := w.content.Goods.Get(d.Good); !known {
			c.Fail("deposit %d is not valid", d.ID)
		}
	}
}
