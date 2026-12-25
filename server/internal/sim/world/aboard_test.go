package world_test

import (
	"errors"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// whole codes all of a world, with the occupations and who is aboard, which the whole state of a match codes apart
// from the rest.
type whole struct{ *world.World }

func (w whole) State(c *kernel.Coder) {
	w.World.State(c)
	w.StateOccupation(c)
	w.StateAboard(c)
}

const shipType = "test_ship"

func shipContent(t *testing.T) *content.Set {
	t.Helper()
	files := worldtest.Files()
	ship := *files["units/test.yaml"]
	ship.Data = []byte("- {key: " + shipType + `, name: Test Ship, class: navy, cost: {money: 1},
  population: 1, recruit_time: 1, upkeep: 1, food: 1, speed: 1, vision: 1, strength: 1, carries: 2}
`)
	files["units/ship.yaml"] = &ship
	even := *files["units/test.yaml"]
	even.Data = []byte("- {key: matchup_navy_navy, value: 101}\n")
	files["balance/ship.yaml"] = &even
	set, err := content.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// harbour is a world with a ship, a second one and two units of its nation next to it, and a unit of another.
type harbour struct {
	set                                *content.Set
	w                                  *world.World
	ship, second, first, last, foreign world.UnitID
}

func newHarbour(t *testing.T) harbour {
	t.Helper()
	h := harbour{set: shipContent(t)}
	w, err := world.New(h.set, worldtest.Nations())
	if err != nil {
		t.Fatal(err)
	}
	h.w = w
	add := func(owner world.NationID, kind string, hex world.Hex) world.UnitID {
		id, err := w.AddUnit(owner, kind, hex)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	h.first = add(1, worldtest.UnitType, at(5, 20))
	h.ship = add(1, shipType, at(6, 20))
	h.last = add(1, worldtest.UnitType, at(5, 20))
	h.second = add(1, shipType, at(6, 20))
	h.foreign = add(2, worldtest.UnitType, at(6, 20))
	return h
}

func board(t *testing.T, w *world.World, unit, ship world.UnitID) {
	t.Helper()
	if err := w.Board(unit, ship); err != nil {
		t.Fatal(err)
	}
}

func TestAboardMovesAndSinksWithTheShip(t *testing.T) {
	t.Parallel()
	h := newHarbour(t)
	w := h.w
	board(t, w, h.first, h.ship)
	board(t, w, h.last, h.ship)
	if err := w.MoveUnit(h.ship, at(7, 20)); err != nil {
		t.Fatal(err)
	}
	if u, _ := w.Unit(h.first); u.Carrier != h.ship || u.Hex != at(7, 20) {
		t.Errorf("a passenger is %+v", u)
	}
	if err := w.Land(h.first, at(5, 20)); err != nil {
		t.Fatal(err)
	}
	if u, _ := w.Unit(h.first); u.Carrier != 0 || u.Hex != at(5, 20) {
		t.Errorf("after landing it is %+v", u)
	}
	if err := w.RemoveUnit(h.ship); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.Unit(h.last); ok {
		t.Error("a passenger outlived its ship")
	}
	if _, ok := w.Unit(h.first); !ok {
		t.Error("a unit that had landed went down with the ship")
	}
	for name, err := range map[string]error{
		"no unit":  w.Board(99, h.second),
		"no ship":  w.Board(h.first, h.ship),
		"no lands": w.Land(99, at(5, 20)),
	} {
		if !errors.Is(err, world.ErrNoUnit) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWhoIsAboardIsSavedAndChecked(t *testing.T) {
	t.Parallel()
	read := func(h harbour, damage func([]byte)) (*world.World, error) {
		loop, err := kernel.NewLoop([]byte("sixteen byte seed"), whole{h.w})
		if err != nil {
			t.Fatal(err)
		}
		data, err := kernel.EncodeState(loop)
		if err != nil {
			t.Fatal(err)
		}
		if damage != nil {
			damage(data)
		}
		got, err := kernel.DecodeState(data, whole{world.Blank(h.set)})
		if err != nil {
			return nil, err
		}
		return got.World().World, nil
	}

	h := newHarbour(t)
	board(t, h.w, h.first, h.ship)
	board(t, h.w, h.last, h.ship)
	w, err := read(h, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []world.UnitID{h.first, h.last} {
		if u, _ := w.Unit(id); u.Carrier != h.ship {
			t.Errorf("read %+v, want it aboard", u)
		}
	}

	for name, spoil := range map[string]func(h harbour){
		"of another nation": func(h harbour) { board(t, h.w, h.foreign, h.ship) },
		"itself":            func(h harbour) { board(t, h.w, h.ship, h.ship) },
		"on a ship that is aboard": func(h harbour) {
			board(t, h.w, h.ship, h.second)
			board(t, h.w, h.first, h.ship)
		},
		"elsewhere": func(h harbour) {
			board(t, h.w, h.first, h.ship)
			if err := h.w.MoveUnit(h.first, at(5, 20)); err != nil {
				t.Fatal(err)
			}
		},
	} {
		h := newHarbour(t)
		spoil(h)
		if _, err := read(h, nil); !errors.Is(err, kernel.ErrEncoding) {
			t.Errorf("read a unit aboard %s: %v", name, err)
		}
	}

	// The ship of the only berth is the last number.
	h = newHarbour(t)
	board(t, h.w, h.first, h.ship)
	if _, err := read(h, func(data []byte) { data[len(data)-1] = 99 }); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("read a unit aboard a ship that there is not: %v", err)
	}
}

func TestSetUnitOwner(t *testing.T) {
	h := newHarbour(t)
	board(t, h.w, h.first, h.ship)
	for _, id := range []world.UnitID{h.first, h.ship} {
		if err := h.w.SetUnitOwner(id, 2); err != nil {
			t.Fatal(err)
		}
	}
	first, _ := h.w.Unit(h.first)
	ship, _ := h.w.Unit(h.ship)
	last, _ := h.w.Unit(h.last)
	if first.Owner != 2 || first.Carrier != h.ship || ship.Owner != 2 || last.Owner != 1 {
		t.Errorf("%+v, %+v, %+v", first, ship, last)
	}
	if err := h.w.SetUnitOwner(99, 2); !errors.Is(err, world.ErrNoUnit) {
		t.Errorf("a missing unit: %v", err)
	}
	for _, nobody := range []world.NationID{0, 99} {
		if err := h.w.SetUnitOwner(h.last, nobody); !errors.Is(err, world.ErrNoNation) {
			t.Errorf("a missing nation: %v", err)
		}
	}
}
