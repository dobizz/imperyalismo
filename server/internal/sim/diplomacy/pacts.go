package diplomacy

import (
	"cmp"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// PactLevel is how closely a pact binds two nations. Each level includes those below it.
type PactLevel uint8

// The levels. The view has the same numbers.
const (
	// NoPact means that war can start at once.
	NoPact PactLevel = iota
	// PactNonAggression means that a declaration of war gives notice first.
	PactNonAggression
	// PactDefensive means that each calls the other when it is attacked.
	PactDefensive
	// PactAlliance means that each calls the other in every war, and is at home in the land of the other.
	PactAlliance
)

// pactCauses are what the signature of a pact means for the relation, by level.
var pactCauses = [...]Cause{PactNonAggression: NonAggressionPact, PactDefensive: DefensivePact, PactAlliance: Alliance}

// Pact is a non-aggression pact, a defensive pact or an alliance. It is mutual.
type Pact struct {
	standing
	Level PactLevel
	// Ended says that it was given up by a notice of war or the refusal of a call, before its time. Then it
	// earns nobody trust.
	Ended bool
}

// NewPact returns a pact that lasts some hours.
func NewPact(level PactLevel, hours int64) *Pact {
	return &Pact{standing: standing{hours}, Level: level}
}

// The kinds of the three levels follow each other.
func (t *Pact) kind() termKind {
	return kindNonAggression + termKind(t.Level) - termKind(PactNonAggression)
}

func (t *Pact) code(c *kernel.Coder) {
	t.standing.code(c)
	c.Bool(&t.Ended)
}

func (t *Pact) valid(r *treatyRules) bool {
	return t.Level >= PactNonAggression && t.Level <= PactAlliance && t.lasts(r)
}

func (t *Pact) binds(Side) bool { return !t.Ended }

// pact returns the position of the pact in force in a treaty, and its level, or NoPact.
func (t *Treaty) pact() (int, PactLevel) {
	if t.Signed {
		for i, c := range t.Clauses {
			if term, ok := c.Term.(*Pact); ok && !c.Done {
				return i, term.Level
			}
		}
	}
	return 0, NoPact
}

// bars reports whether a treaty in force makes a declaration of war between its nations give notice.
func (t *Treaty) bars() bool {
	_, level := t.pact()
	_, vassalage := t.vassalage()
	return level != NoPact || vassalage != nil
}

// parting remembers that a nation broke a pact with another. Until its tick the nation still has to give notice of
// war, so that nobody can break first and strike at once.
type parting struct {
	breaker, other world.NationID
	until          kernel.Tick
}

func compareParting(a, b parting) int {
	return cmp.Or(cmp.Compare(a.breaker, b.breaker), cmp.Compare(a.other, b.other))
}

// part records that a nation broke a pact.
func (t *Treaties) part(tick kernel.Tick, breaker, other world.NationID) {
	p := parting{breaker, other, tick + t.rules.notice}
	i, ok := slices.BinarySearchFunc(t.partings, p, compareParting)
	if ok {
		t.partings[i] = p
	} else {
		t.partings = slices.Insert(t.partings, i, p)
	}
	t.revision++
}

// pruneParting forgets the pacts that were broken long enough ago.
func (t *Treaties) pruneParting(tick kernel.Tick) {
	n := len(t.partings)
	if t.partings = slices.DeleteFunc(t.partings, func(p parting) bool { return tick >= p.until }); len(t.partings) != n {
		t.revision++
	}
}

// pactTable has for each level and nation a bit for each nation that it has a pact of at least that level with. It
// follows from the treaties, and is there because every unit asks for the allies of its nation.
type pactTable struct {
	bound [PactAlliance + 1][mostNations + 1]uint64
	any   bool // Whether there is an alliance.
	// overlord is that of each vassal, since the tick in since, and vassals has a bit for each nation that has one.
	overlord [mostNations + 1]world.NationID
	since    [mostNations + 1]kernel.Tick
	vassals  uint64
	// revision is that of the treaties that it was made from, once read is set.
	revision uint64
	read     bool
}

func (t *Treaties) pactsNow() *pactTable {
	table := &t.pacts
	if table.read && table.revision == t.revision {
		return table
	}
	*table = pactTable{revision: t.revision, read: true}
	for i := range t.list {
		x := &t.list[i]
		if max(x.Proposer, x.Recipient) > mostNations {
			continue
		}
		_, level := x.pact()
		if _, term := x.vassalage(); term != nil {
			vassal, overlord := x.nation(term.Vassal), x.nation(term.Vassal.Opposite())
			table.overlord[vassal], table.since[vassal] = overlord, x.Since
			table.vassals |= 1 << overlord
			level = max(level, PactNonAggression)
		}
		for l := PactNonAggression; l <= level; l++ {
			table.bound[l][x.Proposer] |= 1 << x.Recipient
			table.bound[l][x.Recipient] |= 1 << x.Proposer
		}
		table.any = table.any || level == PactAlliance
	}
	return table
}

// Pact returns the closest pact in force between two nations. A vassal has a non-aggression pact with its overlord.
func (t *Treaties) Pact(a, b world.NationID) PactLevel {
	if max(a, b) <= mostNations {
		table := t.pactsNow()
		for level := PactAlliance; level > NoPact; level-- {
			if table.bound[level][a]&(1<<b) != 0 {
				return level
			}
		}
	}
	return NoPact
}

// Allied reports whether two nations have an alliance. It is quick, for units ask it often.
func (t *Treaties) Allied(a, b world.NationID) bool { return t.Allies(a)&(1<<b) != 0 }

// Allies returns a bit for each ally of a nation.
func (t *Treaties) Allies(nation world.NationID) uint64 {
	if nation > mostNations {
		return 0
	}
	return t.pactsNow().bound[PactAlliance][nation]
}

// AnyAlliance reports whether there is an alliance anywhere.
func (t *Treaties) AnyAlliance() bool { return t.pactsNow().any }

// NoticeUntil returns when a war starts that a nation declares on another at a tick, and whether that is later than
// at once: because they have a pact, or because the nation broke one a short while ago.
func (t *Treaties) NoticeUntil(tick kernel.Tick, nation, other world.NationID) (kernel.Tick, bool) {
	if t.Pact(nation, other) != NoPact {
		return tick + t.rules.notice, true
	}
	i, ok := slices.BinarySearchFunc(t.partings, parting{breaker: nation, other: other}, compareParting)
	if !ok || tick >= t.partings[i].until {
		return 0, false
	}
	return t.partings[i].until, true
}

// GiveNotice ends the pacts between two nations, for the war of which nation gives notice to other. A treaty with a
// defensive pact, an alliance or a vassalage ends as broken by nation, whose reputation suffers once for all of them. A
// non-aggression pact ends without blame, and the rest of its treaty goes on.
func (t *Treaties) GiveNotice(
	tick kernel.Tick, ledger *economy.Ledger, relations *Relations, nation, other world.NationID,
) error {
	broken := t.select2(nation, other, func(x *Treaty) bool {
		_, level := x.pact()
		_, vassalage := x.vassalage()
		return level >= PactDefensive || vassalage != nil
	})
	if err := t.breakAll(tick, ledger, relations, nation, other, broken); err != nil {
		return err
	}
	return t.leave(tick, relations, nation, other, PactNonAggression)
}

// Refuse ends the defensive pacts and alliances of a nation with the partner whose call it refuses. The rest of
// their treaties goes on. An overlord that refuses to protect its vassal loses it.
func (t *Treaties) Refuse(tick kernel.Tick, relations *Relations, nation, caller world.NationID) error {
	if t.protects(nation, caller) {
		if err := t.Release(tick, relations, nation, caller); err != nil {
			return err
		}
	}
	return t.leave(tick, relations, nation, caller, PactDefensive)
}

// leave ends the pacts of at least a level between two nations, without the blame of a broken treaty. The one that
// leaves still has to give notice of war for a while.
func (t *Treaties) leave(
	tick kernel.Tick, relations *Relations, nation, other world.NationID, least PactLevel,
) error {
	for _, id := range t.select2(nation, other, func(x *Treaty) bool { _, level := x.pact(); return level >= least }) {
		treaty := t.byID(id)
		at, _ := treaty.pact()
		treaty.Clauses[at].Term.(*Pact).Ended = true
		t.part(tick, nation, other)
		if err := t.conclude(tick, relations, treaty, at); err != nil {
			return err
		}
	}
	return nil
}

// Bond is what the pacts with another nation mean for a declaration of war on it.
type Bond struct {
	Other world.NationID
	// Level is the closest pact in force.
	Level PactLevel
	// Notice is how long after a declaration a war would start, while a pact is in force.
	Notice kernel.Tick
	// Until is when a war would start that the nation declares, because it broke a pact, and 0 otherwise.
	Until kernel.Tick
}

// Bonds returns what a nation may know about its own pacts, by the ID of the other nation. Only the nation that
// broke a pact has a reason to know until when it has to give notice, so the other one is not told.
func (t *Treaties) Bonds(nation world.NationID) []Bond {
	var list []Bond
	for other := range world.NationID(mostNations + 1) {
		b := Bond{Other: other, Level: t.Pact(nation, other)}
		if b.Level != NoPact {
			b.Notice = t.rules.notice
		} else if i, ok := slices.BinarySearchFunc(t.partings, parting{breaker: nation, other: other}, compareParting); ok {
			b.Until = t.partings[i].until
		}
		if b.Notice+b.Until > 0 {
			list = append(list, b)
		}
	}
	return list
}

// StatePacts codes who broke a pact a short while ago, which version 11 of snapshots added. It is apart from
// [Treaties.State], so that the parts before it keep their places.
func (t *Treaties) StatePacts(c *kernel.Coder) {
	kernel.CodeList(c, &t.partings, func(c *kernel.Coder, p *parting) {
		kernel.CodeInt(c, &p.breaker)
		kernel.CodeInt(c, &p.other)
		kernel.CodeInt(c, &p.until)
	})
	if !c.Reading() || c.Err() != nil {
		return
	}
	for i, p := range t.partings {
		if p.breaker == p.other || p.until <= 0 || i > 0 && compareParting(t.partings[i-1], p) >= 0 {
			c.Fail("the broken pacts are not valid")
			return
		}
	}
}
