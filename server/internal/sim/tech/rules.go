package tech

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// ErrBalance reports balance numbers that are missing or make no sense.
var ErrBalance = errors.New("invalid technology balance")

// techID is the position of a technology in rules.techs.
type techID uint16

// rules is what the content says, with the prices for the length of this match. It never changes.
type rules struct {
	set          *content.Set
	calendar     calendar.Calendar
	techs        []techRule // In key order.
	queueLimit   int
	costPercent  int64 // Before the technologies of a nation change it.
	perContact   int   // Percent that each contact takes off a price.
	mostDiscount int   // The most that all of them do.
	// work is how long a technology takes. Progress is counted in the same ticks.
	work kernel.Tick
}

type techRule struct {
	key           content.TechRef
	from          int64 // The first year in which anyone can know it.
	prerequisites []techID
	price         Price // At 100% of the cost and without a discount.
}

// Price is what a technology costs, in thousandths.
type Price struct{ Money, Paper kernel.Quantity }

func newRules(set *content.Set, c calendar.Calendar) (*rules, error) {
	const (
		largeRate  = 1_000_000 // Far above any sensible number, and small enough that no price overflows.
		largeValue = 1_000_000
	)
	var problems []error
	number := func(key string, least, most int64) int64 {
		p, ok := set.Balance.Get(key)
		if !ok || p.Value < least || p.Value > most {
			problems = append(problems, fmt.Errorf("%w: %s must be from %d to %d", ErrBalance, key, least, most))
			return least
		}
		return p.Value
	}
	r := &rules{
		set: set, calendar: c,
		queueLimit:   int(number("research_queue_limit", 1, 100)),
		costPercent:  number("research_cost_percent", 0, 1000),
		perContact:   int(number("research_discount_percent", 0, 100)),
		mostDiscount: int(number("research_discount_maximum_percent", 0, 100)),
		work:         kernel.Tick(number("research_years", 1, 100)) * c.YearLength(),
	}
	money, paper := number("research_money_per_value", 0, largeRate), number("research_paper_per_value", 0, largeRate)
	ids := map[content.TechRef]techID{} // For lookup only.
	for key := range set.Techs.All() {
		if len(ids) > math.MaxUint16 {
			return nil, fmt.Errorf("%w: too many technologies", ErrBalance)
		}
		ids[content.TechRef(key)] = techID(len(ids)) //nolint:gosec // Checked above.
	}
	for key, t := range set.Techs.All() {
		rule := techRule{key: content.TechRef(key), from: t.AvailableFrom}
		for _, p := range t.Prerequisites {
			rule.prerequisites = append(rule.prerequisites, ids[p])
		}
		value := number(content.TechValuePrefix+key, 1, largeValue)
		// The rates are for a game year of an hour, so a price is the same share of what a nation earns in a
		// match of any length. None of this can overflow within the limits above.
		perYear := func(rate int64) kernel.Quantity {
			q, _ := kernel.Quantity(rate*value).Scale(int64(c.YearLength()), int64(kernel.Governance))
			return q
		}
		rule.price = Price{perYear(money), perYear(paper)}
		r.techs = append(r.techs, rule)
	}
	return r, errors.Join(problems...)
}

// find returns the technology with a key, and whether there is one.
func (r *rules) find(key content.TechRef) (techID, bool) {
	i, ok := slices.BinarySearchFunc(r.techs, key, func(t techRule, key content.TechRef) int {
		switch {
		case t.key < key:
			return -1
		case t.key > key:
			return 1
		}
		return 0
	})
	return techID(i), ok //nolint:gosec // At most the number of technologies.
}
