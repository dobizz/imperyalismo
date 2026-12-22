package world

import (
	"errors"
	"math"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

func unitTable(t *testing.T, n int) *table[UnitID, Unit] {
	t.Helper()
	units := &table[UnitID, Unit]{}
	for range n {
		addRow(t, units)
	}
	return units
}

func addRow(t *testing.T, units *table[UnitID, Unit]) UnitID {
	t.Helper()
	id, err := units.add(func(id UnitID) Unit { return Unit{ID: id} })
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func rowIDs(units *table[UnitID, Unit]) []UnitID {
	var ids []UnitID
	for u := range units.all() {
		ids = append(ids, u.ID)
	}
	return ids
}

func TestTableNeverReusesIDs(t *testing.T) {
	units := unitTable(t, 3)
	for _, id := range []UnitID{3, 1} {
		if !units.remove(id) || units.remove(id) {
			t.Fatalf("removing row %d must work exactly once", id)
		}
	}
	if id := addRow(t, units); id != 4 {
		t.Errorf("new ID = %d, want 4", id)
	}
	if got, want := rowIDs(units), []UnitID{2, 4}; !slices.Equal(got, want) {
		t.Errorf("rows = %v, want %v", got, want)
	}
	for id, want := range map[UnitID]bool{0: false, 1: false, 2: true, 3: false, 4: true, 5: false} {
		if u, ok := units.get(id); ok != want || (ok && u.ID != id) || (!ok && u != Unit{}) {
			t.Errorf("get(%d) = %v, %v; want found %v", id, u, ok, want)
		}
	}
}

func TestTableRunsOutOfIDs(t *testing.T) {
	units := newTable[UnitID]([]Unit{{ID: math.MaxUint32}})
	for range 2 {
		id, err := units.add(func(id UnitID) Unit { return Unit{ID: id} })
		if id != 0 || !errors.Is(err, ErrIDsUsedUp) {
			t.Fatalf("add = %d, %v; want ErrIDsUsedUp", id, err)
		}
	}
	if got := rowIDs(&units); len(got) != 1 {
		t.Errorf("rows = %v, want one", got)
	}
	w := &World{content: testContent(t), units: units, nations: newTable[NationID]([]Nation{{ID: 1}})}
	if _, err := w.AddUnit(1, "u", Hex{}); !errors.Is(err, ErrIDsUsedUp) {
		t.Errorf("AddUnit error = %v, want ErrIDsUsedUp", err)
	}
}

func TestTableChangedWhileIterating(t *testing.T) {
	tests := []struct {
		name    string
		removed []UnitID // Removed while visiting row 3.
		want    []UnitID
	}{
		{"nothing", nil, []UnitID{1, 2, 3, 4, 5}},
		{"itself", []UnitID{3}, []UnitID{1, 2, 3, 4, 5}},
		{"earlier", []UnitID{1}, []UnitID{1, 2, 3, 4, 5}},
		{"all earlier", []UnitID{1, 2}, []UnitID{1, 2, 3, 4, 5}},
		{"later", []UnitID{4}, []UnitID{1, 2, 3, 5}},
		{"earlier, itself and later", []UnitID{2, 3, 4}, []UnitID{1, 2, 3, 5}},
		{"itself and all later", []UnitID{3, 4, 5}, []UnitID{1, 2, 3}},
		{"everything", []UnitID{1, 2, 3, 4, 5}, []UnitID{1, 2, 3}},
	}
	for _, tt := range tests {
		units := unitTable(t, 5)
		var got []UnitID
		for u := range units.all() {
			got = append(got, u.ID)
			if u.ID == 3 {
				addRow(t, units)
				for _, id := range tt.removed {
					units.remove(id)
				}
			}
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: visited %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestTableIterationStops(t *testing.T) {
	for u := range unitTable(t, 3).all() {
		if u.ID == 2 {
			return
		}
	}
	t.Error("row 2 was not visited")
}

// Load rejects an unknown letter, but the world must not trust that both know the same ones.
func TestUnknownTerrainLetter(t *testing.T) {
	w, problems := &World{}, &Error{}
	w.addTiles([]Province{{ID: 1, Key: "a"}}, content.TileRun{Row: 2, Col: 5, Terrain: "px"}, problems)
	if want := []string{`row 2, column 6: unknown terrain letter 'x'`}; !slices.Equal(problems.Problems, want) {
		t.Errorf("problems = %q, want %q", problems.Problems, want)
	}
}

// unitFiles has one unit type, u.
var unitFiles = fstest.MapFS{"units/u.yaml": {Data: []byte("- {key: u, name: U}\n")}}

func testContent(t *testing.T) *content.Set {
	t.Helper()
	set, err := content.Load(unitFiles)
	if err != nil {
		t.Fatal(err)
	}
	return set
}
