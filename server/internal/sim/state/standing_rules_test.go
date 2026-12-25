package state

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const (
	done      = pb.RuleOutcome_RULE_OUTCOME_DONE
	offerOpen = pb.RuleOutcome_RULE_OUTCOME_OFFER_OPEN
)

// tradeTerms has quantities in whole units.
func tradeTerms(good string, units, price, stock int64) *pb.TradeRule {
	return &pb.TradeRule{Good: good, Quantity: units * int64(kernel.One), Price: price, Stock: stock * int64(kernel.One)}
}

func buyKind(good string, units, price, under int64) *pb.PutRule {
	return &pb.PutRule{Kind: &pb.PutRule_Buy{Buy: tradeTerms(good, units, price, under)}}
}

func sellKind(good string, units, price, over int64) *pb.PutRule {
	return &pb.PutRule{Kind: &pb.PutRule_Sell{Sell: tradeTerms(good, units, price, over)}}
}

func step(building, good string, count uint32) *pb.BuildStep {
	return &pb.BuildStep{Building: building, Good: good, Count: count}
}

func buildKind(province string, steps ...*pb.BuildStep) *pb.PutRule {
	return &pb.PutRule{Kind: &pb.PutRule_Build{Build: &pb.BuildRule{Province: province, Steps: steps}}}
}

// putCommand puts a rule that is on.
func putCommand(number uint32, rule *pb.PutRule) *pb.Command {
	rule.Rule, rule.On = number, true
	return &pb.Command{Intention: &pb.Command_PutRule{PutRule: rule}}
}

func turnedOff(c *pb.Command) *pb.Command {
	c.GetPutRule().On = false
	return c
}

func mustAccept(t *testing.T, m *Match, seat kernel.Seat, commands ...*pb.Command) {
	t.Helper()
	for i, r := range submitAll(t, m, seat, commands...) {
		if r != kernel.Accepted {
			t.Fatalf("command %d: result %v", i, r)
		}
	}
}

func stockOf(m *Match, nation world.NationID, asset economy.Asset) kernel.Quantity {
	return m.State().Ledger.Balance(economy.NationAccount(nation), asset)
}

// totalOf returns all of an asset that there is, in every account.
func totalOf(m *Match, asset economy.Asset) (total kernel.Quantity) {
	l := m.State().Ledger
	for _, a := range l.Accounts() {
		total += l.Balance(a, asset)
	}
	return total
}

// This is the check of task P7-02: a rule posts an offer, nothing matches for a while, then another nation posts
// one that does, and both get what they wanted. It goes the same whether or not anybody is connected.
func TestPostedRuleTradesLater(t *testing.T) {
	t.Parallel()
	watched, alone := newDuel(t), newDuel(t)
	both := []*Match{watched, alone}
	england, france := nationAt(t, alone, 1), nationAt(t, alone, 2)
	feeds := make([]func(), 0, 3)
	for seat := range kernel.Seat(3) {
		feed, _ := watched.Feed(seat + 1)
		feeds = append(feeds, func() { feed.Next() })
	}
	run := func(until kernel.Tick) {
		t.Helper()
		for alone.Tick() < until {
			for _, m := range both {
				steps(t, m, m.Tick()+1)
			}
			for _, next := range feeds {
				next()
			}
			if alone.Tick()%100 == 0 && hash(t, watched) != hash(t, alone) {
				t.Fatalf("the matches differ at tick %d", alone.Tick())
			}
		}
	}
	for _, m := range both {
		give(t, m, france, "arms", 30_000)
		drain(t, m, england, "arms")
		sendAll(t, m, 1, putCommand(0, buyKind("arms", 8, 5000, 20)))
	}
	all := totalOf(alone, "arms")
	run(5 * 300)
	rule := standingOf(t, alone, 1).GetRules()[0]
	own := marketOf(t, alone, 1).GetOwnOffers()
	if rule.GetOutcome() != offerOpen || len(own) != 1 || own[0].GetId() != rule.GetOffer() || own[0].GetQuantity() != 8000 {
		t.Fatalf("rule %v, offers %v", rule, own)
	}
	if seen := marketOf(t, alone, 2).GetOffers(); len(seen) != 1 || seen[0].GetNation() != "england" || len(marketOf(t, alone, 1).GetCargo()) != 0 {
		t.Fatalf("France sees %v", seen)
	}

	paid := stockOf(alone, france, economy.Money)
	for _, m := range both {
		if got := sendAll(t, m, 2, postCommand(sells, "arms", 8, 4000)); got[0] != kernel.Accepted {
			t.Fatal(got)
		}
	}
	run(6 * 300)
	market := marketOf(t, alone, 1)
	if len(market.GetCargo()) != 1 || market.GetCargo()[0].GetAmount() != 8000 || len(marketOf(t, alone, 2).GetOwnOffers()) != 0 {
		t.Fatalf("England sees %v", market)
	}
	if got := stockOf(alone, france, economy.Money) - paid; got < 8*4000 {
		t.Errorf("France got %d", got)
	}
	run(kernel.Tick(market.GetCargo()[0].GetArrivalTick()))
	if got := stockOf(alone, england, "arms"); got != 8000 {
		t.Errorf("England has %d arms", got)
	}
	// It goes on until it has 20.
	if offers := marketOf(t, alone, 1).GetOwnOffers(); len(offers) != 1 || offers[0].GetQuantity() != 8000 {
		t.Errorf("the next offer is %v", offers)
	}
	if totalOf(alone, "arms") != all {
		t.Error("arms were made or lost")
	}
}

// Whatever the rules of three nations do in a real match, a run of the rules leaves every reserve, and nothing is
// made or lost.
func TestRulesKeepReservesInAMatch(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	s, rng := m.State(), rand.New(rand.NewPCG(3, 4)) //nolint:gosec // A repeatable test.
	goods := []string{"arms", "cannon", "silk"}
	outcomes := map[pb.RuleOutcome]int{}
	for range 25 {
		for seat := range kernel.Seat(3) {
			seat++
			nation := nationAt(t, m, seat)
			key := capitalOf(t, m, nation).Key
			for _, good := range goods {
				give(t, m, nation, economy.Asset(good), kernel.Quantity(1+rng.IntN(9000)))
			}
			give(t, m, nation, "timber", 10_000)
			sendAll(t, m, seat, reserveCommand("", rng.Int64N(2_000_000)), reserveCommand(goods[rng.IntN(3)], rng.Int64N(30_000)))
			if m.Tick() < 5*300 {
				buy, sell := goods[rng.IntN(3)], goods[rng.IntN(3)]
				submitAll(t, m, seat, putCommand(0, buyKind(buy, 1+rng.Int64N(9), 1000+rng.Int64N(9000), 1+rng.Int64N(60))),
					putCommand(0, sellKind(sell, 1+rng.Int64N(9), 1000+rng.Int64N(9000), rng.Int64N(20))),
					putCommand(0, buildKind(key, step("road", "", 8))), ruleCommand(0, trainRule(key, artisanLevel, 3)))
			}
		}
		at := (m.Tick()/300 + 1) * 300
		steps(t, m, at-1)
		held := map[world.NationID]map[economy.Asset]kernel.Quantity{}
		for n := range s.World.Nations() {
			held[n.ID] = map[economy.Asset]kernel.Quantity{}
			for a, q := range s.Ledger.Balances(economy.NationAccount(n.ID)) {
				held[n.ID][a] = q
			}
		}
		// Only the rules run, as they do in the next step.
		if err := runStanding(s, at, nil); err != nil {
			t.Fatal(err)
		}
		if err := s.Ledger.Check(); err != nil {
			t.Fatal(err)
		}
		for n, before := range held {
			for a, q := range before {
				if now := stockOf(m, n, a); now < min(q, s.Standing.Reserve(n, a)) {
					t.Fatalf("tick %d: %s of nation %d fell from %d to %d", at, a, n, q, now)
				}
			}
		}
		steps(t, m, at)
		for seat := range kernel.Seat(3) {
			for _, r := range standingOf(t, m, seat+1).GetRules() {
				outcomes[r.GetOutcome()]++
			}
		}
	}
	for _, want := range []pb.RuleOutcome{offerOpen, pb.RuleOutcome_RULE_OUTCOME_RESERVE, pb.RuleOutcome_RULE_OUTCOME_NOTHING_TO_DO} {
		if outcomes[want] == 0 {
			t.Errorf("no rule had outcome %v: %v", want, outcomes)
		}
	}
	if len(marketOf(t, m, 1).GetPrices()) == 0 {
		t.Error("nothing was traded")
	}
}

// Others cannot tell the offer of a rule from one that a player posts in the same minute.
func TestOfferOfARuleLooksLikeAnyOther(t *testing.T) {
	t.Parallel()
	ruled, manual := newDuel(t), newDuel(t)
	for _, m := range []*Match{ruled, manual} {
		give(t, m, nationAt(t, m, 1), "arms", 9000)
	}
	mustAccept(t, ruled, 1, putCommand(0, sellKind("arms", 5, 700, 1)))
	steps(t, manual, 300-kernel.MinDelay)
	mustAccept(t, manual, 1, postCommand(sells, "arms", 5, 700))
	for _, m := range []*Match{ruled, manual} {
		steps(t, m, 299)
	}
	for range 301 {
		steps(t, ruled, ruled.Tick()+1)
		steps(t, manual, ruled.Tick())
		a, _ := ruled.View(2)
		b, _ := manual.View(2)
		if !proto.Equal(a, b) {
			t.Fatalf("France can tell at tick %d", ruled.Tick())
		}
	}
	if len(marketOf(t, ruled, 2).GetOffers()) != 1 {
		t.Error("France sees no offer")
	}
}

func TestOffersOfRulesAreTakenBack(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	drain(t, m, england, "arms")
	give(t, m, england, "arms", 9000)
	sell := func() *pb.PutRule { return sellKind("arms", 9, 7000, 0) }
	arms := func() kernel.Quantity { return stockOf(m, england, "arms") }
	open := func() []*pb.OwnOffer { return marketOf(t, m, 1).GetOwnOffers() }
	mustAccept(t, m, 1, putCommand(0, sell()))
	nextEconomyTick(t, m)
	first := open()
	if arms() != 0 || len(first) != 1 {
		t.Fatalf("%d arms, offers %v", arms(), first)
	}
	// The player cancels it by hand, and the rule posts another one.
	mustAccept(t, m, 1, cancelOfferCommand(first[0].GetId()))
	if arms() != 9000 {
		t.Fatalf("%d arms", arms())
	}
	nextEconomyTick(t, m)
	if again := open(); len(again) != 1 || again[0].GetId() == first[0].GetId() || arms() != 0 {
		t.Fatalf("%d arms, offers %v", arms(), again)
	}
	// Off: it goes at the next run. Removed: at once.
	mustAccept(t, m, 1, turnedOff(putCommand(1, sell())))
	if len(open()) != 1 {
		t.Error("the offer is gone before the run")
	}
	nextEconomyTick(t, m)
	if rule := standingOf(t, m, 1).GetRules()[0]; len(open()) != 0 || arms() != 9000 || rule.GetOffer() != 0 || rule.GetOutcome() != 0 {
		t.Errorf("%d arms, offers %v, rule %v", arms(), open(), rule)
	}
	mustAccept(t, m, 1, putCommand(1, sell()))
	nextEconomyTick(t, m)
	if len(open()) != 1 {
		t.Fatal("no offer")
	}
	mustAccept(t, m, 1, removeRuleCommand(1))
	if len(open()) != 0 || arms() != 9000 {
		t.Errorf("%d arms, offers %v", arms(), open())
	}
}

// Two rules of one nation never trade with each other, and the limit on open offers holds for rules too.
func TestRulesUseTheUsualMarket(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	drain(t, m, england, "arms")
	give(t, m, england, "arms", 10_000)
	mustAccept(t, m, 1, putCommand(0, sellKind("arms", 5, 100, 5)), putCommand(0, buyKind("arms", 5, 200, 50)))
	for range 3 {
		nextEconomyTick(t, m)
	}
	if own := marketOf(t, m, 1).GetOwnOffers(); len(own) != 2 || len(marketOf(t, m, 1).GetCargo()) != 0 {
		t.Fatalf("offers %v", own)
	}
	posts := slices.Repeat([]*pb.Command{postCommand(sells, "wool", 1, 9000)}, 18)
	mustAccept(t, m, 1, append(posts, putCommand(0, sellKind("wool", 1, 9000, 0)))...)
	nextEconomyTick(t, m)
	if got := standingOf(t, m, 1).GetRules()[2]; got.GetOutcome() != pb.RuleOutcome_RULE_OUTCOME_OFFER_LIMIT || got.GetOffer() != 0 {
		t.Errorf("rule %v", got)
	}
}

func TestRuleCommandsForTradeAndBuildings(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	own, foreign := capitalOf(t, m, nationAt(t, m, 1)).Key, capitalOf(t, m, nationAt(t, m, 2)).Key
	part := buyKind("wool", 1, 1, 1)
	part.GetBuy().Quantity++
	for want, rules := range map[kernel.Result][]*pb.PutRule{
		kernel.Accepted: {
			buyKind("wool", 100_000, 10_000_000, 1), sellKind("wool", 1, 1, 0), buildKind(own, step("road", "", 8), step("mine", "gold", 1)),
			buildKind(own, slices.Repeat([]*pb.BuildStep{step("road", "", 1)}, 10)...),
		},
		kernel.InvalidTarget: {buildKind(foreign, step("road", "", 1)), buildKind("atlantis", step("road", "", 1))},
		kernel.Malformed: {
			buyKind("", 1, 1, 1), buyKind("sand", 1, 1, 1), buyKind("$money", 1, 1, 1), buyKind("wool", 0, 1, 1), buyKind("wool", -1, 1, 1),
			buyKind("wool", 1, 0, 1), buyKind("wool", 1, 1, 0), buyKind("wool", 100_001, 1, 1), buyKind("wool", 1, 10_000_001, 1),
			sellKind("wool", 1, 1, -1), sellKind("wool", 1, 1, 1<<50), part,
			{Kind: &pb.PutRule_Buy{}},
			{Kind: &pb.PutRule_Sell{}},
			{Kind: &pb.PutRule_Build{}},
			{Kind: &pb.PutRule_TrainWorkers{}},
			buildKind(own), buildKind("", step("road", "", 1)), buildKind(own, step("road", "", 0)), buildKind(own, step("road", "", 9)),
			buildKind(own, step("road", "", 101)), buildKind(own, step("", "", 1)), buildKind(own, step("castle", "", 1)),
			buildKind(own, step("mine", "", 1)), buildKind(own, step("mine", "wool", 1)),
			buildKind(own, slices.Repeat([]*pb.BuildStep{step("road", "", 1)}, 11)...),
		},
	} {
		for _, rule := range rules {
			if got := submitAll(t, m, 1, putCommand(0, rule)); got[0] != want {
				t.Errorf("%v: result %v, want %v", rule, got[0], want)
			}
		}
	}
	got := standingOf(t, m, 1).GetRules()
	if len(got) != 4 || got[2].GetBuild().GetProvince() != own || len(got[2].GetBuild().GetSteps()) != 2 || got[1].GetSell().GetGood() != "wool" {
		t.Errorf("rules %v", got)
	}
}

func TestRuleContinuesTheQueue(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	capital := capitalOf(t, m, england)
	s := m.State()
	give(t, m, england, "timber", 100_000)
	count := func(key string) (n int) {
		for _, b := range s.Economy.Buildings(capital.ID) {
			if b.Key == key {
				n++
			}
		}
		return n
	}
	rule := func() *pb.StandingRule { return standingOf(t, m, 1).GetRules()[0] }
	drain(t, m, england, "tools")
	// No gold is known there, so the rule passes over the mine. A fort needs tools, and the last road waits for it.
	roads := count("road")
	free := 8 - len(s.Economy.Buildings(capital.ID))
	if free < 3 {
		t.Fatalf("only %d free slots", free)
	}
	mustAccept(t, m, 1, putCommand(0, buildKind(capital.Key, step("mine", "silver", 1), step("road", "", uint32(roads+1)), //nolint:gosec // Small.
		step("fort", "", 1), step("road", "", uint32(roads+2))))) //nolint:gosec // The same.
	nextEconomyTick(t, m)
	queue := s.Economy.Queue(capital.ID)
	if rule().GetOutcome() != done || len(queue) != 1 || queue[0].Building.Key != "road" || !queue[0].Paid {
		t.Fatalf("rule %v, queue %+v", rule(), queue)
	}
	nextEconomyTick(t, m)
	if rule().GetOutcome() != pb.RuleOutcome_RULE_OUTCOME_NOTHING_TO_DO || len(s.Economy.Queue(capital.ID)) != 1 {
		t.Errorf("rule %v", rule())
	}
	for range 62 {
		nextEconomyTick(t, m)
	}
	if count("road") != roads+1 || len(s.Economy.Queue(capital.ID)) != 0 || rule().GetOutcome() != pb.RuleOutcome_RULE_OUTCOME_NO_STOCK {
		t.Fatalf("%d roads, rule %v", count("road"), rule())
	}

	// With the goods it orders the fort.
	give(t, m, england, "tools", 100_000)
	give(t, m, england, "lumber", 100_000)
	give(t, m, england, economy.Money, 5_000_000)
	nextEconomyTick(t, m)
	if queue = s.Economy.Queue(capital.ID); len(queue) != 1 || queue[0].Building.Key != "fort" || !queue[0].Paid {
		t.Fatalf("rule %v, queue %+v", rule(), queue)
	}
}

// Version 9 had rules, but none that trade or build.
func TestReadsVersion9(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	mustAccept(t, m, 1, ruleCommand(0, trainRule(capitalOf(t, m, england).Key, artisanLevel, 4)),
		queueCommand(capitalOf(t, m, england).Key, "road", ""))
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn10(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(9, beforeMinors(m.State(), old), s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) || len(s.Standing.Rules(england)) != 1 {
		t.Error("the state differs")
	}
}

// A saved match goes on with the offers and buildings of its rules.
func TestOffersOfRulesAreSaved(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	drain(t, m, england, "arms")
	give(t, m, england, "arms", 9000)
	give(t, m, england, "timber", 100_000)
	mustAccept(t, m, 1, putCommand(0, sellKind("arms", 5, 7000, 2)), putCommand(0, buyKind("silk", 5, 100, 500)),
		putCommand(0, buildKind(capitalOf(t, m, england).Key, step("road", "", 8))))
	nextEconomyTick(t, m)
	if n := len(marketOf(t, m, 1).GetOwnOffers()); n != 2 {
		t.Fatalf("%d offers", n)
	}
	saved, err := Restore(snapshot(t, m), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(standingOf(t, saved, 1), standingOf(t, m, 1)) {
		t.Error("the views differ")
	}
	for _, x := range []*Match{m, saved} {
		sendAll(t, x, 1, removeRuleCommand(1), turnedOff(putCommand(2, buyKind("silk", 5, 100, 500))))
		nextEconomyTick(t, x)
		if own := marketOf(t, x, 1).GetOwnOffers(); len(own) != 0 {
			t.Errorf("offers %v", own)
		}
	}
	if hash(t, m) != hash(t, saved) {
		t.Error("the restored match went differently")
	}
}

// A rule must not get hold of an offer that it did not post.
func TestRestoreRefusesOffersThatNeverWere(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	mustAccept(t, m, 1, putCommand(0, sellKind("wool", 5, 7000, 0)))
	nextEconomyTick(t, m)
	data := encoded(t, m.State())
	// The part of version 10 starts with the first rule of the first nation that has one.
	at := len(data) - chanceSize - addedIn10(t, m.State())
	i := slices.IndexFunc(data[at:], func(b byte) bool { return b == 1 })
	if i < 0 {
		t.Fatal("no offer in the state")
	}
	data[at+i] = 100
	if _, err := kernel.DecodeState(data, blank(playersOnly())); err == nil || !strings.Contains(err.Error(), "never was") {
		t.Errorf("DecodeState() = %v", err)
	}
}
