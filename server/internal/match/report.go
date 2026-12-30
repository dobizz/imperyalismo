package match

import (
	"cmp"
	"context"
	"math"
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// AwayTicks is how long the match must have gone on without a player for a report: 10 minutes.
	AwayTicks = kernel.Tick(kernel.Governance) / 6

	// A report has to fit one screen, whatever happened.
	mostLines     = 12
	mostRuleLines = 4
	mostSubjects  = 3
	mostCounts    = 8
)

// told is the last report of a seat, and to whom it was given.
type told struct {
	visitor store.UserID
	report  *pb.AwayReport
}

// AwayReport returns what happened since the last visit of a player, or nil if there is nothing to tell because the match
// did not go on for AwayTicks. In that case the player gets the report of the same visit again, if there was one, marked
// as such. It says whether a caretaker looked after the nation. Nothing in it is from before the player had the seat, which
// somebody else may have had then. The seat, the player and the visit must come from the server. The match only waits for a
// copy of the journal.
func (m *Match) AwayReport(ctx context.Context, seat kernel.Seat, visitor store.UserID, visit store.Visit) (*pb.AwayReport, error) {
	joined := kernel.Tick(visit.Joined)
	lastVisit := kernel.Tick(visit.Last)
	if joined > 0 {
		lastVisit = max(lastVisit, joined)
	}
	m.toldTo.Lock()
	defer m.toldTo.Unlock() // Other seats can wait, because it takes no longer than a tick.
	before := m.told[seat]
	if before.visitor != visitor {
		before = told{}
	}
	if before.report != nil { // The visit is known even if the database could not take it.
		lastVisit = max(lastVisit, kernel.Tick(before.report.GetToTick()))
	}
	if m.Tick()-lastVisit < AwayTicks {
		if before.report == nil {
			return nil, nil //nolint:nilnil // It is no error.
		}
		again := proto.CloneOf(before.report)
		again.Again = true
		return again, nil
	}
	if m.config.Journal == nil {
		return nil, ErrNoView
	}
	var journal []vision.Entry
	var ok bool
	var now kernel.Tick
	var err error
	if callErr := m.call(ctx, func() {
		err = guard(func() error {
			journal, ok = m.config.Journal(seat)
			now = m.config.Simulation.Tick()
			return nil
		})
	}); callErr != nil {
		return nil, callErr
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNoView
	}
	if joined > 0 {
		journal = ownPart(journal, joined)
	}
	report := Summarize(journal, lastVisit, now)
	if after := m.config.CaretakerAfter; after > 0 && now-lastVisit >= after {
		report.CaretakerSinceTick = tick32(lastVisit + after)
	}
	m.told[seat] = told{visitor, report}
	return report, nil
}

// ownPart leaves out what happened to a nation before a player took it over.
func ownPart(journal []vision.Entry, joined kernel.Tick) (own []vision.Entry) {
	for _, e := range journal {
		if e, ok := e.From(joined); ok {
			own = append(own, e)
		}
	}
	return own
}

// line is a line of a report that is being written.
type line struct {
	kind          vision.EntryKind
	rule          uint32
	topic, reason uint8
	subjects      []subject
	times         int64
	first, last   kernel.Tick
	going         bool
	lasted        int64 // Of the subject of which it is the longest.
	longest       int64 // Of the entry that gave the reason.
}

// subject is what a line is about. The same one comes only once.
type subject struct {
	nation, enemy, province, thing string
	place                          int32
	last                           kernel.Tick
	times, amount                  int64
}

// Summarize makes a report of the journal of a nation for the time after a visit. It depends on nothing else.
func Summarize(journal []vision.Entry, lastVisit, now kernel.Tick) *pb.AwayReport {
	from := max(lastVisit, now-vision.JournalTicks)
	report := &pb.AwayReport{LastVisitTick: tick32(lastVisit), FromTick: tick32(from), ToTick: tick32(now)}
	var lines []*line
	for _, e := range journal {
		if e, ok := e.Since(from, now); ok {
			l := lineOf(e)
			at := slices.IndexFunc(lines, func(o *line) bool {
				return o.kind == l.kind && o.rule == l.rule && (l.aboutRule() || o.topic == l.topic && o.reason == l.reason)
			})
			if at < 0 {
				at, lines = len(lines), append(lines, l)
			}
			lines[at].add(e, now)
		}
	}
	slices.SortFunc(lines, compareLines)
	var rest []*pb.AwayCount
	rules := 0
	for _, l := range lines {
		if len(report.Lines) < mostLines && (!l.aboutRule() || rules < mostRuleLines) {
			report.Lines = append(report.Lines, l.view())
			if l.aboutRule() {
				rules++
			}
			continue
		}
		kind := pb.AwayEvent(l.kind)
		at := slices.IndexFunc(rest, func(c *pb.AwayCount) bool { return c.GetEvent() == kind })
		if at < 0 {
			at, rest = len(rest), append(rest, &pb.AwayCount{Event: kind})
		}
		rest[at].Times += clamp(l.times)
	}
	for _, c := range rest[min(len(rest), mostCounts):] {
		report.Others += c.GetTimes()
	}
	report.Rest = rest[:min(len(rest), mostCounts)]
	return report
}

// aboutRule reports whether a line is about a standing order and not about something that one accepted.
func (l *line) aboutRule() bool { return l.kind == vision.RuleFailed || l.kind == vision.RuleActed }

// compareLines puts what matters more first: the more important, then what still goes on, then what happened to more, then
// the newer. The rest makes the order the same every time.
func compareLines(a, b *line) int {
	going := func(l *line) int {
		if l.going {
			return 1
		}
		return 0
	}
	return cmp.Or(
		cmp.Compare(b.kind.Importance(), a.kind.Importance()), going(b)-going(a), len(b.subjects)-len(a.subjects),
		cmp.Compare(b.last, a.last), cmp.Compare(b.lasted, a.lasted), cmp.Compare(a.kind, b.kind),
		cmp.Compare(a.rule, b.rule), cmp.Compare(a.topic, b.topic), cmp.Compare(a.reason, b.reason),
	)
}

func lineOf(e vision.Entry) *line {
	return &line{kind: e.Kind, rule: e.Rule, topic: e.Topic, reason: e.Reason, first: math.MaxInt64}
}

func (l *line) add(e vision.Entry, now kernel.Tick) {
	s := subject{nation: e.Nation, enemy: e.Enemy, province: e.Province, thing: e.Thing, place: e.Place}
	at := slices.IndexFunc(l.subjects, func(o subject) bool {
		return o.nation == s.nation && o.enemy == s.enemy && o.province == s.province && o.thing == s.thing
	})
	if at < 0 {
		at, l.subjects = len(l.subjects), append(l.subjects, s)
	}
	of, here := &l.subjects[at], int64(0)
	for _, span := range e.Spans {
		l.first, l.last, of.last = min(l.first, span.From), max(l.last, span.To), max(of.last, span.To)
		l.times, of.times, here = l.times+span.Count, of.times+span.Count, here+span.Amount
	}
	if e.Place != 0 {
		of.place = e.Place
	}
	l.going = l.going || e.Going
	of.amount += here
	if e.Kind.Lasts() {
		l.lasted = max(l.lasted, of.amount)
	}
	if e.Going {
		here += int64(now) // What stops a rule now matters more than what did before.
	}
	if here >= l.longest {
		l.longest, l.topic, l.reason = here, e.Topic, e.Reason
	}
}

func (l *line) view() *pb.AwayLine {
	v := &pb.AwayLine{
		Event:      pb.AwayEvent(l.kind),                       // The numbers are the same.
		Importance: pb.AwayImportance(l.kind.Importance()) + 1, // It starts at 1 there.
		Times:      clamp(l.times), FirstTick: tick32(l.first), LastTick: tick32(l.last), Going: l.going, Rule: l.rule,
	}
	if l.kind.Lasts() {
		v.LastedTicks = clamp(l.lasted)
	}
	slices.SortFunc(l.subjects, func(a, b subject) int {
		return cmp.Or(
			cmp.Compare(b.times, a.times), cmp.Compare(b.last, a.last), cmp.Compare(a.province, b.province),
			cmp.Compare(a.nation, b.nation), cmp.Compare(a.enemy, b.enemy), cmp.Compare(a.thing, b.thing),
		)
	})
	for _, s := range l.subjects {
		if s.nation == "" && s.enemy == "" && s.province == "" && s.thing == "" && s.amount == 0 && s.place == 0 {
			continue
		}
		if v.SubjectCount++; v.SubjectCount > mostSubjects {
			continue
		}
		view := &pb.AwaySubject{
			Nation: s.nation, Enemy: s.enemy, Province: s.province, Thing: s.thing, Hex: clamp(int64(s.place)), Times: clamp(s.times),
		}
		if !l.kind.Lasts() {
			view.Amount = s.amount
		}
		v.Subjects = append(v.Subjects, view)
	}
	l.explain(v)
	return v
}

// explain turns the topic and the reason of a line into what they mean for its kind.
func (l *line) explain(v *pb.AwayLine) {
	reason := pb.AwayReason_AWAY_REASON_UNSPECIFIED
	switch l.kind {
	case vision.RuleFailed:
		v.RuleKind, v.Outcome = pb.AwayRuleKind(l.topic), pb.RuleOutcome(l.reason)
	case vision.RuleActed:
		v.RuleKind = pb.AwayRuleKind(l.topic)
	case vision.MissionDone:
		v.Mission, v.SpyOutcome = pb.SpyMission(l.topic), pb.SpyOutcome(l.reason)
	case vision.WorkersTrained:
		v.Level = pb.WorkerLevel(l.topic)
	case vision.LoanDefault, vision.SubsidyStopped:
		reason = pb.AwayReason_AWAY_REASON_OWN_DEBT
	case vision.ConferenceOver:
		reason = pb.AwayReason_AWAY_REASON_PEACE
	case vision.VassalLost, vision.OverlordLost:
		reason = pb.AwayReason_AWAY_REASON_RELEASED
	case vision.CongressVote, vision.CongressAccused, vision.CongressAgainst, vision.CongressDecided:
		v.Resolution = pb.ResolutionKind(l.topic)
		reason = pb.AwayReason_AWAY_REASON_ADOPTED
	case vision.HistoryDecided:
		v.Choice = uint32(l.topic)
		reason = pb.AwayReason_AWAY_REASON_CHOSEN
	case vision.ProposalWaiting:
		reason = pb.AwayReason_AWAY_REASON_COUNTER
	}
	if l.reason != 0 && reason != 0 {
		v.Reason = reason + pb.AwayReason(l.reason) - 1 // Both have the reasons of a kind in the same order, from 1.
	}
}

func clamp(n int64) uint32 { return uint32(max(0, min(n, math.MaxUint32))) } //nolint:gosec // It fits.

func tick32(t kernel.Tick) uint32 { return clamp(int64(t)) }
