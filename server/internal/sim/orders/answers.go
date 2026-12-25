package orders

import (
	"iter"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The limits of a relation in the content, which package diplomacy checks.
const (
	balanceRelationMinimum = "relation_minimum"
	balanceRelationMaximum = "relation_maximum"
)

// Envoys is what the rules that answer other nations need of the match.
type Envoys interface {
	// Relation returns the relation of the nation with another.
	Relation(nation, other world.NationID) int64
	// Proposals returns the proposals to the nation that are open now, the one that lapses first at the front.
	Proposals(nation world.NationID) []Proposal
	// AnswerProposal accepts or declines one, like the command of a player.
	AnswerProposal(nation world.NationID, p Proposal, accept bool) (kernel.Result, error)
	// Calls returns the open calls to arms to the nation, the one that lapses first at the front.
	Calls(nation world.NationID) []Call
	// AnswerCall joins or refuses one, like the command of a player.
	AnswerCall(nation world.NationID, c Call, join bool) (kernel.Result, error)
}

// Proposal is a treaty that another nation has proposed.
type Proposal struct {
	From world.NationID
	// Number is that of the treaty between the two nations.
	Number uint32
	Terms  Terms
	// Asks is set if the nation would give or owe something, or if there is a term that no rule can accept.
	Asks bool
}

// Call is a call to join the war of a partner.
type Call struct {
	Caller, Enemy world.NationID
	// Attacked is set if the enemy declared the war.
	Attacked bool
}

// Terms is a set of the kinds of terms that a rule can accept.
type Terms uint8

// The kinds of terms, in the order of the numbers in the protocol.
const (
	Embassy Terms = 1 << iota
	TradeAgreement
	NonAggression
	Defensive
	Alliance
	Peace

	termKinds = iota
)

// TermOf returns the set of only the kind with a number of the protocol, or an empty one if there is no such kind.
func TermOf(number int) Terms {
	if number < 1 || number > termKinds {
		return 0
	}
	return 1 << (number - 1)
}

// All iterates over the numbers of the kinds in the set.
func (s Terms) All() iter.Seq[int] {
	return func(yield func(int) bool) {
		for n := 1; n <= termKinds; n++ {
			if s&TermOf(n) != 0 && !yield(n) {
				return
			}
		}
	}
}

// Reply is what a rule does with a proposal or a call. The numbers are those of the protocol.
type Reply uint8

// The replies.
const (
	// Agree accepts a proposal or joins a war.
	Agree Reply = iota + 1
	// Refuse declines a proposal or refuses to join.
	Refuse
	// Leave leaves it for the player, also if a later rule is about it.
	Leave
)

// Attitude says how a rule answers whom.
type Attitude struct {
	Reply Reply
	// From is the only nation that the rule is about, or 0 for all.
	From world.NationID
	// Relation is the least one with the other nation to agree, and otherwise the greatest.
	Relation int64
}

func (a Attitude) valid() bool { return a.Reply >= Agree && a.Reply <= Leave }

func (a Attitude) fits(w *world.World) bool {
	set := w.Content()
	least, _ := set.Balance.Get(balanceRelationMinimum)
	most, _ := set.Balance.Get(balanceRelationMaximum)
	_, known := w.Nation(a.From)
	return (known || a.From == 0) && a.Relation >= least.Value && a.Relation <= most.Value
}

func (a *Attitude) code(c *kernel.Coder) {
	kernel.CodeInt(c, &a.Reply)
	kernel.CodeInt(c, &a.From)
	kernel.CodeInt(c, &a.Relation)
}

// covers reports whether the rule is about another nation as the relation is now.
func (a Attitude) covers(w World, nation, other world.NationID) bool {
	if a.From != 0 && a.From != other {
		return false
	}
	if a.Reply == Agree {
		return w.Relation(nation, other) >= a.Relation
	}
	return w.Relation(nation, other) <= a.Relation
}

// post is where a rule finds the proposals, or the calls, to its nation.
type post[M comparable] struct {
	open func() []M
	// about reports whether the rule is about one.
	about  func(M) bool
	answer func(M, bool) (kernel.Result, error)
	// decided holds those that a rule of the nation has decided about at this tick. No other rule touches them.
	decided *[]M
	// act says what the answer to one was.
	act func(M) Act
}

// next returns the first one that the rule has to decide about.
func (p post[M]) next() (M, bool) {
	var none M
	list := p.open()
	i := slices.IndexFunc(list, func(m M) bool { return !slices.Contains(*p.decided, m) && p.about(m) })
	if i < 0 {
		return none, false
	}
	return list[i], true
}

// reply answers everything that the rule is about. An answer can change what is open and how the nations stand to
// each other, so it looks anew after each. What the match refuses to sign changes nothing. It stays for the player,
// and the next run tries it again, which costs no more than to find out whether it would work now.
func (p post[M]) reply(w World, t turn, how Reply) answer {
	if w.Stage(t.nation) == economy.Bankrupt {
		return answer{outcome: Insolvent}
	}
	first, ok := p.next()
	if !ok {
		return answer{outcome: NothingToDo}
	}
	if how == Leave {
		for m := first; ok; m, ok = p.next() {
			*p.decided = append(*p.decided, m)
		}
		return answer{outcome: NothingToDo}
	}
	return answer{act: func() (kernel.Result, error) {
		t.surveyed = false // The nation may get an ally, or lose one.
		sum := kernel.NotAble
		for m, ok := p.next(); ok; m, ok = p.next() {
			*p.decided = append(*p.decided, m)
			result, err := p.answer(m, how == Agree)
			if err != nil {
				return 0, err
			}
			if result == kernel.Accepted {
				sum = result
				act := p.act(m)
				act.Reply = how
				t.did(act)
			}
		}
		return sum, nil
	}}
}

// AnswerProposals is the rule "accept, decline or leave for me the proposals of this nation, or of anybody, with
// these kinds of terms". It accepts only what costs the nation neither goods nor money, now or later.
type AnswerProposals struct {
	Attitude
	// Terms are the only ones to accept, beside what the other nation gives for nothing. To decline or leave a
	// proposal, one of them is enough, and an empty set means every proposal.
	Terms Terms
}

// Kind implements [Rule].
func (r *AnswerProposals) Kind() Kind { return KindAnswerProposals }

// Valid implements [Rule].
func (r *AnswerProposals) Valid() bool { return r.valid() && r.Terms < 1<<termKinds }

// Allowed implements [Rule]. Nobody proposes anything to itself.
func (r *AnswerProposals) Allowed(_ World, nation world.NationID) bool { return r.From != nation }

func (r *AnswerProposals) period() kernel.Tick { return kernel.Tick(kernel.Economy) }

func (r *AnswerProposals) evaluate(w World, t turn, _ Budget) answer {
	return post[Proposal]{
		open: func() []Proposal { return w.Proposals(t.nation) },
		about: func(p Proposal) bool {
			fits := r.Terms == 0 || p.Terms&r.Terms != 0
			if r.Reply == Agree {
				fits = !p.Asks && p.Terms&^r.Terms == 0
			}
			return fits && r.covers(w, t.nation, p.From)
		},
		answer:  func(p Proposal, accept bool) (kernel.Result, error) { return w.AnswerProposal(t.nation, p, accept) },
		decided: &t.proposals,
		act:     func(p Proposal) Act { return Act{Other: p.From, Number: p.Number} },
	}.reply(w, t, r.Reply)
}

func (r *AnswerProposals) code(c *kernel.Coder) {
	r.Attitude.code(c)
	kernel.CodeInt(c, &r.Terms)
}

// AnswerCalls is the rule "join, refuse or leave for me the calls to arms of this nation, or of anybody".
type AnswerCalls struct {
	Attitude
	// Attacked limits the rule to wars in which the caller was attacked.
	Attacked bool
}

// Kind implements [Rule].
func (r *AnswerCalls) Kind() Kind { return KindAnswerCalls }

// Valid implements [Rule].
func (r *AnswerCalls) Valid() bool { return r.valid() }

// Allowed implements [Rule]. Nobody calls itself.
func (r *AnswerCalls) Allowed(_ World, nation world.NationID) bool { return r.From != nation }

func (r *AnswerCalls) period() kernel.Tick { return kernel.Tick(kernel.Economy) }

func (r *AnswerCalls) evaluate(w World, t turn, _ Budget) answer {
	return post[Call]{
		open:    func() []Call { return w.Calls(t.nation) },
		about:   func(c Call) bool { return (c.Attacked || !r.Attacked) && r.covers(w, t.nation, c.Caller) },
		answer:  func(c Call, join bool) (kernel.Result, error) { return w.AnswerCall(t.nation, c, join) },
		decided: &t.calls,
		act:     func(c Call) Act { return Act{Other: c.Caller, Enemy: c.Enemy} },
	}.reply(w, t, r.Reply)
}

func (r *AnswerCalls) code(c *kernel.Coder) {
	r.Attitude.code(c)
	c.Bool(&r.Attacked)
}
