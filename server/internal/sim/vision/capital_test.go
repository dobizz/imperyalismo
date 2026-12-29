package vision

import (
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The nation sees its move from the order to the end, and another one gets the same views as if nothing had happened.
func TestCapitalMoveShowsOnlyToItsNation(t *testing.T) {
	t.Parallel()
	moved, still := newMarket(t), newMarket(t)
	const nation, rival = world.NationID(1), world.NationID(2)
	n, _ := moved.w.Nation(nation)
	var to world.Province
	for _, p := range moved.own(nation) {
		if p.ID != n.Capital {
			to = p
		}
	}
	mine, theirs, plain := connect(t, moved.v, nation), connect(t, moved.v, rival), connect(t, still.v, rival)
	run := func(until kernel.Tick, orders func()) {
		t.Helper()
		for moved.tick < until {
			moved.step(orders)
			still.step(func() {})
			orders = func() {}
			mine.receive(t)
			theirs.receive(t)
			plain.receive(t)
			a, _ := moved.v.Snapshot(rival)
			b, _ := still.v.Snapshot(rival)
			if !proto.Equal(a, b) {
				t.Fatalf("tick %d: a rival can tell that a capital moves", moved.tick)
			}
		}
	}
	at := func() *pb.ProvinceEconomy { return mine.economy.provinces[to.Key] }
	run(1, func() {})
	if at() == nil || at().GetCapitalMove() != nil {
		t.Fatalf("before the order: %v", at())
	}
	run(2, func() {
		if got := moved.books.Economy.MoveCapital(moved.w, nation, to.ID); got != kernel.Accepted {
			t.Fatalf("refused: %d", got)
		}
	})
	if x := at().GetCapitalMove(); x == nil || x.GetNeeded() != 720 || x.GetDone() != 0 {
		t.Errorf("an ordered move: %v", x)
	}
	const tick = kernel.Tick(kernel.Economy)
	run(tick, func() {})
	if x := at().GetCapitalMove(); x.GetDone() != 1 || x.GetWait() != pb.WaitReason_WAIT_REASON_UNSPECIFIED {
		t.Errorf("a move under way: %v", x)
	}
	// How a move ends by itself is in the tests of sim/economy and sim/state: here the 12 hours would take minutes.
	run(tick+1, func() {
		if err := moved.books.Economy.CancelCapitalMove(moved.books.Ledger, nation); err != nil {
			t.Fatal(err)
		}
	})
	if x := at(); x.GetCapitalMove() != nil {
		t.Errorf("a cancelled move: %v", x)
	}
	run(tick+2, func() {
		if err := moved.w.SetCapital(nation, to.ID); err != nil {
			t.Fatal(err)
		}
	})
	run(2*tick+1, func() {})
	if at().GetConnection() != pb.Connection_CONNECTION_CAPITAL {
		t.Errorf("after the move: %v", at())
	}
}

func TestViewCapitalMove(t *testing.T) {
	t.Parallel()
	if viewCapitalMove(economy.MoveReport{Time: 5}) != nil {
		t.Error("a move that nobody ordered")
	}
	got := viewCapitalMove(economy.MoveReport{
		Ordered: true, Time: 5, Wait: economy.WaitForGoods, Missing: []economy.Amount{{Asset: economy.Money, Amount: 7}},
	})
	want := &pb.CapitalMove{Needed: 5, Wait: pb.WaitReason_WAIT_REASON_RESOURCES, Missing: []*pb.Stock{{Amount: 7}}}
	if !proto.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}
