package tech

import (
	"cmp"
	"errors"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/effects"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// These errors say that a nation cannot learn a technology. Nothing has changed then.
var (
	// ErrUnknown reports a technology or a nation that does not exist.
	ErrUnknown = errors.New("no such technology or nation")
	// ErrTooEarly reports a technology before the year in which it existed anywhere.
	ErrTooEarly = errors.New("the technology does not exist yet")
	// ErrPrerequisite reports a technology that needs another one first.
	ErrPrerequisite = errors.New("the nation lacks a prerequisite")
)

// Tech holds what every nation knows and what it works on. Create it with [New]. It is not safe for
// concurrent use.
type Tech struct {
	rules    *rules
	nations  []nation // In ID order.
	revision uint64   // See Revision.
	// changed is called with the new effects of a nation that has learned something. See Follow.
	changed func(world.NationID, *effects.Effects)
}

type nation struct {
	id    world.NationID   // It never changes.
	fx    *effects.Effects // Of what is known, made once when that changes.
	known []techID         // In ascending order. It always holds the prerequisites too.
	queue []techID         // What to research, first things first. Nothing in it is known.
	// begun holds the work on technologies that are not known, in the order of their IDs. It stays when a
	// technology leaves the queue.
	begun []progress
	// discounts holds the percentage that contacts take off the price of each technology, by techID. It is
	// counted once in an economy tick, and 0 for what the nation knows.
	discounts []uint8
}

type progress struct {
	tech techID
	done kernel.Tick // More than 0, and less than rules.work.
}

// New returns the state at the start of a match, in which every nation knows its common, regional and head
// start technologies. Call [Tech.Follow] and [Tech.Meet] before the first tick.
func New(w *world.World, c calendar.Calendar) (*Tech, error) {
	r, err := newRules(w.Content(), c)
	if err != nil {
		return nil, err
	}
	t := &Tech{rules: r, changed: func(world.NationID, *effects.Effects) {}}
	for at := range w.Players() {
		n := nation{id: at.ID, discounts: make([]uint8, len(r.techs))}
		if err := t.start(&n, r.starting(at.Key)); err != nil {
			return nil, err
		}
		t.nations = append(t.nations, n)
	}
	return t, nil
}

// starting returns what a nation knows when the match starts. Package content checks it.
func (r *rules) starting(nation string) []techID {
	n, _ := r.set.Nations.Get(nation)
	var list []techID
	for _, key := range r.set.StartingTechs(n) {
		id, _ := r.find(key)
		list = append(list, id)
	}
	return list
}

func (t *Tech) start(n *nation, list []techID) error {
	for _, id := range list {
		if err := t.start(n, t.rules.techs[id].prerequisites); err != nil {
			return err
		}
		if err := t.learn(content.StartYear, n, id); err != nil {
			return err
		}
	}
	return nil
}

// Follow makes the technologies of all nations count, also after reading a state: it calls apply for each nation now, and again whenever
// one learns something.
func (t *Tech) Follow(apply func(world.NationID, *effects.Effects)) {
	t.changed = apply
	for i := range t.nations {
		t.nations[i].fx = t.effects(&t.nations[i])
		apply(t.nations[i].id, t.nations[i].fx)
	}
}

func (t *Tech) effects(n *nation) *effects.Effects {
	known := make([]content.TechRef, 0, len(n.known))
	for _, id := range n.known {
		known = append(known, t.rules.techs[id].key)
	}
	return effects.New(t.rules.set, known)
}

// learn is the only place where a nation gets to know a technology. It changes nothing if the nation knows it
// already.
func (t *Tech) learn(year int64, n *nation, id techID) error {
	rule := &t.rules.techs[id]
	switch {
	case year < rule.from:
		return ErrTooEarly
	case n.knows(id):
		return nil
	case !n.ready(rule):
		return ErrPrerequisite
	}
	i, _ := slices.BinarySearch(n.known, id)
	n.known = slices.Insert(n.known, i, id)
	n.queue = slices.DeleteFunc(n.queue, func(other techID) bool { return other == id })
	n.begun = slices.DeleteFunc(n.begun, func(p progress) bool { return p.tech == id })
	n.discounts[id] = 0
	t.revision++
	n.fx = t.effects(n)
	t.changed(n.id, n.fx)
	return nil
}

// Learn gives a technology to a nation, whatever the route. It returns ErrTooEarly before the year of the
// technology and ErrPrerequisite if the nation lacks another one. It is no error if the nation knows it.
func (t *Tech) Learn(tick kernel.Tick, id world.NationID, key content.TechRef) error {
	n := t.nation(id)
	tech, ok := t.rules.find(key)
	if n == nil || !ok {
		return ErrUnknown
	}
	return t.learn(t.Year(tick), n, tech)
}

// Effects returns what the technologies of a nation change, or nil if there is no such nation.
func (t *Tech) Effects(id world.NationID) *effects.Effects {
	n := t.nation(id)
	if n == nil {
		return nil
	}
	return n.fx
}

// Year returns the game year at a tick.
func (t *Tech) Year(tick kernel.Tick) int64 { return t.rules.calendar.Year(tick) }

// Available reports whether there is such a technology and its year has come, which is no secret.
func (t *Tech) Available(tick kernel.Tick, key content.TechRef) bool {
	id, ok := t.rules.find(key)
	return ok && t.Year(tick) >= t.rules.techs[id].from
}

// Knows reports whether a nation knows a technology. That is a secret of the nation.
func (t *Tech) Knows(id world.NationID, key content.TechRef) bool {
	n := t.nation(id)
	tech, ok := t.rules.find(key)
	return n != nil && ok && n.knows(tech)
}

// CanLearn reports whether a nation does not know a technology but all that it needs, whatever the year. That
// is a secret of the nation.
func (t *Tech) CanLearn(id world.NationID, key content.TechRef) bool {
	n := t.nation(id)
	tech, ok := t.rules.find(key)
	return n != nil && ok && !n.knows(tech) && n.ready(&t.rules.techs[tech])
}

// Revision changes whenever anything here does, so that a reader can tell that there is nothing new without
// looking. It is not part of the state.
func (t *Tech) Revision() uint64 { return t.revision }

// nation returns the state of a nation, or nil if there is none with this ID.
func (t *Tech) nation(id world.NationID) *nation {
	i, ok := t.position(id)
	if !ok {
		return nil
	}
	return &t.nations[i]
}

func (t *Tech) position(id world.NationID) (int, bool) {
	return slices.BinarySearchFunc(t.nations, id, func(n nation, id world.NationID) int { return cmp.Compare(n.id, id) })
}

func (n *nation) knows(id techID) bool {
	_, ok := slices.BinarySearch(n.known, id)
	return ok
}

// ready reports whether the nation knows all prerequisites.
func (n *nation) ready(rule *techRule) bool {
	return !slices.ContainsFunc(rule.prerequisites, func(id techID) bool { return !n.knows(id) })
}
