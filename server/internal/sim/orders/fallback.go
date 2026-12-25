package orders

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// MaxFallBack is the highest share of its strength, in percent, at which a rule can make an army fall back.
const MaxFallBack = 90

// FallBack is the rule "units in this scope withdraw when they are attacked and have this share of their full strength
// or less". Those on one hex count and go together. At 0 percent they never do, which also keeps later rules from it.
type FallBack struct {
	Scope   Scope
	Percent uint8 // At most MaxFallBack.
}

// Kind implements [Rule].
func (r *FallBack) Kind() Kind { return KindFallBack }

// Valid implements [Rule].
func (r *FallBack) Valid() bool { return r.Scope.valid() && r.Percent <= MaxFallBack }

// Allowed implements [Rule]. The units are always the nation's own, wherever they are.
func (r *FallBack) Allowed(World, world.NationID) bool { return true }

func (r *FallBack) period() kernel.Tick { return military.RoundTicks }

// evaluate costs next to nothing while no unit of the nation is hit. Whoever has a plain order to go somewhere is left
// alone, so the rule needs no memory of what it ordered, and the player can lead an army back.
func (r *FallBack) evaluate(w World, t turn, _ Budget) answer {
	if !t.looked {
		t.struck, t.looked = w.Struck(t.nation), true
	}
	var own []military.Troop
	own, t.struck = r.Scope.claim(t.struck)
	armies := r.weak(own)
	if len(armies) == 0 {
		return answer{outcome: NothingToDo}
	}
	if !w.MayPlan(t.nation, t.entry.Outcome == NoRefuge) {
		return answer{outcome: t.entry.Outcome} // It looks again in a later round.
	}
	armies = slices.DeleteFunc(armies, func(a []military.Troop) bool { return w.Sheltered(a[0]) })
	if len(armies) == 0 {
		return answer{outcome: NothingToDo}
	}
	found, leave := w.Refuge(t.nation, armies)
	outcome := Done
	if !found {
		outcome = NoRefuge
	}
	return answer{outcome: outcome, act: func() (kernel.Result, error) {
		leave()
		return kernel.Accepted, nil
	}}
}

// weak returns for each hex where the units were attacked and are weak enough those that have to go, in the order of
// the first unit of each hex.
func (r *FallBack) weak(units []military.Troop) [][]military.Troop {
	if r.Percent == 0 || len(units) == 0 {
		return nil
	}
	type army struct {
		strength, full kernel.Quantity
		hit            bool
		stay           []military.Troop // Without those that are on their way already.
	}
	var armies []army
	at := map[world.Hex]int{} // The position in armies, for lookup only.
	for _, u := range units {
		i, ok := at[u.Unit.Hex]
		if !ok {
			i = len(armies)
			at[u.Unit.Hex], armies = i, append(armies, army{})
		}
		a := &armies[i]
		a.strength += u.Unit.Strength
		a.full += u.Unit.FullStrength
		a.hit = a.hit || u.Hit
		if !u.Leaving {
			a.stay = append(a.stay, u)
		}
	}
	var list [][]military.Troop
	for _, a := range armies {
		// Far from overflow, see world.MaxStrength.
		if a.hit && len(a.stay) > 0 && 100*a.strength <= kernel.Quantity(r.Percent)*a.full {
			list = append(list, a.stay)
		}
	}
	return list
}

func (r *FallBack) fits(w *world.World) bool { return r.Scope.fits(w) }

func (r *FallBack) code(c *kernel.Coder) {
	r.Scope.code(c)
	kernel.CodeInt(c, &r.Percent)
}
