// Package effects works out what the technologies of a nation change. It is the only thing that the other
// systems see of package tech, which makes a new value whenever a nation learns something.
package effects

import (
	"github.com/dobizz/imperyalismo/server/internal/content"
)

// Effects is what a nation can do and how its numbers change because of what it knows. It never changes. Nil
// is a nation without any technology: nothing changes, and what needs a technology is locked.
//
// If several technologies change the same number, their percentages are added and applied once. The result
// is rounded down.
type Effects struct {
	// Both are for lookup only.
	known   map[content.TechRef]bool
	changes map[target]int64 // In percent.
}

// target is a number that a technology can change.
type target struct{ kind, what, stat string }

// New returns the effects of technologies, which must be in the content.
func New(set *content.Set, known []content.TechRef) *Effects {
	e := &Effects{known: map[content.TechRef]bool{}, changes: map[target]int64{}}
	for _, key := range known {
		e.known[key] = true
		t, _ := set.Techs.Get(string(key))
		for _, x := range t.Effects {
			switch x.Kind {
			case content.TechEffectBalance:
				e.changes[target{kind: x.Kind, what: string(x.Number)}] += x.Percent
			case content.TechEffectOutput:
				e.changes[target{kind: x.Kind, what: string(x.Good)}] += x.Percent
			case content.TechEffectUnit:
				e.changes[target{x.Kind, x.Class, x.Stat}] += x.Percent
			}
			// What is unlocked names its technologies itself, see Allows.
		}
	}
	return e
}

// Allows reports whether the nation knows every technology that something requires.
func (e *Effects) Allows(requires []content.TechRef) bool {
	for _, key := range requires {
		if e == nil || !e.known[key] {
			return false
		}
	}
	return true
}

// Number returns a balance number as it is for the nation. Which numbers can differ between nations is
// decided in package content.
func (e *Effects) Number(key string, value int64) int64 {
	return e.change(target{kind: content.TechEffectBalance, what: key}, value)
}

// Output returns what a building of the nation makes of a good.
func (e *Effects) Output(good string, value int64) int64 {
	return e.change(target{kind: content.TechEffectOutput, what: good}, value)
}

// Unit returns a stat of a unit of a class, which are constants of package content.
func (e *Effects) Unit(class, stat string, value int64) int64 {
	return e.change(target{content.TechEffectUnit, class, stat}, value)
}

func (e *Effects) change(t target, value int64) int64 {
	if e == nil || e.changes[t] == 0 {
		return value
	}
	return Percent(value, max(0, 100+e.changes[t]))
}

// Percent returns a percentage of a value, rounded down. Neither may be negative.
func Percent(value, percent int64) int64 {
	return value/100*percent + value%100*percent/100 // In two parts, so that it cannot overflow on the way.
}
