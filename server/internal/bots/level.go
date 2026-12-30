package bots

import (
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

// Levels are all levels of bots, from the weakest to the strongest.
var Levels = []string{"easy", "medium", "hard", "insane"}

// defaultLevel is used for a level that is not known.
const defaultLevel = "medium"

// Level says how well a bot plays. All of it is about what the brain thinks of and how often: no level sees more, has more
// or may do more than another. What each number means is in content/balance/bots.yaml.
type Level struct {
	// Interval is how many ticks lie between two decisions.
	Interval int64

	ResearchPayback int64 // Hours.
	Surveys         int64
	Granary         int64 // Hours.
	Luxuries        int64 // Hours.

	ArmyPeace, ArmyCause, ArmyFull int64 // Percent of the people.
	Garrisons                      int64

	Embassies    int64 // Hexes.
	Proposals    int64
	Courts       int64
	CongressLike int64 // Points of relation.

	WarOdds  int64 // Percent, or 0 if it never starts a war.
	WarCause int64 // 1 if it needs a cause.
	WarName  int64 // The reputation that it needs without one.
	Fronts   int64
	WarChest int64 // Ducats.
	Spies    int64

	Stock     int64 // Units of a good.
	Ask       int64 // Percent of the worth.
	Curiosity int64 // Thousandths of a ducat a minute.
	PactMight int64 // Percent.
	// WeighsEvents is 1 if it answers historical events by what they are worth to it, and 0 if it does what history did.
	WeighsEvents int64
}

// ErrLevels reports balance numbers of bots that are missing or make no sense.
var ErrLevels = errors.New("invalid balance of the bots")

// Prefix is how the balance numbers of all levels begin. The name of the level and that of the number follow.
const Prefix = "bot_"

// number is one of the numbers of a level, with its limits.
type number struct {
	name        string
	least, most int64
	of          func(*Level) *int64
	// skill marks a number whose 0 means that the level does not do it at all. A leaning does not teach it.
	skill bool
}

// interval is the name of the only number that the driver uses, and not the brain.
const interval = "interval_ticks"

// Everywhere is a distance in hexes that means everybody, also those whose land the nation does not know.
const Everywhere = 1000

var numbers = []number{
	{interval, 1, 3000, func(l *Level) *int64 { return &l.Interval }, false},
	{"research_payback_hours", 0, 720, func(l *Level) *int64 { return &l.ResearchPayback }, false},
	{"surveys", 0, 1000, func(l *Level) *int64 { return &l.Surveys }, false},
	{"granary_hours", 8, 72, func(l *Level) *int64 { return &l.Granary }, false},
	{"luxury_hours", 0, 72, func(l *Level) *int64 { return &l.Luxuries }, true},
	{"army_peace_percent", 0, 25, func(l *Level) *int64 { return &l.ArmyPeace }, false},
	{"army_cause_percent", 0, 25, func(l *Level) *int64 { return &l.ArmyCause }, false},
	{"army_full_percent", 0, 25, func(l *Level) *int64 { return &l.ArmyFull }, false},
	{"garrisons", 0, 2, func(l *Level) *int64 { return &l.Garrisons }, false},
	{"embassy_hexes", 0, Everywhere, func(l *Level) *int64 { return &l.Embassies }, true},
	{"proposals", 1, 10, func(l *Level) *int64 { return &l.Proposals }, false},
	{"courts", 0, 10, func(l *Level) *int64 { return &l.Courts }, true},
	{"congress_relation", -1000, 1000, func(l *Level) *int64 { return &l.CongressLike }, false},
	{"war_odds_percent", 0, 1000, func(l *Level) *int64 { return &l.WarOdds }, true},
	{"war_cause", 0, 1, func(l *Level) *int64 { return &l.WarCause }, false},
	{"war_reputation", 0, 100, func(l *Level) *int64 { return &l.WarName }, false},
	{"war_fronts", 1, 5, func(l *Level) *int64 { return &l.Fronts }, false},
	{"war_chest_ducats", 0, 1_000_000, func(l *Level) *int64 { return &l.WarChest }, false},
	{"spies", 0, 4, func(l *Level) *int64 { return &l.Spies }, true},
	{"stock_units", 10, 1000, func(l *Level) *int64 { return &l.Stock }, false},
	{"ask_percent", 80, 120, func(l *Level) *int64 { return &l.Ask }, false},
	{"study_worth", 0, 10_000, func(l *Level) *int64 { return &l.Curiosity }, false},
	{"pact_might_percent", 0, 1000, func(l *Level) *int64 { return &l.PactMight }, false},
	{"weighs_events", 0, 1, func(l *Level) *int64 { return &l.WeighsEvents }, false},
}

// LevelOf returns how a level plays by the balance numbers of the content. One that is not known plays like medium.
func LevelOf(set *content.Set, name string) (Level, error) {
	if !slices.Contains(Levels, name) {
		name = defaultLevel
	}
	var l Level
	var problems []error
	for _, n := range numbers {
		key := Prefix + name + "_" + n.name
		p, ok := set.Balance.Get(key)
		if !ok || p.Value < n.least || p.Value > n.most {
			problems = append(problems, fmt.Errorf("%w: %s must be from %d to %d", ErrLevels, key, n.least, n.most))
		}
		*n.of(&l) = p.Value
	}
	return l, errors.Join(problems...)
}

// CheckLevels returns an error if the balance numbers of any level or leaning, or that of the caretaker, are missing or make no sense.
func CheckLevels(set *content.Set) error {
	problems := make([]error, len(Levels), len(Levels)+2)
	for i, name := range Levels {
		_, problems[i] = LevelOf(set, name)
	}
	_, away := CaretakerAfter(set)
	problems = append(problems, checkLeanings(set), away)
	return errors.Join(problems...)
}
