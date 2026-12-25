package diplomacy

import (
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const noticeTime = 12 * hour

// bonded codes who broke a pact.
type bonded struct{ *Treaties }

func (b bonded) State(c *kernel.Coder) {
	b.Treaties.State(c)
	b.StatePacts(c)
}

func encodeBonds(t *testing.T, x *Treaties) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), bonded{x})
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (b *table) wantReputation(n world.NationID, want int64) {
	b.Helper()
	if got, _ := b.relations.Reputation(n); got != want {
		b.Errorf("reputation of %d is %d, want %d", n, got, want)
	}
}

func (b *table) wantPact(want PactLevel) {
	b.Helper()
	if x, y := b.Pact(alice, bruno), b.Pact(bruno, alice); x != want || y != want {
		b.Errorf("pacts %d and %d, want %d", x, y, want)
	}
}

func TestPactLevels(t *testing.T) {
	b := newTable(t)
	b.wantPact(NoPact)
	b.signed(1, alice, bruno, NewPact(PactNonAggression, 100))
	b.wantPact(PactNonAggression)
	b.refused(ErrDuplicate, alice, bruno, NewPact(PactNonAggression, 100))
	b.signed(2, bruno, alice, NewPact(PactDefensive, 100))
	b.wantPact(PactDefensive)
	if b.Allied(alice, bruno) || b.AnyAlliance() || b.Allies(alice) != 0 {
		t.Error("allied by a defensive pact")
	}
	b.signed(3, alice, bruno, NewPact(PactAlliance, 100))
	b.wantPact(PactAlliance)
	b.refused(ErrDuplicate, alice, bruno, NewPact(PactDefensive, 100))
	if !b.Allied(alice, bruno) || !b.Allied(bruno, alice) || b.Allied(alice, clara) || !b.AnyAlliance() ||
		b.Allies(alice) != 1<<bruno || b.Allies(64) != 0 || b.Pact(alice, 64) != NoPact || b.Pact(alice, clara) != NoPact {
		t.Error("the allies are wrong")
	}
	for _, cause := range []Cause{NonAggressionPact, DefensivePact, Alliance} {
		if !slices.ContainsFunc(b.relations.RelationCauses(alice, bruno), func(p Points) bool { return p.Cause == cause }) {
			t.Errorf("no %s", cause)
		}
	}
	want := []Bond{{Other: bruno, Level: PactAlliance, Notice: noticeTime}}
	if got := b.Bonds(alice); !slices.Equal(got, want) {
		t.Errorf("bonds %v, want %v", got, want)
	}
	if b.Bonds(clara) != nil {
		t.Error("clara has a bond")
	}
}

func TestPactsThatMakeNoSense(t *testing.T) {
	b := newTable(t)
	for name, terms := range map[string][]Term{
		"too short": {NewPact(PactAlliance, 1)}, "too long": {NewPact(PactAlliance, 100_000)},
		"no level": {NewPact(NoPact, 100)}, "a level too high": {NewPact(PactAlliance+1, 100)},
		"two": {NewPact(PactAlliance, 100), NewPact(PactNonAggression, 100)},
	} {
		if _, err := b.Propose(0, b.ledger, alice, bruno, terms); !errors.Is(err, ErrTerms) {
			t.Errorf("%s: %v", name, err)
		}
	}
	wars := b.atWar()
	b.must(wars.Declare(0, alice, bruno, true))
	b.refused(ErrAtWar, alice, bruno, NewPact(PactAlliance, 100))
	b.signed(1, alice, bruno, NewPact(PactAlliance, 100), NewPeace())
	b.wantPact(PactAlliance)
	b.must(b.Check(b.ledger, b.relations))
	// Only a mistake can bring a war and a pact together.
	wars.wars, wars.foes[0], wars.foes[1] = []War{{Aggressor: alice, Defender: bruno}}, 1<<bruno, 1<<alice
	if err := b.Check(b.ledger, b.relations); !errors.Is(err, ErrTreaties) {
		t.Errorf("a pact in war: %v", err)
	}
}

// A pact that lasts until its end earns trust, and leaves no notice to give.
func TestPactRunsOut(t *testing.T) {
	b := newTable(t)
	b.signed(0, alice, bruno, NewPact(PactDefensive, 100))
	b.run(100 * hour)
	b.wantPact(NoPact)
	b.wantReputation(alice, 72)
	if _, later := b.NoticeUntil(100*hour, alice, bruno); later || b.Bonds(alice) != nil {
		t.Error("there is still a notice")
	}
}

func TestBreakingAPactLeavesTheNotice(t *testing.T) {
	b := newTable(t)
	number := b.signed(0, alice, bruno, NewPact(PactNonAggression, 100))
	if at, later := b.NoticeUntil(5, bruno, alice); !later || at != 5+noticeTime {
		t.Errorf("notice until %d, %t", at, later)
	}
	b.must(b.Break(10, b.ledger, b.relations, alice, bruno, number))
	b.wantReputation(alice, 50)
	end := 10 + noticeTime
	if at, later := b.NoticeUntil(500, alice, bruno); !later || at != end {
		t.Errorf("notice until %d, %t, want %d", at, later, end)
	}
	if _, later := b.NoticeUntil(500, bruno, alice); later {
		t.Error("the other one owes a notice")
	}
	if _, later := b.NoticeUntil(end, alice, bruno); later {
		t.Error("the notice never ends")
	}
	if got := b.Bonds(alice); !slices.Equal(got, []Bond{{Other: bruno, Until: end}}) || b.Bonds(bruno) != nil {
		t.Errorf("bonds %v and %v", got, b.Bonds(bruno))
	}
	// Breaking a second one starts the time again.
	number = b.signed(20, alice, bruno, NewPact(PactAlliance, 100))
	b.must(b.Break(30, b.ledger, b.relations, alice, bruno, number))
	if at, _ := b.NoticeUntil(500, alice, bruno); at != 30+noticeTime || len(b.partings) != 1 {
		t.Errorf("notice until %d, %d entries", at, len(b.partings))
	}
	revision := b.Revision()
	b.run(30 + noticeTime - 1)
	if len(b.partings) != 1 {
		t.Error("forgotten early")
	}
	b.run(30 + noticeTime)
	if len(b.partings) != 0 || b.Revision() == revision {
		t.Error("the broken pact is still remembered")
	}
}

// A notice ends a non-aggression pact without blame, and the rest of its treaty goes on. Closer pacts are broken, for
// one penalty.
func TestGiveNotice(t *testing.T) {
	b := newTable(t)
	wars := b.atWar()
	b.signed(0, alice, bruno, NewPact(PactNonAggression, 100), money(Proposer, 100, 50))
	b.signed(0, bruno, alice, NewEmbassy(100))
	b.must(b.GiveNotice(1, b.ledger, b.relations, bruno, alice))
	b.wantPact(NoPact)
	b.wantReputation(bruno, 70)
	if len(b.Of(alice)) != 2 {
		t.Errorf("treaties %v", b.Of(alice))
	}
	b.must(b.Check(b.ledger, b.relations))
	b.run(50 * hour) // The payment ends the treaty. Only the one that paid kept something.
	b.wantHeld(bruno, 1100, 500)
	if len(b.Of(alice)) != 1 {
		t.Errorf("treaties %v", b.Of(alice))
	}

	b.signed(51*hour, alice, bruno, NewPact(PactNonAggression, 100))
	b.must(b.GiveNotice(51*hour, b.ledger, b.relations, alice, bruno))
	if len(b.Of(alice)) != 1 {
		t.Error("a treaty without any term is left")
	}
	before, _ := b.relations.Reputation(alice)
	b.signed(52*hour, alice, bruno, NewPact(PactNonAggression, 100), NewTrade(100))
	b.signed(52*hour, alice, bruno, NewPact(PactDefensive, 100))
	b.signed(52*hour, alice, bruno, NewPact(PactAlliance, 100))
	b.must(b.GiveNotice(53*hour, b.ledger, b.relations, alice, bruno))
	b.wantPact(NoPact)
	b.wantReputation(alice, before-20)
	if !b.TradeAgreed(alice, bruno) {
		t.Error("the trade agreement went with the non-aggression pact")
	}
	if wars.Causes(53*hour, bruno, func(world.ProvinceID) (world.NationID, bool) { return 0, false }) != 1<<alice {
		t.Error("the victim has no cause")
	}
}

func TestRefuseEndsOnlyThePact(t *testing.T) {
	b := newTable(t)
	b.signed(0, alice, bruno, NewPact(PactNonAggression, 100))
	b.signed(0, alice, bruno, NewPact(PactDefensive, 100), NewEmbassy(100))
	b.signed(0, alice, bruno, NewPact(PactAlliance, 100))
	b.must(b.Refuse(1, b.relations, bruno, alice))
	b.wantPact(PactNonAggression)
	b.wantReputation(bruno, 70)
	if !b.Embassy(alice, bruno) || len(b.Of(alice)) != 2 {
		t.Errorf("treaties %v", b.Of(alice))
	}
	if at, _ := b.NoticeUntil(2, bruno, alice); at != 2+noticeTime {
		t.Errorf("notice until %d", at)
	}
}

func TestPactErrors(t *testing.T) {
	b := newTable(t)
	b.atWar()
	set, err := gameContent()
	b.must(err)
	stranger := newRelations(t, set, alice, clara)
	b.signed(0, alice, bruno, NewPact(PactAlliance, 100), money(Proposer, 10, 50))
	if err := b.GiveNotice(1, b.ledger, stranger, alice, bruno); !errors.Is(err, ErrNation) {
		t.Errorf("unknown to the relations: %v", err)
	}
	if err := b.GiveNotice(1, economy.NewLedger(set), b.relations, alice, bruno); err == nil {
		t.Error("a treaty ended without its money")
	}
	// Someone who kept the rest of a treaty is unknown.
	b = newTable(t)
	b.atWar()
	b.signed(0, alice, bruno, NewPact(PactDefensive, 100), money(Proposer, 10, 48))
	b.list[0].Clauses[1].Done = true
	if err := b.Refuse(200*hour, newRelations(t, set, clara), alice, bruno); !errors.Is(err, ErrNation) {
		t.Errorf("trust for a stranger: %v", err)
	}
}

// If this fails, a field of a pact or of the time after one is not saved.
func TestPactsAreEncoded(t *testing.T) {
	b := newTable(t)
	b.signed(3, alice, bruno, NewPact(PactDefensive, 100), NewEmbassy(100))
	b.part(4, clara, alice)
	encode := func() []byte { return encodeBonds(t, b.Treaties) }
	for _, path := range kerneltest.Unencoded(&b.partings[0], encode) {
		t.Errorf("%s is not encoded", path)
	}
	// The level is the kind of the term.
	for _, path := range kerneltest.Unencoded(b.list[0].Clauses[0].Term, encode, "Pact.Level") {
		t.Errorf("%s is not encoded", path)
	}
	for level := PactNonAggression; level <= PactAlliance; level++ {
		b := newTable(t)
		b.signed(3, alice, bruno, NewPact(level, 100))
		read := newTable(t)
		if _, err := kernel.DecodeState(encodeBonds(t, b.Treaties), bonded{read.Treaties}); err != nil {
			t.Fatal(err)
		}
		if read.Pact(alice, bruno) != level {
			t.Errorf("level %d comes back as %d", level, read.Pact(alice, bruno))
		}
	}
}

func TestInvalidSavedPacts(t *testing.T) {
	for name, damage := range map[string]func(*table){
		"in force after its end":       func(b *table) { b.list[0].Clauses[0].Term.(*Pact).Ended = true },
		"broken with oneself":          func(b *table) { b.partings[0].other = b.partings[0].breaker },
		"broken before time":           func(b *table) { b.partings[0].until = 0 },
		"broken twice":                 func(b *table) { b.partings = append(b.partings, b.partings[0]) },
		"two pacts in a single treaty": func(b *table) { b.list[0].Clauses = append(b.list[0].Clauses, b.list[0].Clauses[0]) },
	} {
		b := newTable(t)
		b.signed(3, alice, bruno, NewPact(PactDefensive, 100), NewEmbassy(100))
		b.part(4, clara, alice)
		damage(b)
		if _, err := kernel.DecodeState(encodeBonds(t, b.Treaties), bonded{newTable(t).Treaties}); !errors.Is(err, kernel.ErrEncoding) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b := newTable(t)
	b.part(4, alice, 9)
	if err := b.Check(b.ledger, b.relations); !errors.Is(err, ErrTreaties) {
		t.Errorf("broken with a missing nation: %v", err)
	}
	if _, err := kernel.DecodeState(nil, bonded{newTable(t).Treaties}); err == nil {
		t.Error("nothing was read")
	}
}

// Nations beyond the masks are never there in a match, and have no pacts.
func TestNoPactBeyondTheMasks(t *testing.T) {
	set, err := gameContent()
	if err != nil {
		t.Fatal(err)
	}
	b := newTable(t)
	b.relations = newRelations(t, set, alice, 64)
	b.signed(0, alice, 64, NewPact(PactAlliance, 100))
	if b.AnyAlliance() || b.Pact(alice, 64) != NoPact {
		t.Error("a nation without a bit has a pact")
	}
}
