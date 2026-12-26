package diplomacy

import (
	"cmp"
	"errors"
	"iter"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrAnnexed reports annexed nations that cannot be.
var ErrAnnexed = errors.New("invalid annexed nations")

// Annexed is a nation that agreed to become a part of its overlord. All of it is public.
type Annexed struct {
	Nation, By world.NationID
	Tick       kernel.Tick
	// Since is the tick from which it was a vassal without a break.
	Since kernel.Tick
}

// Annals remembers the nations that were annexed. The zero value has none.
type Annals struct {
	list []Annexed // By nation.
}

func (a *Annals) find(nation world.NationID) (int, bool) {
	return slices.BinarySearchFunc(a.list, nation, func(x Annexed, n world.NationID) int { return cmp.Compare(x.Nation, n) })
}

// Record adds an annexed nation. A nation can be annexed only once.
func (a *Annals) Record(x Annexed) error {
	i, ok := a.find(x.Nation)
	if ok {
		return ErrAnnexed
	}
	a.list = slices.Insert(a.list, i, x)
	return nil
}

// Has reports whether a nation was annexed.
func (a *Annals) Has(nation world.NationID) bool {
	_, ok := a.find(nation)
	return ok
}

// All iterates over the annexed nations by ID.
func (a *Annals) All() iter.Seq[Annexed] { return slices.Values(a.list) }

// Len returns how many there are. It only grows.
func (a *Annals) Len() int { return len(a.list) }

// State implements [kernel.Stateful]. When reading, call [Annals.Validate] once the world is there too.
func (a *Annals) State(c *kernel.Coder) {
	kernel.CodeList(c, &a.list, func(c *kernel.Coder, x *Annexed) {
		kernel.CodeInt(c, &x.Nation)
		kernel.CodeInt(c, &x.By)
		kernel.CodeInt(c, &x.Tick)
		kernel.CodeInt(c, &x.Since)
	})
}

// Validate checks what was read against the world: an annexed nation has no land and no units.
func (a *Annals) Validate(w *world.World) error {
	for i, x := range a.list {
		if !w.WasSeated(x.Nation) || !w.WasSeated(x.By) || x.Nation == x.By || x.Since < 0 || x.Tick < x.Since ||
			i > 0 && a.list[i-1].Nation >= x.Nation {
			return ErrAnnexed
		}
	}
	for p := range w.Provinces() {
		if a.Has(p.Owner) {
			return ErrAnnexed
		}
	}
	for u := range w.Units() {
		if a.Has(u.Owner) {
			return ErrAnnexed
		}
	}
	return nil
}
