package vision

import (
	"slices"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// hiddenProvince returns a province with an owner and a hidden deposit, and that deposit.
func (m *market) hiddenProvince() (world.Province, world.Deposit) {
	m.Helper()
	for d := range m.w.Deposits() {
		if p, _ := m.w.Province(m.w.Tile(d.Hex).Province); d.Hidden && p.Owner != 0 {
			return p, d
		}
	}
	m.Fatal("nobody has a hidden deposit")
	return world.Province{}, world.Deposit{}
}

func TestSurveyShowsOnlyToItsNation(t *testing.T) {
	t.Parallel()
	m := newMarket(t)
	p, deposit := m.hiddenProvince()
	rival := world.NationID(1)
	if p.Owner == rival {
		rival = 2
	}
	mine, theirs := connect(t, m.v, p.Owner), connect(t, m.v, rival)
	province := func(c *connection) *pb.ProvinceEconomy { return c.economy.provinces[p.Key] }
	listed := func(x *pb.ProvinceEconomy) bool {
		return slices.ContainsFunc(x.GetDeposits(), func(d *pb.ProvinceDeposit) bool {
			return int(d.GetColumn()) == deposit.Hex.Col() && int(d.GetRow()) == deposit.Hex.Row() &&
				d.GetGood() == deposit.Good && d.GetUnderground() && !d.GetUsed()
		})
	}
	run := func(until kernel.Tick, orders func()) {
		t.Helper()
		for m.tick < until {
			m.step(orders)
			orders = func() {}
			mine.receive(t)
			theirs.receive(t)
		}
	}
	run(1, func() {})
	if x := province(mine); x == nil || x.GetSurvey() != nil || listed(x) {
		t.Fatalf("before the survey: %v", x)
	}
	run(2, func() {
		if _, err := m.books.Economy.ProspectProvince(m.books.Ledger, p.Owner, p.ID); err != nil {
			t.Fatal(err)
		}
	})
	if s := province(mine).GetSurvey(); s.GetFinished() || s.GetNeeded() != 30 || s.GetDone() != 0 || listed(province(mine)) {
		t.Errorf("an ordered survey: %v", s)
	}
	run(kernel.Tick(kernel.Economy), func() {})
	if s := province(mine).GetSurvey(); s.GetDone() != 1 || s.GetWait() != pb.WaitReason_WAIT_REASON_UNSPECIFIED {
		t.Errorf("a running survey: %v", s)
	}
	run(30*kernel.Tick(kernel.Economy), func() {})
	x := province(mine)
	if !x.GetSurvey().GetFinished() || !listed(x) {
		t.Fatalf("a finished survey: %v", x)
	}
	for key, other := range theirs.economy.provinces {
		if key == p.Key || other.GetSurvey() != nil {
			t.Errorf("a rival sees %v", other)
		}
	}
	// The new owner of the province learns nothing.
	run(m.tick+1, func() { m.conquer(p.ID, rival) })
	if province(mine) != nil {
		t.Error("the old owner still has the province")
	}
	if x := province(theirs); x == nil || x.GetSurvey() != nil || listed(x) {
		t.Errorf("the new owner sees %v", x)
	}
}
