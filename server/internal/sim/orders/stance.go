package orders

import (
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Commanders is what the rules about units need of the match. The units are the military ones that are not aboard a
// ship, in ID order.
type Commanders interface {
	// Troops returns all of them that the nation has. The caller must not change the list.
	Troops(nation world.NationID) []military.Troop
	// SetStance gives units of the nation a stance, like the command of a player.
	SetStance(units []military.Troop, stance world.Stance)

	// Struck returns those on hexes where one was hit a short while ago, without the routed ones. The caller must not
	// change the list.
	Struck(nation world.NationID) []military.Troop
	// MayPlan reports whether the nation may look for ways now. failed says that it has just found none.
	MayPlan(nation world.NationID, failed bool) bool
	// Sheltered reports whether a unit is in or next to a safe town already.
	Sheltered(u military.Troop) bool
	// Refuge looks for a way to a safe town for armies that stand on a hex each. found is false if there is none for
	// any. leave orders those that have one to go, like the command of a player, and must be called in any case, for
	// it also counts the search.
	Refuge(nation world.NationID, armies [][]military.Troop) (found bool, leave func())
}

// Branch is a part of the armed forces. The numbers are those of the protocol.
type Branch uint8

// The branches.
const (
	Land Branch = iota + 1
	Navy
)

// Scope says which military units a rule is about: a whole branch, or those that are in a province now, which may be a
// sea zone and anybody's. Exactly one is set.
type Scope struct {
	Branch   Branch
	Province world.ProvinceID
}

func (s Scope) valid() bool { return s.Branch <= Navy && (s.Branch == 0) != (s.Province == 0) }

func (s Scope) has(u *military.Troop) bool {
	if s.Province != 0 {
		return u.Province == s.Province
	}
	return u.Naval == (s.Branch == Navy)
}

func (s Scope) fits(w *world.World) bool {
	_, ok := w.Province(s.Province)
	return s.Province == 0 || ok
}

func (s *Scope) code(c *kernel.Coder) {
	kernel.CodeInt(c, &s.Branch)
	kernel.CodeInt(c, &s.Province)
}

// claim splits units into those of the scope and the rest, both in the same order. The first rule that claims a unit
// decides about it.
func (s Scope) claim(units []military.Troop) (own, rest []military.Troop) {
	for i := range units {
		if s.has(&units[i]) {
			own = append(own, units[i])
		} else {
			rest = append(rest, units[i])
		}
	}
	return own, rest
}

// Stance is the rule "units in this scope have this stance".
type Stance struct {
	Scope  Scope
	Stance world.Stance
}

// Kind implements [Rule].
func (r *Stance) Kind() Kind { return KindStance }

// Valid implements [Rule].
func (r *Stance) Valid() bool { return r.Scope.valid() && r.Stance.Valid() }

// Allowed implements [Rule]. The units are always the nation's own, wherever they are.
func (r *Stance) Allowed(World, world.NationID) bool { return true }

func (r *Stance) period() kernel.Tick { return kernel.Tick(kernel.Economy) }

func (r *Stance) evaluate(w World, t turn, _ Budget) answer {
	if !t.mustered {
		t.troops, t.mustered = w.Troops(t.nation), true
	}
	var own, change []military.Troop
	own, t.troops = r.Scope.claim(t.troops)
	for _, u := range own {
		if u.Stance != r.Stance {
			change = append(change, u)
		}
	}
	if len(change) == 0 {
		return answer{outcome: NothingToDo}
	}
	return answer{act: func() (kernel.Result, error) {
		w.SetStance(change, r.Stance)
		return kernel.Accepted, nil
	}}
}

func (r *Stance) fits(w *world.World) bool { return r.Scope.fits(w) }

func (r *Stance) code(c *kernel.Coder) {
	r.Scope.code(c)
	kernel.CodeInt(c, &r.Stance)
}
