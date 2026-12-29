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

// Nation is a nation in the match: one with a seat, or a minor nation.
type Nation struct {
	ID NationID
	// Key is the key of its [content.Nation].
	Key string
	// Capital can be a province that the nation has lost, until it has moved it.
	Capital ProvinceID
	// Minor marks a nation that never had a seat, see [content.Nation].
	Minor bool
	// Fallen marks one that had a seat, lost the game with land left, and is a minor nation since then.
	Fallen bool
}

func (n Nation) isMinor() bool { return n.Minor || n.Fallen }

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
	// Occupier holds the town in place of the owner since the tick Since, after a siege. Both are 0 for a
	// province that is not occupied. See [World.Occupy].
	Occupier NationID
	Since    kernel.Tick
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
	// Strength is what is left of FullStrength, the strength that the unit had when it was new. A military unit
	// has at least 1 of it, because it is removed at 0. A civilian has none of either.
	Strength, FullStrength kernel.Quantity
	// Carrier is the ship that the unit is aboard, or 0. Such a unit is on the hex of the ship, see [World.Board].
	// It is saved by [World.StateAboard] and not with the unit.
	Carrier UnitID
}

// Quarters returns how many quarters of its full strength a unit has left, rounded up: 1 to 4, or 0 for a
// civilian. It is all that others learn about its strength.
func (u Unit) Quarters() uint32 {
	if u.FullStrength <= 0 {
		return 0
	}
	return uint32((4*u.Strength + u.FullStrength - 1) / u.FullStrength) //nolint:gosec // At most 4.
}

// FullMorale is the morale of a new unit.
const FullMorale = kernel.One

// MaxStrength is the most strength that a unit can have. It leaves room for the arithmetic of combat, and is
// far more than any unit has.
const MaxStrength = 1000 * kernel.One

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
	// occupied lists the occupied provinces in ascending order. It follows from the provinces.
	occupied []ProvinceID
}

// Content returns the content that the world was built from. It must not be modified.
func (w *World) Content() *content.Set { return w.content }

// Tile returns the tile at a hex.
func (w *World) Tile(h Hex) Tile { return w.tiles[h.index()] }

// Nation returns a nation, and whether it exists.
func (w *World) Nation(id NationID) (Nation, bool) { return w.nations.get(id) }

// Nations iterates over the nations.
func (w *World) Nations() iter.Seq[Nation] { return w.nations.all() }

// Players iterates over the nations that have a seat and did not become minor ones.
func (w *World) Players() iter.Seq[Nation] {
	return w.nationsThat(func(n Nation) bool { return !n.isMinor() })
}

// Minors iterates over the minor nations, with those that became one.
func (w *World) Minors() iter.Seq[Nation] { return w.nationsThat(Nation.isMinor) }

// Seated iterates over the nations that had a seat at the start. They stay the same for the whole match, so what is
// kept for each player is kept by them.
func (w *World) Seated() iter.Seq[Nation] {
	return w.nationsThat(func(n Nation) bool { return !n.Minor })
}

func (w *World) nationsThat(are func(Nation) bool) iter.Seq[Nation] {
	return func(yield func(Nation) bool) {
		for _, n := range w.nations.rows {
			if are(n) && !yield(n) {
				return
			}
		}
	}
}

// IsMinor reports whether a nation exists and is a minor one.
func (w *World) IsMinor(id NationID) bool {
	n, ok := w.nations.get(id)
	return ok && n.isMinor()
}

// IsPlayer reports whether a nation exists, has a seat and is no minor nation.
func (w *World) IsPlayer(id NationID) bool {
	n, ok := w.nations.get(id)
	return ok && !n.isMinor()
}

// WasSeated reports whether a nation exists and had a seat at the start.
func (w *World) WasSeated(id NationID) bool {
	n, ok := w.nations.get(id)
	return ok && !n.Minor
}

// Fall makes a nation with a seat a minor one, for good. What follows from that is for the rules: use State.fall in
// package state.
func (w *World) Fall(id NationID) error {
	i, ok := w.nations.find(id)
	if !ok || w.nations.rows[i].isMinor() {
		return fmt.Errorf("fall of nation %d: %w", id, ErrNoNation)
	}
	w.nations.rows[i].Fallen = true
	return nil
}

// SetCapital makes a land province the capital of a nation. Whether it may be is for the rules: see economy.Economy.
func (w *World) SetCapital(id NationID, capital ProvinceID) error {
	i, ok := w.nations.find(id)
	if !ok {
		return fmt.Errorf("move the capital of nation %d: %w", id, ErrNoNation)
	}
	if p, ok := w.provinces.get(capital); !ok || p.Sea {
		return fmt.Errorf("move the capital of nation %d to province %d: %w", id, capital, ErrNoLand)
	}
	w.nations.rows[i].Capital = capital
	return nil
}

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

// AddUnit creates a unit with full morale and the strength in the content, and returns its new ID. Technologies
// can make it stronger: see military.Military.AddUnit, which is what the rules use. It returns ErrNoNation or
// ErrNoUnitType if the owner or type does not exist. Whether the unit can stand on the hex is for the caller to check.
func (w *World) AddUnit(owner NationID, unitType string, at Hex) (UnitID, error) {
	if _, ok := w.nations.get(owner); !ok {
		return 0, fmt.Errorf("add unit: %w: %d", ErrNoNation, owner)
	}
	kind, ok := w.content.Units.Get(unitType)
	if !ok {
		return 0, fmt.Errorf("add unit: %w: %q", ErrNoUnitType, unitType)
	}
	id, err := w.units.add(func(id UnitID) Unit {
		strength := fullStrength(kind)
		return Unit{
			ID: id, Owner: owner, Type: unitType, Hex: at, Morale: FullMorale, Strength: strength, FullStrength: strength,
		}
	})
	if err != nil {
		return 0, fmt.Errorf("add unit: %w", err)
	}
	return id, nil
}

// MoveUnit puts a unit on a hex, or returns ErrNoUnit. Who is aboard it comes along. The caller applies the
// rules of movement.
func (w *World) MoveUnit(id UnitID, to Hex) error {
	i, ok := w.units.find(id)
	if !ok {
		return fmt.Errorf("move unit: %w: %d", ErrNoUnit, id)
	}
	w.units.rows[i].Hex = to
	if w.carries(w.units.rows[i]) {
		for j := range w.units.rows {
			if w.units.rows[j].Carrier == id {
				w.units.rows[j].Hex = to
			}
		}
	}
	return nil
}

// carries reports whether units can be aboard a unit.
func (w *World) carries(u Unit) bool {
	kind, ok := w.content.Units.Get(u.Type)
	return ok && kind.Carries > 0
}

// Board puts a unit aboard a ship, or returns ErrNoUnit. It is then on the hex of the ship, and moves with it.
// The caller applies the rules of who may board.
func (w *World) Board(id, ship UnitID) error {
	i, ok := w.units.find(id)
	at, found := w.units.get(ship)
	if !ok || !found {
		return fmt.Errorf("board: %w: %d on %d", ErrNoUnit, id, ship)
	}
	w.units.rows[i].Carrier, w.units.rows[i].Hex = ship, at.Hex
	return nil
}

// Land puts a unit that is aboard on a hex, or returns ErrNoUnit.
func (w *World) Land(id UnitID, at Hex) error {
	i, ok := w.units.find(id)
	if !ok {
		return fmt.Errorf("land: %w: %d", ErrNoUnit, id)
	}
	w.units.rows[i].Carrier, w.units.rows[i].Hex = 0, at
	return nil
}

// SetUnitOwner gives a unit to another nation, or returns ErrNoUnit. The caller does the same for all who are aboard.
func (w *World) SetUnitOwner(id UnitID, owner NationID) error {
	i, ok := w.units.find(id)
	if !ok {
		return fmt.Errorf("give unit: %w: %d", ErrNoUnit, id)
	}
	if _, known := w.Nation(owner); !known {
		return fmt.Errorf("give unit to %d: %w", owner, ErrNoNation)
	}
	w.units.rows[i].Owner = owner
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

// SetStrength changes the strength of a unit, or returns ErrNoUnit. A value outside 0 to its full strength counts
// as the nearest of the two. The caller removes a unit that has none left.
func (w *World) SetStrength(id UnitID, strength kernel.Quantity) error {
	i, ok := w.units.find(id)
	if !ok {
		return fmt.Errorf("set strength: %w: %d", ErrNoUnit, id)
	}
	u := &w.units.rows[i]
	u.Strength = min(max(strength, 0), u.FullStrength)
	return nil
}

// SetFullStrength makes a unit as good as new with another full strength, or returns ErrNoUnit. More than
// [MaxStrength] counts as that.
func (w *World) SetFullStrength(id UnitID, strength kernel.Quantity) error {
	i, ok := w.units.find(id)
	if !ok {
		return fmt.Errorf("set full strength: %w: %d", ErrNoUnit, id)
	}
	u := &w.units.rows[i]
	u.FullStrength = min(max(strength, 0), MaxStrength)
	u.Strength = u.FullStrength
	return nil
}

// fullStrength returns the strength of a new unit without technologies.
func fullStrength(kind content.Unit) kernel.Quantity {
	if kind.Class == "" {
		return 0
	}
	return min(kernel.Quantity(kind.Strength), MaxStrength)
}

// RemoveUnit deletes a unit for good, or returns ErrNoUnit. Its ID is not used again. A ship takes all who are
// aboard it with it.
func (w *World) RemoveUnit(id UnitID) error {
	u, ok := w.units.get(id)
	if !ok {
		return fmt.Errorf("remove unit: %w: %d", ErrNoUnit, id)
	}
	w.units.remove(id)
	if w.carries(u) {
		var aboard []UnitID
		for _, x := range w.units.rows {
			if x.Carrier == id {
				aboard = append(aboard, x.ID)
			}
		}
		for _, x := range aboard {
			w.units.remove(x)
		}
	}
	return nil
}

// index returns the position of the hex when the map is read row by row.
func (h Hex) index() int { return h.row*Width + h.col }

// hexAtIndex is the reverse of index.
func hexAtIndex(i int) Hex { return Hex{col: i % Width, row: i / Width} }
