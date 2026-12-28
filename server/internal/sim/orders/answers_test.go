package orders

import (
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// foreign is the part of a fake about other nations.
type foreign struct {
	relations map[world.NationID]int64
	proposals []Proposal
	calls     []Call
	accepted  []uint32 // The numbers of the proposals.
	declined  []uint32
	joined    []world.NationID // The callers.
	refused   []world.NationID
	// answered is called after each answer that is accepted.
	answered func(f *fake, from world.NationID)
	// stuck are the numbers of the proposals that cannot be signed.
	stuck []uint32
	tried int
}

func (f *fake) Relation(_, other world.NationID) int64 { return f.relations[other] }

func (f *fake) Proposals(world.NationID) []Proposal { return slices.Clone(f.proposals) }

func (f *fake) AnswerProposal(_ world.NationID, p Proposal, accept bool) (kernel.Result, error) {
	f.tried++
	if f.fail != nil || accept && slices.Contains(f.stuck, p.Number) {
		return kernel.NotAble, f.fail
	}
	if accept {
		f.accepted = append(f.accepted, p.Number)
	} else {
		f.declined = append(f.declined, p.Number)
	}
	f.proposals = slices.DeleteFunc(f.proposals, func(q Proposal) bool { return q == p })
	if f.answered != nil {
		f.answered(f, p.From)
	}
	return kernel.Accepted, nil
}

func (f *fake) Calls(world.NationID) []Call { return slices.Clone(f.calls) }

func (f *fake) AnswerCall(_ world.NationID, c Call, join bool) (kernel.Result, error) {
	if f.fail != nil {
		return 0, f.fail
	}
	if join {
		f.joined = append(f.joined, c.Caller)
	} else {
		f.refused = append(f.refused, c.Caller)
	}
	f.calls = slices.DeleteFunc(f.calls, func(d Call) bool { return d == c })
	if f.answered != nil {
		f.answered(f, c.Caller)
	}
	return kernel.Accepted, nil
}

func onProposals(reply Reply, from world.NationID, relation int64, terms Terms) *AnswerProposals {
	return &AnswerProposals{Attitude{reply, from, relation}, terms}
}

func onCalls(reply Reply, from world.NationID, relation int64, attacked bool) *AnswerCalls {
	return &AnswerCalls{Attitude{reply, from, relation}, attacked}
}

// answering runs the rules of nation 1 once, and returns their outcomes.
func answering(t *testing.T, f *fake, rules ...Rule) []Outcome {
	t.Helper()
	b, _ := newBook(t)
	for _, r := range rules {
		if got := b.Put(1, 0, true, r); got != kernel.Accepted {
			t.Fatalf("%+v: %d", r, got)
		}
	}
	if err := b.Run(f, tick); err != nil {
		t.Fatal(err)
	}
	var list []Outcome
	for _, e := range b.Rules(1) {
		list = append(list, e.Outcome)
	}
	return list
}

func TestWhichProposalsARuleIsAbout(t *testing.T) {
	const both = Embassy | TradeAgreement
	for name, c := range map[string]struct {
		rule *AnswerProposals
		p    Proposal
		want bool
	}{
		"accept one kind":                {onProposals(Agree, 0, 10, both), Proposal{Terms: Embassy}, true},
		"accept all kinds":               {onProposals(Agree, 0, 10, both), Proposal{Terms: both}, true},
		"accept with another kind in it": {onProposals(Agree, 0, 10, both), Proposal{Terms: Embassy | Alliance}, false},
		"accept what asks for something": {onProposals(Agree, 0, 10, both), Proposal{Terms: Embassy, Asks: true}, false},
		"accept a gift":                  {onProposals(Agree, 0, 10, 0), Proposal{}, true},
		"accept more than a gift":        {onProposals(Agree, 0, 10, 0), Proposal{Terms: Peace}, false},
		"accept with a worse relation":   {onProposals(Agree, 0, 11, both), Proposal{Terms: Embassy}, false},
		"accept from this nation":        {onProposals(Agree, 2, 10, both), Proposal{Terms: Embassy}, true},
		"accept from another nation":     {onProposals(Agree, 3, 10, both), Proposal{Terms: Embassy}, false},
		"decline one of the kinds":       {onProposals(Refuse, 0, 10, both), Proposal{Terms: Embassy | Alliance, Asks: true}, true},
		"decline none of the kinds":      {onProposals(Refuse, 0, 10, both), Proposal{Terms: Alliance}, false},
		"decline everything":             {onProposals(Refuse, 0, 10, 0), Proposal{Asks: true}, true},
		"decline with a better relation": {onProposals(Refuse, 0, 9, 0), Proposal{}, false},
		"decline from another nation":    {onProposals(Refuse, 3, 10, 0), Proposal{}, false},
	} {
		f := newFake()
		c.p.From, c.p.Number = 2, 1
		f.relations, f.proposals = map[world.NationID]int64{2: 10}, []Proposal{c.p}
		got := answering(t, f, c.rule)[0]
		want := NothingToDo
		if c.want {
			want = Done
		}
		if got != want || (len(f.accepted) == 1) != (c.want && c.rule.Reply == Agree) ||
			(len(f.declined) == 1) != (c.want && c.rule.Reply == Refuse) {
			t.Errorf("%s: outcome %d, accepted %v, declined %v", name, got, f.accepted, f.declined)
		}
	}
}

func TestWhichCallsARuleIsAbout(t *testing.T) {
	for name, c := range map[string]struct {
		rule     *AnswerCalls
		attacked bool
		want     bool
	}{
		"join":                            {onCalls(Agree, 0, 10, false), false, true},
		"join an attacked caller":         {onCalls(Agree, 0, 10, true), true, true},
		"join a caller that attacked":     {onCalls(Agree, 0, 10, true), false, false},
		"join with a worse relation":      {onCalls(Agree, 0, 11, false), true, false},
		"join another nation":             {onCalls(Agree, 3, 10, false), true, false},
		"refuse":                          {onCalls(Refuse, 2, 10, false), true, true},
		"refuse with a better relation":   {onCalls(Refuse, 0, 9, false), true, false},
		"refuse only a caller in defence": {onCalls(Refuse, 0, 10, true), false, false},
	} {
		f := newFake()
		f.relations, f.calls = map[world.NationID]int64{2: 10}, []Call{{2, 3, c.attacked}}
		got := answering(t, f, c.rule)[0]
		if (got == Done) != c.want || (len(f.joined) == 1) != (c.want && c.rule.Reply == Agree) ||
			(len(f.refused) == 1) != (c.want && c.rule.Reply == Refuse) {
			t.Errorf("%s: outcome %d, joined %v, refused %v", name, got, f.joined, f.refused)
		}
	}
}

// The first rule that is about something decides, also if it leaves it or cannot do it.
func TestFirstRuleAnswers(t *testing.T) {
	all := func() *fake {
		f := newFake()
		f.proposals = []Proposal{{From: 2, Number: 1, Terms: Embassy}, {From: 3, Number: 1, Terms: Alliance}, {From: 3, Number: 2, Terms: Embassy}}
		f.calls = []Call{{2, 4, true}, {3, 4, false}}
		return f
	}
	f := all()
	got := answering(t, f, onProposals(Leave, 3, 0, Alliance), onProposals(Agree, 2, 0, Embassy), onProposals(Refuse, 0, 0, 0),
		onCalls(Leave, 0, 0, true), onCalls(Agree, 0, 0, false))
	if !slices.Equal(got, []Outcome{NothingToDo, Done, Done, NothingToDo, Done}) || len(f.proposals) != 1 ||
		f.proposals[0].Terms != Alliance || !slices.Equal(f.accepted, []uint32{1}) || !slices.Equal(f.declined, []uint32{2}) ||
		!slices.Equal(f.joined, []world.NationID{3}) || len(f.calls) != 1 {
		t.Errorf("outcomes %v, left %v and %v", got, f.proposals, f.calls)
	}

	f = all()
	f.stuck = []uint32{1}
	got = answering(t, f, onProposals(Agree, 0, 0, Alliance), onProposals(Agree, 0, 0, Embassy), onProposals(Refuse, 0, 0, 0))
	if !slices.Equal(got, []Outcome{NotPossible, Done, NothingToDo}) || f.tried != 3 || len(f.proposals) != 2 {
		t.Errorf("outcomes %v after %d tries, left %v", got, f.tried, f.proposals)
	}
}

// Each answer sees what those before it changed.
func TestAnswersSeeTheOnesBefore(t *testing.T) {
	f := newFake()
	f.relations = map[world.NationID]int64{2: 10}
	f.proposals = []Proposal{{From: 2, Number: 1, Terms: Embassy}, {From: 2, Number: 2, Terms: Embassy}, {From: 2, Number: 3, Terms: Embassy}}
	f.answered = func(f *fake, from world.NationID) {
		f.relations[from] -= 5
		f.proposals = slices.DeleteFunc(f.proposals, func(p Proposal) bool { return p.Number == 2 })
	}
	if got := answering(t, f, onProposals(Agree, 0, 6, Embassy))[0]; got != Done || !slices.Equal(f.accepted, []uint32{1}) || len(f.proposals) != 1 {
		t.Errorf("outcome %d, accepted %v", got, f.accepted)
	}

	// An ally is no border any more, so the rule after it looks again.
	f = newFake()
	f.proposals, f.borders = []Proposal{{From: 2, Number: 1, Terms: Alliance}}, []world.ProvinceID{1}
	f.answered = func(f *fake, _ world.NationID) { f.borders = nil }
	f.muster.Room, f.muster.Hands = 8, 8
	border := &Recruit{Unit: "pikemen", Count: 1}
	if got := answering(t, f, border, onProposals(Agree, 0, 0, Alliance), border); got[0] != Done || f.surveys < 2 || len(f.recruited) != 1 {
		t.Errorf("outcomes %v, %d surveys, recruited %v", got, f.surveys, f.recruited)
	}
}

func TestAnswersOfABankruptNation(t *testing.T) {
	for stage, want := range map[economy.Stage]Outcome{economy.Insolvent: Done, economy.Bankrupt: Insolvent} {
		f := newFake()
		f.stage, f.proposals, f.calls = stage, []Proposal{{From: 2, Number: 1}}, []Call{{2, 3, true}}
		if got := answering(t, f, onProposals(Refuse, 0, 0, 0), onCalls(Refuse, 0, 0, false)); got[0] != want || got[1] != want {
			t.Errorf("stage %d: outcomes %v", stage, got)
		}
	}
}

func TestBrokenStateStopsAnswers(t *testing.T) {
	for _, r := range []Rule{onProposals(Agree, 0, 0, 0), onCalls(Agree, 0, 0, false)} {
		b, _ := newBook(t)
		f := newFake()
		f.fail, f.proposals, f.calls = errors.New("broken"), []Proposal{{From: 2, Number: 1}}, []Call{{2, 3, true}}
		b.Put(1, 0, true, r)
		if err := b.Run(f, tick); !errors.Is(err, f.fail) {
			t.Errorf("Run() = %v", err)
		}
	}
}

func TestAnswerParameters(t *testing.T) {
	_, w := newBook(t)
	for _, r := range []Rule{
		onProposals(0, 0, 0, 0), onProposals(Leave+1, 0, 0, 0), onProposals(Agree, 0, 0, 1<<termKinds), onCalls(0, 0, 0, false),
	} {
		if r.Valid() {
			t.Errorf("%+v is valid", r)
		}
	}
	for _, a := range []Attitude{{Agree, 200, 0}, {Agree, 0, 201}, {Agree, 0, -201}} {
		if Fits(&AnswerProposals{Attitude: a}, w) || Fits(&AnswerCalls{Attitude: a}, w) {
			t.Errorf("%+v fits", a)
		}
	}
	for _, r := range []Rule{onProposals(Leave, 2, -200, Peace|Embassy), onCalls(Refuse, 2, 200, true)} {
		if !r.Valid() || !Fits(r, w) || !r.Allowed(nil, 1) || r.Allowed(nil, 2) {
			t.Errorf("%+v is refused, or is about oneself", r)
		}
	}
	if TermOf(0)|TermOf(termKinds+1) != 0 || TermOf(1) != Embassy || TermOf(termKinds) != Peace {
		t.Error("the numbers of the terms differ")
	}
	for n := range (Defensive | Peace).All() {
		if n != 4 {
			t.Errorf("first term %d", n)
		}
		break
	}
}
