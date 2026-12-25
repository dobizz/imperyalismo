package orders

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Kind tells the kinds of rule apart. Saved matches hold these numbers, so add new ones at the end.
type Kind uint8

// The kinds.
const (
	KindTrainWorkers Kind = iota + 1
	KindBuy
	KindSell
	KindBuild
	KindRecruit
	KindStance
	KindFallBack
	KindAnswerProposals
	KindAnswerCalls
)

// blankRule returns an empty rule of a kind, to be read into, or nil if there is no such kind.
func blankRule(k Kind) Rule {
	switch k {
	case KindTrainWorkers:
		return &TrainWorkers{}
	case KindBuy, KindSell:
		return &Trade{Buy: k == KindBuy}
	case KindBuild:
		return &Build{}
	case KindRecruit:
		return &Recruit{}
	case KindStance:
		return &Stance{}
	case KindFallBack:
		return &FallBack{}
	case KindAnswerProposals:
		return &AnswerProposals{}
	case KindAnswerCalls:
		return &AnswerCalls{}
	}
	return nil
}

// periods holds the periods of all kinds, so that a tick on which no rule can run costs next to nothing.
var periods = []kernel.Tick{kernel.Tick(kernel.Economy), military.RoundTicks}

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
	evaluate(w World, t turn, budget Budget) answer
	// fits is [Fits].
	fits(w *world.World) bool
	// code codes the parameters.
	code(c *kernel.Coder)
}

// Fits reports whether what a valid rule names is in the world at all, and its numbers are within the limits of
// the content. A rule that does not fit must not get into a [Book].
func Fits(r Rule, w *world.World) bool { return r.fits(w) }

// turn is one evaluation of a rule.
type turn struct {
	*shift
	entry *Entry // Only an action may change it.
}

// shift is what the evaluations of the rules of a nation at one tick share.
type shift struct {
	nation world.NationID
	tick   kernel.Tick
	pause  kernel.Tick // See Book.pause.
	all    bool        // Every kind is due, see [Book.RunNow].
	// cargo is what is on its way to the nation, once asked is set. No rule changes it.
	cargo []economy.Amount
	asked bool
	// committed is what the nation has ordered and not yet paid for, while counted is set. An action resets it.
	committed []economy.Amount
	counted   bool
	// borders is what the nation knows of its borders, once surveyed is set. Only an answer to another nation
	// changes it, and resets it.
	borders  []world.ProvinceID
	surveyed bool
	// troops and struck are the units that no stance or fallback rule has decided about yet, once mustered and
	// looked are set.
	troops, struck   []military.Troop
	mustered, looked bool
	// proposals and calls are those that a rule has decided about.
	proposals []Proposal
	calls     []Call
	// acts is what the rules have done.
	acts []Act
}

// Act is something that a rule did, like a command of the player.
type Act struct {
	Nation world.NationID
	Rule   uint32
	Kind   Kind
	// Reply is what a rule that answers others said to Other. Number is that of the proposal, and Enemy that of the call.
	Reply        Reply
	Other, Enemy world.NationID
	Number       uint32
}

func (t turn) did(a Act) {
	a.Nation, a.Rule, a.Kind = t.nation, t.entry.Number, t.entry.Rule.Kind()
	t.acts = append(t.acts, a)
}

// due reports whether rules with a period are evaluated at this tick.
func (s *shift) due(period kernel.Tick) bool { return s.all || s.tick%period == 0 }

// ordered returns what the nation has ordered and not yet paid for.
func (s *shift) ordered(w World) []economy.Amount {
	if !s.counted {
		s.committed, s.counted = w.Committed(s.nation), true
	}
	return s.committed
}

// arriving returns how much of an asset is on its way to the nation.
func (s *shift) arriving(w World, asset economy.Asset) kernel.Quantity {
	if !s.asked {
		s.cargo, s.asked = w.Arriving(s.nation), true
	}
	if at, ok := slices.BinarySearchFunc(s.cargo, asset, compareAsset); ok {
		return s.cargo[at].Amount
	}
	return 0
}

// answer is what a rule would do: nothing, and why, or one action with everything that it costs.
type answer struct {
	// outcome is that of an answer without an action, or of the action if that is not Done.
	outcome Outcome
	refused Outcome // The outcome if the action is refused and that is not NotPossible.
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
	Traders
	Builders
	Recruiters
	Commanders
	Envoys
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
	OfferOpen                   // Its offer is in the market and waits for a match.
	Withdrawn                   // It took its offer back, as the stock no longer asks for it, and pauses.
	OfferLimit                  // The nation has as many open offers as it can have.
	InDebt                      // The nation may not buy, because of a debt or a loan in default.
	NoSite                      // The province cannot have what is left to build.
	NoUnit                      // The nation cannot recruit the unit there.
	NoRefuge                    // There is no safe town to fall back to.
	outcomeCount
)

// Failed reports whether the rule wanted to do something and could not.
func (o Outcome) Failed() bool { return o > NothingToDo && o != OfferOpen && o != Withdrawn }

// Budget says what the rules of a nation can still spend.
type Budget struct {
	*shift
	w    World
	book *Book
}

// Spare returns how much of an asset lies above the reserve of a nation. This is what standing orders, and
// later player agents, may spend.
func (b *Book) Spare(nation world.NationID, asset economy.Asset, held kernel.Quantity) kernel.Quantity {
	return max(0, held-b.Reserve(nation, asset))
}

// free returns what the nation holds and has not spoken for.
func (b Budget) free(asset economy.Asset) kernel.Quantity {
	free := b.w.Held(b.nation, asset)
	committed := b.ordered(b.w)
	if at, ok := slices.BinarySearchFunc(committed, asset, compareAsset); ok {
		free = max(0, free-committed[at].Amount)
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
