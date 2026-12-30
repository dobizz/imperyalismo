package vision

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The journal of a nation is what it may read about the time in which nobody looked. It is made from the changes of the
// view of that nation, or of what other packages hand over about its own doings, so it tells nothing that the view does not.
// It is kept for every player nation whether anybody is connected or not, and nothing in it depends on that.

// EntryKind says what an entry is about. The numbers are in saved matches and in the protocol: never change one.
type EntryKind uint8

// The kinds of entries. Those that last have a start and an end. Those that wait go once nothing waits any more.
const (
	// WarDeclared by Nation on the nation of the journal.
	WarDeclared EntryKind = iota + 1
	// WarNotice is a notice of war from Nation.
	WarNotice
	// WarJoined is a war against Enemy at the side of Nation, which is empty if it was no answer to a call.
	WarJoined
	// CallWaiting is a call of Nation to war against Enemy. It waits.
	CallWaiting
	// CallMissed is one that nobody answered.
	CallMissed
	// TownLost to Nation.
	TownLost
	ProvinceLost
	// CapitalBesieged by Nation. It lasts.
	CapitalBesieged
	// Insolvency lasts, and so does Bankruptcy.
	Insolvency
	Bankruptcy
	// ConferenceOpened is a peace conference on the nation itself.
	ConferenceOpened
	DemandsChanged
	// ConferenceLost is one that ended with the peace that it demanded.
	ConferenceLost
	// BecameVassal of Nation.
	BecameVassal
	// WasAnnexed by Nation. Nothing comes after it.
	WasAnnexed
	// LoanDefault on a loan from or to Nation. The reason is OwnDebt or OwedToUs.
	LoanDefault

	// TownBesieged by Nation. It lasts.
	TownBesieged
	TownTaken
	TownBack
	TownLeft
	ProvinceGained
	MinorJoined
	MinorLost
	// PeaceMade with Nation.
	PeaceMade
	TreatySigned
	TreatyBroken
	TreatyEnded
	// ProposalWaiting is a proposal of Nation. It waits.
	ProposalWaiting
	ProposalMissed
	// These are what became of a proposal to Nation. The view does not tell how one was closed.
	ProposalDeclined
	ProposalLapsed
	ProposalClosed
	// ConferenceOpen is one on Nation that the nation can join.
	ConferenceOpen
	// ConferenceOver is one on Nation that ended as the reason says.
	ConferenceOver
	VassalGained
	// VassalLost and OverlordLost have a reason.
	VassalLost
	OverlordLost
	NationAnnexed
	// UnitsLost near a province.
	UnitsLost
	// Hunger in a province lasts, and so does Unrest that is high.
	Hunger
	Unrest
	// SubsidyStopped has the reason OwnDebt or OwedToUs.
	SubsidyStopped
	// RuleFailed has the outcome of the rule as its reason and its kind as its topic. It lasts.
	RuleFailed

	// ThirdAnnexed is Nation, by Enemy.
	ThirdAnnexed
	TechnologyLearned
	SurveyFind
	// SpyCaught is one of Nation.
	SpyCaught
	// SpyLost is an own one, caught by Nation.
	SpyLost
	// MissionDone has the mission as its topic and the outcome as its reason.
	MissionDone
	UnitsAttacked

	BuildingFinished
	UnitsRaised
	// GoodsBought and GoodsSold have the units as their amount.
	GoodsBought
	GoodsSold
	// WorkersTrained has the level as its topic.
	WorkersTrained
	// RuleActed has the kind of the rule as its topic.
	RuleActed

	// Liquidated is a sale of goods to avert a bankruptcy, with the money as its amount.
	Liquidated
	// NationEliminated is Nation, which has lost the game.
	NationEliminated

	// These are about a resolution of a Congress on Nation, brought by Enemy, about Province if it is a claim. Its kind is
	// the topic.

	// CongressVote is one on which the nation has not voted yet. It waits.
	CongressVote
	// CongressAccused is one about the nation itself that comes to a vote.
	CongressAccused
	// CongressAgainst is one about the nation itself that was adopted.
	CongressAgainst
	// CongressDecided is any other result, which is the reason.
	CongressDecided
	// CongressEmbargoOver is the end of an embargo on the nation itself, without a topic.
	CongressEmbargoOver

	// PortBlockaded by Nation. It lasts.
	PortBlockaded
	// CargoLost to Nation, which is empty if nobody saw it, with the units as its amount.
	CargoLost
	// CargoCaptured from others. The view does not say from whom.
	CargoCaptured

	// These are about a historical event, whose key is the thing.

	// HistoryQuestion is one that asks the nation to choose. It waits.
	HistoryQuestion
	// HistoryHappened is one that asked the nation nothing.
	HistoryHappened
	// HistoryDecided is a question that got an answer. The topic is the place of the choice in the event, from 1, and the
	// reason is ChosenByUs or ByDefault.
	HistoryDecided

	entryKinds = iota
)

// Importance is how much an entry matters.
type Importance uint8

// The levels, the least important first.
const (
	Minor Importance = iota
	Normal
	Important
	Critical
)

// Importance of all entries of a kind.
func (k EntryKind) Importance() Importance {
	switch {
	case k == Liquidated, k == CongressAccused, k == CongressAgainst:
		return Critical
	case k == NationEliminated, k == CongressVote, k == CongressDecided, k == PortBlockaded, k == CargoLost,
		k == HistoryQuestion, k == HistoryDecided:
		return Important
	case k == CongressEmbargoOver, k == CargoCaptured, k == HistoryHappened:
		return Normal
	case k <= LoanDefault:
		return Critical
	case k <= RuleFailed:
		return Important
	case k <= UnitsAttacked:
		return Normal
	}
	return Minor
}

// Lasts reports whether a kind has a beginning and an end.
func (k EntryKind) Lasts() bool {
	switch k {
	case CapitalBesieged, Insolvency, Bankruptcy, TownBesieged, Hunger, Unrest, RuleFailed, PortBlockaded:
		return true
	}
	return k.waits()
}

func (k EntryKind) waits() bool {
	return k == CallWaiting || k == ProposalWaiting || k == CongressVote || k == HistoryQuestion
}

// The reasons of entries, by kind. That of RuleFailed is a [orders.Outcome], and that of MissionDone one of the numbers
// of pb.SpyOutcome.
const (
	// OwnDebt is a debt of the nation, and OwedToUs one to it.
	OwnDebt uint8 = iota + 1
	OwedToUs
)

const (
	// OverWithPeace is a conference that brought peace to the nation.
	OverWithPeace uint8 = iota + 1
	// OverWithoutUs is one that did so only for others.
	OverWithoutUs
	// OverRefused is one that the enemy refused.
	OverRefused
	// OverLapsed is one in which nobody was left.
	OverLapsed
)

const (
	// Released is a vassal that is free for a reason that the view does not tell.
	Released uint8 = iota + 1
	// BrokeAway is one that broke its treaty.
	BrokeAway
	// Unprotected is one whose overlord did not answer its call.
	Unprotected
)

const (
	// ChosenByUs is a choice that the nation made.
	ChosenByUs uint8 = iota + 1
	// ByDefault is what applied because it made none in time.
	ByDefault
)

// Counter is the reason of a proposal that answers one of the nation.
const Counter uint8 = 1

// About is what an entry tells, except when. Names are the keys of the content. What a kind does not use is empty.
type About struct {
	Kind          EntryKind
	Nation, Enemy string
	Province      string
	// Thing is the key of a good, building, unit, technology or historical event.
	Thing string
	// Rule is the number of the standing order that it is about, or that did it.
	Rule          uint32
	Topic, Reason uint8
}

// Span is a time in which something happened, once or several times.
type Span struct {
	From, To kernel.Tick
	Count    int64
	// Amount is how many ticks it lasted in all, for what lasts, and otherwise how much it was.
	Amount int64
}

// Entry is a line of a journal.
type Entry struct {
	About
	// Place is one more than the index of the hex where it happened last, or 0 for none.
	Place int32
	// Going says that it is still so. The end and the amount of the last span are not known then.
	Going bool
	// Spans is when it happened, in the order of time. There is at least one.
	Spans []Span
}

const (
	// mostEntries is how many a nation has at most.
	mostEntries = 300
	// mostSpans is how many times an entry tells apart.
	mostSpans = 4
	// mergeTicks is how long after an entry more of the same is still a part of it.
	mergeTicks = kernel.Tick(kernel.Governance)
	// JournalTicks is how far a journal goes back: 7 days.
	JournalTicks = 7 * 24 * kernel.Tick(kernel.Governance)
)

func (e *Entry) last() *Span { return &e.Spans[len(e.Spans)-1] }

// add writes another span. If there are too many, the two with the shortest time between them become one, so that a long
// time in which nothing happened, like that of a visit, stays visible.
func (e *Entry) add(s Span) {
	if last := e.last(); last.To == s.From && last.From == s.From {
		last.Count, last.Amount = last.Count+s.Count, last.Amount+s.Amount
		return
	}
	e.Spans = append(e.Spans, s)
	if len(e.Spans) <= mostSpans {
		return
	}
	at := 0
	for i := 1; i < len(e.Spans)-1; i++ {
		if e.Spans[i+1].From-e.Spans[i].To < e.Spans[at+1].From-e.Spans[at].To {
			at = i
		}
	}
	a, b := &e.Spans[at], e.Spans[at+1]
	a.To, a.Count, a.Amount = b.To, a.Count+b.Count, a.Amount+b.Amount
	e.Spans = slices.Delete(e.Spans, at+1, at+2)
}

// journal holds the entries of a nation, in the order in which they began.
type journal []Entry

// find returns the newest entry about something, or -1.
func (j journal) find(about About) int {
	for i := len(j) - 1; i >= 0; i-- {
		if j[i].About == about {
			return i
		}
	}
	return -1
}

// recent returns the entry that more of the same belongs to, or nil.
func (j journal) recent(about About, tick kernel.Tick) *Entry {
	i := j.find(about)
	if i < 0 || !j[i].Going && tick-j[i].last().To > mergeTicks {
		return nil
	}
	return &j[i]
}

// note writes that something happened, with an amount that may be 0.
func (j *journal) note(tick kernel.Tick, about About, place int32, amount int64) {
	j.write(tick, about, place, 1, amount)
}

// write is note for what happened several times at once.
func (j *journal) write(tick kernel.Tick, about About, place int32, count, amount int64) {
	span := Span{From: tick, To: tick, Count: count, Amount: amount}
	if e := j.recent(about, tick); e != nil {
		e.Place = place
		e.add(span)
		return
	}
	j.put(Entry{About: about, Place: place, Spans: []Span{span}})
}

// begin writes that something that lasts has begun.
func (j *journal) begin(tick kernel.Tick, about About, place int32) {
	span := Span{From: tick, To: tick, Count: 1}
	e := j.recent(about, tick)
	switch {
	case e == nil:
		j.put(Entry{About: about, Place: place, Going: true, Spans: []Span{span}})
	case !e.Going:
		e.Place, e.Going = place, true
		e.Spans = append(e.Spans, span) // It gets no other span before this one ends.
	}
}

// end writes that it is over. What waits leaves no trace.
func (j *journal) end(tick kernel.Tick, about About) {
	i := j.find(about)
	if i < 0 || !(*j)[i].Going { // It was dropped.
		return
	}
	if about.Kind.waits() {
		*j = slices.Delete(*j, i, i+1)
		return
	}
	e := &(*j)[i]
	span := *e.last()
	span.To, span.Amount = tick, int64(tick-span.From)
	e.Going = false
	if e.Spans = e.Spans[:len(e.Spans)-1]; len(e.Spans) == 0 {
		e.Spans = append(e.Spans, span)
		return
	}
	e.add(span)
}

// close ends everything that still goes on.
func (j *journal) close(tick kernel.Tick) {
	for _, e := range slices.Clone(*j) {
		if e.Going {
			j.end(tick, e.About)
		}
	}
}

// put adds an entry. If there are too many, the oldest of the least important ones goes.
func (j *journal) put(e Entry) {
	*j = append(*j, e)
	if len(*j) <= mostEntries {
		return
	}
	drop := 0
	for i := range *j {
		a, b := &(*j)[i], &(*j)[drop]
		if x, y := a.Kind.Importance(), b.Kind.Importance(); x < y || x == y && a.last().To < b.last().To {
			drop = i
		}
	}
	*j = slices.Delete(*j, drop, drop+1)
}

// prune drops what is too old.
func (j *journal) prune(tick kernel.Tick) {
	*j = slices.DeleteFunc(*j, func(e Entry) bool { return e.old(tick) })
}

func (e *Entry) old(tick kernel.Tick) bool { return !e.Going && tick-e.last().To > JournalTicks }

// Journal returns what a nation may read about the last days, in the order in which it began. It is a copy. Take the
// nation from the session.
func (v *Vision) Journal(nation world.NationID) []Entry {
	s := v.sightOf(nation)
	if s == nil {
		return nil
	}
	list := make([]Entry, 0, len(s.journal))
	for _, e := range s.journal {
		if !e.old(v.tick) {
			e.Spans = slices.Clone(e.Spans)
			list = append(list, e)
		}
	}
	return list
}

// Since returns the part of an entry that belongs to the time after a tick, and whether there is any. How long and how
// much can be too much for a span that was put together from several times on both sides of it.
func (e Entry) Since(tick, now kernel.Tick) (Entry, bool) {
	var spans []Span
	for i, s := range e.Spans {
		if e.Going && i == len(e.Spans)-1 {
			s.To, s.Amount = now, int64(now-s.From)
		}
		if s.To <= tick {
			continue
		}
		if s.From < tick && e.Kind.Lasts() {
			s.Amount, s.From = min(s.Amount, int64(s.To-tick)), tick
		}
		spans = append(spans, s)
	}
	e.Spans = spans
	return e, len(spans) > 0
}

// From returns the part of an entry that surely belongs to the time from a tick on, and whether there is any. Unlike Since it
// never counts anything from before: a span on both sides of the tick is left out, unless it still goes on, and then it
// begins at the tick.
func (e Entry) From(tick kernel.Tick) (Entry, bool) {
	var spans []Span
	for i, s := range e.Spans {
		if s.From < tick {
			if !e.Going || i < len(e.Spans)-1 {
				continue
			}
			s = Span{From: tick, To: tick, Count: 1} // Since works out the rest of what goes on.
		}
		spans = append(spans, s)
	}
	e.Spans = spans
	return e, len(spans) > 0
}
