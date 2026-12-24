package world

import (
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// A town that has fallen to a siege is occupied. The province keeps its owner, and the occupier holds it. The
// rules of sieges are in sim/military, and what occupation does to the owner is with each rule.

// Holder returns who holds the town of the province: the occupier if there is one, and otherwise the owner.
func (p Province) Holder() NationID {
	if p.Occupier != 0 {
		return p.Occupier
	}
	return p.Owner
}

// Occupy makes a nation the occupier of a land province with an owner, from a tick on, or ends the occupation
// with 0, when the tick does not count. The owner cannot occupy its own province. It does not change what
// follows from the occupation: the rules do that.
func (w *World) Occupy(id ProvinceID, occupier NationID, since kernel.Tick) error {
	i, ok := w.provinces.find(id)
	if !ok || w.provinces.rows[i].Sea {
		return fmt.Errorf("occupy: %w: %d", ErrNoLand, id)
	}
	p := &w.provinces.rows[i]
	at, listed := slices.BinarySearch(w.occupied, id)
	if occupier == 0 {
		p.Occupier, p.Since = 0, 0
		if listed {
			w.occupied = slices.Delete(w.occupied, at, at+1)
		}
		return nil
	}
	if _, known := w.nations.get(occupier); !known || p.Owner == 0 || p.Owner == occupier {
		return fmt.Errorf("occupy province %d: %w: %d", id, ErrNoNation, occupier)
	}
	p.Occupier, p.Since = occupier, since
	if !listed {
		w.occupied = slices.Insert(w.occupied, at, id)
	}
	return nil
}

// Occupied returns the occupied provinces in the order of their IDs. The caller may change the slice.
func (w *World) Occupied() []ProvinceID { return slices.Clone(w.occupied) }

// occupation is how one occupied province is saved.
type occupation struct {
	province ProvinceID
	occupier NationID
	since    kernel.Tick
}

// StateOccupation codes which provinces are occupied, which version 8 of the state added. It is not a part of
// [World.State], so that the parts before it keep their places.
func (w *World) StateOccupation(c *kernel.Coder) {
	var list []occupation
	if !c.Reading() {
		for _, p := range w.provinces.rows {
			if p.Occupier != 0 || p.Since != 0 {
				list = append(list, occupation{p.ID, p.Occupier, p.Since})
			}
		}
	}
	var last ProvinceID
	kernel.CodeList(c, &list, func(c *kernel.Coder, o *occupation) {
		kernel.CodeInt(c, &o.province)
		kernel.CodeInt(c, &o.occupier)
		kernel.CodeInt(c, &o.since)
		if !c.Reading() || c.Err() != nil {
			return
		}
		if o.province <= last || o.occupier == 0 || o.since < 0 {
			c.Fail("an occupation is not valid")
		} else if err := w.Occupy(o.province, o.occupier, o.since); err != nil {
			c.Fail("%v", err)
		}
		last = o.province
	})
}
