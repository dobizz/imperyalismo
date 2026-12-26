package world

import (
	"errors"
	"fmt"
)

// ErrNoLand reports a province ID that is not a land province of the world.
var ErrNoLand = errors.New("no such land province")

// SetOwner gives a land province to a nation, or to nobody with 0. Whatever depends on the owner must be told:
// see State.Cede in package state, which is what the rules use.
func (w *World) SetOwner(id ProvinceID, owner NationID) error {
	p, ok := w.provinces.get(id)
	if !ok || p.Sea {
		return fmt.Errorf("set owner: %w: %d", ErrNoLand, id)
	}
	if _, ok := w.nations.get(owner); !ok && owner != 0 {
		return fmt.Errorf("set owner: %w: %d", ErrNoNation, owner)
	}
	i, _ := w.provinces.find(id)
	w.provinces.rows[i].Owner = owner
	return nil
}

// Holders appends the owner and the occupier of every province to two lists, by ID. It is for rules that look at all of
// them in every tick, which takes far longer with [World.Provinces].
func (w *World) Holders(owners, occupiers []NationID) (o, c []NationID) {
	for i := range w.provinces.rows {
		p := &w.provinces.rows[i]
		owners, occupiers = append(owners, p.Owner), append(occupiers, p.Occupier)
	}
	return owners, occupiers
}

// Lands returns how many provinces each nation owns, by ID. At 0 are those that nobody owns.
func (w *World) Lands() []int {
	lands := make([]int, w.nations.last+1)
	for i := range w.provinces.rows {
		lands[w.provinces.rows[i].Owner]++
	}
	return lands
}
