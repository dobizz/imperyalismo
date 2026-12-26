package world_test

import (
	"bytes"
	"encoding/binary"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// beforeMinors takes out of a state without minor nations what versions 12 and 14 say about each nation: that it is none.
func beforeMinors(w *world.World, data []byte) []byte { return withoutStatus(w, data, 0) }

// withoutStatus takes out the bytes about the status of each nation, except for the first ones.
func withoutStatus(w *world.World, data []byte, keep int) []byte {
	const status = 2 // Whether it is a minor nation, and whether it has fallen.
	data = slices.Clone(data)
	at := 0
	for n := range w.Nations() {
		key := append([]byte{byte(len(n.Key))}, n.Key...) //nolint:gosec // Keys are short.
		at += bytes.Index(data[at:], key) + len(key)
		_, size := binary.Uvarint(data[at:]) // The capital.
		data = slices.Delete(data, at+size+keep, at+size+status)
	}
	return data
}

// minorContent is the test world with two minor nations, whose keys come before and after all others.
func minorContent(t *testing.T) *content.Set {
	t.Helper()
	files := worldtest.Files()
	files["nations/minor.yaml"] = &fstest.MapFile{Data: []byte(`- {key: a_small, name: N, culture: test, sources: ["Test fixture, not a real source"], minor: true, capital: province_2_2, provinces: [province_2_2]}
- {key: z_small, name: N, culture: test, sources: ["Test fixture, not a real source"], minor: true, capital: province_3_1, provinces: [province_3_1, province_3_2]}
`)}
	return loadContent(t, files)
}

func TestMinorNationsTakePart(t *testing.T) {
	t.Parallel()
	w := newWorld(t, minorContent(t), []string{"nation_c", "nation_a"})
	var players, minors []string
	for n := range w.Players() {
		players = append(players, n.Key)
		if !w.IsPlayer(n.ID) || w.IsMinor(n.ID) || n.Minor {
			t.Errorf("%+v is no player", n)
		}
	}
	for n := range w.Minors() {
		minors = append(minors, n.Key)
		if w.IsPlayer(n.ID) || !w.IsMinor(n.ID) || !n.Minor {
			t.Errorf("%+v is no minor nation", n)
		}
		if p, _ := w.Province(n.Capital); p.Owner != n.ID {
			t.Errorf("the capital of %s belongs to %d", n.Key, p.Owner)
		}
	}
	if !slices.Equal(players, []string{"nation_a", "nation_c"}) || !slices.Equal(minors, []string{"a_small", "z_small"}) {
		t.Errorf("players %v and minor nations %v", players, minors)
	}
	// Those with a seat have the first IDs.
	if n, _ := w.Nation(3); n.Key != "a_small" || w.IsMinor(9) || w.IsPlayer(9) || w.IsMinor(0) || w.IsPlayer(0) {
		t.Errorf("nation 3 is %+v", n)
	}
	for n := range w.Minors() { // Stopping early is fine.
		if n.Key != "a_small" {
			t.Error(n)
		}
		break
	}
	if _, err := world.New(minorContent(t), []string{"nation_a", "z_small"}); err == nil || !strings.Contains(err.Error(), "which nobody can play") {
		t.Errorf("a seat for a minor nation: %v", err)
	}
}

func TestMinorNationsAreSaved(t *testing.T) {
	t.Parallel()
	set := minorContent(t)
	w := newWorld(t, set, []string{"nation_a"})
	data, err := kernel.EncodeState(newLoop(t, w))
	if err != nil {
		t.Fatal(err)
	}
	loop, err := kernel.DecodeState(data, world.Blank(set))
	if err != nil {
		t.Fatal(err)
	}
	if !loop.World().IsMinor(2) || loop.World().IsMinor(1) {
		t.Error("the marks are lost")
	}
	at := bytes.Index(data, []byte("a_small")) + len("a_small")
	_, size := binary.Uvarint(data[at:])
	data[at+size] = 0
	if _, err := kernel.DecodeState(data, world.Blank(set)); err == nil {
		t.Error("read a minor nation as another one")
	}
}
