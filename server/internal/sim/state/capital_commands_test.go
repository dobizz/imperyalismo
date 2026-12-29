package state

import (
	"slices"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// What a move costs and takes in the content.
const (
	moveMoney = 500_000
	moveTime  = 720 * kernel.Tick(kernel.Economy)
)

func moveCapitalCommand(province string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_MoveCapital{MoveCapital: &pb.MoveCapital{Province: province}}}
}

func cancelMoveCommand() *pb.Command {
	return &pb.Command{Intention: &pb.Command_CancelCapitalMove{CancelCapitalMove: &pb.CancelCapitalMove{}}}
}

// elsewhere returns a province of the nation of a seat that is not its capital.
func elsewhere(t *testing.T, m *Match, seat kernel.Seat) world.Province {
	t.Helper()
	capital := capitalOf(t, m, nationAt(t, m, seat)).ID
	for p := range m.State().World.Provinces() {
		if p.Owner == nationAt(t, m, seat) && p.ID != capital {
			return p
		}
	}
	t.Fatal("only one province")
	return world.Province{}
}

// moveFund returns what a nation has set aside for the move of its capital.
func moveFund(m *Match, nation world.NationID) kernel.Quantity {
	fund, ok := m.State().Economy.CapitalFund(nation)
	if !ok {
		return 0
	}
	return m.State().Ledger.Balance(fund, economy.Money)
}

func audited(t *testing.T, m *Match) {
	t.Helper()
	if found := m.Audit(); len(found) != 0 {
		t.Errorf("tick %d: the ledger does not add up: %+v", m.Tick(), found)
	}
}

func TestCapitalCommands(t *testing.T) {
	t.Parallel()
	config := fullMatch()
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	york, _ := ownProvince(m.State(), 1, "york")
	occupied, _ := ownProvince(m.State(), 1, "exeter")
	if err := m.State().World.Occupy(occupied, 2, 0); err != nil {
		t.Fatal(err)
	}
	const refused, malformed = kernel.InvalidTarget, kernel.Malformed
	// What a nation does not own and what does not exist look the same.
	for _, tt := range []struct {
		name    string
		seat    kernel.Seat
		command *pb.Command
		want    kernel.Result
	}{
		{"foreign", 2, moveCapitalCommand("york"), refused},
		{"the capital of another", 2, moveCapitalCommand("london"), refused},
		{"free", 2, moveCapitalCommand("acoma"), refused},
		{"missing", 2, moveCapitalCommand("atlantis"), refused},
		{"the capital", 1, moveCapitalCommand("london"), refused},
		{"occupied", 1, moveCapitalCommand("exeter"), refused},
		{"no province", 1, moveCapitalCommand(""), malformed},
		{"nothing", 1, &pb.Command{Intention: &pb.Command_MoveCapital{}}, malformed},
		{"nothing to cancel", 1, cancelMoveCommand(), refused},
		{"a move", 1, moveCapitalCommand("york"), kernel.Accepted},
		{"the same again", 1, moveCapitalCommand("york"), refused},
		{"another cancels", 2, cancelMoveCommand(), refused},
		{"cancelled", 1, cancelMoveCommand(), kernel.Accepted},
		{"cancelled again", 1, cancelMoveCommand(), refused},
		{"once more", 1, moveCapitalCommand("york"), kernel.Accepted},
	} {
		if got := send(t, m, tt.seat, tt.command); got != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, got, tt.want)
		}
	}
	if m.State().Economy.MovingCapital(1) != york {
		t.Error("the capital does not move to York")
	}
}

// The first part of the check of task P5-13: the cost is charged once, also if the order comes twice and the match is
// restored on the way, and connections and load are then those of the new capital.
func TestCapitalMovesInAMatch(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	setMoney(t, m, england, 100_000_000)
	home, to := capitalOf(t, m, england), elsewhere(t, m, 1)
	must(t, m, 1, moveCapitalCommand(to.Key))
	nextEconomyTick(t, m)
	if got := moveFund(m, england); got != moveMoney {
		t.Fatalf("%d is set aside, want %d", got, moveMoney)
	}
	paid := m.Tick()
	view, _ := m.View(1)
	if got := provinceView(view, to.Key).GetCapitalMove(); got.GetDone() != 1 || got.GetNeeded() != 720 || got.GetWait() != 0 {
		t.Errorf("the view shows %v", got)
	}
	flow := func(m *Match) kernel.Quantity {
		return m.State().Ledger.Flow(economy.Construction, economy.Money)
	}
	before := flow(m)

	steps(t, m, paid+moveTime/2)
	if got := send(t, m, 1, moveCapitalCommand(to.Key)); got != kernel.InvalidTarget {
		t.Errorf("the same order again: %d", got)
	}
	restored := mustRestore(t, snapshot(t, m))
	for _, x := range []*Match{m, restored} {
		steps(t, x, paid+moveTime-kernel.Tick(kernel.Economy)-1)
		if capitalOf(t, x, england).ID != home.ID || moveFund(x, england) != moveMoney {
			t.Error("the capital moves too early")
		}
		audited(t, x)
		nextEconomyTick(t, x)
		if capitalOf(t, x, england).ID != to.ID || moveFund(x, england) != 0 || flow(x)-before != moveMoney {
			t.Errorf("after the end the capital is %s, and %d was spent", capitalOf(t, x, england).Key, flow(x)-before)
		}
		audited(t, x)
		view, _ := x.View(1)
		if got := provinceView(view, to.Key); got.GetConnection() != pb.Connection_CONNECTION_CAPITAL || got.GetLoadDistance() != 0 || got.GetCapitalMove() != nil {
			t.Errorf("the new capital is %v", got)
		}
		if got := provinceView(view, home.Key); got.GetConnection() == pb.Connection_CONNECTION_CAPITAL || got.GetConnection() == pb.Connection_CONNECTION_UNSPECIFIED {
			t.Errorf("the old capital is %v", got)
		}
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the restored match ran otherwise")
	}
}

// The second part: a province that falls before the move ends cancels it at once, and the rest of the cost comes back.
func TestOccupationCancelsTheMove(t *testing.T) {
	t.Parallel()
	m, at := frontier(t)
	france := nationAt(t, m, 2)
	setMoney(t, m, france, 100_000_000)
	must(t, m, 2, moveCapitalCommand(at.Key))
	must(t, m, 1, warCommand("france"))
	nextEconomyTick(t, m)
	declared := m.Tick()
	for atID(t, m, at.ID).Occupier == 0 {
		if m.State().Economy.MovingCapital(france) != at.ID || moveFund(m, france) != moveMoney {
			t.Fatal("the move ends before the town falls")
		}
		if m.Tick() > declared+1000 {
			t.Fatal("the town does not fall")
		}
		steps(t, m, m.Tick()+1)
	}
	if m.State().Economy.MovingCapital(france) != 0 || moveFund(m, france) != 0 {
		t.Error("the move outlasts the fall of the town")
	}
	audited(t, m)
	if got := send(t, m, 2, moveCapitalCommand(at.Key)); got != kernel.InvalidTarget {
		t.Errorf("a move to an occupied province: %d", got)
	}
}

// A province that is ceded, as by a treaty, a peace or a rebellion, cancels it too, and so does the end of a nation.
func TestLossCancelsTheMove(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(t *testing.T, m *Match, to world.Province){
		"ceded": func(t *testing.T, m *Match, to world.Province) {
			if err := m.State().Cede(to.ID, nationAt(t, m, 2), m.Tick()); err != nil {
				t.Fatal(err)
			}
		},
		"free": func(t *testing.T, m *Match, to world.Province) {
			if err := m.State().Cede(to.ID, 0, m.Tick()); err != nil {
				t.Fatal(err)
			}
		},
		"resigned": func(t *testing.T, m *Match, _ world.Province) {
			submitResign(t, m, 1)
			steps(t, m, m.Tick()+kernel.MinDelay)
		},
	} {
		m := newDuel(t)
		england, home := nationAt(t, m, 1), capitalOf(t, m, nationAt(t, m, 1))
		to := elsewhere(t, m, 1)
		must(t, m, 1, moveCapitalCommand(to.Key))
		nextEconomyTick(t, m)
		if moveFund(m, england) != moveMoney {
			t.Fatal("the move is not paid")
		}
		had := treasury(m, 1)
		end(t, m, to)
		if m.State().Economy.MovingCapital(england) != 0 || moveFund(m, england) != 0 {
			t.Errorf("%s: the move goes on", name)
		}
		// 719 of 720 ticks are not done.
		if got := treasury(m, 1) - had; name != "resigned" && got != 499_305 {
			t.Errorf("%s: %d comes back", name, got)
		}
		audited(t, m)
		steps(t, m, m.Tick()+600)
		if capitalOf(t, m, england).ID != home.ID {
			t.Errorf("%s: the capital has moved", name)
		}
		audited(t, m)
		if hash(t, m) != hash(t, mustRestore(t, snapshot(t, m))) {
			t.Errorf("%s: a restored match differs", name)
		}
	}
}

// What is set aside for a move still belongs to the nation.
func TestCapitalMoveCountsInNetWorth(t *testing.T) {
	t.Parallel()
	m, still := newDuel(t), newDuel(t)
	must(t, m, 1, moveCapitalCommand(elsewhere(t, m, 1).Key))
	steps(t, still, m.Tick())
	nextEconomyTick(t, m)
	nextEconomyTick(t, still)
	if moveFund(m, nationAt(t, m, 1)) != moveMoney {
		t.Fatal("the move is not paid")
	}
	if a, b := worthOf(t, m, 1), worthOf(t, still, 1); !slices.Equal(a, b) {
		t.Errorf("net worth %v, and %v without a move", a, b)
	}
}

// A siege counts for the capital of now. That and the journal of the besieged nation change with the move.
func TestSiegeOfAMovedCapital(t *testing.T) {
	t.Parallel()
	m, at := invasion(t)
	steps(t, m, 100)
	needed := func(seat kernel.Seat) uint32 {
		list := sidesOf(t, m, seat)
		if len(list) != 1 {
			t.Fatalf("seat %d sees the sieges %v", seat, list)
		}
		return list[0].GetNeeded()
	}
	town := needed(1)
	if err := m.State().World.SetCapital(nationAt(t, m, 2), at.ID); err != nil {
		t.Fatal(err)
	}
	steps(t, m, 400) // Past an economy tick, after which the economy is looked at again.
	if got := needed(1); got <= town || got != needed(2) {
		t.Errorf("the siege of the new capital takes %d, that of the town %d", got, town)
	}
	about := vision.About{Kind: vision.CapitalBesieged, Nation: "england", Province: at.Key}
	if e := wantEntry(t, m, 2, about); !e.Going {
		t.Errorf("the siege of the capital is over: %+v", e)
	}
	about.Kind = vision.TownBesieged
	if e := wantEntry(t, m, 2, about); e.Going {
		t.Errorf("the siege of the town goes on: %+v", e)
	}
}

// Cargo that is under way arrives where and when it was going to.
func TestCargoKeepsItsWayWhenTheCapitalMoves(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	give(t, m, nationAt(t, m, 2), "wool", 100_000)
	must(t, m, 1, postCommand(buys, "wool", 5, 2000))
	must(t, m, 2, postCommand(sells, "wool", 5, 1000))
	nextEconomyTick(t, m)
	before := marketOf(t, m, 1).GetCargo()
	if len(before) == 0 {
		t.Fatal("nothing is under way")
	}
	for _, seat := range []kernel.Seat{1, 2} {
		if err := m.State().World.SetCapital(nationAt(t, m, seat), elsewhere(t, m, seat).ID); err != nil {
			t.Fatal(err)
		}
	}
	nextEconomyTick(t, m)
	for i, c := range marketOf(t, m, 1).GetCargo() {
		if c.GetArrivalTick() != before[i].GetArrivalTick() {
			t.Errorf("cargo arrives at %d, and was going to at %d", c.GetArrivalTick(), before[i].GetArrivalTick())
		}
	}
	audited(t, m)
}

// A match of version 19 knew no moves of capitals.
func TestReadsVersion19(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	steps(t, m, 300)
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn20(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(19, old, s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) {
		t.Error("the state differs")
	}
	if _, err := kernel.DecodeState(old, blank(playersOnly())); err == nil {
		t.Error("read as the newest version")
	}
}
