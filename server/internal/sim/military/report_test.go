package military

import (
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func (g *game) reported(nation world.NationID, id world.ProvinceID) []RecruitReport {
	at, _ := g.w.Province(id)
	return g.m.ReportRecruits(g.e, g.l, nation, at)
}

// The report says why each entry waits, as the next economy tick will find it.
func TestReportRecruits(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, capital := g.home("ming_china")
	enemy, _ := g.home("japan")
	g.recruit(nation, capital, "pikemen")
	g.recruit(nation, capital, "archers")
	wants := func(when string, paid bool, wait economy.Wait, missing ...economy.Amount) {
		t.Helper()
		got := g.reported(nation, capital)
		queue := g.m.Queue(capital)
		want := []RecruitReport{
			{Recruits: queue[0], Paid: paid, Wait: wait, Missing: missing},
			{Recruits: queue[1], Wait: economy.WaitForTurn},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", when, got, want)
		}
	}
	wants("with nothing", false, economy.WaitForGoods, economy.Amount{Asset: economy.Money, Amount: 60_000}, economy.Amount{Asset: "arms", Amount: 1000})
	g.give(nation, economy.Money, 60_000)
	g.give(nation, "arms", 400)
	wants("with too few arms", false, economy.WaitForGoods, economy.Amount{Asset: "arms", Amount: 600})
	g.give(nation, "arms", 600)
	g.settle(capital, 1999)
	wants("with too few people", false, economy.WaitForWorkers)
	g.settle(capital, 1)
	wants("with everything", false, economy.NoWait)
	if err := g.w.Occupy(capital, enemy, 1); err != nil {
		t.Fatal(err)
	}
	wants("occupied", false, economy.WaitForLiberation)
	if err := g.w.Occupy(capital, 0, 1); err != nil {
		t.Fatal(err)
	}
	g.train()
	wants("in training", true, economy.NoWait)

	if got := g.reported(enemy, capital); got != nil {
		t.Errorf("another nation is told %+v", got)
	}
	g.conquer(capital, enemy)
	if got := g.reported(enemy, capital); got != nil {
		t.Errorf("the new owner is told %+v", got)
	}
	if got := g.reported(nation, capital); got != nil {
		t.Errorf("the owner before is told %+v", got)
	}
	if got := g.m.ReportRecruits(g.e, g.l, nation, world.Province{}); got != nil {
		t.Errorf("no province has %+v", got)
	}
}

func TestInsolventNationWaitsForCredit(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, capital := g.home("ming_china")
	g.recruit(nation, capital, "pikemen")
	if _, err := g.m.AddUnit(g.w, nation, "pikemen", g.town(capital)); err != nil {
		t.Fatal(err)
	}
	for range 3 { // Nobody pays for the unit.
		g.run()
	}
	if stage := g.e.Finances(g.l, nation).Stage; stage < economy.Insolvent {
		t.Fatalf("stage %d", stage)
	}
	if got := g.reported(nation, capital); len(got) != 1 || got[0].Wait != economy.WaitForCredit {
		t.Errorf("report %+v", got)
	}
}

func TestTerms(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, capital := g.home("ming_china")
	of := func(unit string) Terms {
		t.Helper()
		list := g.m.Terms(nation)
		if !slices.IsSortedFunc(list, func(a, b Terms) int { return map[bool]int{true: -1, false: 1}[a.Unit < b.Unit] }) {
			t.Error("the units are not in order")
		}
		i := slices.IndexFunc(list, func(x Terms) bool { return x.Unit == unit })
		if i < 0 {
			t.Fatalf("no terms for %s", unit)
		}
		return list[i]
	}
	want := Terms{
		Unit: "pikemen", Cost: []economy.Amount{{Asset: economy.Money, Amount: 60_000}, {Asset: "arms", Amount: 1000}},
		Time: 15, People: 1000, Strength: 10_000,
	}
	if got := of("pikemen"); !reflect.DeepEqual(got, want) {
		t.Errorf("terms %+v, want %+v", got, want)
	}
	if !of("arquebusiers").Locked {
		t.Error("arquebusiers need no technology")
	}
	before, revision := of("lancers"), g.m.Revision()
	g.learn(nation, "gunpowder", "service_estate_cavalry")
	if g.m.Revision() == revision {
		t.Error("a technology does not change the revision")
	}
	if after := of("lancers"); after.Time != before.Time*80/100 || after.Cost[0].Amount != before.Cost[0].Amount*75/100 {
		t.Errorf("terms %+v, were %+v", after, before)
	}
	if of("arquebusiers").Locked {
		t.Error("arquebusiers are still locked")
	}
	for p := range g.w.Provinces() {
		if g.m.Harbour(p.ID) != g.m.rules.harbours[p.ID-1].exists {
			t.Fatalf("harbour of %s", p.Key)
		}
	}
	if g.m.Harbour(0) || g.m.Harbour(60_000) {
		t.Error("no province has a harbour")
	}
	if !g.m.Harbour(capital) && len(g.m.Terms(0)) != len(g.m.Terms(nation)) {
		t.Error("the units depend on the nation")
	}
}

// Every change of a queue changes the revision, so that the view follows.
func TestRevision(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, capital := g.home("ming_china")
	venice, _ := g.home("venice")
	last := g.m.Revision()
	changes := func(what string) {
		t.Helper()
		if now := g.m.Revision(); now == last {
			t.Errorf("%s does not change the revision", what)
		}
		last = g.m.Revision()
	}
	g.recruit(nation, capital, "archers")
	changes("an order")
	g.recruit(nation, capital, "pikemen")
	changes("another")
	g.m.MoveInQueue(capital, 2, 0)
	changes("another order of the queue")
	if err := g.m.Cancel(g.e, g.l, capital, 2); err != nil {
		t.Fatal(err)
	}
	changes("cancelling")
	g.give(nation, economy.Money, 60_000)
	g.give(nation, "lumber", 5000)
	g.settle(capital, 5000)
	g.train()
	changes("training")
	g.conquer(capital, venice)
	g.train()
	changes("the loss of the province")
}

// The reach covers exactly the units that the next economy tick supplies.
func TestReach(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	d.give(d.france, "grain", 1_000_000)
	r := d.m.Reach(d.w, d.e, d.sight(), d.france)
	if !slices.Equal(r.Whole, []world.ProvinceID{d.capital}) {
		t.Errorf("whole provinces %v", r.Whole)
	}
	has := func(set []uint64, h world.Hex) bool {
		i := h.Row()*world.Width + h.Col()
		return set[i/64]>>(i%64)&1 != 0
	}
	units := map[world.UnitID]world.Hex{}
	for distance := 10; distance <= 14; distance++ {
		at := d.away(distance)
		units[d.stored("pikemen", at)] = at
	}
	d.minute()
	for id, at := range units {
		if got := has(r.Land, at); got != (d.m.stage(id) == world.Supplied) {
			t.Errorf("%d hexes away: in reach %t, stage %d", at.Distance(d.town), got, d.m.stage(id))
		}
	}
	if err := d.w.Occupy(d.capital, d.england, 1); err != nil {
		t.Fatal(err)
	}
	r = d.m.Reach(d.w, d.e, Sight{}, d.france)
	if len(r.Whole) != 0 || slices.ContainsFunc(r.Land, func(w uint64) bool { return w != 0 }) {
		t.Error("supply comes from an occupied town")
	}
}
