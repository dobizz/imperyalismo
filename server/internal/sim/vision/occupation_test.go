package vision

import (
	"errors"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

func occupy(t *testing.T, w *world.World, id world.ProvinceID, occupier world.NationID) {
	t.Helper()
	if err := w.Occupy(id, occupier, 1); err != nil {
		t.Fatal(err)
	}
}

// Who sees a town learns who occupies it, and remembers it as it was, as with the owner.
func TestOccupierIsSeenAndRemembered(t *testing.T) {
	w := worldtest.New()
	town := at(0, 22) // Of nation 2.
	id := w.Tile(town).Province
	scout := addUnit(t, w, 1, town)
	params := ranges(1)
	v := start(w, params)
	if got := v.KnownOccupier(1, id); got != 0 {
		t.Fatalf("occupied by %d", got)
	}
	occupy(t, w, id, 3)
	v.Update(1)
	if run := runAt(snapshot(t, v, 1), town); run.GetOwner() != "nation_b" || run.GetOccupier() != "nation_c" {
		t.Errorf("nation 1 has %v", run)
	}
	if run := runAt(snapshot(t, v, 1), at(1, 22)); run.GetOccupier() != "" {
		t.Errorf("a hex beside the town has %v", run)
	}
	moveUnit(t, w, scout, far)
	v.Update(2)
	occupy(t, w, id, 0)
	v.Update(3)
	if run := runAt(snapshot(t, v, 1), town); run.GetOccupier() != "nation_c" || run.GetVisible() {
		t.Errorf("nation 1 has %v, want what it saw", run)
	}
	if run := runAt(snapshot(t, v, 2), town); run.GetOccupier() != "" {
		t.Errorf("nation 2 has %v", run)
	}
	if v.KnownOccupier(1, id) != 3 || v.KnownOccupier(2, id) != 0 {
		t.Errorf("known: %d and %d", v.KnownOccupier(1, id), v.KnownOccupier(2, id))
	}
	for _, unknown := range []world.ProvinceID{0, 60_000} {
		if got := v.KnownOccupier(1, unknown); got != 0 {
			t.Errorf("province %d is occupied by %d", unknown, got)
		}
	}
	if v.KnownOccupier(0, id) != 0 || v.KnownOccupier(3, w.Tile(far).Province) != 0 {
		t.Error("somebody knows what it has not seen")
	}

	restored, err := Restore(w, params, v.AppendMemory(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(snapshot(t, restored, 1), snapshot(t, v, 1)) || restored.KnownOccupier(1, id) != 3 ||
		!slices.Equal(restored.AppendMemory(nil), v.AppendMemory(nil)) {
		t.Error("the occupation is forgotten")
	}

	// Seeing the town again, the nation learns that it is over.
	moveUnit(t, w, scout, town)
	v.Update(4)
	if run := runAt(snapshot(t, v, 1), town); run.GetOccupier() != "" || v.KnownOccupier(1, id) != 0 {
		t.Errorf("nation 1 has %v", run)
	}
}

// Memory of version 2 has no occupations, and damaged ones are refused.
func TestOccupationsInSavedMemory(t *testing.T) {
	w, err := world.New(worldtest.Content(), worldtest.Nations()[:1])
	if err != nil {
		t.Fatal(err)
	}
	var town world.Hex
	for x := range w.Towns() {
		town = x.Hex
		break
	}
	addUnit(t, w, 1, town)
	v := start(w, ranges(1))
	good := v.AppendMemory(nil)
	body := good[1 : len(good)-2] // Without the version and the numbers of occupations and entries, which are 0.

	old, err := Restore(w, ranges(1), append([]byte{oldestMemory}, body...))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(old.AppendMemory(nil), good) {
		t.Error("memory of version 2 is read otherwise")
	}
	// Version 3 has the occupations and no journal.
	if old, err = Restore(w, ranges(1), slices.Concat([]byte{3}, body, []byte{0})); err != nil || !slices.Equal(old.AppendMemory(nil), good) {
		t.Errorf("memory of version 3 is read otherwise: %v", err)
	}

	seen := uint64(indexOf(town)) //nolint:gosec // Not negative.
	for name, numbers := range map[string][]uint64{
		"not explored": {1, 0, 1},
		"no town":      {1, seen + 1, 1},
		"no occupier":  {1, seen, 0},
		"no nation":    {1, seen, 9},
		"twice":        {2, seen, 1, seen, 1},
		"cut off":      {2, seen, 1},
	} {
		data := slices.Concat([]byte{memoryVersion}, body, binaryNumbers(numbers...))
		if v, err := Restore(w, ranges(1), data); v != nil || !errors.Is(err, ErrMemory) {
			t.Errorf("%s: error %v", name, err)
		}
	}
}

// The holder of a town and each besieger learn how far a siege has got, each besieger only its own. Nobody else
// learns anything.
func TestSiegesAreForTheirSides(t *testing.T) {
	w := worldtest.New()
	id := w.Tile(at(0, 22)).Province // Of nation 2.
	sieges := &fakeSieges{
		{Province: id, Besieger: 1, Progress: 5, Needed: 9, Pace: 100},
		{Province: id, Besieger: 3, Progress: 1, Needed: 9, Pace: 25},
		{Province: 60_000, Besieger: 1},
	}
	v := start(w, ranges(1))
	v.books.Sieges = sieges
	besiegers := func(nation world.NationID) (list []string) {
		v.readSieges()
		for _, s := range snapshot(t, v, nation).GetSieges() {
			list = append(list, s.GetBesieger())
		}
		return list
	}
	for nation, want := range map[world.NationID][]string{1: {"nation_a"}, 2: {"nation_a", "nation_c"}, 3: {"nation_c"}, 4: nil} {
		if got := besiegers(nation); !slices.Equal(got, want) {
			t.Errorf("nation %d sees %v, want %v", nation, got, want)
		}
	}
	// The occupier holds the town now, and the owner besieges it like anybody else.
	occupy(t, w, id, 3)
	v.Update(1)
	*sieges = fakeSieges{{Province: id, Besieger: 2, Progress: 5, Needed: 9, Pace: 100}}
	for nation, want := range map[world.NationID][]string{1: nil, 2: {"nation_b"}, 3: {"nation_b"}} {
		if got := besiegers(nation); !slices.Equal(got, want) {
			t.Errorf("occupied: nation %d sees %v, want %v", nation, got, want)
		}
	}
}

// An ally of the holder or of a besieger sees who occupies the town, and is told nothing of the siege, nor is its journal.
func TestSiegesAreSecretToAllies(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	town := at(0, 22) // Of nation 2.
	id := w.Tile(town).Province
	occupy(t, w, id, 3)
	addUnit(t, w, 1, town)
	addUnit(t, w, 3, town)
	var l leagues
	l.set(3, 4, true) // With the holder.
	l.set(1, 5, true) // With a besieger.
	v := start(w, l.params(1))
	v.books.Sieges = &fakeSieges{
		{Province: id, Besieger: 1, Progress: 5, Needed: 9, Pace: 100}, {Province: id, Besieger: 2, Progress: 1, Needed: 9, Pace: 25},
	}
	feeds := map[world.NationID]*Feed{}
	for nation := world.NationID(1); nation <= 5; nation++ {
		feeds[nation], _ = v.Feed(nation)
		feeds[nation].Next()
	}
	v.Update(1)
	for nation, want := range map[world.NationID]int{1: 1, 2: 1, 3: 2, 4: 0, 5: 0} {
		if got := snapshot(t, v, nation).GetSieges(); len(got) != want {
			t.Errorf("nation %d sees %v, want %d", nation, got, want)
		}
		if got := feeds[nation].Next().GetViewDelta().GetSieges().GetSieges(); len(got) != want {
			t.Errorf("nation %d is sent %v, want %d", nation, got, want)
		}
		if run := runAt(snapshot(t, v, nation), town); nation != 2 && (!run.GetVisible() || run.GetOccupier() != "nation_c") {
			t.Errorf("nation %d has %v of the town, want the occupier", nation, run)
		}
	}
}

// The owner of a port and each blockader learn of a blockade, each blockader only of its own, whether there is a port or
// not. Nobody else learns anything.
func TestBlockadesAreForTheirSides(t *testing.T) {
	w := worldtest.New()
	id := w.Tile(at(0, 22)).Province // Of nation 2.
	blockades := &fakeBlockades{
		{Province: id, Blockader: 1, Port: true}, {Province: id, Blockader: 3, Port: true}, {Province: 60_000, Blockader: 1, Port: true},
	}
	v := start(w, ranges(1))
	v.books.Blockades = blockades
	blockaders := func(nation world.NationID) (list []string) {
		v.readBlockades()
		for _, b := range snapshot(t, v, nation).GetBlockades().GetBlockades() {
			list = append(list, b.GetBlockader())
		}
		return list
	}
	for nation, want := range map[world.NationID][]string{1: {"nation_a"}, 2: {"nation_a", "nation_c"}, 3: {"nation_c"}, 4: nil} {
		if got := blockaders(nation); !slices.Equal(got, want) {
			t.Errorf("nation %d sees %v, want %v", nation, got, want)
		}
	}
	*blockades = fakeBlockades{{Province: id, Blockader: 1}} // There is no port.
	for nation, want := range map[world.NationID][]string{1: {"nation_a"}, 2: nil, 3: nil} {
		if got := blockaders(nation); !slices.Equal(got, want) {
			t.Errorf("without a port: nation %d sees %v, want %v", nation, got, want)
		}
	}
	// The part is gone once it is empty, and a delta says so.
	before := v.nations[1].blockades
	*blockades = nil
	if blockaders(1); v.nations[1].blockades != nil {
		t.Error("an empty part stays")
	}
	if d := blockadesDelta(before, nil); d == nil || len(d.GetBlockades()) != 0 || blockadesDelta(before, before) != nil || blockadesDelta(nil, before) != before {
		t.Errorf("the delta is %v", d)
	}
}
