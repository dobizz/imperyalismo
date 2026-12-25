package content

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// FirstYear is the year in which every match starts.
const FirstYear = 1500

const (
	maxEventTimes   = 100
	maxTimeoutHours = 168
	maxEventUnits   = 20
)

// Event is a historical event that a match may or may not see. It happens as soon as the calendar is in
// its window, all its actors are still in the game and all its conditions hold. The rules are in
// sim/events.
type Event struct {
	Header
	Historical
	// Text tells players what happens.
	Text   string `content:"text"`
	Window Years  `content:"window"`
	// Actors are the nations without which the event cannot happen. The first one makes the choice. Only
	// actors can appear in conditions and effects.
	Actors     []NationRef `content:"actors"`
	Conditions []Condition `content:"conditions,optional"`
	// Times is how often the event can happen in a match. 0 stands for once.
	Times int64 `content:"times,optional"`
	// EveryYears is the shortest time between two occurrences.
	EveryYears int64 `content:"every_years,optional"`
	// Effects apply at once, whatever is chosen.
	Effects []Effect `content:"effects,optional"`
	// Choices are the options of the first actor. An event has none or at least two.
	Choices []Choice `content:"choices,optional"`
	// Default is the key of the choice that applies if the actor does not choose in time.
	Default string `content:"default,optional"`
	// TimeoutHours is how long the actor has to choose, in hours of real time and not of the calendar.
	TimeoutHours int64 `content:"timeout_hours,optional"`
}

// Years is a period that includes both of its years.
type Years struct {
	From int64 `content:"from"`
	To   int64 `content:"to"`
}

func (y Years) validate() []violation {
	var out []violation
	if y.From < FirstYear {
		out = append(out, violation{"from", fmt.Sprintf("must be %d or later", FirstYear)})
	}
	if y.To < y.From {
		out = append(out, violation{"to", "must not be before from"})
	}
	return out
}

// Choice is one option of an event.
type Choice struct {
	// Key is unique within the event.
	Key     string   `content:"key"`
	Name    string   `content:"name"`
	Effects []Effect `content:"effects,optional"`
}

// Choice returns the choice with a key, and whether it exists.
func (e Event) Choice(key string) (Choice, bool) {
	i := slices.IndexFunc(e.Choices, func(c Choice) bool { return c.Key == key })
	if i < 0 {
		return Choice{}, false
	}
	return e.Choices[i], true
}

func (e Event) validate() []violation {
	out := e.Historical.validate()
	switch {
	case e.Times < 0 || e.Times > maxEventTimes:
		out = append(out, violation{"times", fmt.Sprintf("must be from 1 to %d", maxEventTimes)})
	case e.Times > 1 && e.EveryYears <= 0:
		out = append(out, violation{"times", "an event that repeats needs every_years above 0"})
	case e.Times <= 1 && e.EveryYears != 0:
		out = append(out, violation{"every_years", "only allowed if times is above 1"})
	}
	if len(e.Choices) == 0 {
		if len(e.Effects) == 0 {
			out = append(out, violation{"", "an event needs effects or choices"})
		}
		if e.Default != "" {
			out = append(out, violation{"default", "only allowed with choices"})
		}
		if e.TimeoutHours != 0 {
			out = append(out, violation{"timeout_hours", "only allowed with choices"})
		}
	} else {
		out = append(out, e.validateChoices()...)
	}
	for i, c := range e.Conditions {
		out = append(out, e.outsiders(fmt.Sprintf("conditions[%d]", i), "conditions", c.Nation, c.Other)...)
		if string(c.Event) == e.Key && e.Key != "" && !c.Not {
			out = append(out, violation{"conditions", "the event waits for itself"})
		}
	}
	for i, effect := range e.Effects {
		out = append(out, e.outsiders(fmt.Sprintf("effects[%d]", i), "effects", effect.Nation, effect.Other)...)
	}
	return out
}

func (e Event) validateChoices() []violation {
	var out []violation
	if len(e.Choices) == 1 {
		out = append(out, violation{"choices", "must have at least two, or none"})
	}
	for i, c := range e.Choices {
		if !keyPattern.MatchString(c.Key) {
			out = append(out, violation{"choices", fmt.Sprintf("bad key %q", c.Key)})
		}
		if first := slices.IndexFunc(e.Choices, func(o Choice) bool { return o.Key == c.Key }); first < i {
			out = append(out, violation{"choices", fmt.Sprintf("key %q is given more than once", c.Key)})
		}
		for j, effect := range c.Effects {
			out = append(out, e.outsiders(fmt.Sprintf("choices[%d].effects[%d]", i, j), "choices", effect.Nation, effect.Other)...)
		}
	}
	if _, ok := e.Choice(e.Default); !ok {
		out = append(out, violation{"default", "must be the key of one of the choices"})
	}
	if e.TimeoutHours < 1 || e.TimeoutHours > maxTimeoutHours {
		out = append(out, violation{"timeout_hours", fmt.Sprintf("must be from 1 to %d", maxTimeoutHours)})
	}
	return out
}

// outsiders reports nations that are not actors.
func (e Event) outsiders(at, field string, nations ...NationRef) []violation {
	var out []violation
	for _, n := range nations {
		if n != "" && !slices.Contains(e.Actors, n) {
			out = append(out, violation{field, fmt.Sprintf("%s: %q is not one of the actors", at, n)})
		}
	}
	return out
}

// The kinds of condition. Each holds for the nation in the field nation, except ConditionEventHappened.
const (
	// ConditionOwnsProvince holds if the nation owns the province.
	ConditionOwnsProvince = "owns_province"
	// ConditionRelation holds if the relation with the other nation is at least the value.
	ConditionRelation = "relation_at_least"
	// ConditionReputation holds if the reputation is at least the value.
	ConditionReputation = "reputation_at_least"
	// ConditionStock holds if the national stockpile has at least the amount of the good.
	ConditionStock = "stock_at_least"
	// ConditionTreasury holds if the treasury has at least the money.
	ConditionTreasury = "treasury_at_least"
	// ConditionEventHappened holds if another event has happened in the match.
	ConditionEventHappened = "event_happened"
)

// Condition is something that must hold for an event to happen. The kind decides which other fields it
// has.
type Condition struct {
	Kind string `content:"kind"`
	// Not turns the condition round.
	Not      bool        `content:"not,optional"`
	Nation   NationRef   `content:"nation,optional"`
	Other    NationRef   `content:"other,optional"`
	Province ProvinceRef `content:"province,optional"`
	Good     GoodRef     `content:"good,optional"`
	// Amount is in thousandths of a unit.
	Amount int64 `content:"amount,optional"`
	// Money is in thousandths of a ducat.
	Money int64 `content:"money,optional"`
	// Value is a relation or a reputation in points. It may be 0 or left out.
	Value int64    `content:"value,optional"`
	Event EventRef `content:"event,optional"`
}

var conditionFields = map[string][]string{
	ConditionOwnsProvince:  {"nation", "province"},
	ConditionRelation:      {"nation", "other", "value"},
	ConditionReputation:    {"nation", "value"},
	ConditionStock:         {"nation", "good", "amount"},
	ConditionTreasury:      {"nation", "money"},
	ConditionEventHappened: {"event"},
}

func (c Condition) validate() []violation {
	out := checkFields(c.Kind, conditionFields, []givenField{
		{"nation", c.Nation != ""},
		{"other", c.Other != ""},
		{"province", c.Province != ""},
		{"good", c.Good != ""},
		{"amount", c.Amount != 0},
		{"money", c.Money != 0},
		{"value", c.Value != 0},
		{"event", c.Event != ""},
	})
	out = append(out, notNegative("amount", c.Amount)...)
	out = append(out, notNegative("money", c.Money)...)
	return append(out, twoNations(c.Nation, c.Other)...)
}

// The kinds of effect. An effect never fails: it takes at most what is there.
const (
	// EffectRelation records a cause in the relation of the nation with the other one, and in the
	// reputation of the nation. The points of the cause are balance numbers.
	EffectRelation = "relation"
	// EffectLoseGood destroys a share of the nation's stock of a good.
	EffectLoseGood = "lose_good"
	// EffectTransferGood moves an amount of a good from the nation to the other one.
	EffectTransferGood = "transfer_good"
	// EffectTransferMoney moves money from the nation to the other one.
	EffectTransferMoney = "transfer_money"
	// EffectUnits gives the nation units in the town of a province, if it owns the province.
	EffectUnits = "units"
)

// Effect is something that an event changes. The kind decides which other fields it has.
type Effect struct {
	Kind   string    `content:"kind"`
	Nation NationRef `content:"nation"`
	Other  NationRef `content:"other,optional"`
	// Cause is the name of a cause in the balance numbers relation_<cause>.
	Cause string  `content:"cause,optional"`
	Good  GoodRef `content:"good,optional"`
	// Percent is the share that is lost.
	Percent int64 `content:"percent,optional"`
	// Amount is in thousandths of a unit.
	Amount int64 `content:"amount,optional"`
	// Money is in thousandths of a ducat.
	Money    int64       `content:"money,optional"`
	Unit     UnitRef     `content:"unit,optional"`
	Province ProvinceRef `content:"province,optional"`
	// Count is a number of units.
	Count int64 `content:"count,optional"`
}

var effectFields = map[string][]string{
	EffectRelation:      {"nation", "other", "cause"},
	EffectLoseGood:      {"nation", "good", "percent"},
	EffectTransferGood:  {"nation", "other", "good", "amount"},
	EffectTransferMoney: {"nation", "other", "money"},
	EffectUnits:         {"nation", "unit", "province", "count"},
}

func (e Effect) validate() []violation {
	out := checkFields(e.Kind, effectFields, []givenField{
		{"other", e.Other != ""},
		{"cause", e.Cause != ""},
		{"good", e.Good != ""},
		{"percent", e.Percent != 0},
		{"amount", e.Amount != 0},
		{"money", e.Money != 0},
		{"unit", e.Unit != ""},
		{"province", e.Province != ""},
		{"count", e.Count != 0},
	})
	if e.Percent < 0 || e.Percent > 100 {
		out = append(out, violation{"percent", "must be from 1 to 100"})
	}
	if e.Count < 0 || e.Count > maxEventUnits {
		out = append(out, violation{"count", fmt.Sprintf("must be from 1 to %d", maxEventUnits)})
	}
	out = append(out, notNegative("amount", e.Amount)...)
	out = append(out, notNegative("money", e.Money)...)
	return append(out, twoNations(e.Nation, e.Other)...)
}

type givenField struct {
	name  string
	given bool
}

// checkFields checks that a condition or effect has the fields of its kind and no others. A value may be
// left out, because 0 is a value too.
func checkFields(kind string, kinds map[string][]string, fields []givenField) []violation {
	wanted, ok := kinds[kind]
	if !ok {
		return []violation{{"kind", "must be one of " + strings.Join(slices.Sorted(maps.Keys(kinds)), ", ")}}
	}
	var out []violation
	for _, f := range fields {
		switch want := slices.Contains(wanted, f.name); {
		case f.given && !want:
			out = append(out, violation{f.name, "not allowed for the kind " + kind})
		case !f.given && want && f.name != "value":
			out = append(out, violation{"kind", fmt.Sprintf("%s needs %s", kind, f.name)})
		}
	}
	return out
}

func notNegative(field string, n int64) []violation {
	if n < 0 {
		return []violation{{field, "must not be negative"}}
	}
	return nil
}

func twoNations(nation, other NationRef) []violation {
	if nation != "" && nation == other {
		return []violation{{"other", "must be another nation"}}
	}
	return nil
}

// checkEvents reports what does not fit the map, the units and the balance numbers.
func (l *loader) checkEvents(set *Set) {
	for key, e := range set.Events.All() {
		at := l.keys[KindEvents][key]
		for i, actor := range e.Actors {
			if n, _ := set.Nations.Get(string(actor)); n.Minor {
				l.report(at, "actors[%d]: %q is a minor nation, which decides nothing", i, actor)
			}
		}
		for i, c := range e.Conditions {
			if province, _ := set.Map.Get(string(c.Province)); c.Province != "" && province.Type != ProvinceLand {
				l.report(at, "conditions[%d]: %q is a sea zone", i, c.Province)
			}
		}
		l.checkEffects(set, at, "effects", e.Effects)
		for i, c := range e.Choices {
			l.checkEffects(set, at, fmt.Sprintf("choices[%d].effects", i), c.Effects)
		}
	}
}

func (l *loader) checkEffects(set *Set, at position, field string, effects []Effect) {
	for i, e := range effects {
		switch e.Kind {
		case EffectRelation:
			if _, ok := set.Balance.Get("relation_" + e.Cause); !ok {
				l.report(at, "%s[%d]: %q is not a cause, because the balance has no %q", field, i, e.Cause, "relation_"+e.Cause)
			}
		case EffectUnits:
			if unit, _ := set.Units.Get(string(e.Unit)); unit.Naval() {
				l.report(at, "%s[%d]: %q is a ship, which cannot start in a town", field, i, e.Unit)
			}
			if province, _ := set.Map.Get(string(e.Province)); province.Type != ProvinceLand {
				l.report(at, "%s[%d]: %q is a sea zone", field, i, e.Province)
			}
		}
	}
}
