package orders

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Kind tells the kinds of rule apart. Saved matches hold these numbers, so add new ones at the end.
type Kind uint8

// The kinds.
const (
	KindTrainWorkers Kind = iota + 1
)

// blankRule returns an empty rule of a kind, to be read into, or nil if there is no such kind.
func blankRule(k Kind) Rule {
	if k == KindTrainWorkers {
		return &TrainWorkers{}
	}
	return nil
}

// periods holds the periods of all kinds, so that a tick on which no rule can run costs next to nothing.
var periods = []kernel.Tick{kernel.Tick(kernel.Economy)}

// Rule is what a rule of one kind wants. Its values must be comparable with ==, and never change once they
// are in a [Book]. The unexported methods keep the kinds in this package.
type Rule interface {
	// Kind returns the kind.
	Kind() Kind
	// Valid reports whether the parameters make sense in any world.
	Valid() bool
	// Allowed reports whether the nation could give the orders of the rule now: everything that it names
	// exists and belongs to the nation.
	Allowed(w World, nation world.NationID) bool

	// period returns every how many ticks the rule is evaluated.
	period() kernel.Tick
	// evaluate says what the rule would do now. It must change nothing.
	evaluate(w World, nation world.NationID, budget Budget) answer
	// fits reports whether what the rule names is in the world at all, for reading a saved match.
	fits(w *world.World) bool
	// code codes the parameters.
	code(c *kernel.Coder)
}

// answer is what a rule would do: nothing, and why, or one action with everything that it costs.
type answer struct {
	outcome Outcome // Of an answer without an action.
	cost    []economy.Amount
	act     func() (kernel.Result, error)
}

// World is what the rules may know of the match and do in it. Package state fills it in. Every method says
// only what the nation knows, or what it asks about its own things.
type World interface {
	// Held returns what lies in the national stock of a nation.
	Held(nation world.NationID, asset economy.Asset) kernel.Quantity
	// Committed returns what the nation has ordered and not yet paid for.
	Committed(nation world.NationID) []economy.Amount
	Trainers
}

// Outcome is what came of the last evaluation of a rule. Saved matches hold these numbers, so add new ones at
// the end.
type Outcome uint8

// The outcomes. A reason says nothing that the nation does not see itself.
const (
	NotRun       Outcome = iota // The rule has not been evaluated since it was put.
	Done                        // It gave an order.
	NothingToDo                 // What it wants is there, or on its way.
	Reserved                    // A reserve stops it.
	NoStock                     // The nation lacks goods or money.
	ProvinceLost                // The province belongs to the nation no longer.
	Occupied                    // The province is occupied.
	NotPossible                 // Its order was refused.
	Hungry                      // The people of the province are hungry.
	Insolvent                   // The nation is insolvent.
	NoWorkers                   // The province has nobody to train.
	outcomeCount
)

// Failed reports whether the rule wanted to do something and could not.
func (o Outcome) Failed() bool { return o > NothingToDo }

// Budget says what the rules of a nation can still spend.
type Budget struct {
	nation    world.NationID
	w         World
	book      *Book
	committed []economy.Amount
}

// Spare returns how much of an asset lies above the reserve of a nation. This is what standing orders, and
// later player agents, may spend.
func (b *Book) Spare(nation world.NationID, asset economy.Asset, held kernel.Quantity) kernel.Quantity {
	return max(0, held-b.Reserve(nation, asset))
}

// free returns what the nation holds and has not spoken for.
func (b Budget) free(asset economy.Asset) kernel.Quantity {
	free := b.w.Held(b.nation, asset)
	if at, ok := slices.BinarySearchFunc(b.committed, asset, compareAsset); ok {
		free = max(0, free-b.committed[at].Amount)
	}
	return free
}

// above returns what a rule may spend of an asset: what is free and not reserved.
func (b Budget) above(asset economy.Asset) kernel.Quantity {
	return b.book.Spare(b.nation, asset, b.free(asset))
}

// times returns how often a cost can be paid, at most the given number. If that is 0, it says why.
func (b Budget) times(cost []economy.Amount, most int) (int, Outcome) {
	n, stock := kernel.Quantity(most), true
	for _, c := range cost {
		if c.Amount <= 0 {
			continue
		}
		n = min(n, b.above(c.Asset)/c.Amount)
		stock = stock && b.free(c.Asset) >= c.Amount
	}
	switch {
	case n > 0:
		return int(n), Done
	case stock:
		return 0, Reserved
	}
	return 0, NoStock
}

// stuck returns why a cost of something that was ordered earlier cannot be paid now, or NothingToDo if it
// can. The reserves count only if a rule ordered it.
func (b Budget) stuck(cost []economy.Amount, ruled bool) Outcome {
	why := NothingToDo
	for _, c := range cost {
		held := b.w.Held(b.nation, c.Asset)
		if held < c.Amount {
			return NoStock
		}
		if ruled && b.book.Spare(b.nation, c.Asset, held) < c.Amount {
			why = Reserved
		}
	}
	return why
}

// covers reports whether the whole cost of an action is within the budget.
func (b Budget) covers(cost []economy.Amount) bool {
	return !slices.ContainsFunc(cost, func(c economy.Amount) bool { return c.Amount > b.above(c.Asset) })
}
