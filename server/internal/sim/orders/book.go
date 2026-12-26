package orders

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrBalance reports balance numbers that are missing or make no sense.
var ErrBalance = errors.New("invalid standing order balance")

// MaxReserve is the largest reserve that a nation can set, in thousandths. It is far above any stock.
const MaxReserve kernel.Quantity = 1_000_000_000_000_000

// ruleLimit keeps a mistake in the content from making every view and tick large.
const ruleLimit = 200

const (
	balanceMaxRules = "standing_rules_max"
	balancePause    = "standing_offer_pause_minutes"
)

// pauseLimit is the longest pause that the content can ask for, a day.
const pauseLimit = 24 * 60

// Entry is a rule in the list of a nation.
type Entry struct {
	Number uint32 // It names the rule, and no other rule of the nation ever gets it.
	On     bool
	Rule   Rule
	// Outcome is that of the last evaluation, and Since the tick from which the rule has had it.
	Outcome Outcome
	Since   kernel.Tick
	// Offer is the number of the offer that the rule has posted, as the nation counts the offers that it sees,
	// or 0. The offer may be gone since the last run. If Outcome is NotRun, it is from before the rule was put,
	// and the next run takes it back.
	Offer uint64
}

type list struct {
	nation   world.NationID
	reserves []economy.Amount // In the order of the assets, each above 0.
	rules    []Entry          // In the order of their priority.
	last     uint32           // The newest number that was given out.
}

// Book holds the reserves and rules of every nation of a match. It is secret. Create it with [New].
type Book struct {
	assets   []economy.Asset // What can be reserved, in order. It never changes.
	most     int             // Rules of a nation.
	pause    kernel.Tick     // How long a rule posts nothing after it has taken an offer back.
	nations  []list          // In ID order.
	revision uint64          // See Revision.
	acts     []Act           // See TakeActs.
}

// New returns a book without reserves and rules for the nations of a world.
func New(w *world.World) (*Book, error) {
	set := w.Content()
	p, ok := set.Balance.Get(balanceMaxRules)
	if !ok || p.Value < 1 || p.Value > ruleLimit {
		return nil, fmt.Errorf("%w: %s must be from 1 to %d", ErrBalance, balanceMaxRules, ruleLimit)
	}
	pause, ok := set.Balance.Get(balancePause)
	if !ok || pause.Value < 0 || pause.Value > pauseLimit {
		return nil, fmt.Errorf("%w: %s must be from 0 to %d", ErrBalance, balancePause, pauseLimit)
	}
	b := &Book{assets: assets(set), most: int(p.Value), pause: kernel.Tick(pause.Value) * kernel.Tick(kernel.Economy)}
	for n := range w.Players() {
		b.nations = append(b.nations, list{nation: n.ID})
	}
	return b, nil
}

func assets(set *content.Set) []economy.Asset { return economy.NewLedger(set).Assets() }

// Revision changes whenever anything in the book does. It is not part of the state.
func (b *Book) Revision() uint64 { return b.revision }

func (b *Book) of(nation world.NationID) *list {
	i, ok := slices.BinarySearchFunc(b.nations, nation, func(l list, id world.NationID) int { return cmp.Compare(l.nation, id) })
	if !ok {
		return nil
	}
	return &b.nations[i]
}

func compareAsset(a economy.Amount, asset economy.Asset) int { return cmp.Compare(a.Asset, asset) }

// Reserve returns what a nation keeps of an asset.
func (b *Book) Reserve(nation world.NationID, asset economy.Asset) kernel.Quantity {
	if l := b.of(nation); l != nil {
		if at, ok := slices.BinarySearchFunc(l.reserves, asset, compareAsset); ok {
			return l.reserves[at].Amount
		}
	}
	return 0
}

// Clear removes all reserves and rules of a nation that is gone. No later rule gets the number of one of them.
func (b *Book) Clear(nation world.NationID) {
	if l := b.of(nation); l != nil {
		l.reserves, l.rules = nil, nil
		b.revision++
	}
}

// Reserves returns the reserves of a nation, in the order of the assets.
func (b *Book) Reserves(nation world.NationID) []economy.Amount {
	if l := b.of(nation); l != nil {
		return slices.Clone(l.reserves)
	}
	return nil
}

// SetReserve sets what a nation keeps of an asset, where 0 removes the reserve. It answers Malformed for an
// asset that does not exist or an amount out of range.
func (b *Book) SetReserve(nation world.NationID, asset economy.Asset, amount kernel.Quantity) kernel.Result {
	l := b.of(nation)
	_, known := slices.BinarySearch(b.assets, asset)
	if l == nil || !known || amount < 0 || amount > MaxReserve {
		return kernel.Malformed
	}
	at, ok := slices.BinarySearchFunc(l.reserves, asset, compareAsset)
	switch {
	case amount == 0 && ok:
		l.reserves = slices.Delete(l.reserves, at, at+1)
	case amount == 0:
		return kernel.Accepted
	case ok:
		l.reserves[at].Amount = amount
	default:
		l.reserves = slices.Insert(l.reserves, at, economy.Amount{Asset: asset, Amount: amount})
	}
	b.revision++
	return kernel.Accepted
}

// Rules returns the rules of a nation, first things first. The caller must not change the rules in them.
func (b *Book) Rules(nation world.NationID) []Entry {
	if l := b.of(nation); l != nil {
		return slices.Clone(l.rules)
	}
	return nil
}

func (l *list) find(number uint32) int {
	return slices.IndexFunc(l.rules, func(e Entry) bool { return e.Number == number })
}

// Entry returns the rule of a nation with a number, and whether there is one.
func (b *Book) Entry(nation world.NationID, number uint32) (Entry, bool) {
	l := b.of(nation)
	if l == nil {
		return Entry{}, false
	}
	at := l.find(number)
	if at < 0 {
		return Entry{}, false
	}
	return l.rules[at], true
}

// Put adds a rule to the end of the list of a nation, if the number is 0, and otherwise replaces the one with
// that number. A new or changed rule has not run yet, and the next run takes back the offer of the old one. The answer is NotAble if the list is full,
// InvalidTarget if there is no rule with the number, and Malformed for parameters that make no sense.
func (b *Book) Put(nation world.NationID, number uint32, on bool, rule Rule) kernel.Result {
	l := b.of(nation)
	if l == nil || rule == nil || !rule.Valid() {
		return kernel.Malformed
	}
	if number == 0 {
		if len(l.rules) >= b.most || l.last == ^uint32(0) {
			return kernel.NotAble
		}
		l.last++
		l.rules = append(l.rules, Entry{Number: l.last, On: on, Rule: rule})
		b.revision++
		return kernel.Accepted
	}
	at := l.find(number)
	if at < 0 {
		return kernel.InvalidTarget
	}
	if old := l.rules[at]; old.On != on || !Same(old.Rule, rule) {
		l.rules[at] = Entry{Number: number, On: on, Rule: rule, Offer: old.Offer}
		b.revision++
	}
	return kernel.Accepted
}

// Same reports whether two rules want the same.
func Same(a, b Rule) bool {
	switch x := a.(type) {
	case *TrainWorkers:
		return equal(x, b)
	case *Trade:
		return equal(x, b)
	case *Build:
		return equal(x, b)
	case *Recruit:
		return equal(x, b)
	case *Stance:
		return equal(x, b)
	case *FallBack:
		return equal(x, b)
	case *AnswerProposals:
		return equal(x, b)
	case *AnswerCalls:
		return equal(x, b)
	}
	return false
}

func equal[T comparable](a *T, b Rule) bool {
	other, ok := any(b).(*T)
	return ok && *a == *other
}

// Move puts a rule at another place in the list, where 0 is the first and a place past the end the last.
func (b *Book) Move(nation world.NationID, number uint32, position int) kernel.Result {
	l := b.of(nation)
	if l == nil || l.find(number) < 0 {
		return kernel.InvalidTarget
	}
	at := l.find(number)
	entry := l.rules[at]
	l.rules = slices.Delete(l.rules, at, at+1)
	l.rules = slices.Insert(l.rules, max(0, min(position, len(l.rules))), entry)
	b.revision++
	return kernel.Accepted
}

// Remove takes a rule out of the list. The caller must take back its offer first.
func (b *Book) Remove(nation world.NationID, number uint32) kernel.Result {
	l := b.of(nation)
	if l == nil || l.find(number) < 0 {
		return kernel.InvalidTarget
	}
	at := l.find(number)
	l.rules = slices.Delete(l.rules, at, at+1)
	b.revision++
	return kernel.Accepted
}

// TakeActs returns what the rules did since the last call, and forgets it. It is not part of the state.
func (b *Book) TakeActs() []Act {
	list := b.acts
	b.acts = nil
	return list
}

// Run evaluates the rules that are due at a tick: the nations in the order of their IDs, and the rules of each
// by priority, so that a rule sees what those before it did. A rule acts only if the whole cost of its action
// is above the reserves and not spoken for. An error means that the state can no longer be trusted.
func (b *Book) Run(w World, tick kernel.Tick) error {
	if !slices.ContainsFunc(periods, func(p kernel.Tick) bool { return tick%p == 0 }) {
		return nil
	}
	for n := range b.nations {
		if err := b.run(w, &b.nations[n], tick, false, nil); err != nil {
			return err
		}
	}
	return nil
}

// RunNow evaluates the rules of one nation as if all kinds were due at a tick, and otherwise like [Book.Run]. It calls
// ran after each rule, also after one that is off, with what the rule has become. It is for a copy of a match, to find
// out what the rules would do.
func (b *Book) RunNow(w World, nation world.NationID, tick kernel.Tick, ran func(Entry)) error {
	l := b.of(nation)
	if l == nil {
		return nil
	}
	return b.run(w, l, tick, true, ran)
}

// run evaluates the rules of a nation that are due, or all that are on. ran may be nil.
func (b *Book) run(w World, l *list, tick kernel.Tick, all bool, ran func(Entry)) error {
	now := &shift{nation: l.nation, tick: tick, pause: b.pause, all: all}
	for i := range l.rules {
		e := &l.rules[i]
		if err := b.evaluate(w, now, e); err != nil {
			return err
		}
		if ran != nil {
			ran(*e)
		}
	}
	if !all { // What a preview does is no news.
		b.acts = append(b.acts, now.acts...)
	}
	return nil
}

func (b *Book) evaluate(w World, now *shift, e *Entry) error {
	if err := b.tidy(w, now, e); err != nil {
		return err
	}
	if !e.On || !now.due(e.Rule.period()) {
		return nil
	}
	budget := Budget{shift: now, w: w, book: b}
	run := turn{now, e}
	a := e.Rule.evaluate(w, run, budget)
	outcome := a.outcome
	switch {
	case a.act == nil:
	case !budget.covers(a.cost):
		outcome = Reserved
	default:
		result, err := a.act()
		if err != nil {
			return fmt.Errorf("nation %d, rule %d: %w", now.nation, e.Number, err)
		}
		outcome, now.counted = cmp.Or(a.outcome, Done), false
		switch e.Rule.(type) {
		case *AnswerProposals, *AnswerCalls: // Each answer is an act.
		default:
			if result == kernel.Accepted {
				run.did(Act{})
			}
		}
		if result != kernel.Accepted {
			outcome = cmp.Or(a.refused, NotPossible)
		}
	}
	if outcome != e.Outcome {
		e.Outcome, e.Since = outcome, now.tick
		b.revision++
	}
	return nil
}

// tidy forgets the offer of a rule if it is gone: traded, or cancelled by the player or the market. It takes the
// offer back if the rule was changed or turned off after it had posted it.
func (b *Book) tidy(w World, s *shift, e *Entry) error {
	due := s.due(tradePeriod) || e.On && s.due(e.Rule.period()) // Before the new rule runs.
	if e.Offer == 0 || !due {
		return nil
	}
	if _, open := w.Offered(s.nation, e.Offer); open {
		if e.Outcome != NotRun {
			return nil
		}
		if err := w.Withdraw(s.nation, e.Offer); err != nil {
			return fmt.Errorf("nation %d, rule %d: %w", s.nation, e.Number, err)
		}
	}
	e.Offer = 0
	b.revision++
	return nil
}
