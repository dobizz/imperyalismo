package diplomacy

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// In a Congress the nations with a seat vote on one resolution, every 25 game years. See "Congress" in
// docs/design/gameplay.md. This file holds the rules of the vote. Package state carries the result out.

var (
	// ErrCongress reports what a nation cannot do in a Congress now.
	ErrCongress = errors.New("the nation cannot do this in the Congress now")
	// ErrCongresses reports a Congress that cannot be.
	ErrCongresses = errors.New("invalid Congress")
)

// ResolutionKind is what a resolution does. Snapshots and the protocol hold these numbers.
type ResolutionKind uint8

const (
	// EmbargoResolution closes the trade of all nations with a seat with the target.
	EmbargoResolution ResolutionKind = iota + 1
	// ClaimResolution recognises the claim of its proposer to a province that the target holds.
	ClaimResolution
	// CondemnResolution costs the target reputation.
	CondemnResolution
	resolutionKinds
)

// Resolution is what a nation asks a Congress to decide. All of it is public.
type Resolution struct {
	Kind             ResolutionKind
	Proposer, Target world.NationID
	// Province is that of a claim, and 0 for the others.
	Province world.ProvinceID
}

// Verdict is how a vote ended. Snapshots and the protocol hold these numbers.
type Verdict uint8

const (
	// Adopted resolutions take effect with the next tick.
	Adopted Verdict = iota + 1
	// Rejected resolutions had half of the votes or fewer.
	Rejected
	// Lapsed ones lost their proposer or their target, or there were too few nations left.
	Lapsed
	verdicts
)

// Vote is what one nation said, with how many votes it had.
type Vote struct {
	Nation world.NationID
	Weight int64
	Favour bool
}

// Outcome is what became of a resolution.
type Outcome struct {
	Resolution
	// Session counts the congresses of the match from 1.
	Session int64
	Verdict Verdict
	Tick    kernel.Tick
	// Votes are by nation. There are none if the resolution lapsed.
	Votes []Vote
}

// Tally returns the votes for and against the resolution.
func (o *Outcome) Tally() (favour, against int64) {
	for _, v := range o.Votes {
		if v.Favour {
			favour += v.Weight
		} else {
			against += v.Weight
		}
	}
	return favour, against
}

type ballot struct {
	nation world.NationID
	favour bool
}

// delegate is what a nation did in all congresses.
type delegate struct {
	nation world.NationID
	// brought counts its resolutions that came to a vote, and wins those that were adopted. The score counts the wins.
	brought, wins int64
}

// Congress holds the proposals, the vote, and what the last resolution means. Create it with [NewCongress]. It is not safe
// for concurrent use.
type Congress struct {
	every, voting, end kernel.Tick
	nations, least     int64

	proposals []Resolution // By proposer. There are none during a vote.
	motion    []Resolution // What is voted on: one or none.
	ballots   []ballot     // By nation.
	delegates []delegate   // By nation, of those that brought something.
	last      []Outcome    // The last one: one or none.
	// pending says that the last one was adopted in the last tick, and has to take effect.
	pending bool
	force   []Resolution // What is in force: one or none. A condemnation is over at once.
	until   kernel.Tick  // The first tick at which it is not in force any more.

	revision uint64
}

// NewCongress returns a match before its first Congress, with the rules in the balance numbers of the content.
func NewCongress(set *content.Set, years calendar.Calendar) (*Congress, error) {
	r := reader{set: set}
	x := &Congress{
		every:   kernel.Tick(r.within("congress_years", 1000)) * years.YearLength(),
		voting:  kernel.Tick(r.within("congress_vote_years", 1000)) * years.YearLength(),
		end:     years.End(),
		nations: r.within("congress_nations_minimum", kernel.MaxSeats), least: r.within("congress_weight_minimum", 100),
	}
	if len(r.problems) == 0 && x.voting >= x.every {
		r.problems = append(r.problems, fmt.Errorf("%w: congress_vote_years must be less than congress_years", ErrBalance))
	}
	return x, errors.Join(r.problems...)
}

// Revision changes whenever anything here does. It is not part of the state.
func (x *Congress) Revision() uint64 { return x.revision }

// Session returns the Congress that commands of a tick are about, counted from 1, and the last ticks at which proposals and
// votes for it count. It is 0 if no more follows, because the match would end with it or before it.
func (x *Congress) Session(tick kernel.Tick) (number int64, vote, decide kernel.Tick) {
	n := max(tick-1, 0)/x.every + 1
	if decide = n * x.every; x.end != 0 && decide >= x.end {
		return 0, 0, 0
	}
	return int64(n), decide - x.voting, decide
}

func (x *Congress) proposal(nation world.NationID) (int, bool) {
	return slices.BinarySearchFunc(x.proposals, nation, func(r Resolution, n world.NationID) int { return cmp.Compare(r.Proposer, n) })
}

// Propose puts the resolution of a nation in the place of its last one. The caller checks that the target has a seat in the
// game, and that the nation has the claim.
func (x *Congress) Propose(tick kernel.Tick, r Resolution) error {
	if number, vote, _ := x.Session(tick); number == 0 || tick > vote || r.Proposer == r.Target {
		return ErrCongress
	}
	if i, ok := x.proposal(r.Proposer); ok {
		x.proposals[i] = r
	} else {
		x.proposals = slices.Insert(x.proposals, i, r)
	}
	x.revision++
	return nil
}

// Withdraw takes the proposal of a nation back.
func (x *Congress) Withdraw(nation world.NationID) error {
	i, ok := x.proposal(nation)
	if !ok {
		return ErrCongress
	}
	x.proposals = slices.Delete(x.proposals, i, i+1)
	x.revision++
	return nil
}

func (x *Congress) ballot(nation world.NationID) (int, bool) {
	return slices.BinarySearchFunc(x.ballots, nation, func(b ballot, n world.NationID) int { return cmp.Compare(b.nation, n) })
}

// Cast votes in a session, or changes the vote. The proposer and the target have their votes fixed.
func (x *Congress) Cast(tick kernel.Tick, session int64, nation world.NationID, favour bool) error {
	now, _, _ := x.Session(tick)
	if len(x.motion) == 0 || now != session || nation == x.motion[0].Proposer || nation == x.motion[0].Target {
		return ErrCongress
	}
	i, ok := x.ballot(nation)
	if !ok {
		x.ballots = slices.Insert(x.ballots, i, ballot{nation: nation})
	}
	x.ballots[i].favour = favour
	x.revision++
	return nil
}

func (x *Congress) delegate(nation world.NationID) (int, bool) {
	return slices.BinarySearchFunc(x.delegates, nation, func(d delegate, n world.NationID) int { return cmp.Compare(d.nation, n) })
}

// Wins returns how many resolutions of a nation were adopted. That is what the score counts as the congresses that it won.
func (x *Congress) Wins(nation world.NationID) int64 {
	if i, ok := x.delegate(nation); ok {
		return x.delegates[i].wins
	}
	return 0
}

func (x *Congress) brought(nation world.NationID) int64 {
	if i, ok := x.delegate(nation); ok {
		return x.delegates[i].brought
	}
	return 0
}

// Proposals returns the open proposals, the one first that would come to a vote now: that of the nation that has brought
// the fewest resolutions to a vote before, then of the one with the highest reputation, and then of the one that comes
// first in the match.
func (x *Congress) Proposals(relations *Relations) []Resolution {
	list := slices.Clone(x.proposals)
	slices.SortStableFunc(list, func(a, b Resolution) int { // They are by nation already.
		first, _ := relations.Reputation(a.Proposer)
		second, _ := relations.Reputation(b.Proposer)
		return cmp.Or(cmp.Compare(x.brought(a.Proposer), x.brought(b.Proposer)), cmp.Compare(second, first))
	})
	return list
}

// Motion returns what is voted on, and whether there is anything.
func (x *Congress) Motion() (Resolution, bool) { return one(x.motion) }

func one(list []Resolution) (Resolution, bool) {
	if len(list) == 0 {
		return Resolution{}, false
	}
	return list[0], true
}

// Ballot returns how a nation has voted, and whether it has. It is secret until the vote is over.
func (x *Congress) Ballot(nation world.NationID) (favour, cast bool) {
	i, ok := x.ballot(nation)
	return ok && x.ballots[i].favour, ok
}

// Weight returns how many votes a nation has: its reputation, but not fewer than the least.
func (x *Congress) Weight(relations *Relations, nation world.NationID) int64 {
	reputation, _ := relations.Reputation(nation)
	return max(reputation, x.least)
}

// Silence returns what it means if a nation does not vote. It is for the resolution if its relation with the proposer is
// better than that with the target. The proposer is always for it, and the target against.
func (x *Congress) Silence(relations *Relations, nation world.NationID) bool {
	r, ok := x.Motion()
	if !ok || nation == r.Target {
		return false
	}
	with, _ := relations.Relation(nation, r.Proposer)
	against, _ := relations.Relation(nation, r.Target)
	return nation == r.Proposer || with > against
}

// Run opens the vote and decides it, when it is time. Call it at the end of every tick, once it is known who has lost the
// game in it. The voters are the nations with a seat that are still in the game, by ID.
func (x *Congress) Run(tick kernel.Tick, relations *Relations, voters []world.NationID) {
	number, vote, decide := x.Session(tick)
	if number == 0 || tick != vote && tick != decide {
		return
	}
	x.revision++
	enough := int64(len(voters)) >= x.nations
	if tick == vote {
		if list := x.Proposals(relations); enough && len(list) > 0 {
			x.motion = list[:1:1]
			i, ok := x.delegate(list[0].Proposer)
			if !ok {
				x.delegates = slices.Insert(x.delegates, i, delegate{nation: list[0].Proposer})
			}
			x.delegates[i].brought++
		}
		x.proposals = nil
		return
	}
	r, ok := x.Motion()
	if !ok {
		return
	}
	if !enough {
		x.lapse(tick)
		return
	}
	o := Outcome{Resolution: r, Session: number, Verdict: Rejected, Tick: tick}
	for _, nation := range voters {
		favour, cast := x.Ballot(nation)
		if !cast {
			favour = x.Silence(relations, nation)
		}
		o.Votes = append(o.Votes, Vote{nation, x.Weight(relations, nation), favour})
	}
	if favour, against := o.Tally(); favour > against {
		o.Verdict, x.pending = Adopted, true
		i, _ := x.delegate(r.Proposer) // It is there since the vote began.
		x.delegates[i].wins++
	}
	x.last, x.motion, x.ballots = []Outcome{o}, nil, nil
}

// lapse ends the vote without a result.
func (x *Congress) lapse(tick kernel.Tick) {
	number, _, _ := x.Session(tick)
	x.last = []Outcome{{Resolution: x.motion[0], Session: number, Verdict: Lapsed, Tick: tick}}
	x.motion, x.ballots = nil, nil
}

// Enforce ends what was in force long enough, and puts in force what the last tick adopted. Call it at the start of every
// tick, before the commands. It reports whether anything changed, and returns the nation that is condemned now, or 0.
func (x *Congress) Enforce(tick kernel.Tick) (condemned world.NationID, changed bool) {
	if len(x.force) > 0 && tick >= x.until {
		x.lift()
		changed = true
	}
	if !x.pending {
		return 0, changed
	}
	x.pending = false
	x.revision++
	r := x.last[0].Resolution
	if r.Kind == CondemnResolution {
		return r.Target, true
	}
	x.force, x.until = []Resolution{r}, tick+x.every
	return 0, true
}

func (x *Congress) lift() {
	x.force, x.until = nil, 0
	x.revision++
}

// InForce returns the resolution that is in force and the first tick at which it is not any more, and whether there is one.
func (x *Congress) InForce() (r Resolution, until kernel.Tick, ok bool) {
	r, ok = one(x.force)
	return r, x.until, ok
}

// Last returns what became of the last resolution that came to a vote, and whether there was one.
func (x *Congress) Last() (Outcome, bool) {
	if len(x.last) == 0 {
		return Outcome{}, false
	}
	return x.last[0], true
}

// Embargoed reports whether an embargo in force closes the trade of a nation with a partner. It is one between two nations
// with a seat, which the caller checks.
func (x *Congress) Embargoed(nation, partner world.NationID) bool {
	r, ok := one(x.force)
	return ok && r.Kind == EmbargoResolution && partner == r.Target && nation != partner
}

// Recognised reports whether the claim of a nation to a province is recognised now.
func (x *Congress) Recognised(nation world.NationID, province world.ProvinceID) bool {
	r, ok := one(x.force)
	return ok && r.Kind == ClaimResolution && r.Proposer == nation && r.Province == province
}

// Forget takes a nation that has lost the game out of the Congress. What it proposed and what is about it lapses, and so
// does an embargo on it or its claim. An embargo that it brought stays, for the Congress decided it.
func (x *Congress) Forget(tick kernel.Tick, nation world.NationID) {
	x.proposals = slices.DeleteFunc(x.proposals, func(r Resolution) bool { return r.Proposer == nation || r.Target == nation })
	if i, ok := x.ballot(nation); ok {
		x.ballots = slices.Delete(x.ballots, i, i+1)
	}
	if r, ok := x.Motion(); ok && (r.Proposer == nation || r.Target == nation) {
		x.lapse(tick)
	}
	if r, ok := one(x.force); ok && (r.Kind == EmbargoResolution && r.Target == nation || r.Kind == ClaimResolution && r.Proposer == nation) {
		x.lift()
	}
	x.revision++
}

func (r *Resolution) code(c *kernel.Coder) {
	kernel.CodeInt(c, &r.Kind)
	kernel.CodeInt(c, &r.Proposer)
	kernel.CodeInt(c, &r.Target)
	kernel.CodeInt(c, &r.Province)
}

// State implements [kernel.Stateful], which version 15 of snapshots added. When reading, call [Congress.Validate] once the
// world is there too.
func (x *Congress) State(c *kernel.Coder) {
	resolutions := func(list *[]Resolution) {
		kernel.CodeList(c, list, func(c *kernel.Coder, r *Resolution) { r.code(c) })
	}
	resolutions(&x.proposals)
	resolutions(&x.motion)
	kernel.CodeList(c, &x.ballots, func(c *kernel.Coder, b *ballot) {
		kernel.CodeInt(c, &b.nation)
		c.Bool(&b.favour)
	})
	kernel.CodeList(c, &x.delegates, func(c *kernel.Coder, d *delegate) {
		kernel.CodeInt(c, &d.nation)
		kernel.CodeInt(c, &d.brought)
		kernel.CodeInt(c, &d.wins)
	})
	kernel.CodeList(c, &x.last, func(c *kernel.Coder, o *Outcome) {
		o.code(c)
		kernel.CodeInt(c, &o.Session)
		kernel.CodeInt(c, &o.Verdict)
		kernel.CodeInt(c, &o.Tick)
		kernel.CodeList(c, &o.Votes, func(c *kernel.Coder, v *Vote) {
			kernel.CodeInt(c, &v.Nation)
			kernel.CodeInt(c, &v.Weight)
			c.Bool(&v.Favour)
		})
	})
	c.Bool(&x.pending)
	resolutions(&x.force)
	kernel.CodeInt(c, &x.until)
}

// Validate checks what was read against the world. The error wraps ErrCongresses. playing reports whether a nation is still
// in the game.
func (x *Congress) Validate(w *world.World, playing func(world.NationID) bool) error {
	sound := func(r Resolution) bool {
		at, ok := w.Province(r.Province)
		return w.WasSeated(r.Proposer) && w.WasSeated(r.Target) && r.Proposer != r.Target && r.Kind > 0 && r.Kind < resolutionKinds &&
			(r.Kind == ClaimResolution) == (r.Province != 0) && (r.Province == 0 || ok && !at.Sea)
	}
	open := func(r Resolution) bool { return sound(r) && playing(r.Proposer) && playing(r.Target) }
	if !slices.IsSortedFunc(x.proposals, func(a, b Resolution) int { return cmp.Compare(a.Proposer, b.Proposer) }) ||
		slices.ContainsFunc(slices.Concat(x.proposals, x.motion), func(r Resolution) bool { return !open(r) }) ||
		len(x.motion) > 1 || len(x.motion) > 0 && len(x.proposals) > 0 {
		return fmt.Errorf("%w: a proposal", ErrCongresses)
	}
	for i, p := range x.proposals {
		if i > 0 && x.proposals[i-1].Proposer == p.Proposer {
			return fmt.Errorf("%w: two proposals of a nation", ErrCongresses)
		}
	}
	for i, b := range x.ballots {
		if len(x.motion) == 0 || !playing(b.nation) || i > 0 && x.ballots[i-1].nation >= b.nation ||
			b.nation == x.motion[0].Proposer || b.nation == x.motion[0].Target {
			return fmt.Errorf("%w: a vote", ErrCongresses)
		}
	}
	for i, d := range x.delegates {
		if !w.WasSeated(d.nation) || d.brought < 1 || d.wins < 0 || d.wins > d.brought || i > 0 && x.delegates[i-1].nation >= d.nation {
			return fmt.Errorf("%w: the resolutions of a nation", ErrCongresses)
		}
	}
	if len(x.last) > 1 || x.pending && (len(x.last) == 0 || x.last[0].Verdict != Adopted) {
		return fmt.Errorf("%w: the last result", ErrCongresses)
	}
	for _, o := range x.last {
		if !sound(o.Resolution) || o.Session < 1 || o.Verdict == 0 || o.Verdict >= verdicts || o.Tick < 0 {
			return fmt.Errorf("%w: the last result", ErrCongresses)
		}
		for i, v := range o.Votes {
			if !w.WasSeated(v.Nation) || v.Weight < 1 || v.Weight > maxPoints || i > 0 && o.Votes[i-1].Nation >= v.Nation {
				return fmt.Errorf("%w: the votes of the last result", ErrCongresses)
			}
		}
	}
	if len(x.force) > 1 || (len(x.force) == 0) != (x.until == 0) || x.until < 0 {
		return fmt.Errorf("%w: what is in force", ErrCongresses)
	}
	for _, r := range x.force {
		if !sound(r) || r.Kind == CondemnResolution {
			return fmt.Errorf("%w: what is in force", ErrCongresses)
		}
	}
	return nil
}

// Seat is a nation that can vote.
type Seat struct {
	Nation       world.NationID
	Weight, Wins int64
}

// Agenda is all of a Congress that is public.
type Agenda struct {
	// Session, Vote and Decide are as in [Congress.Session], for the commands of the next tick.
	Session      int64
	Vote, Decide kernel.Tick
	Proposals    []Resolution // As in [Congress.Proposals].
	Motion       *Resolution  // Nil if nothing is voted on.
	Seats        []Seat       // By nation.
	Last         *Outcome     // Nil if there was none.
	InForce      *Resolution  // Nil if nothing is.
	Until        kernel.Tick
}

// Agenda returns what is public after a tick.
func (x *Congress) Agenda(tick kernel.Tick, relations *Relations, voters []world.NationID) Agenda {
	a := Agenda{Proposals: x.Proposals(relations), Until: x.until}
	a.Session, a.Vote, a.Decide = x.Session(tick + 1)
	if r, ok := x.Motion(); ok {
		a.Motion = &r
	}
	if o, ok := x.Last(); ok {
		a.Last = &o
	}
	if r, ok := one(x.force); ok {
		a.InForce = &r
	}
	for _, nation := range voters {
		a.Seats = append(a.Seats, Seat{nation, x.Weight(relations, nation), x.Wins(nation)})
	}
	return a
}
