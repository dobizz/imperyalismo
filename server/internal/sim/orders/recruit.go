package orders

import (
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// MaxRecruits is how many units a [Recruit] can ask for in a province.
const MaxRecruits = 100

// Recruiters is what the rules that recruit need of the match, besides the tenure and workers from [Trainers] and the
// solvency from [Traders].
type Recruiters interface {
	// Borders returns the provinces of the nation that touch by land one that it last saw in the hands of another
	// nation that is not its ally, in ID order.
	Borders(nation world.NationID) []world.ProvinceID
	// Garrison returns how many units of a type the nation has in a province: standing there, aboard a ship at its
	// coast or, for ships, lying there.
	Garrison(nation world.NationID, province world.ProvinceID, unit string) int
	// Muster says how the recruitment of a province of the nation stands for a type of unit.
	Muster(nation world.NationID, province world.ProvinceID, unit string) military.Muster
	// Recruit adds a unit to the queue, like the command of a player. The reserves of the nation bind it.
	Recruit(nation world.NationID, province world.ProvinceID, unit string) (kernel.Result, error)
}

// Recruit is the rule "keep at least this many units of a type in a province, or in each border province".
type Recruit struct {
	Province world.ProvinceID // 0 for each border province.
	Unit     string
	Count    uint8 // From 1 to MaxRecruits.
}

// Kind implements [Rule].
func (r *Recruit) Kind() Kind { return KindRecruit }

// Valid implements [Rule].
func (r *Recruit) Valid() bool { return r.Unit != "" && r.Count > 0 && r.Count <= MaxRecruits }

// Allowed implements [Rule]. An occupied province is still the nation's own.
func (r *Recruit) Allowed(w World, nation world.NationID) bool {
	return r.Province == 0 || w.Tenure(nation, r.Province) != Lost
}

func (r *Recruit) period() kernel.Tick { return kernel.Tick(kernel.Economy) }

// evaluate orders what is missing, province by province, as far as there are people and places in the queue and the
// stock above the reserves reaches.
func (r *Recruit) evaluate(w World, t turn, budget Budget) answer {
	provinces := []world.ProvinceID{r.Province}
	if r.Province == 0 {
		if !t.surveyed {
			t.borders, t.surveyed = w.Borders(t.nation), true
		}
		provinces = t.borders
	}
	type order struct {
		province world.ProvinceID
		units    int
	}
	var list []order
	var cost []economy.Amount
	total, inland, done := 0, 0, NothingToDo
	for _, id := range provinces {
		units, m, why := r.lacks(w, t.nation, id, budget)
		switch {
		case units > 0:
			list, cost, total = append(list, order{id, units}), m.Cost, total+units
		case m.Inland && r.Province == 0: // A ship is not meant for it.
			inland++
		case done == NothingToDo:
			done = why
		}
	}
	if total == 0 {
		if inland > 0 && inland == len(provinces) {
			done = NoUnit
		}
		return answer{outcome: done}
	}
	n, why := budget.times(cost, total)
	if n == 0 {
		return answer{outcome: why}
	}
	all := make([]economy.Amount, 0, len(cost))
	for _, c := range cost {
		all = append(all, economy.Amount{Asset: c.Asset, Amount: c.Amount * kernel.Quantity(n)})
	}
	return answer{cost: all, act: func() (kernel.Result, error) {
		outcome := kernel.NotAble
		for _, o := range list {
			for range min(o.units, n) {
				result, err := w.Recruit(t.nation, o.province, r.Unit)
				if err != nil {
					return result, err
				}
				if result != kernel.Accepted {
					break
				}
				n--
				outcome = result
			}
		}
		return outcome, nil
	}}
}

// lacks returns how many units the rule would order in a province if they cost nothing. If that is 0, it says why. The
// muster is empty if it was not needed for that.
func (r *Recruit) lacks(
	w World, nation world.NationID, id world.ProvinceID, budget Budget,
) (units int, m military.Muster, why Outcome) {
	switch w.Tenure(nation, id) {
	case Lost:
		return 0, m, ProvinceLost
	case Taken:
		return 0, m, Occupied
	}
	missing := int(r.Count) - w.Garrison(nation, id, r.Unit)
	switch {
	case missing <= 0:
		return 0, m, NothingToDo
	case w.Stage(nation) >= economy.Insolvent:
		return 0, m, Insolvent
	}
	m = w.Muster(nation, id, r.Unit)
	missing -= m.Waiting
	if missing <= 0 || m.Waiting > 0 && m.Room == 0 { // Enough wait. Say why the next one does not come, if it does not.
		why = NothingToDo
		if !m.First.Paid {
			why = budget.stuck(m.First.Cost, m.First.Ruled)
			if why == NothingToDo && !m.First.Manned {
				why = NoWorkers
			}
		}
		return 0, m, why
	}
	switch {
	case m.Inland || m.Locked:
		return 0, m, NoUnit
	case w.Staff(nation, id, economy.Artisans).Hungry:
		return 0, m, Hungry
	case m.Room == 0: // With units of other types.
		return 0, m, NotPossible
	case m.Hands == 0:
		return 0, m, NoWorkers
	}
	return min(missing, m.Hands), m, Done
}

func (r *Recruit) fits(w *world.World) bool {
	u, ok := w.Content().Units.Get(r.Unit)
	if !ok || u.Class == "" {
		return false
	}
	p, ok := w.Province(r.Province)
	return r.Province == 0 || ok && !p.Sea
}

func (r *Recruit) code(c *kernel.Coder) {
	kernel.CodeInt(c, &r.Province)
	c.Text(&r.Unit)
	kernel.CodeInt(c, &r.Count)
}
