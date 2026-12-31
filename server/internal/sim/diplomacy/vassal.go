package diplomacy

import (
	"errors"
	"fmt"
	"math"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// This file is about vassals: a nation that pays tribute to an overlord, which protects it, and that can agree to
// become a part of it. Who is whose vassal is public.

var (
	// ErrVassal reports a vassalage or a pact that the vassalages there are, or the land of the nation that asks,
	// do not allow. It never speaks of what only the other nation knows.
	ErrVassal = errors.New("the vassalages do not allow this")
	// ErrAnnexation reports an annexation that is not possible now. It never speaks of what only the other nation
	// knows.
	ErrAnnexation = errors.New("the annexation is not possible now")
)

// forever is the length of a term without an end.
const forever kernel.Tick = math.MaxInt64

// Vassalage makes a side the vassal of the other, until something ends it.
type Vassalage struct {
	Vassal Side
	// Tribute is the share of its taxes that the vassal pays every hour, in percent.
	Tribute int64
}

func (*Vassalage) kind() termKind { return kindVassalage }

func (t *Vassalage) code(c *kernel.Coder) {
	kernel.CodeInt(c, &t.Vassal)
	kernel.CodeInt(c, &t.Tribute)
}

func (t *Vassalage) valid(r *treatyRules) bool {
	return t.Vassal.valid() && t.Tribute >= 0 && t.Tribute <= r.tribute
}

func (*Vassalage) length() kernel.Tick { return forever }

// binds is false, for a vassalage has no end to which a side could keep it, and so earns nobody trust.
func (*Vassalage) binds(Side) bool                            { return false }
func (*Vassalage) hold(*parties, Side) []economy.Transfer     { return nil }
func (*Vassalage) giveBack(*parties, Side) []economy.Transfer { return nil }
func (*Vassalage) fulfil(*parties) []economy.Transfer         { return nil }

// Annexation ends the vassal, whose land and goods all go to the other side. The treaty only says that both agree:
// whoever calls [Treaties.Accept] then moves everything.
type Annexation struct {
	Vassal Side
}

func (*Annexation) kind() termKind                             { return kindAnnexation }
func (t *Annexation) code(c *kernel.Coder)                     { kernel.CodeInt(c, &t.Vassal) }
func (t *Annexation) valid(*treatyRules) bool                  { return t.Vassal.valid() }
func (*Annexation) length() kernel.Tick                        { return 0 }
func (*Annexation) binds(Side) bool                            { return false }
func (*Annexation) hold(*parties, Side) []economy.Transfer     { return nil }
func (*Annexation) giveBack(*parties, Side) []economy.Transfer { return nil }
func (*Annexation) fulfil(*parties) []economy.Transfer         { return nil }

// Annexes returns the nation that would end with the treaty, and the one that would get all it has. Both are 0 if
// the treaty is about something else.
func (t *Treaty) Annexes() (vassal, heir world.NationID) {
	for _, c := range t.Clauses {
		if term, ok := c.Term.(*Annexation); ok {
			return t.nation(term.Vassal), t.nation(term.Vassal.Opposite())
		}
	}
	return 0, 0
}

// Submits reports whether a nation has a part in the treaty that makes it a vassal, or ends it.
func (t *Treaty) Submits(nation world.NationID) bool {
	for _, c := range t.Clauses {
		switch term := c.Term.(type) {
		case *Vassalage:
			if t.nation(term.Vassal) == nation {
				return true
			}
		case *Annexation:
			if t.nation(term.Vassal) == nation {
				return true
			}
		}
	}
	return false
}

// vassalage returns the position of the vassalage in force in a treaty, and the term, or nil.
func (t *Treaty) vassalage() (int, *Vassalage) {
	if t.Signed {
		for i, c := range t.Clauses {
			if term, ok := c.Term.(*Vassalage); ok && !c.Done {
				return i, term
			}
		}
	}
	return 0, nil
}

// Realm says how the land and the wars of the nations stand. What it says about a nation is a secret of that nation,
// except for [Realm.Fights].
type Realm interface {
	// Landed reports whether a nation has a province.
	Landed(nation world.NationID) bool
	// Occupied reports whether another nation occupies a province of a nation.
	Occupied(nation world.NationID) bool
	// Fights reports whether a nation is in a war that the viewer knows of. A nation knows its own.
	Fights(nation, viewer world.NationID) bool
}

// noRealm is the Realm before [Treaties.UseRealm]. Every nation has land and is left alone.
type noRealm struct{}

func (noRealm) Landed(world.NationID) bool                 { return true }
func (noRealm) Occupied(world.NationID) bool               { return false }
func (noRealm) Fights(world.NationID, world.NationID) bool { return false }

// UseRealm sets where the land and the wars of the nations are known.
func (t *Treaties) UseRealm(r Realm) { t.realm = r }

// Vassal is a nation and its overlord.
type Vassal struct {
	Nation, Overlord world.NationID
	// Since is the tick from which it is a vassal, and Annexable the first at which the two can agree on an
	// annexation.
	Since, Annexable kernel.Tick
}

// Vassals returns all vassals by ID. They are public.
func (t *Treaties) Vassals() []Vassal {
	var list []Vassal
	table := t.pactsNow()
	for n, overlord := range table.overlord {
		if overlord != 0 {
			since := table.since[n]
			list = append(list, Vassal{world.NationID(n), overlord, since, since + t.rules.annexation}) //nolint:gosec // Few.
		}
	}
	return list
}

// Overlord returns the overlord of a nation, or 0.
func (t *Treaties) Overlord(nation world.NationID) world.NationID {
	if nation > mostNations {
		return 0
	}
	return t.pactsNow().overlord[nation]
}

// hasVassal reports whether a nation is an overlord.
func (t *Treaties) hasVassal(nation world.NationID) bool {
	return nation != 0 && t.pactsNow().vassals&(1<<nation) != 0
}

// Answers reports whether a nation is called when the caller gets into a war: as its partner, see [Summons], or as
// its overlord when somebody declares war on it.
func (t *Treaties) Answers(caller, called world.NationID, aggressor bool) bool {
	return t.Pact(caller, called) >= Summons(aggressor) || !aggressor && t.protects(called, caller)
}

func (t *Treaties) protects(overlord, vassal world.NationID) bool {
	return overlord != 0 && t.Overlord(vassal) == overlord
}

// mayRule checks a vassalage between two nations against the others, which are public.
func (t *Treaties) mayRule(vassal, overlord world.NationID) error {
	if t.Overlord(vassal) != 0 || t.hasVassal(vassal) || t.Overlord(overlord) != 0 {
		return ErrVassal
	}
	return nil
}

// mayAnnex checks an annexation against what both nations know.
func (t *Treaties) mayAnnex(tick kernel.Tick, vassal, heir world.NationID) error {
	if !t.protects(heir, vassal) || tick-t.pactsNow().since[vassal] < t.rules.annexation || t.realm.Fights(vassal, heir) {
		return ErrAnnexation
	}
	return nil
}

// able checks whether a side can take its part in a vassalage or an annexation. Only that side may learn the answer.
func (t *Treaties) able(ledger *economy.Ledger, treaty *Treaty, side Side) error {
	nation := treaty.nation(side)
	for _, c := range treaty.Clauses {
		switch term := c.Term.(type) {
		case *Vassalage:
			if !t.realm.Landed(nation) || t.bankrupt(ledger, nation) {
				return ErrVassal
			}
		case *Annexation:
			if !t.realm.Landed(nation) || t.bankrupt(ledger, nation) {
				return ErrAnnexation
			}
			if side == term.Vassal && (t.realm.Fights(nation, nation) || t.realm.Occupied(nation) ||
				t.owesOther(nation, treaty.nation(side.Opposite()))) {
				return ErrAnnexation
			}
		}
	}
	return nil
}

// owesOther reports whether a nation has a loan to pay back to anybody but its overlord.
func (t *Treaties) owesOther(nation, overlord world.NationID) bool {
	for _, k := range t.contracts {
		treaty, term := t.term(k)
		if _, loan := term.(*Loan); loan && k.left(term) > 0 && treaty.nation(term.debtor()) == nation &&
			treaty.Side(overlord) == noSide {
			return true
		}
	}
	return false
}

// submit ends the defensive pacts and alliances of a new vassal, at no cost to anybody.
func (t *Treaties) submit(tick kernel.Tick, relations *Relations, vassal world.NationID) error {
	var ids []uint32
	for i := range t.list {
		x := &t.list[i]
		if _, level := x.pact(); level >= PactDefensive && x.Side(vassal) != noSide {
			ids = append(ids, x.id)
		}
	}
	for _, id := range ids {
		treaty := t.byID(id)
		at, _ := treaty.pact()
		treaty.Clauses[at].Term.(*Pact).Ended = true
		if err := t.conclude(tick, relations, treaty, at); err != nil {
			return err
		}
	}
	return nil
}

// conclude ends one clause of a signed treaty, and the treaty if it was the last. The rest goes on.
func (t *Treaties) conclude(tick kernel.Tick, relations *Relations, treaty *Treaty, at int) error {
	treaty.Clauses[at].Done = true
	t.revision++
	for _, c := range treaty.Clauses {
		if !c.Done {
			return nil
		}
	}
	if err := t.reward(tick, relations, treaty); err != nil {
		return err
	}
	t.remove(treaty.id)
	t.forget()
	return nil
}

// free ends the vassalage of a nation without a broken treaty.
func (t *Treaties) free(tick kernel.Tick, relations *Relations, vassal world.NationID) error {
	for i := range t.list {
		treaty := &t.list[i]
		if at, term := treaty.vassalage(); term != nil && treaty.nation(term.Vassal) == vassal {
			return t.conclude(tick, relations, treaty, at)
		}
	}
	return nil
}

// Release ends the vassalage of a nation by the will of its overlord, at no cost to either. The rest of the treaty
// goes on. The overlord still has to give notice of a war for a while, or it could release a vassal to strike it.
func (t *Treaties) Release(tick kernel.Tick, relations *Relations, overlord, vassal world.NationID) error {
	if !t.protects(overlord, vassal) {
		return ErrNoTreaty
	}
	t.part(tick, overlord, vassal)
	return t.free(tick, relations, vassal)
}

// freeLandless ends the vassalages whose overlord has lost its last province.
func (t *Treaties) freeLandless(tick kernel.Tick, relations *Relations) error {
	for _, v := range t.Vassals() {
		if !t.realm.Landed(v.Overlord) {
			if err := t.free(tick, relations, v.Nation); err != nil {
				return err
			}
		}
	}
	return nil
}

// Levy pays the tribute of an hour: of what taxed says that each vassal took in taxes, its share goes to its
// overlord, rounded down, and at most what the vassal has. What it lacks is not owed later.
func (t *Treaties) Levy(ledger *economy.Ledger, taxed func(world.NationID) kernel.Quantity) error {
	for i := range t.list {
		treaty := &t.list[i]
		_, term := treaty.vassalage()
		if term == nil {
			continue
		}
		vassal, overlord := treaty.nation(term.Vassal), treaty.nation(term.Vassal.Opposite())
		share, err := taxed(vassal).Scale(term.Tribute, 100)
		if err != nil {
			return fmt.Errorf("%w: a tribute: %w", ErrTreaties, err)
		}
		share = min(share, t.available(ledger, vassal, economy.Money))
		if share <= 0 {
			continue
		}
		if err := ledger.Move(economy.Transfer{
			From: economy.NationAccount(vassal), To: economy.NationAccount(overlord),
			Asset: economy.Money, Amount: share, Reason: economy.Agreement,
		}); err != nil {
			return fmt.Errorf("%w: a tribute: %w", ErrTreaties, err)
		}
	}
	return nil
}

// Dissolve ends all treaties and proposals of a nation that is gone, and blames nobody: what is set aside goes back
// to who gave it, and loans are forgiven.
func (t *Treaties) Dissolve(ledger *economy.Ledger, nation world.NationID) error {
	for i := 0; i < len(t.list); {
		treaty := &t.list[i]
		if treaty.Side(nation) == noSide {
			i++
			continue
		}
		if err := t.drop(ledger, treaty); err != nil {
			return err
		}
	}
	return nil
}

// checkVassals checks that no nation has two overlords, and that no vassal has a vassal or a defensive pact.
func (t *Treaties) checkVassals() error {
	var vassals, overlords, partners uint64
	for i := range t.list {
		treaty := &t.list[i]
		if _, level := treaty.pact(); level >= PactDefensive {
			partners |= 1<<treaty.Proposer | 1<<treaty.Recipient
		}
		_, term := treaty.vassalage()
		if term == nil {
			continue
		}
		vassal := uint64(1) << treaty.nation(term.Vassal)
		if vassals&vassal != 0 {
			return fmt.Errorf("%w: a vassal of two nations", ErrTreaties)
		}
		vassals |= vassal
		overlords |= 1 << treaty.nation(term.Vassal.Opposite())
		if t.wars.AtWar(treaty.Proposer, treaty.Recipient) {
			return fmt.Errorf("%w: a vassal at war with its overlord", ErrTreaties)
		}
	}
	if vassals&(overlords|partners) != 0 {
		return fmt.Errorf("%w: a vassal with a vassal or a defensive pact", ErrTreaties)
	}
	return nil
}
