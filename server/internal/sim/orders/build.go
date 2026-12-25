package orders

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// MaxSteps is how many entries a [Build] can have.
const MaxSteps = 10

// MaxCount is how many of a building a [Step] can ask for. The slots of a province allow fewer.
const MaxCount = 100

const balanceSlots = "province_building_slots"

// Builders is what the rules that build need of the match, besides the tenure from [Trainers].
type Builders interface {
	// Backlog describes the construction queue of a province of the nation.
	Backlog(nation world.NationID, province world.ProvinceID) economy.Backlog
	// Prospect says how a province of the nation stands with a building.
	Prospect(nation world.NationID, province world.ProvinceID, building string, good economy.Asset) economy.Prospect
	// Build adds a building to the queue, like the command of a player. The reserves of the nation bind it.
	Build(nation world.NationID, province world.ProvinceID, building string, good economy.Asset) (kernel.Result, error)
}

// Step is one entry of a [Build]: a building, until the province has so many of them.
type Step struct {
	Building string
	Good     economy.Asset // What it extracts, as in the command of a player.
	Count    uint8         // 0 only in places that are not used.
}

// Build is the rule "continue the construction queue of a province with these buildings, in this order". It
// remembers no position, so it builds again what was lost, and counts what the player built.
type Build struct {
	Province world.ProvinceID
	Steps    [MaxSteps]Step // An array, so that rules can be compared. Those in use come first.
}

// Kind implements [Rule].
func (r *Build) Kind() Kind { return KindBuild }

// Used returns the steps that are in use.
func (r *Build) Used() []Step {
	n := slices.IndexFunc(r.Steps[:], func(s Step) bool { return s.Count == 0 })
	if n < 0 {
		n = MaxSteps
	}
	return r.Steps[:n]
}

// Valid implements [Rule].
func (r *Build) Valid() bool {
	used := r.Used()
	return r.Province != 0 && len(used) > 0 &&
		!slices.ContainsFunc(used, func(s Step) bool { return s.Building == "" || s.Count > MaxCount }) &&
		!slices.ContainsFunc(r.Steps[len(used):], func(s Step) bool { return s != Step{} })
}

// Allowed implements [Rule]. An occupied province is still the nation's own.
func (r *Build) Allowed(w World, nation world.NationID) bool {
	return w.Tenure(nation, r.Province) != Lost
}

func (r *Build) period() kernel.Tick { return kernel.Tick(kernel.Economy) }

// evaluate orders the first building that is not there, once the queue is empty. It passes over what the province
// cannot have now, and waits for anything else. If that changes, the building gets its turn again.
func (r *Build) evaluate(w World, t turn, budget Budget) answer {
	switch w.Tenure(t.nation, r.Province) {
	case Lost:
		return answer{outcome: ProvinceLost}
	case Taken:
		return answer{outcome: Occupied}
	}
	insolvent := w.Stage(t.nation) >= economy.Insolvent
	queue := w.Backlog(t.nation, r.Province)
	switch {
	case queue.Length > 0 && insolvent:
		return answer{outcome: Insolvent}
	case queue.Length > 0 && queue.Paid:
		return answer{outcome: NothingToDo}
	case queue.Length > 0:
		return answer{outcome: budget.stuck(queue.Cost, queue.Ruled)}
	}
	done := NothingToDo
	for _, s := range r.Used() {
		p := w.Prospect(t.nation, r.Province, s.Building, s.Good)
		switch {
		case p.Have >= int(s.Count):
			continue
		case !p.Possible:
			done = NoSite
			continue
		case insolvent:
			return answer{outcome: Insolvent}
		}
		if n, why := budget.times(p.Cost, 1); n == 0 {
			return answer{outcome: why}
		}
		return answer{cost: p.Cost, act: func() (kernel.Result, error) {
			return w.Build(t.nation, r.Province, s.Building, s.Good)
		}}
	}
	return answer{outcome: done}
}

func (r *Build) fits(w *world.World) bool {
	p, ok := w.Province(r.Province)
	slots, _ := w.Content().Balance.Get(balanceSlots)
	return ok && !p.Sea && !slices.ContainsFunc(r.Used(), func(s Step) bool {
		b, known := w.Content().Buildings.Get(s.Building)
		if !known || int64(s.Count) > slots.Value {
			return true
		}
		if s.Good == "" {
			return len(b.Extracts) > 1 // It must say which.
		}
		return !slices.ContainsFunc(b.Extracts, func(e content.Extraction) bool { return string(e.Good) == string(s.Good) })
	})
}

func (r *Build) code(c *kernel.Coder) {
	kernel.CodeInt(c, &r.Province)
	steps := slices.Clone(r.Used())
	kernel.CodeList(c, &steps, func(c *kernel.Coder, s *Step) {
		c.Text(&s.Building)
		c.Text((*string)(&s.Good))
		kernel.CodeInt(c, &s.Count)
	})
	if !c.Reading() || c.Err() != nil {
		return
	}
	if len(steps) > MaxSteps || slices.ContainsFunc(steps, func(s Step) bool { return s.Count == 0 }) {
		c.Fail("a rule that builds nothing")
		return
	}
	copy(r.Steps[:], steps)
}
