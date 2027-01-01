package state

import (
	"reflect"
	"slices"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
)

// journalOf also checks that nothing waits for the journals between two ticks, because a snapshot would lose it.
func journalOf(t *testing.T, m *Match, seat kernel.Seat) []vision.Entry {
	t.Helper()
	news := newsBook{m.State()}
	if acts, deals, units, strikes := news.Acts(), news.Deals(), news.Ended(), news.Strikes(); len(acts)+len(deals)+len(units)+len(strikes) > 0 {
		t.Errorf("vision has not taken %v, %v, %v and %v", acts, deals, units, strikes)
	}
	list, ok := m.Journal(seat)
	if !ok {
		t.Fatalf("seat %d has no journal", seat)
	}
	return list
}

// entriesOf returns those of a kind.
func entriesOf(t *testing.T, m *Match, seat kernel.Seat, kind vision.EntryKind) (list []vision.Entry) {
	t.Helper()
	for _, e := range journalOf(t, m, seat) {
		if e.Kind == kind {
			list = append(list, e)
		}
	}
	return list
}

// wantEntry checks that there is exactly one entry of a kind, and what it says.
func wantEntry(t *testing.T, m *Match, seat kernel.Seat, want vision.About) vision.Entry {
	t.Helper()
	list := entriesOf(t, m, seat, want.Kind)
	if len(list) != 1 || list[0].About != want {
		t.Fatalf("seat %d has %+v, want %+v", seat, list, want)
	}
	return list[0]
}

// wantLine returns the only line of a report about an event.
func wantLine(t *testing.T, report *pb.AwayReport, event pb.AwayEvent) *pb.AwayLine {
	t.Helper()
	var list []*pb.AwayLine
	for _, l := range report.GetLines() {
		if l.GetEvent() == event {
			list = append(list, l)
		}
	}
	if len(list) != 1 {
		t.Fatalf("%d lines are about %v: %v", len(list), event, report)
	}
	return list[0]
}

func hasEvent(report *pb.AwayReport, event pb.AwayEvent) bool {
	return slices.ContainsFunc(report.GetLines(), func(l *pb.AwayLine) bool { return l.GetEvent() == event })
}

// A nation loses a province while nobody is connected. Its journal says how, and is the same after the match was saved
// and restored in the middle.
func TestJournalOfALostProvince(t *testing.T) {
	t.Parallel()
	m, at := fallen(t)
	restored, err := restore(snapshot(t, m), m.State().World.Content(), decode)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []*Match{m, restored} {
		steps(t, x, at.Since+hour+300)
		wantEntry(t, x, 2, vision.About{Kind: vision.WarDeclared, Nation: "england"})
		siege := wantEntry(t, x, 2, vision.About{Kind: vision.TownBesieged, Nation: "england", Province: at.Key})
		if siege.Going || siege.Spans[0].Amount < 500 {
			t.Errorf("the siege was %+v", siege)
		}
		wantEntry(t, x, 2, vision.About{Kind: vision.TownLost, Nation: "england", Province: at.Key})
		lost := wantEntry(t, x, 2, vision.About{Kind: vision.ProvinceLost, Nation: "england", Province: at.Key})
		if lost.Spans[0].From != at.Since+hour {
			t.Errorf("the province was lost at %+v", lost)
		}
		report := match.Summarize(journalOf(t, x, 2), 0, x.Tick())
		line := wantLine(t, report, pb.AwayEvent_AWAY_EVENT_PROVINCE_LOST)
		if s := line.GetSubjects(); len(s) != 1 || s[0].GetProvince() != at.Key || s[0].GetNation() != "england" ||
			line.GetImportance() != pb.AwayImportance_AWAY_IMPORTANCE_CRITICAL {
			t.Errorf("the report says %v", line)
		}
		// Somebody who looked in between reads of the town in the first visit and of the province in the second.
		visit := at.Since + hour/2
		wantLine(t, match.Summarize(journalOf(t, x, 2), 0, visit), pb.AwayEvent_AWAY_EVENT_TOWN_LOST)
		later := match.Summarize(journalOf(t, x, 2), visit, x.Tick())
		wantLine(t, later, pb.AwayEvent_AWAY_EVENT_PROVINCE_LOST)
		if hasEvent(later, pb.AwayEvent_AWAY_EVENT_TOWN_LOST) || hasEvent(later, pb.AwayEvent_AWAY_EVENT_WAR_DECLARED) {
			t.Errorf("the second report repeats the first: %v", later)
		}
		wantEntry(t, x, 1, vision.About{Kind: vision.TownTaken, Nation: "france", Province: at.Key})
		wantEntry(t, x, 1, vision.About{Kind: vision.ProvinceGained, Province: at.Key})
		for _, e := range journalOf(t, x, 3) { // The war is public, but it is not that of Venice.
			if e.Nation != "" || e.Province == at.Key {
				t.Errorf("Venice reads of %+v", e)
			}
		}
	}
	for seat := range kernel.Seat(3) {
		if a, b := journalOf(t, m, seat+1), journalOf(t, restored, seat+1); !reflect.DeepEqual(a, b) {
			t.Errorf("seat %d reads something else in the restored match: %+v and %+v", seat+1, a, b)
		}
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the restored match ran otherwise")
	}
	if _, ok := m.Journal(9); ok {
		t.Error("an empty seat has a journal")
	}
}

// A rule that fails is told with its reason, and also when it works again and what it did then. A preview tells nothing.
func TestJournalOfARule(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	key := capitalOf(t, m, england).Key
	drain(t, m, england, "paper")
	submitAll(t, m, 1, ruleCommand(0, trainRule(key, artisanLevel, 9)))
	nextEconomyTick(t, m)
	nextEconomyTick(t, m)
	about := vision.About{
		Kind: vision.RuleFailed, Rule: 1, Topic: uint8(orders.KindTrainWorkers), Reason: uint8(orders.NoStock), Province: key,
	}
	if failed := wantEntry(t, m, 1, about); !failed.Going {
		t.Errorf("the rule works again: %+v", failed)
	}
	give(t, m, england, "paper", 1_000_000)
	run, ok, err := m.PreviewOrders(1, &pb.PreviewOrders{})
	if err != nil || !ok {
		t.Fatal(err)
	}
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	nextEconomyTick(t, m)
	failed := wantEntry(t, m, 1, about)
	if failed.Going || len(failed.Spans) != 1 || failed.Spans[0].Amount != 2*int64(kernel.Economy) {
		t.Errorf("the rule failed %+v", failed)
	}
	acted := wantEntry(t, m, 1, vision.About{Kind: vision.RuleActed, Rule: 1, Topic: uint8(orders.KindTrainWorkers), Province: key})
	if acted.Spans[0].Count != 1 {
		t.Errorf("the rule acted %+v", acted)
	}
	report := match.Summarize(journalOf(t, m, 1), 0, m.Tick())
	line := wantLine(t, report, pb.AwayEvent_AWAY_EVENT_RULE_FAILED)
	if line.GetGoing() || line.GetRule() != 1 || line.GetOutcome() != pb.RuleOutcome_RULE_OUTCOME_NO_STOCK ||
		line.GetRuleKind() != pb.AwayRuleKind_AWAY_RULE_KIND_TRAIN_WORKERS || line.GetLastedTicks() != 2*uint32(kernel.Economy) {
		t.Errorf("the report says of the rule %v", line)
	}
	wantLine(t, report, pb.AwayEvent_AWAY_EVENT_RULE_ACTED)
}

// What rules answered names the rule.
func TestJournalOfAnswers(t *testing.T) {
	t.Parallel()
	m := concert(t)
	putRules(t, m, french, proposalsKind("", accepts, -100, embassyKind), callsKind("", accepts, -100, false))
	must(t, m, 1, proposeTo("france", embassyTerm(24)))
	nextEconomyTick(t, m)
	signed := vision.About{Kind: vision.TreatySigned, Nation: "england", Rule: 1}
	wantEntry(t, m, french, signed)
	signed.Nation, signed.Rule = "france", 0
	wantEntry(t, m, 1, signed)
	if list := entriesOf(t, m, french, vision.ProposalWaiting); len(list) != 0 {
		t.Errorf("it still waits: %+v", list)
	}
}

// A unit that its nation sent home is not lost, and a trade is in the journals of both sides.
func TestJournalOfUnitsAndTrade(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england, france := nationAt(t, m, 1), nationAt(t, m, 2)
	addUnits(t, m, england, "pikemen", townOf(t, m, england), 2)
	give(t, m, england, "grain", 50_000)
	give(t, m, france, economy.Money, 100_000_000)
	reattach(t, m)
	steps(t, m, m.Tick()+1)
	mustAccept(t, m, 1, disbandCommand(unitIDs(t, m, 1, "england")[0]))
	if list := entriesOf(t, m, 1, vision.UnitsLost); len(list) != 0 {
		t.Errorf("the unit is lost: %+v", list)
	}
	mustAccept(t, m, 1, postCommand(pb.OfferSide_OFFER_SIDE_SELL, "grain", 5, 1000))
	mustAccept(t, m, 2, postCommand(pb.OfferSide_OFFER_SIDE_BUY, "grain", 5, 9000))
	nextEconomyTick(t, m)
	if sold := wantEntry(t, m, 1, vision.About{Kind: vision.GoodsSold, Thing: "grain"}); sold.Spans[0].Amount != 5000 {
		t.Errorf("England sold %+v", sold)
	}
	if bought := wantEntry(t, m, 2, vision.About{Kind: vision.GoodsBought, Thing: "grain"}); bought.Spans[0].Amount != 5000 {
		t.Errorf("France bought %+v", bought)
	}
}
