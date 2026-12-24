package tech

import (
	"errors"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

func TestAdvance(t *testing.T) {
	t.Parallel()
	g := newGame(t, 7)
	n := g.nation("venice")
	key := g.open(n, 1)[0]
	work := g.tech.rules.work
	done := func() kernel.Tick {
		if at, begun := n.progress(g.id(key)); begun {
			return n.begun[at].done
		}
		return 0
	}
	revision := g.tech.Revision()
	g.must(g.tech.Advance(300, n.id, key, 30))
	if done() != work*30/100 || g.tech.Revision() == revision {
		t.Errorf("%d of %d is done after 30%%", done(), work)
	}
	g.must(g.tech.Validate(g.w))
	if price := g.has(n); price != (Price{}) {
		t.Errorf("it cost %v", price)
	}
	g.must(g.tech.Advance(300, n.id, key, 69))
	if n.knows(g.id(key)) {
		t.Error("99% is enough")
	}
	g.must(g.tech.Advance(300, n.id, key, 30))
	if !n.knows(g.id(key)) || done() != 0 {
		t.Error("the finished work teaches nothing")
	}
	g.must(g.tech.Advance(300, n.id, key, 30)) // It knows it already.
	if done() != 0 {
		t.Error("a known technology is worked on")
	}
	g.must(g.tech.Validate(g.w))
}

func TestAdvanceRefuses(t *testing.T) {
	t.Parallel()
	g := newGame(t, 7)
	n := g.nation("venice")
	const late = 1_000_000_000
	var locked content.TechRef // One whose year has come, but not the prerequisite.
	for _, rule := range g.tech.rules.techs {
		if g.tech.Available(late, rule.key) && g.tech.obstacle(n, g.id(rule.key), g.tech.Year(late)) == WaitForPrerequisite {
			locked = rule.key
		}
	}
	if locked == "" {
		t.Fatal("no technology lacks only a prerequisite")
	}
	if err := g.tech.Advance(late, n.id, locked, 100); !errors.Is(err, ErrPrerequisite) {
		t.Errorf("without a prerequisite: %v", err)
	}
	if err := g.tech.Advance(late, n.id, "alchemy", 100); !errors.Is(err, ErrUnknown) {
		t.Errorf("no such technology: %v", err)
	}
	if err := g.tech.Advance(late, 99, locked, 100); !errors.Is(err, ErrUnknown) {
		t.Errorf("no such nation: %v", err)
	}
	if len(n.begun) != 0 {
		t.Error("a refusal left some work")
	}
}
