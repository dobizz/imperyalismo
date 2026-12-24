package diplomacy

import (
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// school is a Knowledge for tests. Gunpowder comes at tick 100, and the volley needs it.
type school struct {
	known map[world.NationID][]content.TechRef
	lost  bool // Nobody can learn anything.
}

const (
	gunpowder content.TechRef = "gunpowder"
	weaving   content.TechRef = "weaving"
	volley    content.TechRef = "volley_fire"
)

var errLost = errors.New("nobody can learn")

func (s *school) Available(tick kernel.Tick, tech content.TechRef) bool {
	return tech == weaving || tick >= 100
}

func (s *school) Knows(n world.NationID, tech content.TechRef) bool {
	return slices.Contains(s.known[n], tech)
}

func (s *school) CanLearn(n world.NationID, tech content.TechRef) bool {
	return !s.Knows(n, tech) && (tech != volley || s.Knows(n, gunpowder))
}

func (s *school) Learn(_ kernel.Tick, n world.NationID, tech content.TechRef) error {
	if s.lost {
		return errLost
	}
	if !s.Knows(n, tech) {
		s.known[n] = append(s.known[n], tech)
	}
	return nil
}

func teach(giver Side, tech content.TechRef) *Technology {
	return &Technology{Giver: giver, Tech: tech}
}

// newSchool returns a table at which alice knows gunpowder.
func newSchool(t *testing.T) (*table, *school) {
	t.Helper()
	b := newTable(t)
	if _, ok := slices.BinarySearch(b.rules.techs, volley); !ok {
		t.Fatalf("no technology %s", volley)
	}
	s := &school{known: map[world.NationID][]content.TechRef{alice: {gunpowder}}}
	b.Teach(s)
	return b, s
}

func TestTechnologyIsTaughtAtOnce(t *testing.T) {
	b, s := newSchool(t)
	number := b.propose(100, alice, bruno, teach(Proposer, gunpowder), money(Recipient, 300, 0))
	if s.Knows(bruno, gunpowder) {
		t.Fatal("a proposal teaches")
	}
	b.must(b.Accept(101, b.ledger, b.relations, bruno, alice, number))
	if !s.Knows(bruno, gunpowder) || !s.Knows(alice, gunpowder) {
		t.Error("the technology did not arrive, or the giver lost it")
	}
	b.wantHeld(alice, 1300, 500)
	if len(b.Of(alice)) != 0 {
		t.Error("a treaty with nothing left to do is in force")
	}
	// The other way round, in a treaty that goes on.
	number = b.propose(102, clara, alice, teach(Recipient, gunpowder), money(Proposer, 10, 5))
	b.must(b.Accept(103, b.ledger, b.relations, alice, clara, number))
	b.run(300)
	if !s.Knows(clara, gunpowder) {
		t.Error("the proposer did not learn")
	}
	for x, y := range b.InForce() {
		if x != clara || y != alice {
			t.Errorf("a treaty between %d and %d", x, y)
		}
		break
	}
	b.propose(104, bruno, clara, money(Proposer, 1, 1))
	pairs := 0
	for range b.InForce() {
		pairs++
	}
	if pairs != 1 {
		t.Errorf("%d treaties are in force, want 1", pairs)
	}
	b.must(b.Break(0, b.ledger, b.relations, alice, clara, 1))
	if !s.Knows(clara, gunpowder) {
		t.Error("a broken treaty takes a technology away")
	}
}

func TestTechnologyIsRefused(t *testing.T) {
	for name, tt := range map[string]struct {
		tick  kernel.Tick
		from  world.NationID
		terms []Term
		want  error
	}{
		"before its year":             {99, alice, []Term{teach(Proposer, gunpowder)}, ErrKnowledge},
		"asked for before its year":   {99, bruno, []Term{teach(Recipient, gunpowder)}, ErrKnowledge},
		"giver does not know it":      {100, bruno, []Term{teach(Proposer, gunpowder)}, ErrKnowledge},
		"receiver knows it":           {100, alice, []Term{teach(Recipient, gunpowder)}, ErrKnowledge},
		"receiver lacks something":    {100, bruno, []Term{teach(Recipient, volley)}, ErrKnowledge},
		"one of two":                  {100, alice, []Term{teach(Proposer, gunpowder), teach(Proposer, weaving)}, ErrKnowledge},
		"no such technology":          {100, alice, []Term{teach(Proposer, "alchemy")}, ErrTerms},
		"nobody gives it":             {100, alice, []Term{teach(noSide, gunpowder)}, ErrTerms},
		"the same technology twice":   {100, alice, []Term{teach(Proposer, gunpowder), teach(Proposer, gunpowder)}, ErrTerms},
		"the same in both directions": {100, alice, []Term{teach(Proposer, gunpowder), teach(Recipient, gunpowder)}, ErrTerms},
	} {
		t.Run(name, func(t *testing.T) {
			b, _ := newSchool(t)
			b.unchanged(tt.want, func() error {
				_, err := b.Propose(tt.tick, b.ledger, tt.from, clara, tt.terms)
				return err
			})
		})
	}
	// Without knowledge there are no such treaties.
	b := newTable(t)
	b.unchanged(ErrKnowledge, func() error {
		_, err := b.Propose(100, b.ledger, alice, bruno, []Term{teach(Recipient, weaving)})
		return err
	})
	if (noKnowledge{}).Available(1, weaving) || (noKnowledge{}).Knows(alice, weaving) || (noKnowledge{}).Learn(1, alice, weaving) == nil {
		t.Error("nobody knows anything")
	}
}

// The proposer gets the same answer whatever the other nation knows, and only the recipient learns why it
// cannot accept.
func TestProposerLearnsNothingAboutTechnology(t *testing.T) {
	for name, tt := range map[string]struct {
		known []content.TechRef // By the recipient.
		term  Term
	}{
		"it knows it already":     {[]content.TechRef{gunpowder}, teach(Proposer, gunpowder)},
		"it does not know it":     {nil, teach(Recipient, weaving)},
		"it lacks a prerequisite": {nil, teach(Proposer, volley)},
	} {
		t.Run(name, func(t *testing.T) {
			b, s := newSchool(t)
			s.known[alice] = append(s.known[alice], volley)
			s.known[bruno] = tt.known
			number := b.propose(100, alice, bruno, money(Proposer, 5, 0), tt.term)
			b.unchanged(ErrKnowledge, func() error { return b.Accept(101, b.ledger, b.relations, bruno, alice, number) })
			b.must(b.Check(b.ledger, b.relations))
			if _, open := b.Get(alice, bruno, number); !open {
				t.Error("the proposal is gone, which tells the proposer something")
			}
		})
	}
}

// Between the proposal and the acceptance the proposer may learn it in another way, and a counter-proposal
// checks the nation that makes it.
func TestTechnologyInTheMeantime(t *testing.T) {
	b, s := newSchool(t)
	number := b.propose(100, bruno, alice, teach(Recipient, gunpowder), money(Proposer, 5, 0))
	s.known[bruno] = []content.TechRef{gunpowder}
	b.must(b.Check(b.ledger, b.relations))
	b.must(b.Accept(101, b.ledger, b.relations, alice, bruno, number))
	b.wantHeld(alice, 1005, 500)
	if len(s.known[bruno]) != 1 {
		t.Errorf("bruno knows %v", s.known[bruno])
	}

	number = b.propose(102, alice, clara, money(Proposer, 5, 0))
	b.unchanged(ErrKnowledge, func() error {
		_, err := b.Counter(103, b.ledger, clara, alice, number, []Term{teach(Proposer, gunpowder)})
		return err
	})
	if _, err := b.Counter(103, b.ledger, clara, alice, number, []Term{teach(Recipient, gunpowder)}); err != nil {
		t.Error(err)
	}
	// The clock does not run backwards, but a year that has not come is refused on acceptance as well.
	b.unchanged(ErrKnowledge, func() error { return b.Accept(99, b.ledger, b.relations, alice, clara, number+1) })
}

func TestTechnologyTermsAreSaved(t *testing.T) {
	b, s := newSchool(t)
	b.propose(100, alice, bruno, teach(Proposer, gunpowder))
	data := save(t, b.Treaties)
	restored, err := restore(t, data)
	b.must(err)
	restored.Teach(s)
	b.must(restored.Check(b.ledger, b.relations))
	if !slices.Equal(save(t, restored), data) {
		t.Error("the restored treaty differs")
	}
	term := b.list[0].Clauses[0].Term.(*Technology)
	for _, path := range kerneltest.Unencoded(term, func() []byte { return save(t, b.Treaties) }) {
		t.Errorf("%s is not encoded", path)
	}

	s.known[alice] = nil
	if err := restored.Check(b.ledger, b.relations); !errors.Is(err, ErrTreaties) {
		t.Errorf("a giver that knows nothing: %v, want ErrTreaties", err)
	}
	s.known[alice], s.lost = []content.TechRef{gunpowder}, true
	if err := restored.Accept(101, b.ledger, b.relations, bruno, alice, 1); !errors.Is(err, ErrTreaties) || !errors.Is(err, errLost) {
		t.Errorf("a technology that cannot be learned: %v, want ErrTreaties", err)
	}
}
