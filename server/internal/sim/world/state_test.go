package world_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

func newLoop(t testing.TB, w *world.World, systems ...kernel.System[*world.World]) *kernel.Loop[*world.World] {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), w, systems...)
	if err != nil {
		t.Fatal(err)
	}
	return loop
}

func hash(t testing.TB, loop *kernel.Loop[*world.World]) kernel.Hash {
	t.Helper()
	h, err := kernel.HashState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// If this fails, somebody added a field to the state. Add it to state.go, next to the others.
func TestEveryFieldIsEncoded(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	addUnit(t, w, 1, at(0, 20))
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), whole{w})
	if err != nil {
		t.Fatal(err)
	}
	encode := func() []byte {
		h, err := kernel.HashState(loop)
		if err != nil {
			t.Fatal(err)
		}
		return h[:]
	}
	// The content is covered by its hash, which TestHashCoversTheContent checks.
	// The occupied provinces follow from the provinces.
	for _, path := range kerneltest.Unencoded(w, encode, "World.content", "World.occupied", "World.occupied[0]") {
		t.Errorf("%s is not encoded", path)
	}
}

type occupations struct{ w *world.World }

func (o occupations) State(c *kernel.Coder) { o.w.StateOccupation(c) }

func newOccupationLoop(t testing.TB, w *world.World) *kernel.Loop[occupations] {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), occupations{w})
	if err != nil {
		t.Fatal(err)
	}
	return loop
}

func TestHashCoversTheContent(t *testing.T) {
	t.Parallel()
	other := *worldtest.Content()
	other.Hash[0]++
	w, err := world.New(&other, worldtest.Nations())
	if err != nil {
		t.Fatal(err)
	}
	if hash(t, newLoop(t, w)) == hash(t, newLoop(t, worldtest.New())) {
		t.Error("worlds from different content have the same hash")
	}
}

func BenchmarkHashState(b *testing.B) {
	loop := newLoop(b, worldtest.New())
	for b.Loop() {
		hash(b, loop)
	}
}

// Version 1 had no morale. Its units start with all of it.
func TestReadsUnitsOfVersion1(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	id := addUnit(t, w, 1, at(0, 20))
	encode := func(morale kernel.Quantity) []byte {
		if err := w.SetMorale(id, morale); err != nil {
			t.Fatal(err)
		}
		data, err := kernel.EncodeState(newLoop(t, w))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	data, other := encode(world.FullMorale), encode(world.FullMorale-1)
	start := 0
	for data[start] == other[start] {
		start++
	}
	const length = 2 + 2 // Of both numbers, of which only the first byte differs, and of no strength, which came later.
	if !bytes.Equal(data[start+1:], other[start+1:]) {
		t.Fatal("this test no longer knows where the morale is")
	}
	old := slices.Delete(slices.Clone(data), start, start+length)
	loop, err := kernel.DecodeOldState(1, beforeMinors(w, old), world.Blank(worldtest.Content()))
	if err != nil {
		t.Fatal(err)
	}
	if u, ok := loop.World().Unit(id); !ok || u.Morale != world.FullMorale {
		t.Errorf("unit %+v, want full morale", u)
	}
}

// Before version 5 units had no strength. Theirs is then that of a new unit.
func TestStrengthOfOlderVersions(t *testing.T) {
	t.Parallel()
	files := worldtest.Files()
	files["units/test.yaml"].Data = []byte("- {key: " + worldtest.UnitType + `, name: Test Unit, class: infantry, cost: {money: 1},
  population: 1, recruit_time: 1, upkeep: 1, food: 1, speed: 1, vision: 1, strength: 5000}
`)
	files["balance/test.yaml"] = &fstest.MapFile{Data: []byte("- {key: matchup_infantry_infantry, value: 101}\n")}
	set, err := content.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.New(set, worldtest.Nations())
	if err != nil {
		t.Fatal(err)
	}
	id := addUnit(t, w, 1, at(0, 20))
	if u, _ := w.Unit(id); u.Strength != 5000 || u.FullStrength != 5000 {
		t.Fatalf("a new unit is %+v", u)
	}
	encode := func(strength kernel.Quantity) []byte {
		if err := w.SetStrength(id, strength); err != nil {
			t.Fatal(err)
		}
		data, err := kernel.EncodeState(newLoop(t, w))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	data, other := encode(4000), encode(4001)
	start := 0
	for data[start] == other[start] {
		start++
	}
	const length = 2 + 2 // Of the strength and the full strength.
	loop, err := kernel.DecodeOldState(4, beforeMinors(w, slices.Delete(slices.Clone(data), start, start+length)), world.Blank(set))
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := loop.World().Unit(id); u.Strength != 5000 || u.FullStrength != 5000 {
		t.Errorf("read %+v, want full strength", u)
	}
	// No military unit is without strength, and none has more than its full strength.
	if loop, err = kernel.DecodeState(data, world.Blank(set)); err != nil {
		t.Fatal(err)
	}
	if u, _ := loop.World().Unit(id); u.Strength != 4000 || u.FullStrength != 5000 {
		t.Errorf("read %+v", u)
	}
	if _, err := kernel.DecodeState(encode(0), world.Blank(set)); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("read a unit without strength: %v", err)
	}
	full := encode(5000)
	copy(full[start:], full[start+2:start+4])
	full[start+2]-- // Now the full strength is a little less.
	full[start+2]--
	if _, err := kernel.DecodeState(full, world.Blank(set)); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("read a unit with too much strength: %v", err)
	}
}

func TestSetOwner(t *testing.T) {
	w, err := world.New(worldtest.Content(), []string{worldtest.Nations()[0]})
	if err != nil {
		t.Fatal(err)
	}
	var land, sea world.ProvinceID
	for p := range w.Provinces() {
		if p.Sea {
			sea = p.ID
		} else {
			land = p.ID
		}
	}
	for _, owner := range []world.NationID{1, 0} {
		if err := w.SetOwner(land, owner); err != nil {
			t.Fatal(err)
		}
		if p, _ := w.Province(land); p.Owner != owner {
			t.Errorf("owner %d, want %d", p.Owner, owner)
		}
	}
	for name, got := range map[string]error{"a sea zone": w.SetOwner(sea, 1), "nothing": w.SetOwner(0, 1)} {
		if !errors.Is(got, world.ErrNoLand) {
			t.Errorf("%s: %v", name, got)
		}
	}
	if err := w.SetOwner(land, 99); !errors.Is(err, world.ErrNoNation) {
		t.Errorf("an unknown nation: %v", err)
	}
}

func TestSetCapital(t *testing.T) {
	w, err := world.New(worldtest.Content(), worldtest.Nations())
	if err != nil {
		t.Fatal(err)
	}
	var sea, land world.ProvinceID
	n, _ := w.Nation(1)
	for p := range w.Provinces() {
		if p.Sea {
			sea = p.ID
		} else if p.ID != n.Capital {
			land = p.ID
		}
	}
	other, _ := w.Nation(2)
	if err := w.SetCapital(1, land); err != nil {
		t.Fatal(err)
	}
	if n, _ := w.Nation(1); n.Capital != land {
		t.Errorf("the capital is %d, want %d", n.Capital, land)
	}
	if n, _ := w.Nation(2); n.Capital != other.Capital {
		t.Error("another nation has another capital")
	}
	for name, got := range map[string]error{"a sea zone": w.SetCapital(1, sea), "nothing": w.SetCapital(1, 0)} {
		if !errors.Is(got, world.ErrNoLand) {
			t.Errorf("%s: %v", name, got)
		}
	}
	if err := w.SetCapital(99, land); !errors.Is(err, world.ErrNoNation) {
		t.Errorf("an unknown nation: %v", err)
	}
}
