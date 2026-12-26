package victory

import (
	"cmp"
	"errors"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Route is how a nation lost the game. Snapshots and the protocol hold these numbers.
type Route uint8

const (
	// None is for a nation that did not lose.
	None Route = iota
	// Military is the loss of the last province.
	Military
	// Economic is a bankruptcy that no liquidation could avert.
	Economic
	// Diplomatic is an annexation that the nation signed.
	Diplomatic
	// Resigned is the will of the player.
	Resigned
	routeCount
)

// Fall is the end of a nation in the game.
type Fall struct {
	Nation world.NationID
	Route  Route
	Tick   kernel.Tick
}

// End is how a match ended.
type End struct {
	Tick kernel.Tick
	// Winner is the seat that won, or 0 if none did, and Nation the key of its nation.
	Winner kernel.Seat
	Nation string
	// TimeUp says that the match ran for its full length. Otherwise all nations but the winner have lost.
	TimeUp bool
}

// Standing is how a nation that is still in the game stands at the end of a tick.
type Standing struct {
	Nation world.NationID
	// Provinces is how many it owns, occupied or not.
	Provinces  int
	Reputation int64
	// Annexed, Resigned and Bankrupt say that it is out for that reason.
	Annexed, Resigned, Bankrupt bool
}

// route returns how the nation loses now. If several reasons came together, what it signed itself counts first, then its
// resignation, and then its debts.
func (s Standing) route() Route {
	switch {
	case s.Annexed:
		return Diplomatic
	case s.Resigned:
		return Resigned
	case s.Bankrupt:
		return Economic
	case s.Provinces == 0:
		return Military
	}
	return None
}

// compare puts the nation first that wins if all that are left lose in the same tick: one that still has land, then one
// that did not resign, then the one with more provinces, then with the higher reputation, and then with the lower ID.
func (s Standing) compare(t Standing) int {
	last := func(a, b bool) int {
		switch {
		case a == b:
			return 0
		case a:
			return 1
		}
		return -1
	}
	return cmp.Or(
		last(s.Provinces == 0, t.Provinces == 0), last(s.Resigned, t.Resigned), cmp.Compare(t.Provinces, s.Provinces),
		cmp.Compare(t.Reputation, s.Reputation), cmp.Compare(s.Nation, t.Nation),
	)
}

// Roll remembers who has lost, and the end of the match. The zero value is that of a new match.
type Roll struct {
	falls []Fall // In the order in which they lost, and by nation within a tick.
	// resigning are the nations that gave up in this tick, by ID.
	resigning []world.NationID
	// end is the tick at which the match was over, or 0 while it goes on.
	end    kernel.Tick
	winner world.NationID // 0 if nobody won.
}

// Resign notes that a nation gives up. It loses at the end of the tick.
func (r *Roll) Resign(nation world.NationID) {
	if i, ok := slices.BinarySearch(r.resigning, nation); !ok {
		r.resigning = slices.Insert(r.resigning, i, nation)
	}
}

// Resigning reports whether a nation has given up in this tick.
func (r *Roll) Resigning(nation world.NationID) bool {
	_, ok := slices.BinarySearch(r.resigning, nation)
	return ok
}

// Fall returns how a nation lost, and whether it did.
func (r *Roll) Fall(nation world.NationID) (Fall, bool) {
	i := slices.IndexFunc(r.falls, func(f Fall) bool { return f.Nation == nation })
	if i < 0 {
		return Fall{}, false
	}
	return r.falls[i], true
}

// Falls returns all nations that lost, in the order in which they did.
func (r *Roll) Falls() []Fall { return slices.Clone(r.falls) }

// Len returns how many nations have lost. It only grows.
func (r *Roll) Len() int { return len(r.falls) }

// Over returns the winner and whether the match is over. There is no winner, which is 0, if the only nation of a match
// has lost.
func (r *Roll) Over() (winner world.NationID, over bool) { return r.winner, r.end != 0 }

// End returns the tick at which the match was over, or 0.
func (r *Roll) End() kernel.Tick { return r.end }

// Judge decides at the end of a tick who loses now, and returns them in the order of their IDs. The standings are those of
// all nations with a seat that have not lost yet, by ID.
//
// The match is over as soon as one nation is left, which wins. If the last ones all lose in the same tick, the best of
// them wins instead of losing, see [Standing.compare], so that a match with several nations always has a winner. A match
// that started with one nation is only over when that one loses.
func (r *Roll) Judge(tick kernel.Tick, standings []Standing) []Fall {
	if len(r.resigning) > 0 {
		r.resigning = nil
	}
	if r.end != 0 {
		return nil
	}
	alone := len(standings)+len(r.falls) == 1
	var falls []Fall
	var left []Standing
	for _, s := range standings {
		if route := s.route(); route != None {
			falls = append(falls, Fall{s.Nation, route, tick})
		} else {
			left = append(left, s)
		}
	}
	switch {
	case alone:
		if len(left) == 0 {
			r.end = tick
		}
	case len(left) == 1:
		r.end, r.winner = tick, left[0].Nation
	case len(left) == 0 && len(standings) > 0:
		r.end, r.winner = tick, slices.MinFunc(standings, Standing.compare).Nation
		falls = slices.DeleteFunc(falls, func(f Fall) bool { return f.Nation == r.winner })
	}
	if len(falls) > 0 {
		r.falls = append(r.falls, falls...)
	}
	return falls
}

// TimeUp ends the match because its time is over. The winner has the best score, or is 0 in a match of one nation. Nothing
// changes if the match is over already, so the last nation standing goes first.
func (r *Roll) TimeUp(tick kernel.Tick, winner world.NationID) {
	if r.end == 0 {
		r.end, r.winner = tick, winner
	}
}

// State implements [kernel.Stateful]. When reading, call [Roll.Validate] once the world is there too.
func (r *Roll) State(c *kernel.Coder) {
	kernel.CodeList(c, &r.falls, func(c *kernel.Coder, f *Fall) {
		kernel.CodeInt(c, &f.Nation)
		kernel.CodeInt(c, &f.Route)
		kernel.CodeInt(c, &f.Tick)
	})
	kernel.CodeList(c, &r.resigning, func(c *kernel.Coder, id *world.NationID) { kernel.CodeInt(c, id) })
	kernel.CodeInt(c, &r.end)
	kernel.CodeInt(c, &r.winner)
}

// ErrRoll reports nations that cannot have lost like that, or an end that cannot be.
var ErrRoll = errors.New("invalid eliminations")

// Validate checks what was read against the world.
func (r *Roll) Validate(w *world.World) error {
	lost := map[world.NationID]bool{} // For lookup only.
	last := kernel.Tick(1)
	for _, f := range r.falls {
		if !w.WasSeated(f.Nation) || lost[f.Nation] || f.Route == None || f.Route >= routeCount || f.Tick < last {
			return ErrRoll
		}
		lost[f.Nation], last = true, f.Tick
	}
	seated := 0
	for n := range w.Seated() {
		seated++
		if n.Fallen && !lost[n.ID] {
			return ErrRoll
		}
	}
	for i, id := range r.resigning {
		if !w.WasSeated(id) || i > 0 && r.resigning[i-1] >= id {
			return ErrRoll
		}
	}
	// Somebody has won a match that is over, unless there was only one nation.
	if r.end < 0 || r.winner != 0 && (r.end == 0 || !w.WasSeated(r.winner) || lost[r.winner]) ||
		r.end != 0 && (r.winner == 0) != (seated == 1) {
		return ErrRoll
	}
	return nil
}
