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
}

// record is what a match knows about an event that has happened.
type record struct {
	key   string
	times int64
	last  kernel.Tick
	// open is set while the first actor has not chosen.
	open bool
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
	Event    content.Event
	Deadline kernel.Tick
}

// Questions returns the events that wait for a choice of a nation, in the order of their keys.
func (e *Events) Questions(m Match, nation world.NationID) []Question {
	var list []Question
	for _, r := range e.history {
		event, _ := e.content.Events.Get(r.key)
		if id, ok := nationByKey(m, event.Actors[0]); r.open && ok && id == nation {
			list = append(list, Question{event, r.last + timeout(event)})
		}
	}
	return list
}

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
			e.history = slices.Insert(e.history, i, record{key: key})
		}
		r := &e.history[i]
		r.times++
		r.last = tick
		r.open = len(event.Choices) > 0
		if err := applyAll(m, event.Effects); err != nil {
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
		return nil
	}
	if tick-r.last < timeout(event) {
		return nil
	}
	r.open = false
	choice, _ := event.Choice(event.Default)
	if err := applyAll(m, choice.Effects); err != nil {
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
	r.open = false
	if err := applyAll(m, chosen.Effects); err != nil {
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

func applyAll(m Match, effects []content.Effect) error {
	for _, effect := range effects {
		if err := apply(m, effect); err != nil {
			return err
		}
	}
	return nil
}

// apply carries out an effect. Its nations are in the match, because they are actors.
func apply(m Match, e content.Effect) error {
	nation, _ := nationByKey(m, e.Nation)
	other, _ := nationByKey(m, e.Other)
	from, to := economy.NationAccount(nation), economy.NationAccount(other)
	switch e.Kind {
	case content.EffectRelation:
		return m.Relations.Record(diplomacy.Cause(e.Cause), nation, other)
	case content.EffectLoseGood:
		const tenthsPerPercent = 10 // A quantity is in thousandths.
		held := m.Ledger.Balance(from, economy.Asset(e.Good))
		lost, err := held.Mul(kernel.Quantity(e.Percent * tenthsPerPercent))
		if err != nil {
			return err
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

// move moves an amount, or whatever is left of it.
func move(m Match, from, to economy.Account, asset economy.Asset, amount kernel.Quantity, reason economy.Reason) error {
	amount = min(amount, m.Ledger.Balance(from, asset))
	if amount == 0 {
		return nil
	}
	return m.Ledger.Move(economy.Transfer{From: from, To: to, Asset: asset, Amount: amount, Reason: reason})
}

func addUnits(m Match, nation world.NationID, e content.Effect) error {
	p := province(m, e.Province)
	if p.Holder() != nation { // Nobody joins in an occupied province.
		return nil
	}
	town, _ := m.World.Town(p.Town)
	for range e.Count {
		if _, err := m.AddUnit(nation, string(e.Unit), town.Hex); err != nil {
			return err
		}
	}
	return nil
}

// State implements [kernel.Stateful]. When reading, use a value from [New].
func (e *Events) State(c *kernel.Coder) {
	kernel.CodeList(c, &e.history, func(c *kernel.Coder, r *record) {
		c.Text(&r.key)
		kernel.CodeInt(c, &r.times)
		kernel.CodeInt(c, &r.last)
		c.Bool(&r.open)
	})
	if !c.Reading() || c.Err() != nil {
		return
	}
	for i, r := range e.history {
		event, known := e.content.Events.Get(r.key)
		if !known || i > 0 && r.key <= e.history[i-1].key || r.times < 1 || r.times > max(event.Times, 1) ||
			r.last < 0 || r.open && len(event.Choices) == 0 {
			c.Fail("the history of events is not valid")
			return
		}
	}
}
