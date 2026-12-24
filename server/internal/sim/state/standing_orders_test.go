package state

import (
	"encoding/binary"
	"math"
	"slices"
	"sync/atomic"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// standing codes the reserves, the rules and which workers they asked for, which version 9 added.
type standing struct{ s *State }

func (x standing) State(c *kernel.Coder) {
	x.s.Standing.State(c, x.s.World)
	x.s.Economy.StateRuled(c)
}

// addedIn9 returns how many bytes of the state came with version 9.
func addedIn9(t *testing.T, s *State) int {
	t.Helper()
	return len(encoded(t, standing{s})) - len(encoded(t, nothing{}))
}

const (
	artisanLevel = pb.WorkerLevel_WORKER_LEVEL_ARTISAN
	masterLevel  = pb.WorkerLevel_WORKER_LEVEL_MASTER
)

func reserveCommand(good string, amount int64) *pb.Command {
	return &pb.Command{Intention: &pb.Command_SetReserve{SetReserve: &pb.SetReserve{Good: good, Amount: amount}}}
}

func trainRule(province string, level pb.WorkerLevel, count uint32) *pb.TrainWorkersRule {
	return &pb.TrainWorkersRule{Province: province, Level: level, Count: count}
}

// ruleCommand puts a rule that is on.
func ruleCommand(number uint32, train *pb.TrainWorkersRule) *pb.Command {
	return &pb.Command{Intention: &pb.Command_PutRule{PutRule: &pb.PutRule{
		Rule: number, On: true, Kind: &pb.PutRule_TrainWorkers{TrainWorkers: train},
	}}}
}

func moveRuleCommand(number, position uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_MoveRule{MoveRule: &pb.MoveRule{Rule: number, Position: position}}}
}

func removeRuleCommand(number uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_RemoveRule{RemoveRule: &pb.RemoveRule{Rule: number}}}
}

// sent counts the commands of submitAll, so that no two have the same ID. Those of sendAll repeat after 256 ticks.
var sent atomic.Uint64

// submitAll is sendAll for matches that run for long. It fails unless each command got a result.
func submitAll(t *testing.T, m *Match, seat kernel.Seat, commands ...*pb.Command) []kernel.Result {
	t.Helper()
	for _, c := range commands {
		payload, err := proto.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		id := kernel.CommandID{15: 1}
		binary.BigEndian.PutUint64(id[:], sent.Add(1))
		if _, err := m.Submit(seat, id, payload); err != nil {
			t.Fatal(err)
		}
	}
	steps(t, m, m.Tick()+kernel.MinDelay)
	var results []kernel.Result
	for _, o := range m.Outcomes() {
		results = append(results, o.Result)
	}
	if len(results) != len(commands) {
		t.Fatalf("%d results for %d commands", len(results), len(commands))
	}
	return results
}

// capitalOf returns the capital of a nation.
func capitalOf(t *testing.T, m *Match, nation world.NationID) world.Province {
	t.Helper()
	n, _ := m.State().World.Nation(nation)
	p, ok := m.State().World.Province(n.Capital)
	if !ok {
		t.Fatal("no capital")
	}
	return p
}

// standingOf returns the standing orders in the view of a seat.
func standingOf(t *testing.T, m *Match, seat kernel.Seat) *pb.StandingOrders {
	t.Helper()
	view, ok := m.View(seat)
	if !ok {
		t.Fatal("no view")
	}
	return view.GetStandingOrders()
}

// nextEconomyTick runs up to the next tick on which rules are evaluated, inclusive.
func nextEconomyTick(t *testing.T, m *Match) {
	t.Helper()
	steps(t, m, (m.Tick()/kernel.Tick(kernel.Economy)+1)*kernel.Tick(kernel.Economy))
}

func TestStandingOrderCommands(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england, france := nationAt(t, m, 1), nationAt(t, m, 2)
	own, foreign := capitalOf(t, m, england).Key, capitalOf(t, m, france).Key
	expect := func(want kernel.Result, commands ...*pb.Command) {
		t.Helper()
		for i, got := range submitAll(t, m, 1, commands...) {
			if got != want {
				t.Fatalf("command %d: result %v, want %v", i, got, want)
			}
		}
	}
	rule := trainRule(own, artisanLevel, 5)
	expect(kernel.Accepted, reserveCommand("", 500), reserveCommand("wool", 7), reserveCommand("wool", 0),
		reserveCommand("paper", 0), reserveCommand("", 800), ruleCommand(0, rule),
		ruleCommand(0, trainRule(own, masterLevel, 1)), ruleCommand(1, rule), moveRuleCommand(2, 0))
	expect(kernel.Malformed, reserveCommand("", -1), reserveCommand("", int64(orders.MaxReserve)+1),
		reserveCommand("sand", 1), reserveCommand("$money", 1), ruleCommand(0, trainRule("", artisanLevel, 1)),
		ruleCommand(0, trainRule(own, 0, 1)), ruleCommand(0, trainRule(own, artisanLevel, 0)),
		ruleCommand(0, trainRule(own, artisanLevel, 1001)),
		&pb.Command{Intention: &pb.Command_PutRule{PutRule: &pb.PutRule{}}}, moveRuleCommand(0, 0), removeRuleCommand(0))
	// A province of another and one that does not exist give the same answer, as does a rule that there is not.
	expect(kernel.InvalidTarget, ruleCommand(0, trainRule(foreign, artisanLevel, 1)),
		ruleCommand(0, trainRule("atlantis", artisanLevel, 1)), ruleCommand(9, rule), moveRuleCommand(9, 0),
		removeRuleCommand(9), ruleCommand(1, trainRule(foreign, artisanLevel, 5)),
		ruleCommand(1, trainRule("atlantis", artisanLevel, 5)))

	got := standingOf(t, m, 1)
	want := &pb.StandingOrders{
		Reserves: []*pb.Stock{{Amount: 800}},
		Rules: []*pb.StandingRule{
			{Rule: 2, On: true, Kind: &pb.StandingRule_TrainWorkers{TrainWorkers: trainRule(own, masterLevel, 1)}},
			{Rule: 1, On: true, Kind: &pb.StandingRule_TrainWorkers{TrainWorkers: rule}},
		},
	}
	if !proto.Equal(got, want) {
		t.Errorf("standing orders = %v", got)
	}
	// The other nation learns nothing.
	if other := standingOf(t, m, 2); proto.Size(other) != 0 {
		t.Errorf("another nation sees %v", other)
	}
	expect(kernel.Accepted, removeRuleCommand(2), ruleCommand(0, rule))
	if rules := standingOf(t, m, 1).GetRules(); len(rules) != 2 || rules[1].GetRule() != 3 {
		t.Errorf("a number is used again: %v", rules)
	}
	for len(standingOf(t, m, 1).GetRules()) < 50 {
		expect(kernel.Accepted, ruleCommand(0, rule))
	}
	expect(kernel.NotAble, ruleCommand(0, rule))

	// A rule for a lost province stays, can be turned off, and says that it is lost.
	capital := capitalOf(t, m, england)
	if err := m.State().Cede(capital.ID, france, m.Tick()); err != nil {
		t.Fatal(err)
	}
	nextEconomyTick(t, m)
	if first := standingOf(t, m, 1).GetRules()[0]; first.GetOutcome() != pb.RuleOutcome_RULE_OUTCOME_PROVINCE_LOST {
		t.Errorf("outcome %v", first.GetOutcome())
	}
	off := ruleCommand(1, rule)
	off.GetPutRule().On = false
	expect(kernel.Accepted, off)
	expect(kernel.InvalidTarget, ruleCommand(1, trainRule(own, artisanLevel, 6)), ruleCommand(0, rule))
	if first := standingOf(t, m, 1).GetRules()[0]; first.GetOn() || first.GetOutcome() != 0 || first.GetSinceTick() != 0 {
		t.Errorf("rule %v", first)
	}
}

func TestRuleTrainsWorkers(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	capital := capitalOf(t, m, england)
	s := m.State()
	give(t, m, england, "paper", 1_000_000)
	artisans := func() int { return int(s.Economy.People(capital.ID).Artisans / kernel.One) }
	waiting := func() int { return s.Economy.People(capital.ID).TrainArtisans }
	money := func() kernel.Quantity { return s.Ledger.Balance(economy.NationAccount(england), economy.Money) }
	outcome := func() pb.RuleOutcome { return standingOf(t, m, 1).GetRules()[0].GetOutcome() }
	want := artisans() + 3
	submitAll(t, m, 1, ruleCommand(0, trainRule(capital.Key, artisanLevel, uint32(want)))) //nolint:gosec // Small.
	nextEconomyTick(t, m)
	since := m.Tick()
	// Three were ordered before the economy tick, which trained one.
	if waiting() != 2 || artisans() != want-2 || outcome() != pb.RuleOutcome_RULE_OUTCOME_DONE {
		t.Fatalf("waiting %d, artisans %d, outcome %v", waiting(), artisans(), outcome())
	}
	nextEconomyTick(t, m) // Those in training count, so nothing more is ordered.
	if waiting() != 1 || outcome() != pb.RuleOutcome_RULE_OUTCOME_NOTHING_TO_DO ||
		kernel.Tick(standingOf(t, m, 1).GetRules()[0].GetSinceTick()) != m.Tick() || since >= m.Tick() {
		t.Fatalf("waiting %d, outcome %v", waiting(), outcome())
	}

	// A reserve that is set afterwards binds what the rule ordered, also in the economy.
	submitAll(t, m, 1, reserveCommand("", int64(money()+1_000_000)))
	nextEconomyTick(t, m)
	if waiting() != 1 || outcome() != pb.RuleOutcome_RULE_OUTCOME_RESERVE {
		t.Fatalf("waiting %d, outcome %v", waiting(), outcome())
	}
	view, _ := m.View(1)
	for _, p := range view.GetEconomy().GetProvinces() {
		if p.GetProvince() != capital.Key {
			continue
		}
		missing := p.GetArtisanTraining().GetMissing()
		if p.GetArtisanTraining().GetWait() != pb.WaitReason_WAIT_REASON_RESOURCES || len(missing) != 1 || missing[0].GetGood() != "" {
			t.Errorf("training %v", p.GetArtisanTraining())
		}
	}

	// What the player orders itself is not bound.
	before := artisans()
	submitAll(t, m, 1, trainCommand(capital.Key, 1, 0))
	nextEconomyTick(t, m)
	if artisans() != before+1 {
		t.Errorf("the order of the player waits, %d artisans", artisans())
	}

	// With room for one more above the reserve, the rule orders one of those that are missing.
	submitAll(t, m, 1, ruleCommand(1, trainRule(capital.Key, artisanLevel, uint32(artisans()+3)))) //nolint:gosec // Small.
	submitAll(t, m, 1, reserveCommand("", int64(money()-100_000)))
	before = artisans()
	nextEconomyTick(t, m)
	if artisans() != before+1 || waiting() != 0 || outcome() != pb.RuleOutcome_RULE_OUTCOME_DONE {
		t.Errorf("artisans %d of %d, waiting %d, outcome %v", artisans(), before, waiting(), outcome())
	}
}

// Without the stock, the hungry, and those in debt train nobody.
func TestRuleSaysWhyItCannotAct(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england, france := nationAt(t, m, 1), nationAt(t, m, 2)
	capital := capitalOf(t, m, england)
	s := m.State()
	drain(t, m, england, "paper")
	submitAll(t, m, 1, ruleCommand(0, trainRule(capital.Key, artisanLevel, 1000)),
		ruleCommand(0, trainRule(capital.Key, masterLevel, 1000)))
	outcomes := func() []pb.RuleOutcome {
		t.Helper()
		nextEconomyTick(t, m)
		var list []pb.RuleOutcome
		for _, r := range standingOf(t, m, 1).GetRules() {
			list = append(list, r.GetOutcome())
		}
		return list
	}
	noStock := pb.RuleOutcome_RULE_OUTCOME_NO_STOCK
	if s.Economy.People(capital.ID).Artisans >= kernel.One {
		t.Fatal("the capital has artisans at the start")
	}
	if got := outcomes(); !slices.Equal(got, []pb.RuleOutcome{noStock, pb.RuleOutcome_RULE_OUTCOME_NO_WORKERS}) {
		t.Errorf("outcomes %v", got)
	}
	if err := s.World.Occupy(capital.ID, france, m.Tick()); err != nil {
		t.Fatal(err)
	}
	occupied := pb.RuleOutcome_RULE_OUTCOME_OCCUPIED
	if got := outcomes(); !slices.Equal(got, []pb.RuleOutcome{occupied, occupied}) {
		t.Errorf("outcomes %v", got)
	}
}

// drain takes all of an asset from a nation.
func drain(t *testing.T, m *Match, nation world.NationID, asset economy.Asset) {
	t.Helper()
	l := m.State().Ledger
	if q := l.Balance(economy.NationAccount(nation), asset); q > 0 {
		if err := l.Move(economy.Transfer{
			From: economy.NationAccount(nation), To: economy.Outside, Asset: asset, Amount: q, Reason: economy.Consumption,
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// Standing orders run the same whether or not anybody is connected: the match cannot tell.
func TestStandingOrdersRunTheSameOnlineAndOffline(t *testing.T) {
	t.Parallel()
	watched, alone := newDuel(t), newDuel(t)
	for _, m := range []*Match{watched, alone} {
		for seat := range kernel.Seat(3) {
			nation := nationAt(t, m, seat+1)
			key := capitalOf(t, m, nation).Key
			give(t, m, nation, "paper", 10_000)
			sendAll(t, m, seat+1, reserveCommand("", 700_000), reserveCommand("paper", 4000),
				ruleCommand(0, trainRule(key, artisanLevel, 9)), ruleCommand(0, trainRule(key, masterLevel, 2)))
		}
	}
	var feeds []func()
	for seat := range kernel.Seat(3) {
		feed, ok := watched.Feed(seat + 1)
		if !ok {
			t.Fatal("no feed")
		}
		feeds = append(feeds, func() { feed.Next() })
	}
	for range 8 * kernel.Economy {
		for _, m := range []*Match{watched, alone} {
			if err := m.Step(); err != nil {
				t.Fatal(err)
			}
		}
		for _, next := range feeds {
			next()
		}
		standingOf(t, watched, 1)
		if hash(t, watched) != hash(t, alone) {
			t.Fatalf("the matches differ at tick %d", watched.Tick())
		}
	}
	if people := alone.State().Economy.People(capitalOf(t, alone, nationAt(t, alone, 1)).ID); people.Artisans == 0 {
		t.Error("no rule did anything")
	}
}

func TestFeedSendsStandingOrders(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	feed, _ := m.Feed(1)
	other, _ := m.Feed(2)
	feed.Next()
	other.Next()
	submitAll(t, m, 1, reserveCommand("", 5))
	d := feed.Next().GetViewDelta()
	if got := d.GetStandingOrders().GetReserves(); len(got) != 1 || got[0].GetAmount() != 5 {
		t.Errorf("delta %v", d.GetStandingOrders())
	}
	if d := other.Next().GetViewDelta(); d.GetStandingOrders() != nil {
		t.Errorf("another nation gets %v", d.GetStandingOrders())
	}
	steps(t, m, m.Tick()+1)
	if d := feed.Next().GetViewDelta(); d.GetStandingOrders() != nil {
		t.Errorf("sent again: %v", d.GetStandingOrders())
	}
	// Taking the last one away sends an empty part, which replaces the old one.
	submitAll(t, m, 1, reserveCommand("", 0))
	if d := feed.Next().GetViewDelta(); d.GetStandingOrders() == nil || proto.Size(d.GetStandingOrders()) != 0 {
		t.Errorf("delta %v", d.GetStandingOrders())
	}
}

// A saved match keeps its reserves, rules and whose workers wait. One from before has none.
func TestStandingOrdersAreSaved(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	key := capitalOf(t, m, england).Key
	old := encoded(t, m.State())
	old = slices.Concat(old[:len(old)-chanceSize-addedIn9(t, m.State())], old[len(old)-chanceSize:])
	restored := blank(realContent())
	if _, err := kernel.DecodeOldState(8, old, restored); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, restored)) != string(encoded(t, m.State())) ||
		len(restored.Standing.Rules(england))+len(restored.Standing.Reserves(england)) != 0 {
		t.Error("the state differs")
	}

	give(t, m, england, "paper", 100_000)
	submitAll(t, m, 1, reserveCommand("", math.MaxInt32), ruleCommand(0, trainRule(key, artisanLevel, 4)))
	submitAll(t, m, 1, reserveCommand("", 100_000))
	nextEconomyTick(t, m)
	saved, err := Restore(snapshot(t, m), realContent())
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(standingOf(t, saved, 1), standingOf(t, m, 1)) {
		t.Error("the views differ")
	}
	// The reserve still binds what the rule ordered.
	for _, x := range []*Match{m, saved} {
		sendAll(t, x, 1, reserveCommand("", math.MaxInt32))
		nextEconomyTick(t, x)
		nextEconomyTick(t, x)
	}
	if hash(t, m) != hash(t, saved) || saved.State().Economy.People(capitalOf(t, saved, england).ID).TrainArtisans == 0 {
		t.Error("the restored match went differently")
	}
}
