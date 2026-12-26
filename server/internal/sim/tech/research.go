package tech

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// paper is the good that research uses up.
const paper economy.Asset = "paper"

// Queue adds a technology to the end of the research queue of a nation, also before its year and before the
// nation knows its prerequisites.
//
// The result is Malformed if there is no such technology, and NotAble if the nation knows it, has it in the
// queue, or the queue is full.
func (t *Tech) Queue(id world.NationID, key content.TechRef) kernel.Result {
	n := t.nation(id)
	tech, ok := t.rules.find(key)
	switch {
	case !ok:
		return kernel.Malformed
	case n.knows(tech), slices.Contains(n.queue, tech), len(n.queue) >= t.rules.queueLimit:
		return kernel.NotAble
	}
	n.queue = append(n.queue, tech)
	t.revision++
	return kernel.Accepted
}

// Queued reports whether a technology is in the research queue of a nation.
func (t *Tech) Queued(id world.NationID, key content.TechRef) bool {
	n := t.nation(id)
	tech, ok := t.rules.find(key)
	return n != nil && ok && slices.Contains(n.queue, tech)
}

// Move puts a technology that is [Tech.Queued] at a position, where 0 is the front. A position past the end
// means the last.
func (t *Tech) Move(id world.NationID, key content.TechRef, position int) {
	n := t.nation(id)
	tech, _ := t.rules.find(key)
	i := slices.Index(n.queue, tech)
	n.queue = slices.Delete(n.queue, i, i+1)
	n.queue = slices.Insert(n.queue, min(max(position, 0), len(n.queue)), tech)
	t.revision++
}

// Cancel takes a technology that is [Tech.Queued] out of the queue. The work that is done stays, and nothing
// is paid back.
func (t *Tech) Cancel(id world.NationID, key content.TechRef) {
	n := t.nation(id)
	tech, _ := t.rules.find(key)
	n.queue = slices.DeleteFunc(n.queue, func(other techID) bool { return other == tech })
	t.revision++
}

// Stop ends the research of a nation that has lost the game. It still knows what it knew.
func (t *Tech) Stop(id world.NationID) {
	if n := t.nation(id); n != nil {
		n.queue, n.begun = nil, nil
		t.revision++
	}
}

// Run is the economy tick: it counts the contacts of all nations and then does the work of each. It comes
// after the economy, the military and the treaties, so research gets what upkeep and all orders of the player have left.
func (t *Tech) Run(
	w *world.World, e *economy.Economy, l *economy.Ledger, treaties *diplomacy.Treaties, tick kernel.Tick,
) error {
	t.Meet(w, e, treaties)
	for i := range t.nations {
		n := &t.nations[i]
		if e.Finances(l, n.id).Stage >= economy.Insolvent {
			continue
		}
		if err := t.research(l, n, t.Year(tick)); err != nil {
			return fmt.Errorf("research of nation %d: %w", n.id, err)
		}
	}
	return nil
}

// research does one economy tick of work on the first technology in the queue that can proceed. If the nation
// lacks money or paper, it does nothing and takes nothing.
func (t *Tech) research(l *economy.Ledger, n *nation, year int64) error {
	i := slices.IndexFunc(n.queue, func(id techID) bool { return t.obstacle(n, id, year) == NoWait })
	if i < 0 {
		return nil
	}
	id := n.queue[i]
	at, begun := n.progress(id)
	var done kernel.Tick
	if begun {
		done = n.begun[at].done
	}
	next := t.next(done)
	cost := t.price(n, id).between(done, next, t.rules.work)
	if !affordable(l, n.id, cost) {
		return nil
	}
	if err := l.Move(cost.transfers(n.id)...); err != nil {
		return err
	}
	return t.reach(n, id, next, year)
}

// reach sets the progress of a technology that [Tech.obstacle] says nothing against, and teaches it if the work
// is done.
func (t *Tech) reach(n *nation, id techID, done kernel.Tick, year int64) error {
	t.revision++
	at, begun := n.progress(id)
	switch {
	case done == t.rules.work:
		return t.learn(year, n, id)
	case begun:
		n.begun[at].done = done
	default:
		n.begun = slices.Insert(n.begun, at, progress{id, done})
	}
	return nil
}

// Advance adds a percentage of the whole work on a technology to what a nation has done, for nothing. The nation
// learns it if that completes the work. The errors are those of [Tech.Learn], also for a part of the work, and it
// is no error if the nation knows the technology.
func (t *Tech) Advance(tick kernel.Tick, id world.NationID, key content.TechRef, percent int64) error {
	n := t.nation(id)
	tech, ok := t.rules.find(key)
	if n == nil || !ok {
		return ErrUnknown
	}
	if n.knows(tech) {
		return nil
	}
	year := t.Year(tick)
	switch t.obstacle(n, tech, year) {
	case WaitForYear:
		return ErrTooEarly
	case WaitForPrerequisite:
		return ErrPrerequisite
	}
	var done kernel.Tick
	if at, begun := n.progress(tech); begun {
		done = n.begun[at].done
	}
	added := max(1, t.rules.work*kernel.Tick(percent)/100)
	return t.reach(n, tech, min(done+added, t.rules.work), year)
}

// next returns the progress after another economy tick of work.
func (t *Tech) next(done kernel.Tick) kernel.Tick {
	return min(done+kernel.Tick(kernel.Economy), t.rules.work)
}

// obstacle returns what keeps a nation from working on a technology, apart from what that costs.
func (t *Tech) obstacle(n *nation, id techID, year int64) Wait {
	rule := &t.rules.techs[id]
	switch {
	case year < rule.from:
		return WaitForYear
	case !n.ready(rule):
		return WaitForPrerequisite
	}
	return NoWait
}

// progress returns the place of a technology in begun, and whether it is there.
func (n *nation) progress(id techID) (int, bool) {
	return slices.BinarySearchFunc(n.begun, id, func(p progress, id techID) int { return cmp.Compare(p.tech, id) })
}

// price returns what the whole technology costs the nation now.
func (t *Tech) price(n *nation, id techID) Price {
	// What a technology changes about research counts for all others at once.
	percent := n.fx.Number("research_cost_percent", t.rules.costPercent)
	full := t.rules.techs[id].price
	part := func(q kernel.Quantity) kernel.Quantity {
		q, _ = q.Scale(percent*int64(100-n.discounts[id]), 100*100) // Within the limits of newRules, so it cannot overflow.
		return q
	}
	return Price{part(full.Money), part(full.Paper)}
}

// between returns the part of a price for the work from one progress to another. The parts of all the work add
// up to exactly the price, because each is the difference of two sums.
func (p Price) between(from, to, work kernel.Tick) Price {
	upTo := func(q kernel.Quantity, done kernel.Tick) kernel.Quantity {
		q, _ = q.Scale(int64(done), int64(work)) // At most q.
		return q
	}
	return Price{upTo(p.Money, to) - upTo(p.Money, from), upTo(p.Paper, to) - upTo(p.Paper, from)}
}

func (p Price) transfers(nation world.NationID) []economy.Transfer {
	var list []economy.Transfer
	for _, part := range []economy.Amount{{Asset: economy.Money, Amount: p.Money}, {Asset: paper, Amount: p.Paper}} {
		if part.Amount > 0 {
			list = append(list, economy.Transfer{
				From: economy.NationAccount(nation), To: economy.Outside, Asset: part.Asset, Amount: part.Amount, Reason: economy.Research,
			})
		}
	}
	return list
}

func affordable(l *economy.Ledger, nation world.NationID, p Price) bool {
	account := economy.NationAccount(nation)
	return l.Balance(account, economy.Money) >= p.Money && l.Balance(account, paper) >= p.Paper
}
