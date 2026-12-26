package victory

import (
	"cmp"
	"errors"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is what players learn of the scores while the match runs. See "What the scores show" in
// docs/design/anti-cheat.md.

const hour = kernel.Tick(kernel.Governance)

// Band is a rough score in a category. Snapshots and the protocol hold these numbers.
type Band uint8

// The bands, from the lowest score to the highest.
const (
	noBand Band = iota
	Trailing
	Weak
	Average
	Strong
	Leading
	bandEnd
)

const bandCount = int(bandEnd) - 1

// band returns the band that points are in.
func (r *Rules) band(points int64) Band {
	b := Trailing
	for _, limit := range r.limits {
		if points >= limit {
			b++
		}
	}
	return b
}

// Bands is how a nation does, roughly.
type Bands struct {
	Nation                       world.NationID
	Economy, Diplomacy, Military Band
}

// Sample is how the nations did at a tick.
type Sample struct {
	Tick    kernel.Tick
	Nations []Bands // By ID.
}

// mostSeasons is how many of the newest seasons players see.
const mostSeasons = 12

// Season is the order in which the nations stood when a season ended.
type Season struct {
	Tick kernel.Tick
	// Number counts the seasons of the match from 1. It follows from the tick.
	Number int64
	// Order has the best nation first. No two share a place.
	Order []world.NationID
}

// Board remembers the bands of the last hours and the seasons, because players see them only later. It keeps no exact
// score, so that none can leave it. Create it with [NewBoard].
type Board struct {
	rules   *Rules
	samples []Sample // The oldest first. All are from full hours.
	// seasons are the ones that players see and at most one that waits, the oldest first. The one that waits is secret, so
	// only [Board.Seasons] hands them out.
	seasons []Season
}

// NewBoard returns a board without samples.
func NewBoard(rules *Rules) *Board { return &Board{rules: rules} }

// Rules returns how nations are scored.
func (b *Board) Rules() *Rules { return b.rules }

// Record adds the bands of scores at a full hour, and forgets those that nobody will see any more.
func (b *Board) Record(tick kernel.Tick, scores []Score) {
	s := Sample{Tick: tick, Nations: make([]Bands, 0, len(scores))}
	for _, x := range scores {
		s.Nations = append(s.Nations, Bands{x.Nation, b.rules.band(x.Economy), b.rules.band(x.Diplomacy), b.rules.band(x.Military)})
	}
	slices.SortFunc(s.Nations, func(x, y Bands) int { return cmp.Compare(x.Nation, y.Nation) })
	b.samples = append(b.samples, s)
	if i := b.shown(tick); i > 0 {
		b.samples = slices.Delete(b.samples, 0, i)
	}
	// Not when a season ends: that a season is gone would tell that a new one waits.
	if extra := b.published(tick) - mostSeasons; extra > 0 {
		b.seasons = slices.Delete(b.seasons, 0, extra)
	}
}

// EndSeason keeps the order of the scores, which are given like that, if a season ends at the tick. It is for matches without
// an end only.
func (b *Board) EndSeason(tick kernel.Tick, scores []Score) {
	if tick%b.rules.season != 0 {
		return
	}
	order := make([]world.NationID, 0, len(scores))
	for _, x := range scores {
		order = append(order, x.Nation)
	}
	b.seasons = append(b.seasons, Season{Tick: tick, Number: int64(tick / b.rules.season), Order: order})
}

// published returns how many of the seasons are old enough at a tick.
func (b *Board) published(tick kernel.Tick) int {
	n := len(b.seasons)
	for n > 0 && b.seasons[n-1].Tick > tick-b.rules.delay {
		n--
	}
	return n
}

// Seasons returns the seasons that every player may see at a tick, the oldest first. Nothing in it tells that another one
// waits. The caller must not modify it.
func (b *Board) Seasons(tick kernel.Tick) []Season {
	n := b.published(tick)
	return b.seasons[max(0, n-mostSeasons):n:n]
}

// shown returns the position of the newest sample that is old enough at a tick, or -1.
func (b *Board) shown(tick kernel.Tick) int {
	for i, s := range slices.Backward(b.samples) {
		if s.Tick <= tick-b.rules.delay {
			return i
		}
	}
	return -1
}

// Shown returns what every player may see at a tick: the newest sample that is old enough. There is none at first. The
// caller must not modify it.
func (b *Board) Shown(tick kernel.Tick) (Sample, bool) {
	i := b.shown(tick)
	if i < 0 {
		return Sample{}, false
	}
	return b.samples[i], true
}

// State implements [kernel.Stateful]. When reading, call [Board.Validate] once the world is there too.
func (b *Board) State(c *kernel.Coder) {
	kernel.CodeList(c, &b.samples, func(c *kernel.Coder, s *Sample) {
		kernel.CodeInt(c, &s.Tick)
		kernel.CodeList(c, &s.Nations, func(c *kernel.Coder, x *Bands) {
			kernel.CodeInt(c, &x.Nation)
			kernel.CodeInt(c, &x.Economy)
			kernel.CodeInt(c, &x.Diplomacy)
			kernel.CodeInt(c, &x.Military)
		})
	})
}

// StateSeasons codes what version 19 of snapshots added.
func (b *Board) StateSeasons(c *kernel.Coder) {
	kernel.CodeList(c, &b.seasons, func(c *kernel.Coder, s *Season) {
		kernel.CodeInt(c, &s.Tick)
		kernel.CodeInt(c, &s.Number)
		kernel.CodeList(c, &s.Order, func(c *kernel.Coder, id *world.NationID) { kernel.CodeInt(c, id) })
	})
}

// ErrBoard reports samples of scores that cannot be.
var ErrBoard = errors.New("invalid scores")

// Validate checks what was read against the world.
func (b *Board) Validate(w *world.World) error {
	for i, s := range b.samples {
		if s.Tick <= 0 || s.Tick%hour != 0 || i > 0 && b.samples[i-1].Tick >= s.Tick {
			return ErrBoard
		}
		for j, x := range s.Nations {
			if !w.WasSeated(x.Nation) || j > 0 && s.Nations[j-1].Nation >= x.Nation {
				return ErrBoard
			}
			for _, band := range []Band{x.Economy, x.Diplomacy, x.Military} {
				if band == noBand || band >= bandEnd {
					return ErrBoard
				}
			}
		}
	}
	return b.validateSeasons(w)
}

func (b *Board) validateSeasons(w *world.World) error {
	if len(b.seasons) > mostSeasons+1 {
		return ErrBoard
	}
	for i, s := range b.seasons {
		if s.Tick <= 0 || s.Tick != kernel.Tick(s.Number)*b.rules.season || i > 0 && b.seasons[i-1].Tick >= s.Tick {
			return ErrBoard
		}
		for j, id := range s.Order {
			if !w.WasSeated(id) || slices.Contains(s.Order[:j], id) {
				return ErrBoard
			}
		}
	}
	return nil
}
