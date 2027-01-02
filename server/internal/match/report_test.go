package match

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"testing/synctest"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

const (
	minute = kernel.Tick(kernel.Economy)
	hour   = kernel.Tick(kernel.Governance)
	day    = 24 * hour
)

// once is an entry about something that happened at a tick.
func once(tick kernel.Tick, about vision.About) vision.Entry {
	return vision.Entry{About: about, Spans: []vision.Span{{From: tick, To: tick, Count: 1}}}
}

// randomJournal makes entries of all kinds in the ten days before now.
func randomJournal(r *rand.Rand, n int, now kernel.Tick) []vision.Entry {
	list := make([]vision.Entry, 0, n)
	for i := range n {
		kind := vision.EntryKind(i%int(vision.RuleActed) + 1)
		about := vision.About{Kind: kind}
		if r.IntN(4) > 0 {
			about.Province, about.Nation = fmt.Sprintf("province_%d", r.IntN(9)), fmt.Sprintf("nation_%d", r.IntN(5))
		}
		if kind == vision.RuleFailed || kind == vision.RuleActed {
			about.Rule, about.Topic, about.Reason = uint32(1+r.IntN(20)), uint8(1+r.IntN(9)), uint8(3+r.IntN(8)) //nolint:gosec // Small.
		}
		e := vision.Entry{About: about, Place: int32(r.IntN(100)), Going: kind.Lasts() && r.IntN(3) == 0} //nolint:gosec // Small.
		at := now - 10*day + kernel.Tick(r.Int64N(int64(8*day)))
		for range 1 + r.IntN(4) {
			to := at
			if kind.Lasts() {
				to += kernel.Tick(r.Int64N(int64(hour)))
			}
			e.Spans = append(e.Spans, vision.Span{From: at, To: to, Count: int64(1 + r.IntN(50)), Amount: int64(to - at)})
			at = to + 1 + kernel.Tick(r.Int64N(int64(8*hour)))
		}
		list = append(list, e)
	}
	return list
}

// checkReport checks what holds for the report of every journal.
func checkReport(t *testing.T, journal []vision.Entry, lastVisit, now kernel.Tick) *pb.AwayReport {
	t.Helper()
	report := Summarize(journal, lastVisit, now)
	from := max(lastVisit, now-vision.JournalTicks)
	lines, critical := map[pb.AwayEvent]bool{}, map[pb.AwayEvent]bool{}
	total, told, rules := uint32(0), report.GetOthers(), 0
	for _, e := range journal {
		if part, ok := e.Since(from, now); ok {
			for _, s := range part.Spans {
				total += uint32(s.Count) //nolint:gosec // Small.
			}
			if e.Kind.Importance() == vision.Critical {
				critical[pb.AwayEvent(e.Kind)] = true
			}
		}
	}
	for i, l := range report.GetLines() {
		lines[l.GetEvent()] = true
		told += l.GetTimes()
		if l.GetRuleKind() != 0 {
			rules++
		}
		if i > 0 && l.GetImportance() > report.GetLines()[i-1].GetImportance() {
			t.Errorf("line %d matters more than the one before", i)
		}
		if len(l.GetSubjects()) > 3 || int(l.GetSubjectCount()) < len(l.GetSubjects()) {
			t.Errorf("line %d has %d of %d subjects", i, len(l.GetSubjects()), l.GetSubjectCount())
		}
		if l.GetFirstTick() < uint32(from) || l.GetLastTick() > uint32(now) || l.GetFirstTick() > l.GetLastTick() { //nolint:gosec // Small.
			t.Errorf("line %d is about %d to %d", i, l.GetFirstTick(), l.GetLastTick())
		}
	}
	for i, c := range report.GetRest() {
		told += c.GetTimes()
		if i > 0 && vision.EntryKind(c.GetEvent()).Importance() > vision.EntryKind(report.GetRest()[i-1].GetEvent()).Importance() { //nolint:gosec // A kind.
			t.Error("the counts are not in the order of their importance")
		}
	}
	if len(report.GetLines()) > 12 || len(report.GetRest()) > 8 || rules > 4 {
		t.Errorf("%d lines, %d counts and %d rules do not fit", len(report.GetLines()), len(report.GetRest()), rules)
	}
	if told != total {
		t.Errorf("the report accounts for %d of %d events", told, total)
	}
	for event := range critical {
		if len(critical) <= 12 && !lines[event] {
			t.Errorf("%v has no line", event)
		}
	}
	if len(critical) > 12 && slices.ContainsFunc(report.GetLines(), func(l *pb.AwayLine) bool {
		return l.GetImportance() != pb.AwayImportance_AWAY_IMPORTANCE_CRITICAL
	}) {
		t.Error("something else takes the place of what is critical")
	}
	if size := proto.Size(report); size > 4096 {
		t.Errorf("the report has %d bytes", size)
	}
	return report
}

// The report of 500 events of all kinds fits one screen.
func TestReportOfManyEvents(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // A test.
	now := 20 * day
	report := checkReport(t, randomJournal(r, 500, now), 0, now)
	if len(report.GetLines()) != 12 || len(report.GetRest()) != 8 || report.GetOthers() == 0 {
		t.Errorf("%d lines and %d counts", len(report.GetLines()), len(report.GetRest()))
	}
	for range 300 {
		journal := randomJournal(r, r.IntN(500), now)
		r.Shuffle(len(journal), func(i, j int) { journal[i], journal[j] = journal[j], journal[i] })
		visit := kernel.Tick(r.Int64N(int64(now)))
		a := checkReport(t, journal, visit, now)
		if !proto.Equal(a, Summarize(journal, visit, now)) {
			t.Fatal("the same journal gave another report")
		}
	}
}

func TestReportGroups(t *testing.T) {
	now := 2 * day
	lost := func(tick kernel.Tick, province string) vision.Entry {
		return once(tick, vision.About{Kind: vision.ProvinceLost, Province: province, Nation: "france"})
	}
	rule := vision.About{Kind: vision.RuleFailed, Rule: 4, Topic: uint8(orders.KindBuy), Thing: "grain"}
	reserved, debt := rule, rule
	reserved.Reason, debt.Reason = uint8(orders.Reserved), uint8(orders.InDebt)
	units := once(now-minute, vision.About{Kind: vision.UnitsLost, Province: "kent"})
	units.Place, units.Spans[0].Count = 8, 5
	report := Summarize([]vision.Entry{
		once(now-9*minute, vision.About{Kind: vision.BuildingFinished, Thing: "farm"}),
		{About: reserved, Spans: []vision.Span{{From: 0, To: 3 * hour, Count: 1, Amount: int64(3 * hour)}, {From: 4 * hour, To: 7 * hour, Count: 1, Amount: int64(3 * hour)}}},
		{About: debt, Going: true, Spans: []vision.Span{{From: now - hour, To: now - hour, Count: 1}}},
		lost(1, "kent"), lost(2, "essex"), lost(3, "york"), lost(4, "wales"), units,
		once(5, vision.About{Kind: vision.Insolvency}), once(6, vision.About{Kind: vision.WarDeclared, Nation: "france"}),
	}, 0, now)
	want := &pb.AwayReport{ToTick: uint32(now), Lines: []*pb.AwayLine{
		{
			Event: pb.AwayEvent_AWAY_EVENT_PROVINCE_LOST, Importance: 4, SubjectCount: 4, Times: 4, FirstTick: 1, LastTick: 4,
			Subjects: []*pb.AwaySubject{
				{Province: "wales", Nation: "france", Times: 1},
				{Province: "york", Nation: "france", Times: 1},
				{Province: "essex", Nation: "france", Times: 1},
			},
		},
		{
			Event: pb.AwayEvent_AWAY_EVENT_WAR_DECLARED, Importance: 4, SubjectCount: 1, Times: 1, FirstTick: 6, LastTick: 6,
			Subjects: []*pb.AwaySubject{{Nation: "france", Times: 1}},
		},
		{Event: pb.AwayEvent_AWAY_EVENT_INSOLVENCY, Importance: 4, Times: 1, FirstTick: 5, LastTick: 5},
		{ // What stops it now is the reason.
			Event: pb.AwayEvent_AWAY_EVENT_RULE_FAILED, Importance: 3, SubjectCount: 1, Times: 3, LastTick: uint32(now), Going: true,
			LastedTicks: uint32(7 * hour), Rule: 4, RuleKind: pb.AwayRuleKind_AWAY_RULE_KIND_BUY, Outcome: pb.RuleOutcome(orders.InDebt),
			Subjects: []*pb.AwaySubject{{Thing: "grain", Times: 3}},
		},
		{
			Event: pb.AwayEvent_AWAY_EVENT_UNITS_LOST, Importance: 3, SubjectCount: 1, Times: 5, FirstTick: uint32(now - minute),
			LastTick: uint32(now - minute), Subjects: []*pb.AwaySubject{{Province: "kent", Hex: 8, Times: 5}},
		},
		{
			Event: pb.AwayEvent_AWAY_EVENT_BUILDING_FINISHED, Importance: 1, SubjectCount: 1, Times: 1, FirstTick: uint32(now - 9*minute),
			LastTick: uint32(now - 9*minute), Subjects: []*pb.AwaySubject{{Thing: "farm", Times: 1}},
		},
	}}
	if !proto.Equal(report, want) {
		t.Errorf("Summarize() = %v\nwant %v", report, want)
	}
}

// Every event is told once to a visitor who comes twice, and what goes on is told again only for the new time.
func TestReportOfTwoVisits(t *testing.T) {
	journal := []vision.Entry{
		once(hour, vision.About{Kind: vision.TownLost, Province: "kent"}),
		{About: vision.About{Kind: vision.Hunger, Province: "york"}, Going: true, Spans: []vision.Span{{From: hour, To: hour, Count: 1}}},
		once(5*hour, vision.About{Kind: vision.TownBack, Province: "kent"}),
	}
	first, second := Summarize(journal[:2], 0, 4*hour), Summarize(journal, 4*hour, 6*hour)
	events := func(r *pb.AwayReport) (list []pb.AwayEvent) {
		for _, l := range r.GetLines() {
			list = append(list, l.GetEvent())
		}
		return list
	}
	if got := events(first); !slices.Equal(got, []pb.AwayEvent{pb.AwayEvent_AWAY_EVENT_TOWN_LOST, pb.AwayEvent_AWAY_EVENT_HUNGER}) {
		t.Errorf("the first report is about %v", got)
	}
	if got := events(second); !slices.Equal(got, []pb.AwayEvent{pb.AwayEvent_AWAY_EVENT_HUNGER, pb.AwayEvent_AWAY_EVENT_TOWN_BACK}) {
		t.Errorf("the second report is about %v", got)
	}
	if a, b := first.GetLines()[1].GetLastedTicks(), second.GetLines()[0].GetLastedTicks(); a != uint32(3*hour) || b != uint32(2*hour) {
		t.Errorf("the hunger lasted %d and then %d", a, b)
	}
	if r := Summarize(nil, 0, 9*day); r.GetFromTick() != uint32(2*day) || r.GetLastVisitTick() != 0 || len(r.GetLines()) != 0 {
		t.Errorf("a quiet week: %v", r)
	}
}

// The numbers of the protocol are those of the simulation.
func TestReportExplains(t *testing.T) {
	for kind, want := range map[vision.EntryKind]pb.AwayEvent{
		vision.WarDeclared: pb.AwayEvent_AWAY_EVENT_WAR_DECLARED, vision.LoanDefault: pb.AwayEvent_AWAY_EVENT_LOAN_DEFAULT,
		vision.TownBesieged: pb.AwayEvent_AWAY_EVENT_TOWN_BESIEGED, vision.ProposalClosed: pb.AwayEvent_AWAY_EVENT_PROPOSAL_CLOSED,
		vision.RuleFailed: pb.AwayEvent_AWAY_EVENT_RULE_FAILED, vision.UnitsAttacked: pb.AwayEvent_AWAY_EVENT_UNITS_ATTACKED,
		vision.RuleActed: pb.AwayEvent_AWAY_EVENT_RULE_ACTED, vision.PortBlockaded: pb.AwayEvent_AWAY_EVENT_PORT_BLOCKADED,
		vision.HistoryQuestion: pb.AwayEvent_AWAY_EVENT_HISTORY_QUESTION, vision.HistoryDecided: pb.AwayEvent_AWAY_EVENT_HISTORY_DECIDED,
	} {
		if pb.AwayEvent(kind) != want {
			t.Errorf("kind %d is not %v", kind, want)
		}
	}
	if len(pb.AwayEvent_name) != int(vision.HistoryDecided)+1 || len(pb.AwayRuleKind_name) != int(orders.KindAnswerCalls)+1 {
		t.Error("a kind has no number in the protocol")
	}
	for _, tt := range []struct {
		kind          vision.EntryKind
		topic, reason uint8
		want          *pb.AwayLine
	}{
		{vision.LoanDefault, 0, vision.OwedToUs, &pb.AwayLine{Reason: pb.AwayReason_AWAY_REASON_OWED_TO_US}},
		{vision.SubsidyStopped, 0, vision.OwnDebt, &pb.AwayLine{Reason: pb.AwayReason_AWAY_REASON_OWN_DEBT}},
		{vision.ConferenceOver, 0, vision.OverWithPeace, &pb.AwayLine{Reason: pb.AwayReason_AWAY_REASON_PEACE}},
		{vision.ConferenceOver, 0, vision.OverLapsed, &pb.AwayLine{Reason: pb.AwayReason_AWAY_REASON_LAPSED}},
		{vision.CongressVote, 1, 0, &pb.AwayLine{Resolution: pb.ResolutionKind_RESOLUTION_KIND_EMBARGO}},
		{vision.CongressAgainst, 3, 1, &pb.AwayLine{
			Resolution: pb.ResolutionKind_RESOLUTION_KIND_CONDEMNATION, Reason: pb.AwayReason_AWAY_REASON_ADOPTED,
		}},
		{vision.CongressDecided, 2, 3, &pb.AwayLine{
			Resolution: pb.ResolutionKind_RESOLUTION_KIND_CLAIM, Reason: pb.AwayReason_AWAY_REASON_VOTE_LAPSED,
		}},
		{vision.VassalLost, 0, vision.Released, &pb.AwayLine{Reason: pb.AwayReason_AWAY_REASON_RELEASED}},
		{vision.OverlordLost, 0, vision.Unprotected, &pb.AwayLine{Reason: pb.AwayReason_AWAY_REASON_UNPROTECTED}},
		{vision.HistoryDecided, 2, vision.ByDefault, &pb.AwayLine{Choice: 2, Reason: pb.AwayReason_AWAY_REASON_BY_DEFAULT}},
		{vision.HistoryDecided, 1, vision.ChosenByUs, &pb.AwayLine{Choice: 1, Reason: pb.AwayReason_AWAY_REASON_CHOSEN}},
		{vision.ProposalWaiting, 0, vision.Counter, &pb.AwayLine{Reason: pb.AwayReason_AWAY_REASON_COUNTER}},
		{vision.ProposalWaiting, 0, 0, &pb.AwayLine{}},
		{vision.TreatySigned, 0, 0, &pb.AwayLine{}},
		{vision.RuleActed, uint8(orders.KindBuild), 0, &pb.AwayLine{RuleKind: pb.AwayRuleKind_AWAY_RULE_KIND_BUILD}},
		{vision.WorkersTrained, 2, 0, &pb.AwayLine{Level: pb.WorkerLevel_WORKER_LEVEL_MASTER}},
		{vision.MissionDone, 3, 2, &pb.AwayLine{Mission: pb.SpyMission_SPY_MISSION_SABOTAGE, SpyOutcome: pb.SpyOutcome_SPY_OUTCOME_FAILURE}},
	} {
		got := &pb.AwayLine{}
		(&line{kind: tt.kind, topic: tt.topic, reason: tt.reason}).explain(got)
		if !proto.Equal(got, tt.want) {
			t.Errorf("kind %d with %d and %d: %v, want %v", tt.kind, tt.topic, tt.reason, got, tt.want)
		}
	}
	if clamp(-1) != 0 || clamp(math.MaxInt64) != math.MaxUint32 {
		t.Error("a number does not fit")
	}
}

func TestAwayReport(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		asked := 0
		g := newGame(t, func(c *Config) {
			c.Journal = func(seat kernel.Seat) ([]vision.Entry, bool) {
				if asked++; asked == 1 {
					panic("a bug in the copy")
				}
				return []vision.Entry{once(c.Simulation.Tick(), vision.About{Kind: vision.TownLost})}, seat <= 2
			}
		})
		ctx := t.Context()
		if r, err := g.AwayReport(ctx, 1, "alice", store.Visit{Last: 0}); r != nil || err != nil || asked != 0 {
			t.Errorf("a match that has just begun: %v, %v", r, err)
		}
		// A visit is in the past, so the time before the start stands for the time away.
		if _, err := g.AwayReport(ctx, 1, "alice", store.Visit{Last: int64(-AwayTicks)}); !errors.Is(err, ErrPanic) {
			t.Errorf("a journal that fails: %v", err)
		}
		if _, err := g.AwayReport(ctx, 9, "alice", store.Visit{Last: int64(-AwayTicks)}); !errors.Is(err, ErrNoView) {
			t.Errorf("a seat without a nation: %v", err)
		}
		g.clock.advance(TickLength)
		g.wantTick(t, 1)
		first, err := g.AwayReport(ctx, 1, "alice", store.Visit{Last: int64(1 - AwayTicks)})
		if err != nil || len(first.GetLines()) != 1 || first.GetAgain() || first.GetToTick() != 1 {
			t.Fatalf("AwayReport() = %v, %v", first, err)
		}
		// The second time is as good as during the same visit, although it was not written down.
		again, err := g.AwayReport(ctx, 1, "alice", store.Visit{Last: int64(1 - AwayTicks)})
		if err != nil || !again.GetAgain() || first.GetAgain() || len(again.GetLines()) != 1 || asked != 3 {
			t.Errorf("again: %v, %v after %d looks at the journal", again, err, asked)
		}
		if r, err := g.AwayReport(ctx, 1, "bob", store.Visit{Last: 1}); r != nil || err != nil {
			t.Errorf("another player got the report: %v, %v", r, err)
		}
		if r, err := g.AwayReport(ctx, 2, "alice", store.Visit{Last: 1}); r != nil || err != nil {
			t.Errorf("the report was given to another seat: %v, %v", r, err)
		}
		g.stop(t)
		if _, err := g.AwayReport(ctx, 2, "bob", store.Visit{Last: int64(-AwayTicks)}); !errors.Is(err, ErrStopped) {
			t.Errorf("after the end: %v", err)
		}
		blind := newGame(t, nil)
		if _, err := blind.AwayReport(ctx, 1, "alice", store.Visit{Last: int64(-AwayTicks)}); !errors.Is(err, ErrNoView) {
			t.Errorf("a match without journals: %v", err)
		}
		blind.stop(t)
	})
}

// reach lets time pass until a match has run a tick.
func (g *game) reach(t *testing.T, tick kernel.Tick) {
	t.Helper()
	// Ends without a limit: each round has to run a tick, or the test fails.
	for before := g.Tick(); before < tick; before = g.Tick() {
		g.clock.advance(MaxCatchUp * TickLength)
		synctest.Wait()
		if now := g.Tick(); now <= before {
			t.Fatalf("the match stays at tick %d on its way to %d, with the error %v", now, tick, g.Err())
		}
	}
}

func TestAwayReportTellsOfTheCaretaker(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		for after, want := range map[kernel.Tick]uint32{0: 0, AwayTicks + 1: 0, AwayTicks: 1, AwayTicks - 1: 1} {
			g := newGame(t, func(c *Config) {
				c.Journal = func(kernel.Seat) ([]vision.Entry, bool) { return nil, true }
				c.CaretakerAfter = after
			})
			g.reach(t, AwayTicks+1)
			last := g.Tick() - AwayTicks
			if want > 0 {
				want = uint32(last + after) //nolint:gosec // Small.
			}
			for _, again := range []bool{false, true} { // It also counts for the second time.
				r, err := g.AwayReport(t.Context(), 1, "alice", store.Visit{Last: int64(last)})
				if err != nil || r.GetCaretakerSinceTick() != want || r.GetAgain() != again {
					t.Errorf("after %d: AwayReport() = %v, %v, want a caretaker since %d", after, r, err, want)
				}
			}
			g.stop(t)
		}
	})
}

// Who takes a seat over hears nothing from before, whatever the last visit is.
func TestAwayReportBeginsWithTheSeat(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		const joined = 100
		merged := once(10, vision.About{Kind: vision.UnitsAttacked, Province: "secret"})
		merged.Spans[0].To, merged.Spans[0].Count = 2*joined, 50
		g := newGame(t, func(c *Config) {
			c.Journal = func(kernel.Seat) ([]vision.Entry, bool) {
				return []vision.Entry{
					once(joined-1, vision.About{Kind: vision.TownLost, Province: "secret"}), merged,
					once(joined, vision.About{Kind: vision.TownTaken, Province: "known"}),
				}, true
			}
		})
		for range joined + 1 {
			g.clock.advance(TickLength)
			synctest.Wait()
		}
		for _, last := range []int64{joined, 0, int64(-AwayTicks)} { // The last ones cannot happen, but must not matter.
			if r, err := g.AwayReport(t.Context(), 1, "dora", store.Visit{Last: last, Joined: joined}); r != nil || err != nil {
				t.Errorf("right after joining: %v, %v", r, err)
			}
		}
		before := g.Tick()
		g.reach(t, joined+AwayTicks)
		r, err := g.AwayReport(t.Context(), 1, "dora", store.Visit{Last: joined - 50, Joined: joined})
		if err != nil || len(r.GetLines()) != 0 || r.GetLastVisitTick() != joined || before >= g.Tick() {
			t.Errorf("AwayReport() = %v, %v", r, err)
		}
		g.stop(t)
	})
}
