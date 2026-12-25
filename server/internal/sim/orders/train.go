package orders

import (
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Tenure says how a nation holds a province.
type Tenure uint8

// The tenures.
const (
	Lost    Tenure = iota // The nation does not own it.
	Working               // It owns it, and it works for it.
	Taken                 // It owns it, but another occupies it.
)

// Trainers is what the rules that train workers need of the match.
type Trainers interface {
	// Tenure says how the nation holds a province.
	Tenure(nation world.NationID, province world.ProvinceID) Tenure
	// Staff returns the workers of a level in a province of the nation.
	Staff(nation world.NationID, province world.ProvinceID, level economy.Level) economy.Staff
	// Train orders the training of more workers of a level, like the command of a player, on top of those
	// that wait already. The reserves of the nation bind what it adds.
	Train(nation world.NationID, province world.ProvinceID, level economy.Level, more int) (kernel.Result, error)
}

// TrainWorkers is the rule "keep at least this many workers of a level in a province".
type TrainWorkers struct {
	Province world.ProvinceID
	Level    economy.Level
	Count    uint16 // From 1 to economy.MaxTraining.
}

// Kind implements [Rule].
func (r *TrainWorkers) Kind() Kind { return KindTrainWorkers }

// Valid implements [Rule].
func (r *TrainWorkers) Valid() bool {
	return r.Province != 0 && (r.Level == economy.Artisans || r.Level == economy.Masters) &&
		r.Count > 0 && r.Count <= economy.MaxTraining
}

// Allowed implements [Rule]. An occupied province is still the nation's own.
func (r *TrainWorkers) Allowed(w World, nation world.NationID) bool {
	return w.Tenure(nation, r.Province) != Lost
}

func (r *TrainWorkers) period() kernel.Tick { return kernel.Tick(kernel.Economy) }

// evaluate orders what is missing to the count, less those that wait for their training already, as far as
// there are people to train and the stock above the reserves reaches.
func (r *TrainWorkers) evaluate(w World, t turn, budget Budget) answer {
	nation := t.nation
	switch w.Tenure(nation, r.Province) {
	case Lost:
		return answer{outcome: ProvinceLost}
	case Taken:
		return answer{outcome: Occupied}
	}
	staff := w.Staff(nation, r.Province, r.Level)
	have, source := int(staff.Have/kernel.One), int(staff.Source/kernel.One)
	switch {
	case have >= int(r.Count):
		return answer{outcome: NothingToDo}
	case staff.Insolvent:
		return answer{outcome: Insolvent}
	case staff.Hungry:
		return answer{outcome: Hungry}
	case source == 0:
		return answer{outcome: NoWorkers}
	}
	missing := min(int(r.Count)-have, source) - staff.Waiting
	if missing <= 0 { // Enough wait. Say why the next one does not come, if it does not.
		return answer{outcome: budget.stuck(staff.Cost, staff.Ruled >= staff.Waiting)}
	}
	n, why := budget.times(staff.Cost, missing)
	if n == 0 {
		return answer{outcome: why}
	}
	cost := make([]economy.Amount, 0, len(staff.Cost))
	for _, c := range staff.Cost {
		cost = append(cost, economy.Amount{Asset: c.Asset, Amount: c.Amount * kernel.Quantity(n)})
	}
	return answer{cost: cost, act: func() (kernel.Result, error) { return w.Train(nation, r.Province, r.Level, n) }}
}

func (r *TrainWorkers) fits(w *world.World) bool {
	p, ok := w.Province(r.Province)
	return ok && !p.Sea
}

func (r *TrainWorkers) code(c *kernel.Coder) {
	kernel.CodeInt(c, &r.Province)
	kernel.CodeInt(c, &r.Level)
	kernel.CodeInt(c, &r.Count)
}
