package world_test

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

func TestHoldersAndLands(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	var land []world.ProvinceID
	for p := range w.Provinces() {
		if !p.Sea {
			land = append(land, p.ID)
		}
	}
	if err := w.SetOwner(land[0], 2); err != nil {
		t.Fatal(err)
	}
	if err := w.Occupy(land[0], 1, 5); err != nil {
		t.Fatal(err)
	}
	owners, occupiers := w.Holders([]world.NationID{9}, nil)
	lands, i := make([]int, len(w.Lands())), 0
	for p := range w.Provinces() {
		if owners[i+1] != p.Owner || occupiers[i] != p.Occupier {
			t.Errorf("province %d is held by %d and %d, want %d and %d", p.ID, owners[i+1], occupiers[i], p.Owner, p.Occupier)
		}
		lands[p.Owner]++
		i++
	}
	if len(owners) != i+1 || owners[0] != 9 || len(occupiers) != i || occupiers[land[0]-1] != 1 {
		t.Errorf("owners %v, occupiers %v", owners, occupiers)
	}
	if got := w.Lands(); !slices.Equal(got, lands) || got[2] == 0 {
		t.Errorf("Lands() = %v, want %v", got, lands)
	}
}
