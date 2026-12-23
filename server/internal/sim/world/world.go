package world

import (
	"errors"
	"fmt"
	"iter"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// Zero is never the ID of an entity and means none: a province with owner 0 belongs to nobody.
type (
	// NationID identifies a [Nation].
	NationID uint32
	// ProvinceID identifies a [Province]. It is small to keep tiles compact, and large enough for
	// one province on every hex.
	ProvinceID uint16
	// TownID identifies a [Town].
	TownID uint32
	// UnitID identifies a [Unit].
	UnitID uint32
	// DepositID identifies a [Deposit].
	DepositID uint32
)

var (
	// ErrNoNation reports a nation ID that is not in the world.
	ErrNoNation = errors.New("no such nation")
	// ErrNoUnit reports a unit ID that is not in the world.
	ErrNoUnit = errors.New("no such unit")
	// ErrNoUnitType reports a unit type that is not in the content.
	ErrNoUnitType = errors.New("no such unit type")
)

// Tile is one hex of the map.
type Tile struct {
	Terrain  Terrain
	Province ProvinceID
}

// Nation is a nation that takes part in the match.
type Nation struct {
	ID NationID
	// Key is the key of its [content.Nation].
	Key     string
	Capital ProvinceID
}

// Province is an area of land, or a sea zone.
type Province struct {
	ID ProvinceID
	// Key is the key of its [content.Province].
	Key string
	Sea bool
	// Owner is 0 at sea and on land that no nation in the match owns.
	Owner NationID
	// Town is 0 at sea and set on land.
	Town TownID
}

// Town is the settlement of a land province.
type Town struct {
	ID       TownID
	Province ProvinceID
	Hex      Hex
}

// Unit is a military or civilian unit.
type Unit struct {
	ID    UnitID
	Owner NationID
	// Type is the key of its [content.Unit].
	Type string
	Hex  Hex
	// Morale is from 0 to [FullMorale]. The rules for it are in sim/military.
	Morale kernel.Quantity
}

// FullMorale is the morale of a new unit.
const FullMorale = kernel.One

// Deposit is a place where a good can be extracted that does not grow everywhere. A deposit of a staple
// is a start guarantee: it lets the staple be extracted on terrain that does not suit it.
type Deposit struct {
	ID DepositID
	// Good is the key of its [content.Good].
	Good string
	Hex  Hex
	// Hidden is set on minerals, which no nation knows of before it has prospected the hex.
	Hidden bool
}

func (d Deposit) entityID() DepositID   { return d.ID }
func (n Nation) entityID() NationID     { return n.ID }
func (p Province) entityID() ProvinceID { return p.ID }
func (t Town) entityID() TownID         { return t.ID }
func (u Unit) entityID() UnitID         { return u.ID }

// World is the state of one match. Create it with [New]. It is not safe for concurrent use.
//
// Methods return copies, so state changes only through the methods that say so. Iterators run in ID
// order and may be used while the world changes: entities removed before they are reached are
// skipped, and entities added during the loop are not visited.
type World struct {
	content   *content.Set
	tiles     [Width * Height]Tile // Row by row from the north, each from west to east.
	nations   table[NationID, Nation]
	provinces table[ProvinceID, Province]
	towns     table[TownID, Town]
	units     table[UnitID, Unit]
	deposits  table[DepositID, Deposit]
}

// Content returns the content that the world was built from. It must not be modified.
func (w *World) Content() *content.Set { return w.content }

// Tile returns the tile at a hex.
func (w *World) Tile(h Hex) Tile { return w.tiles[h.index()] }

// Nation returns a nation, and whether it exists.
func (w *World) Nation(id NationID) (Nation, bool) { return w.nations.get(id) }

// Nations iterates over the nations.
func (w *World) Nations() iter.Seq[Nation] { return w.nations.all() }

// Province returns a province, and whether it exists.
func (w *World) Province(id ProvinceID) (Province, bool) { return w.provinces.get(id) }

// Provinces iterates over the land provinces and sea zones.
func (w *World) Provinces() iter.Seq[Province] { return w.provinces.all() }

// Town returns a town, and whether it exists.
func (w *World) Town(id TownID) (Town, bool) { return w.towns.get(id) }

// Towns iterates over the towns.
func (w *World) Towns() iter.Seq[Town] { return w.towns.all() }

// Unit returns a unit, and whether it exists.
func (w *World) Unit(id UnitID) (Unit, bool) { return w.units.get(id) }

// Units iterates over the units.
func (w *World) Units() iter.Seq[Unit] { return w.units.all() }

// Deposit returns a deposit, and whether it exists.
func (w *World) Deposit(id DepositID) (Deposit, bool) { return w.deposits.get(id) }

// Deposits iterates over the deposits. The world has none before [World.PlaceDeposits].
func (w *World) Deposits() iter.Seq[Deposit] { return w.deposits.all() }

// AddUnit creates a unit with full morale and returns its new ID. It returns ErrNoNation or ErrNoUnitType if the
// owner or type does not exist. Whether the unit can stand on the hex is for the caller to check.
func (w *World) AddUnit(owner NationID, unitType string, at Hex) (UnitID, error) {
	if _, ok := w.nations.get(owner); !ok {
		return 0, fmt.Errorf("add unit: %w: %d", ErrNoNation, owner)
	}
	if _, ok := w.content.Units.Get(unitType); !ok {
		return 0, fmt.Errorf("add unit: %w: %q", ErrNoUnitType, unitType)
	}
	id, err := w.units.add(func(id UnitID) Unit {
		return Unit{ID: id, Owner: owner, Type: unitType, Hex: at, Morale: FullMorale}
	})
	if err != nil {
		return 0, fmt.Errorf("add unit: %w", err)
	}
	return id, nil
}

// MoveUnit puts a unit on a hex, or returns ErrNoUnit. The caller applies the rules of movement.
func (w *World) MoveUnit(id UnitID, to Hex) error {
	i, ok := w.units.find(id)
	if !ok {
		return fmt.Errorf("move unit: %w: %d", ErrNoUnit, id)
	}
	w.units.rows[i].Hex = to
	return nil
}

// SetMorale changes the morale of a unit, or returns ErrNoUnit. A value outside 0 to [FullMorale] counts as
// the nearest of the two.
func (w *World) SetMorale(id UnitID, morale kernel.Quantity) error {
	i, ok := w.units.find(id)
	if !ok {
		return fmt.Errorf("set morale: %w: %d", ErrNoUnit, id)
	}
	w.units.rows[i].Morale = min(max(morale, 0), FullMorale)
	return nil
}

// RemoveUnit deletes a unit for good, or returns ErrNoUnit. Its ID is not used again.
func (w *World) RemoveUnit(id UnitID) error {
	if !w.units.remove(id) {
		return fmt.Errorf("remove unit: %w: %d", ErrNoUnit, id)
	}
	return nil
}

// index returns the position of the hex when the map is read row by row.
func (h Hex) index() int { return h.row*Width + h.col }

// hexAtIndex is the reverse of index.
func hexAtIndex(i int) Hex { return Hex{col: i % Width, row: i / Width} }
