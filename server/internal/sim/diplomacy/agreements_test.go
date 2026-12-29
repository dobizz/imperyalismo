package diplomacy

import (
	"bytes"
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const (
	shortest = 24
	longest  = 720
)

// signed proposes and accepts terms between two nations.
func (b *table) signed(tick kernel.Tick, from, to world.NationID, terms ...Term) uint32 {
	b.Helper()
	number := b.propose(tick, from, to, terms...)
	b.must(b.Accept(tick, b.ledger, b.relations, to, from, number))
	return number
}

func (b *table) wantRelation(a, c world.NationID, want int64) {
	b.Helper()
	if got, _ := b.relations.Relation(a, c); got != want {
		b.Errorf("relation of %d and %d is %d, want %d", a, c, got, want)
	}
}

func (b *table) refused(want error, from, to world.NationID, terms ...Term) {
	b.Helper()
	b.unchanged(want, func() error {
		_, err := b.Propose(1, b.ledger, from, to, terms)
		return err
	})
}

func TestRound(t *testing.T) {
	for n, want := range map[int64]int64{
		math.MinInt64: 0, -1: 0, 0: 0, 1: 1, 9: 9, 10: 10, 11: 10, 14: 10, 15: 20, 94: 90, 95: 100, 99: 100,
		100: 100, 149: 100, 150: 200, 949: 900, 950: 1000, 999: 1000, 1000: 1000, 44_999: 40_000, 45_000: 50_000,
		123_456_789_012: 100_000_000_000, 8_500_000_000_000_000_000: 9_000_000_000_000_000_000,
		math.MaxInt64: 9_000_000_000_000_000_000,
	} {
		if got := Round(n); got != want {
			t.Errorf("Round(%d) = %d, want %d", n, got, want)
		}
	}
}

func TestEmbassyIsNeeded(t *testing.T) {
	b := newTable(t)
	b.refused(ErrEmbassy, alice, bruno, NewTrade(shortest))
	b.refused(ErrEmbassy, alice, bruno, NewEmbargo(true, false, clara, shortest))
	// Money moves without one.
	b.propose(1, alice, bruno, money(Proposer, 1, 0))
	// The same bundle can open it.
	b.signed(1, alice, bruno, NewEmbassy(shortest), NewTrade(48), NewEmbargo(true, true, clara, 48))
	if !b.Embassy(alice, bruno) || !b.Embassy(bruno, alice) || b.Embassy(alice, clara) || b.Embassy(alice, alice) {
		t.Error("Embassy() is wrong")
	}
	if !b.TradeAgreed(bruno, alice) || !b.Bound(alice, clara) || !b.Bound(bruno, clara) || b.Bound(clara, alice) ||
		b.Bound(alice, bruno) {
		t.Error("the agreements are not in force")
	}
	// The embassy ends first, and what was signed under it stays.
	b.run(1 + shortest*hour)
	if b.Embassy(alice, bruno) || !b.TradeAgreed(alice, bruno) || !b.Bound(alice, clara) {
		t.Error("the agreements must outlive the embassy")
	}
	b.run(1 + 48*hour)
	if b.TradeAgreed(alice, bruno) || b.Bound(alice, clara) || len(b.Of(alice)) != 0 {
		t.Error("the agreements must end by themselves")
	}
}

func TestEmbassyThatEndedBeforeTheSignature(t *testing.T) {
	b := newTable(t)
	number := b.signed(0, alice, bruno, NewEmbassy(longest))
	trade := b.propose(1, alice, bruno, NewTrade(shortest))
	b.must(b.Break(0, b.ledger, b.relations, bruno, alice, number))
	b.unchanged(ErrEmbassy, func() error { return b.Accept(2, b.ledger, b.relations, bruno, alice, trade) })
}

func TestNoSecondEmbassyOrTradeAgreement(t *testing.T) {
	b := newTable(t)
	waiting := b.propose(0, bruno, alice, NewEmbassy(longest))
	b.signed(0, alice, bruno, NewEmbassy(shortest), NewTrade(shortest))
	for _, term := range []Term{NewEmbassy(longest), NewTrade(longest)} {
		b.refused(ErrDuplicate, alice, bruno, term)
		b.refused(ErrDuplicate, bruno, alice, term)
	}
	b.unchanged(ErrDuplicate, func() error { return b.Accept(1, b.ledger, b.relations, alice, bruno, waiting) })
	// Others may, and so may the two once it has ended.
	b.signed(1, alice, clara, NewEmbassy(shortest), NewTrade(shortest))
	b.run(1 + shortest*hour)
	b.signed(2+shortest*hour, alice, bruno, NewEmbassy(shortest), NewTrade(shortest))
}

func TestAgreementsThatMakeNoSense(t *testing.T) {
	b := newTable(t)
	for name, terms := range map[string][]Term{
		"embassy too short":        {NewEmbassy(shortest - 1)},
		"embassy too long":         {NewEmbassy(longest + 1)},
		"trade too short":          {NewEmbassy(shortest), NewTrade(0)},
		"embargo too long":         {NewEmbassy(shortest), NewEmbargo(true, false, clara, longest+1)},
		"embargo by nobody":        {NewEmbassy(shortest), NewEmbargo(false, false, clara, shortest)},
		"embargo on nobody":        {NewEmbassy(shortest), NewEmbargo(true, false, 0, shortest)},
		"embargo on the proposer":  {NewEmbassy(shortest), NewEmbargo(true, false, alice, shortest)},
		"embargo on the recipient": {NewEmbassy(shortest), NewEmbargo(true, false, bruno, shortest)},
		"two embassies":            {NewEmbassy(shortest), NewEmbassy(longest)},
		"two trade agreements":     {NewEmbassy(shortest), NewTrade(shortest), NewTrade(longest)},
		"two embargoes on one nation": {
			NewEmbassy(shortest), NewEmbargo(true, false, clara, shortest), NewEmbargo(false, true, clara, shortest),
		},
	} {
		t.Run(name, func(t *testing.T) {
			b.T = t
			b.refused(ErrTerms, alice, bruno, terms...)
		})
	}
}

func TestAgreementsAndRelations(t *testing.T) {
	b := newTable(t)
	b.signed(0, alice, bruno, NewEmbassy(shortest), NewTrade(shortest))
	b.wantRelation(alice, bruno, 15) // 5 for the embassy and 10 for the agreement.
	// Each side that promises an embargo loses the third nation's favour, once.
	b.signed(0, alice, bruno, NewEmbargo(false, true, clara, shortest))
	b.wantRelation(bruno, clara, -25)
	b.wantRelation(alice, clara, 0)
	b.signed(0, alice, bruno, NewEmbargo(true, true, clara, shortest))
	b.wantRelation(bruno, clara, -50)
	b.wantRelation(alice, clara, -25)
	// Kept to the end, they earn trust for the sides that were bound.
	b.run(shortest * hour)
	b.wantRelation(bruno, clara, -50)
	b.wantRelation(alice, bruno, 40) // And 5 for each side that kept each of the three treaties.
	if trust, _ := b.relations.Reputation(bruno); trust <= 70 {
		t.Errorf("reputation %d", trust)
	}
}

func TestBreakingAnAgreement(t *testing.T) {
	b := newTable(t)
	number := b.signed(0, alice, bruno, NewEmbassy(longest), NewTrade(longest), NewEmbargo(true, false, clara, longest))
	before := b.Revision()
	b.must(b.Break(0, b.ledger, b.relations, bruno, alice, number))
	if b.Embassy(alice, bruno) || b.TradeAgreed(alice, bruno) || b.Bound(alice, clara) || b.Revision() == before {
		t.Error("the agreements go on")
	}
	if trust, _ := b.relations.Reputation(bruno); trust != 50 {
		t.Errorf("reputation %d, want 50", trust)
	}
}

func TestRevisionFollowsAgreements(t *testing.T) {
	b := newTable(t)
	number := b.propose(0, alice, bruno, NewEmbassy(shortest))
	if b.Revision() != 0 {
		t.Error("a proposal changes nothing for others")
	}
	b.must(b.Accept(0, b.ledger, b.relations, bruno, alice, number))
	signed := b.Revision()
	b.run(shortest * hour)
	if signed == 0 || b.Revision() == signed {
		t.Error("the revision did not move")
	}
}

// numbers gives each nation figures that show which it is.
func numbers(n world.NationID) Figures {
	k := int64(n)
	return Figures{Provinces: k, Population: k * 1234, Money: k*100 - 1000, Income: k * 95, Soldiers: k * 14, Warships: k * 999}
}

func TestEmbassyFigures(t *testing.T) {
	b := newTable(t)
	b.Observe(1, numbers)
	if b.Revision() != 0 {
		t.Error("nothing to observe changes nothing")
	}
	number := b.signed(2, clara, alice, NewEmbassy(longest))
	b.signed(2, alice, bruno, NewEmbassy(shortest))
	if len(b.Sightings(alice)) != 0 {
		t.Error("figures before the first observation")
	}
	b.Observe(hour, numbers)
	want := []Sighting{
		{bruno, hour, Figures{2, 2000, 0, 200, 30, 2000}},
		{clara, hour, Figures{3, 4000, 0, 300, 40, 3000}},
	}
	if got := b.Sightings(alice); !reflect.DeepEqual(got, want) {
		t.Errorf("alice sees %v", got)
	}
	if got := b.Sightings(clara); len(got) != 1 || got[0].Host != alice || got[0].Figures.Soldiers != 10 {
		t.Errorf("clara sees %v", got)
	}
	if len(b.Sightings(9)) != 0 {
		t.Error("a stranger sees something")
	}
	// Breaking takes them away at once, and a new embassy starts without any.
	b.must(b.Break(0, b.ledger, b.relations, alice, clara, number))
	b.signed(hour+1, clara, alice, NewEmbassy(shortest))
	if got := b.Sightings(clara); len(got) != 0 {
		t.Errorf("old figures: %v", got)
	}
	// So does the end of the term.
	b.run(2 + shortest*hour)
	if got := b.Sightings(alice); len(got) != 0 {
		t.Errorf("after the end: %v", got)
	}
}

type embassies struct{ *Treaties }

func (e embassies) State(c *kernel.Coder) { e.StateEmbassies(c) }

// everything saves treaties with what was added after them.
func everything(t *testing.T, x *Treaties) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), embassies{x})
	if err != nil {
		t.Fatal(err)
	}
	figures, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return slices.Concat(save(t, x), figures)
}

func observed(t *testing.T) *table {
	t.Helper()
	b := newTable(t)
	b.signed(3, alice, bruno, NewEmbassy(shortest), NewTrade(48), NewEmbargo(true, true, clara, longest))
	b.signed(3, clara, alice, NewEmbassy(shortest))
	b.Observe(hour, numbers)
	return b
}

func TestAgreementsAreEncoded(t *testing.T) {
	b := observed(t)
	encode := func() []byte { return everything(t, b.Treaties) }
	skip := []string{
		"Treaties.rules", "Treaties.knowledge", "Treaties.revision", "Treaties.drafts", "Clause.Term",
		"Treaties.contracts", "Treaties.trusted", "Treaties.bank", "Treaties.wars", "Treaties.realm", "Treaties.partings", "Treaties.pacts",
	} // The first two: see TestContractsAreEncoded.
	for _, path := range kerneltest.Unencoded(b.Treaties, encode, skip...) {
		t.Errorf("%s is not encoded", path)
	}
	for _, c := range b.list[0].Clauses {
		for _, path := range kerneltest.Unencoded(c.Term, encode) {
			t.Errorf("%T: %s is not encoded", c.Term, path)
		}
	}
	x, err := restore(t, save(t, b.Treaties))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(save(t, x), save(t, b.Treaties)) || !x.Embassy(alice, bruno) || !x.Bound(bruno, clara) {
		t.Error("the restored treaties differ")
	}
}

func TestRestoreRefusesWrongFigures(t *testing.T) {
	b := observed(t)
	data := everything(t, b.Treaties)
	read := func(data []byte) (*Treaties, error) {
		set, err := gameContent()
		if err != nil {
			t.Fatal(err)
		}
		x, err := NewTreaties(set)
		if err != nil {
			t.Fatal(err)
		}
		x.list, x.last, x.numbers = b.list, b.last, b.numbers
		_, err = kernel.DecodeState(data, embassies{x})
		return x, err
	}
	figures := data[len(save(t, b.Treaties)):]
	x, err := read(figures)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(x.reports, b.reports) {
		t.Errorf("restored %v, want %v", x.reports, b.reports)
	}
	for name, damage := range map[string]func(r []embassyReport){
		"in reverse":       func(r []embassyReport) { slices.Reverse(r) },
		"of one nation":    func(r []embassyReport) { r[0].high = alice },
		"without embassy":  func(r []embassyReport) { r[1] = embassyReport{low: bruno, high: clara} },
		"before the match": func(r []embassyReport) { r[0].tick = -1 },
		"not rounded":      func(r []embassyReport) { r[0].figures[1].Money = 11 },
		"negative":         func(r []embassyReport) { r[0].figures[0].Income = -1 },
	} {
		saved := slices.Clone(b.reports)
		damage(b.reports)
		changed := everything(t, b.Treaties)[len(save(t, b.Treaties)):]
		b.reports = saved
		if _, err := read(changed); !errors.Is(err, kernel.ErrEncoding) {
			t.Errorf("%s: %v, want ErrEncoding", name, err)
		}
	}
}

// The caller ensures that the third nation is in the match. If it does not, the state stops at once.
func TestEmbargoOnAMissingNation(t *testing.T) {
	b := newTable(t)
	b.propose(0, alice, bruno, NewEmbassy(shortest), NewEmbargo(true, false, 77, shortest))
	if err := b.Check(b.ledger, b.relations); !errors.Is(err, ErrTreaties) {
		t.Errorf("Check() = %v", err)
	}
	if err := b.Accept(1, b.ledger, b.relations, bruno, alice, 1); !errors.Is(err, ErrNation) {
		t.Errorf("Accept() = %v", err)
	}
}

func TestAKeptTradeAgreementBindsBoth(t *testing.T) {
	b := newTable(t)
	b.signed(0, alice, bruno, NewEmbassy(shortest))
	b.signed(0, alice, bruno, NewTrade(48))
	b.run(48 * hour)
	// 5 and 10 for the signatures, and 5 for each side that kept each of the two treaties.
	b.wantRelation(alice, bruno, 35)
}

// What the other nation has signed or proposed with a third one changes no answer to a proposal, nor its number.
func TestRefusalsHideTreatiesWithOthers(t *testing.T) {
	lone, busy := newTable(t), newTable(t)
	busy.signed(0, bruno, clara, NewEmbassy(longest), NewTrade(longest), NewEmbargo(true, true, alice, longest))
	busy.signed(0, clara, bruno, NewPact(PactNonAggression, 100))
	busy.propose(0, bruno, clara, money(Proposer, 1, 0))
	for name, terms := range map[string][]Term{
		"embassy":               {NewEmbassy(shortest)},
		"embassy and trade":     {NewEmbassy(shortest), NewTrade(shortest)},
		"trade without embassy": {NewTrade(shortest)},
		"embargo":               {NewEmbassy(shortest), NewEmbargo(true, true, clara, shortest)},
		"non-aggression":        {NewPact(PactNonAggression, 100)},
		"defence":               {NewPact(PactDefensive, 100)},
		"alliance":              {NewPact(PactAlliance, 100)},
		"payment":               {money(Recipient, 1000, 0)},
	} {
		want, wantErr := lone.Propose(1, lone.ledger, alice, bruno, terms)
		got, err := busy.Propose(1, busy.ledger, alice, bruno, terms)
		if got != want || !errors.Is(err, wantErr) {
			t.Errorf("%s: number %d and %v, but %d and %v if bruno has no treaties", name, got, err, want, wantErr)
		}
		if wantErr != nil {
			continue
		}
		for _, b := range []*table{lone, busy} { // There is a limit to open proposals.
			b.must(b.Close(1, b.ledger, alice, bruno, want))
		}
	}
	if !reflect.DeepEqual(lone.Of(alice), busy.Of(alice)) {
		t.Errorf("alice has %v, and %v if bruno has no treaties", busy.Of(alice), lone.Of(alice))
	}
}
