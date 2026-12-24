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
