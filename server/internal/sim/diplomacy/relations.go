package diplomacy

import (
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

var (
	// ErrBalance reports balance numbers that are missing or make no sense.
	ErrBalance = errors.New("invalid diplomacy balance")
	// ErrCause reports a cause that is not one of the Cause constants.
	ErrCause = errors.New("no such cause")
	// ErrNation reports a nation that is not in the match, or a nation paired with itself.
	ErrNation = errors.New("invalid nation")
)

// Points is what one cause adds to a relation or a reputation, or takes away.
type Points struct {
	Cause  Cause
	Points int64
}

// Relations holds the relation of every pair of nations and the reputation of every nation. Create it
// with [NewRelations]. It is not safe for concurrent use.
type Relations struct {
	relation, reputation scale
	nations              []world.NationID // In ascending order. It never changes.
	// pairs holds the relations by the position that pair returns, and nation reputations by the
	// position in nations.
	pairs, trust []tally
	revision     uint64 // See Revision.
}

// scale is the rules for one of the two values. It never changes.
type scale struct {
	minimum, maximum, start int64
	points                  []int64 // By position in causes.
	drift                   kernel.Tick
}

// tally holds the points of each cause that has any, in the order of causes. With the start of its scale
// they add up to a value within the limits.
type tally []entry

type entry struct {
	cause  int // Position in causes.
	points int64
}

// NewRelations returns relations without any history, with the rules in the balance numbers of the
// content. The nations can be in any order.
func NewRelations(set *content.Set, nations []world.NationID) (*Relations, error) {
	nations = slices.Clone(nations)
	slices.Sort(nations)
	if len(slices.Compact(slices.Clone(nations))) != len(nations) || slices.Contains(nations, 0) {
		return nil, fmt.Errorf("%w: a nation without an ID or given twice", ErrNation)
	}
	rules := reader{set: set}
	r := &Relations{
		relation:   rules.scale("relation", false),
		reputation: rules.scale("reputation", true),
		nations:    nations,
		pairs:      make([]tally, len(nations)*(len(nations)-1)/2),
		trust:      make([]tally, len(nations)),
	}
	if len(rules.problems) > 0 {
		return nil, errors.Join(rules.problems...)
	}
	return r, nil
}

// reader reads balance numbers and collects the problems.
type reader struct {
	set      *content.Set
	problems []error
}

func (r *reader) number(key string) int64 {
	p, ok := r.set.Balance.Get(key)
	if !ok {
		r.problems = append(r.problems, fmt.Errorf("%w: no %s", ErrBalance, key))
	}
	return p.Value
}

// scale reads the rules for one value. Reputation has a start, and only some causes change it.
func (r *reader) scale(name string, reputation bool) scale {
	known := len(r.problems)
	s := scale{minimum: r.number(name + "_minimum"), maximum: r.number(name + "_maximum")}
	if reputation {
		s.start = r.number(name + "_start")
	}
	hours := r.number(name + "_drift_hours")
	for _, cause := range causes {
		key := name + "_" + string(cause)
		if _, ok := r.set.Balance.Get(key); !ok && reputation {
			s.points = append(s.points, 0)
			continue
		}
		s.points = append(s.points, r.number(key))
	}
	if len(r.problems) > known {
		return s
	}
	if s.minimum >= s.maximum || s.start < s.minimum || s.start > s.maximum {
		r.problems = append(r.problems, fmt.Errorf("%w: %s must start within its limits", ErrBalance, name))
	}
	if hours <= 0 {
		r.problems = append(r.problems, fmt.Errorf("%w: %s_drift_hours must be positive", ErrBalance, name))
	}
	s.drift = kernel.Tick(hours) * kernel.Tick(kernel.Governance)
	return s
}

// Relation returns the relation between two nations, and whether they are two nations of the match. It
// is the same in both directions.
func (r *Relations) Relation(a, b world.NationID) (int64, bool) {
	i, ok := r.pair(a, b)
	if !ok {
		return 0, false
	}
	return r.relation.value(r.pairs[i]), true
}

// RelationCauses returns the points that add up to the relation between two nations. The order is that of
// [AllCauses], and causes without points are left out.
func (r *Relations) RelationCauses(a, b world.NationID) []Points {
	i, ok := r.pair(a, b)
	if !ok {
		return nil
	}
	return r.pairs[i].list()
}

// Reputation returns the reputation of a nation, and whether the nation is in the match.
func (r *Relations) Reputation(id world.NationID) (int64, bool) {
	i, ok := slices.BinarySearch(r.nations, id)
	if !ok {
		return 0, false
	}
	return r.reputation.value(r.trust[i]), true
}

// ReputationCauses returns the points that, added to the reputation that every nation starts with, give
// the reputation of a nation. The order is that of [AllCauses].
func (r *Relations) ReputationCauses(id world.NationID) []Points {
	i, ok := slices.BinarySearch(r.nations, id)
	if !ok {
		return nil
	}
	return r.trust[i].list()
}

// Record applies a cause to the relation between two nations and to the reputation of the actor. Points
// that would pass a limit are lost. On an error nothing changes.
func (r *Relations) Record(cause Cause, actor, other world.NationID) error {
	c := slices.Index(causes, cause)
	if c < 0 {
		return fmt.Errorf("%w: %q", ErrCause, cause)
	}
	pair, ok := r.pair(actor, other)
	if !ok {
		return fmt.Errorf("%w: %d and %d", ErrNation, actor, other)
	}
	nation, _ := slices.BinarySearch(r.nations, actor)
	r.pairs[pair] = r.relation.add(r.pairs[pair], c)
	r.trust[nation] = r.reputation.add(r.trust[nation], c)
	r.revision++
	return nil
}

// Condemn takes the reputation from a nation that a condemnation costs. No relation changes.
func (r *Relations) Condemn(id world.NationID) error {
	i, ok := slices.BinarySearch(r.nations, id)
	if !ok {
		return fmt.Errorf("%w: %d", ErrNation, id)
	}
	r.trust[i] = r.reputation.add(r.trust[i], slices.Index(causes, Condemned))
	r.revision++
	return nil
}

// Drift takes one point from every cause when a step is due. Call it at the governance cadence. The
// tick decides which steps are due, so it needs no state of its own.
func (r *Relations) Drift(tick kernel.Tick) {
	if tick%r.relation.drift == 0 || tick%r.reputation.drift == 0 {
		r.revision++
	}
	if tick%r.relation.drift == 0 {
		for i, t := range r.pairs {
			r.pairs[i] = r.relation.fade(t)
		}
	}
	if tick%r.reputation.drift == 0 {
		for i, t := range r.trust {
			r.trust[i] = r.reputation.fade(t)
		}
	}
}

// pair returns the position of two nations in pairs, which lists the pairs (0, 1), (0, 2), (1, 2),
// (0, 3) and so on.
func (r *Relations) pair(a, b world.NationID) (int, bool) {
	low, okLow := slices.BinarySearch(r.nations, min(a, b))
	high, okHigh := slices.BinarySearch(r.nations, max(a, b))
	return high*(high-1)/2 + low, okLow && okHigh && low != high
}

func (s *scale) value(t tally) int64 {
	sum := s.start
	for _, e := range t {
		sum += e.points
	}
	return sum
}

// add applies the points of a cause as far as the limits allow.
func (s *scale) add(t tally, cause int) tally {
	value := s.value(t)
	points := min(max(s.points[cause], s.minimum-value), s.maximum-value)
	i, found := slices.BinarySearchFunc(t, cause, func(e entry, c int) int { return e.cause - c })
	if found {
		t[i].points += points
	} else {
		t = slices.Insert(t, i, entry{cause, points})
	}
	return t.compact()
}

// fade moves every cause one point towards 0. When causes on one side outnumber those on the other, a
// value at a limit would pass it, so the largest cause then loses the rest.
func (s *scale) fade(t tally) tally {
	for i := range t {
		if t[i].points > 0 {
			t[i].points--
		} else {
			t[i].points++
		}
	}
	bySize := func(a, b entry) int { return int(a.points - b.points) }
	if over := s.value(t) - s.maximum; over > 0 {
		t.take(slices.MaxFunc(t, bySize).cause, over)
	} else if under := s.value(t) - s.minimum; under < 0 {
		t.take(slices.MinFunc(t, bySize).cause, under)
	}
	return t.compact()
}

func (t tally) take(cause int, points int64) {
	for i := range t {
		if t[i].cause == cause {
			t[i].points -= points
		}
	}
}

// compact drops the causes without points, so that equal tallies have equal data.
func (t tally) compact() tally {
	return slices.DeleteFunc(t, func(e entry) bool { return e.points == 0 })
}

func (t tally) list() []Points {
	out := make([]Points, 0, len(t))
	for _, e := range t {
		out = append(out, Points{causes[e.cause], e.points})
	}
	return out
}
