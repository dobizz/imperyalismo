package victory

import (
	"cmp"
	"errors"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is what the match keeps for the timeline of its results. See "What the results show" in
// docs/design/anti-cheat.md.

// Day is a day of real time, after which the totals are noted.
const Day = 24 * hour

// mostKept is how many of the newest days, and of the newest resolutions, an archive keeps. A timed match has fewer.
const mostKept = 60

// Total is the exact total score of a nation.
type Total struct {
	Nation world.NationID
	Points int64
}

// Totals are the exact total scores at the end of a day.
type Totals struct {
	Tick    kernel.Tick
	Nations []Total // By ID.
}

// Adoption is a resolution that a Congress adopted. It was public at once.
type Adoption struct {
	Tick kernel.Tick
	diplomacy.Resolution
}

// Archive keeps exact scores for the time after the match. They are secret until then. That is why they are not on the
// [Board], which is there to be shown, and why nothing hands the archive to vision. The zero value is that of a new match.
type Archive struct {
	days    []Totals   // The oldest first.
	adopted []Adoption // The oldest first.
}

// Note keeps the totals at the end of a day.
func (a *Archive) Note(tick kernel.Tick, scores []Score) {
	day := Totals{Tick: tick, Nations: make([]Total, 0, len(scores))}
	for _, s := range scores {
		day.Nations = append(day.Nations, Total{s.Nation, s.Total()})
	}
	slices.SortFunc(day.Nations, func(x, y Total) int { return cmp.Compare(x.Nation, y.Nation) })
	a.days = newest(append(a.days, day))
}

// Adopt keeps a resolution that was adopted.
func (a *Archive) Adopt(tick kernel.Tick, r diplomacy.Resolution) {
	a.adopted = newest(append(a.adopted, Adoption{tick, r}))
}

func newest[T any](list []T) []T { return slices.Delete(list, 0, max(0, len(list)-mostKept)) }

// Days returns the totals of the days, the oldest first. The caller must not modify them.
func (a *Archive) Days() []Totals { return a.days }

// Adopted returns the resolutions, the oldest first. The caller must not modify them.
func (a *Archive) Adopted() []Adoption { return a.adopted }

// State implements [kernel.Stateful], which version 18 of snapshots added. When reading, call [Archive.Validate] once the
// world is there too.
func (a *Archive) State(c *kernel.Coder) {
	kernel.CodeList(c, &a.days, func(c *kernel.Coder, d *Totals) {
		kernel.CodeInt(c, &d.Tick)
		kernel.CodeList(c, &d.Nations, func(c *kernel.Coder, x *Total) {
			kernel.CodeInt(c, &x.Nation)
			kernel.CodeInt(c, &x.Points)
		})
	})
	kernel.CodeList(c, &a.adopted, func(c *kernel.Coder, x *Adoption) {
		kernel.CodeInt(c, &x.Tick)
		kernel.CodeInt(c, &x.Kind)
		kernel.CodeInt(c, &x.Proposer)
		kernel.CodeInt(c, &x.Target)
		kernel.CodeInt(c, &x.Province)
	})
}

// ErrArchive reports scores and resolutions that cannot be.
var ErrArchive = errors.New("invalid archive")

// Validate checks what was read against the world.
func (a *Archive) Validate(w *world.World) error {
	if len(a.days) > mostKept || len(a.adopted) > mostKept {
		return ErrArchive
	}
	for i, d := range a.days {
		if d.Tick <= 0 || d.Tick%Day != 0 || i > 0 && a.days[i-1].Tick >= d.Tick {
			return ErrArchive
		}
		for j, x := range d.Nations {
			if !w.WasSeated(x.Nation) || j > 0 && d.Nations[j-1].Nation >= x.Nation || x.Points < 0 || x.Points > 3*MostPoints {
				return ErrArchive
			}
		}
	}
	for i, x := range a.adopted {
		if x.Tick <= 0 || i > 0 && a.adopted[i-1].Tick >= x.Tick || eventOf(x.Kind) == 0 ||
			!w.WasSeated(x.Proposer) || !w.WasSeated(x.Target) || x.Proposer == x.Target {
			return ErrArchive
		}
		if _, ok := w.Province(x.Province); ok != (x.Kind == diplomacy.ClaimResolution) {
			return ErrArchive
		}
	}
	return nil
}
