// Package events lets historical events happen in a match, from the data in content/events.
//
// An event happens once the calendar is in its window, all its actors are in the game and all its
// conditions hold. So history is where a match starts and not where it must go. An event can change
// something at once, and can ask its first actor to choose. If no choice comes in time, the default
// applies.
//
// The kinds of condition and effect are defined in internal/content/events.go. To add one, add it there
// and in holds or apply here.
package events

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

var (
	// ErrContent reports an event that names something the rules do not have.
	ErrContent = errors.New("invalid event")
	// ErrNoChoice reports an event that does not wait for a choice of the nation, or has no such choice.
	// It does not say which.
	ErrNoChoice = errors.New("no such choice")
)

// Match is the part of a match that events look at and change.
type Match struct {
	World     *world.World
	Ledger    *economy.Ledger
	Relations *diplomacy.Relations
	Calendar  calendar.Calendar
	// AddUnit puts a new unit on a hex, as strong as the technologies of its nation make it.
	AddUnit func(owner world.NationID, unitType string, at world.Hex) (world.UnitID, error)
}

// Events remembers what has happened in a match. Create it with [New]. It is not safe for concurrent use.
type Events struct {
	content *content.Set
	history []record // By key, only events that have happened.
	// revision counts the changes. It is no part of the state.
	revision uint64
}

// record is what a match knows about an event that has happened.
type record struct {
	key   string
	times int64
	last  kernel.Tick
	// open is set while the first actor has not chosen.
	open bool
	// answer is the key of the choice that applied the last time, or empty: while the question is open, if it was closed
	// because an actor left the game, and if there was none. byDefault is set if nobody chose it.
	answer    string
	byDefault bool
	// touched has an entry for each actor: one more than the tick at which the last occurrence that changed something for
	// the actor first did so, or 0 if none has. For the first actor it is when the event last happened. See Happened.
	touched []kernel.Tick
}

func (r record) compareKey(key string) int { return strings.Compare(r.key, key) }

// New returns events of which none has happened.
func New(set *content.Set) (*Events, error) {
	check := func(event string, effects []content.Effect) error {
		for _, e := range effects {
			if e.Kind == content.EffectRelation && !slices.Contains(diplomacy.AllCauses(), diplomacy.Cause(e.Cause)) {
				return fmt.Errorf("%w: %s has the unknown cause %q", ErrContent, event, e.Cause)
			}
		}
		return nil
	}
	for key, event := range set.Events.All() {
		err := check(key, event.Effects)
		for _, choice := range event.Choices {
			err = errors.Join(err, check(key, choice.Effects))
		}
		if err != nil {
			return nil, err
		}
	}
	return &Events{content: set}, nil
}

// Question is an event that waits for a choice.
type Question struct {
	Event content.Event
	// Asked is when it began to wait.
	Asked, Deadline kernel.Tick
}

// Questions returns the events that wait for a choice of a nation, in the order of their keys.
func (e *Events) Questions(m Match, nation world.NationID) []Question {
	var list []Question
	for _, r := range e.history {
		event, _ := e.content.Events.Get(r.key)
		if id, ok := nationByKey(m, event.Actors[0]); r.open && ok && id == nation {
			list = append(list, Question{event, r.last, r.last + timeout(event)})
		}
	}
	return list
}

// Occurrence is an event that has happened, as one of its actors may know it.
type Occurrence struct {
	Event content.Event
	// Tick is when it happened, for the first actor, and otherwise when it first changed something for the nation.
	Tick kernel.Tick
	// Answer is the key of the choice, only for the first actor, and ByDefault whether nobody made it in time. It is empty
	// if the question is open or was closed without an answer, and if there was none.
	Answer    string
	ByDefault bool
}

// Happened returns the events that a nation may know of, in the order of their keys.
//
// An event tells that its conditions held, so not everybody may hear of it. Only its actors do. The first one is asked, and so
// always knows. Any other hears of it only once it has changed something that this nation sees anyway: its own goods or money,
// or how it stands with another. Even then, it hears nothing if one of the conditions is about something that it may not
// know, see mayKnow. It is never told that there was a question, or the answer.
func (e *Events) Happened(m Match, nation world.NationID) []Occurrence {
	n, _ := m.World.Nation(nation)
	var list []Occurrence
	for i := range e.history {
		r := &e.history[i]
		event, _ := e.content.Events.Get(r.key)
		at := slices.Index(event.Actors, content.NationRef(n.Key))
		if !e.knows(r, event, at) {
			continue
		}
		o := Occurrence{Event: event, Tick: r.touched[at] - 1}
		if at == 0 {
			o.Answer, o.ByDefault = r.answer, r.byDefault
		}
		list = append(list, o)
	}
	return list
}

// knows reports whether an actor, by its place in the list, may know of an event that has happened. -1 is no actor.
func (e *Events) knows(r *record, event content.Event, actor int) bool {
	if actor < 0 || r.touched[actor] == 0 {
		return false
	}
	return actor == 0 || !slices.ContainsFunc(event.Conditions, func(c content.Condition) bool {
		return !e.mayKnow(c, event.Actors[actor])
	})
}

// mayKnow reports whether an actor that is not the first may learn that a condition held. It is decided by the kind, never
// for a single event, and a kind without a decision here stays secret.
func (e *Events) mayKnow(c content.Condition, actor content.NationRef) bool {
	switch c.Kind {
	case content.ConditionReputation: // It is public.
		return true
	case content.ConditionOwnsProvince:
		// Who had which land at the start is public. That it is still so, or no more, is told by what the event has changed for
		// the actor, which is why it hears of it at all.
		return true
	case content.ConditionRelation: // Only the two know how they stand.
		return c.Nation == actor || c.Other == actor
	case content.ConditionStock, content.ConditionTreasury: // What a nation has is for itself alone.
		return c.Nation == actor
	case content.ConditionEventHappened:
		// Whoever does not know of the other event must not learn of it here. That it did not happen is never told.
		i, happened := slices.BinarySearchFunc(e.history, string(c.Event), record.compareKey)
		if !happened || c.Not {
			return false
		}
		other, _ := e.content.Events.Get(string(c.Event))
		return e.knows(&e.history[i], other, slices.Index(other.Actors, actor))
	}
	return false
}

// Revision changes whenever Questions or Happened may give something else.
func (e *Events) Revision() uint64 { return e.revision }

func timeout(e content.Event) kernel.Tick {
	return kernel.Tick(e.TimeoutHours) * kernel.Tick(kernel.Governance)
}

// Run closes the questions whose time is over and lets events happen that are due. Call it at the economy
// cadence. An error means that the state can no longer be trusted.
func (e *Events) Run(m Match, tick kernel.Tick) error {
	year := m.Calendar.Year(tick)
	for key, event := range e.content.Events.All() {
		i, happened := slices.BinarySearchFunc(e.history, key, record.compareKey)
		if happened && e.history[i].open {
			if err := e.close(m, tick, event, &e.history[i]); err != nil {
				return err
			}
			continue
		}
		if year < event.Window.From || year > event.Window.To || happened && !e.again(m, tick, event, e.history[i]) {
			continue
		}
		if !present(m, event) || !e.allHold(m, event) {
			continue
		}
		if !happened {
			e.history = slices.Insert(e.history, i, record{key: key, touched: make([]kernel.Tick, len(event.Actors))})
		}
		r := &e.history[i]
		r.times++
		r.last = tick
		r.open = len(event.Choices) > 0
		r.answer, r.byDefault = "", false
		r.touched[0] = tick + 1
		e.revision++
		if err := r.applyAll(m, tick, event, event.Effects); err != nil {
			return fmt.Errorf("event %s: %w", key, err)
		}
	}
	return nil
}

// again reports whether an event that has happened may happen once more.
func (e *Events) again(m Match, tick kernel.Tick, event content.Event, r record) bool {
	return r.times < event.Times && tick-r.last >= kernel.Tick(event.EveryYears)*m.Calendar.YearLength()
}

// close applies the default when the time is over. If an actor has left the game, nothing applies.
func (e *Events) close(m Match, tick kernel.Tick, event content.Event, r *record) error {
	if !present(m, event) {
		r.open = false
		e.revision++
		return nil
	}
	if tick-r.last < timeout(event) {
		return nil
	}
	choice, _ := event.Choice(event.Default)
	r.open, r.answer, r.byDefault = false, choice.Key, true
	e.revision++
	if err := r.applyAll(m, tick, event, choice.Effects); err != nil {
		return fmt.Errorf("event %s: %w", event.Key, err)
	}
	return nil
}

// find returns the record and the choice if the event waits for the nation.
func (e *Events) find(
	m Match, tick kernel.Tick, nation world.NationID, key, choice string,
) (*record, content.Choice, error) {
	i, happened := slices.BinarySearchFunc(e.history, key, record.compareKey)
	if !happened || !e.history[i].open {
		return nil, content.Choice{}, ErrNoChoice
	}
	event, _ := e.content.Events.Get(key)
	id, _ := nationByKey(m, event.Actors[0])
	chosen, ok := event.Choice(choice)
	if id != nation || !ok || !present(m, event) || tick-e.history[i].last >= timeout(event) {
		return nil, content.Choice{}, ErrNoChoice
	}
	return &e.history[i], chosen, nil
}

// Choose answers an event that waits for the nation. It returns ErrNoChoice, and changes nothing, if there
// is no such event or choice. Any other error means that the state can no longer be trusted.
func (e *Events) Choose(m Match, tick kernel.Tick, nation world.NationID, event, choice string) error {
	r, chosen, err := e.find(m, tick, nation, event, choice)
	if err != nil {
		return err
	}
	r.open, r.answer = false, chosen.Key
	e.revision++
	asked, _ := e.content.Events.Get(event)
	if err := r.applyAll(m, tick, asked, chosen.Effects); err != nil {
		return fmt.Errorf("event %s: %w", event, err)
	}
	return nil
}

func nationByKey(m Match, key content.NationRef) (world.NationID, bool) {
	for n := range m.World.Nations() {
		if n.Key == string(key) {
			return n.ID, true
		}
	}
	return 0, false
}

// province returns a province of the map. The world has all of them.
func province(m Match, key content.ProvinceRef) world.Province {
	for p := range m.World.Provinces() {
		if p.Key == string(key) {
			return p
		}
	}
	return world.Province{}
}

// present reports whether all actors are in the match and still own land. A nation without any is out of
// the game, and so is one that has become a minor nation.
func present(m Match, event content.Event) bool {
	return !slices.ContainsFunc(event.Actors, func(key content.NationRef) bool {
		id, ok := nationByKey(m, key)
		if nation, _ := m.World.Nation(id); !ok || nation.Fallen {
			return true
		}
		for p := range m.World.Provinces() {
			if p.Owner == id {
				return false
			}
		}
		return true
	})
}

func (e *Events) allHold(m Match, event content.Event) bool {
	return !slices.ContainsFunc(event.Conditions, func(c content.Condition) bool { return e.holds(m, c) == c.Not })
}

// holds reports whether a condition holds, before Not is applied. Its nations are in the match, because
// they are actors.
func (e *Events) holds(m Match, c content.Condition) bool {
	nation, _ := nationByKey(m, c.Nation)
	account := economy.NationAccount(nation)
	switch c.Kind {
	case content.ConditionOwnsProvince:
		return province(m, c.Province).Owner == nation
	case content.ConditionRelation:
		other, _ := nationByKey(m, c.Other)
		value, _ := m.Relations.Relation(nation, other)
		return value >= c.Value
	case content.ConditionReputation:
		value, _ := m.Relations.Reputation(nation)
		return value >= c.Value
	case content.ConditionStock:
		return m.Ledger.Balance(account, economy.Asset(c.Good)) >= kernel.Quantity(c.Amount)
	case content.ConditionTreasury:
		return m.Ledger.Balance(account, economy.Money) >= kernel.Quantity(c.Money)
	default: // ConditionEventHappened, because the loader accepts no other kind.
		_, happened := slices.BinarySearchFunc(e.history, string(c.Event), record.compareKey)
		return happened
	}
}

// applyAll carries out effects of the event of the record, and remembers which actors can see that.
func (r *record) applyAll(m Match, tick kernel.Tick, event content.Event, effects []content.Effect) error {
	for _, effect := range effects {
		changed, err := apply(m, effect)
		if err != nil {
			return err
		}
		if !changed {
			continue
		}
		for i, actor := range event.Actors {
			first := r.touched[i] <= r.last // Later changes by the same occurrence are nothing new.
			if i > 0 && first && (actor == effect.Nation || actor == effect.Other) {
				r.touched[i] = tick + 1
			}
		}
	}
	return nil
}

// apply carries out an effect, and reports whether it changed anything. Its nations are in the match, because they are
// actors.
func apply(m Match, e content.Effect) (bool, error) {
	nation, _ := nationByKey(m, e.Nation)
	other, _ := nationByKey(m, e.Other)
	from, to := economy.NationAccount(nation), economy.NationAccount(other)
	switch e.Kind {
	case content.EffectRelation:
		return true, m.Relations.Record(diplomacy.Cause(e.Cause), nation, other)
	case content.EffectLoseGood:
		const tenthsPerPercent = 10 // A quantity is in thousandths.
		held := m.Ledger.Balance(from, economy.Asset(e.Good))
		lost, err := held.Mul(kernel.Quantity(e.Percent * tenthsPerPercent))
		if err != nil {
			return false, err
		}
		return move(m, from, economy.Outside, economy.Asset(e.Good), lost, economy.Loss)
	case content.EffectTransferGood:
		return move(m, from, to, economy.Asset(e.Good), kernel.Quantity(e.Amount), economy.Agreement)
	case content.EffectTransferMoney:
		return move(m, from, to, economy.Money, kernel.Quantity(e.Money), economy.Agreement)
	default: // EffectUnits, because the loader accepts no other kind.
		return addUnits(m, nation, e)
	}
}

// move moves an amount, or whatever is left of it, and reports whether that was anything.
func move(m Match, from, to economy.Account, asset economy.Asset, amount kernel.Quantity, reason economy.Reason) (bool, error) {
	amount = min(amount, m.Ledger.Balance(from, asset))
	if amount == 0 {
		return false, nil
	}
	return true, m.Ledger.Move(economy.Transfer{From: from, To: to, Asset: asset, Amount: amount, Reason: reason})
}

func addUnits(m Match, nation world.NationID, e content.Effect) (bool, error) {
	p := province(m, e.Province)
	if p.Holder() != nation { // Nobody joins in an occupied province.
		return false, nil
	}
	town, _ := m.World.Town(p.Town)
	for range e.Count {
		if _, err := m.AddUnit(nation, string(e.Unit), town.Hex); err != nil {
			return false, err
		}
	}
	return true, nil
}

// answers is the first version of a snapshot that has the answers and who was touched. Matches from before it do not know them.
const answers = 21

// State implements [kernel.Stateful]. When reading, use a value from [New].
func (e *Events) State(c *kernel.Coder) {
	kernel.CodeList(c, &e.history, func(c *kernel.Coder, r *record) {
		c.Text(&r.key)
		kernel.CodeInt(c, &r.times)
		kernel.CodeInt(c, &r.last)
		c.Bool(&r.open)
		if c.Since(answers) {
			c.Text(&r.answer)
			c.Bool(&r.byDefault)
			kernel.CodeList(c, &r.touched, func(c *kernel.Coder, t *kernel.Tick) { kernel.CodeInt(c, t) })
		}
	})
	if !c.Reading() || c.Err() != nil {
		return
	}
	for i := range e.history {
		r := &e.history[i]
		event, known := e.content.Events.Get(r.key)
		if !c.Since(answers) && known {
			r.touched = make([]kernel.Tick, len(event.Actors))
			r.touched[0] = r.last + 1
		}
		if !known || i > 0 && r.key <= e.history[i-1].key || r.times < 1 || r.times > max(event.Times, 1) ||
			r.last < 0 || r.open && len(event.Choices) == 0 || !r.valid(event) {
			c.Fail("the history of events is not valid")
			return
		}
	}
}

// valid checks what a snapshot says about the answer and the actors.
func (r *record) valid(event content.Event) bool {
	_, isChoice := event.Choice(r.answer)
	return (r.answer == "" || isChoice && !r.open) && (!r.byDefault || isChoice && r.answer == event.Default) &&
		len(r.touched) == len(event.Actors) && r.touched[0] == r.last+1 &&
		!slices.ContainsFunc(r.touched, func(t kernel.Tick) bool { return t < 0 })
}
