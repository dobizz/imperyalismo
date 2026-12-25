package economy

import (
	"errors"
	"math"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func (g *game) withoutUpkeep() {
	for i := range g.e.rules.buildings {
		g.e.rules.buildings[i].upkeep = 0
	}
}

// goodName is the reputation at the start of a match.
func goodName(world.NationID) int64 { return 70 }

func (g *game) govern(reputation func(world.NationID) int64) {
	g.Helper()
	if err := g.e.Govern(g.w, g.l, reputation); err != nil {
		g.Fatal(err)
	}
	g.check()
}

// hour runs everything up to and with the next governance tick.
func (g *game) hour() {
	g.Helper()
	for range ticksPerHour {
		g.run()
	}
	g.govern(goodName)
}

func (g *game) stage(id world.NationID) Stage { return g.e.Finances(g.l, id).Stage }

// raise gives a nation units and returns their IDs.
func (g *game) raise(id world.NationID, count int) []world.UnitID {
	g.Helper()
	var units []world.UnitID
	for range count {
		u, err := g.w.AddUnit(id, "pikemen", world.Hex{})
		if err != nil {
			g.Fatal(err)
		}
		units = append(units, u)
	}
	return units
}

// ruin gives Venice an army that it cannot pay, and runs until it is insolvent. It returns the army.
func ruin(t *testing.T) (*game, world.NationID, []world.UnitID) {
	t.Helper()
	g := newGame(t, someSeed)
	venice, _ := g.home("venice")
	army := g.raise(venice, 200) // 20 ducats per tick, for a nation that earns less than 5.
	var seen []Stage
	for hours := 0; g.stage(venice) != Insolvent; hours++ {
		if hours > 48 {
			t.Fatal("Venice can pay an army of 200")
		}
		for range ticksPerHour {
			g.run()
			f := g.e.Finances(g.l, venice)
			want := Solvent
			if f.Treasury < -f.CreditLimit {
				want = Insolvent
			} else if f.Treasury < 0 {
				want = InDebt
			}
			if f.Stage != want {
				t.Fatalf("stage %d with %+v, want %d", f.Stage, f, want)
			}
			if len(seen) == 0 || seen[len(seen)-1] != f.Stage {
				seen = append(seen, f.Stage)
			}
			if f.Stage == Insolvent {
				break
			}
		}
		if g.stage(venice) != Insolvent {
			g.govern(goodName)
		}
	}
	if len(seen) != 3 || seen[1] != InDebt {
		t.Fatalf("stages = %v, want solvent, in debt, insolvent", seen)
	}
	return g, venice, army
}

// TestSolvencyStages is the first half of the check of task P4-09: a nation passes through each stage, and
// is bankrupt after exactly 24 hours.
func TestSolvencyStages(t *testing.T) {
	g, venice, _ := ruin(t)
	f := g.e.Finances(g.l, venice)
	if f.InsolventSince != g.tick {
		t.Fatalf("insolvent since %d, want %d", f.InsolventSince, g.tick)
	}
	for g.tick-f.InsolventSince < 24*kernel.Tick(kernel.Governance) {
		if g.stage(venice) != Insolvent {
			t.Fatalf("stage %d after %d ticks", g.stage(venice), g.tick-f.InsolventSince)
		}
		g.run()
	}
	if g.stage(venice) != Bankrupt {
		t.Fatalf("stage %d after 24 hours, want bankrupt", g.stage(venice))
	}
	before := g.e.Finances(g.l, venice)
	g.hour()
	if after := g.e.Finances(g.l, venice); after != before {
		t.Errorf("a bankrupt nation went on: %+v, then %+v", before, after)
	}
}

// The second half: every way out that exists so far. Selling provinces and becoming a vassal need the
// treaties of phase 6.
func TestWaysOutOfInsolvency(t *testing.T) {
	disband := func(g *game, army []world.UnitID) {
		for _, u := range army {
			if err := g.w.RemoveUnit(u); err != nil {
				g.Fatal(err)
			}
		}
	}
	for name, act := range map[string]func(*game, world.NationID, []world.UnitID){
		"cut the army": func(g *game, _ world.NationID, army []world.UnitID) { disband(g, army) },
		"take a bailout": func(g *game, id world.NationID, _ []world.UnitID) {
			ming, _ := g.home("ming_china")
			g.give(ming, Money, 40_000_000)
			mustMove(g.T, g.l, Transfer{NationAccount(ming), NationAccount(id), Money, 40_000_000, Agreement})
		},
		"find gold": func(g *game, id world.NationID, _ []world.UnitID) { g.give(id, "gold", 2_000_000) },
	} {
		t.Run(name, func(t *testing.T) {
			g, venice, army := ruin(t)
			for range 23 { // Late, but not too late.
				g.hour()
			}
			if g.stage(venice) != Insolvent {
				t.Fatalf("stage %d after 23 hours", g.stage(venice))
			}
			owed := -g.e.Finances(g.l, venice).Treasury
			act(g, venice, army)
			g.run()
			switch f := g.e.Finances(g.l, venice); {
			case name != "cut the army":
				if f.Stage != Solvent || f.Treasury <= 0 || f.InsolventSince != 0 {
					t.Errorf("finances = %+v, want solvent", f)
				}
			case -f.Treasury >= owed:
				t.Errorf("the debt still grows: %d, then %d", owed, -f.Treasury)
			}
		})
	}
	// An army that is cut in time is enough by itself.
	t.Run("cut the army at once", func(t *testing.T) {
		g, venice, army := ruin(t)
		disband(g, army)
		hours := 0
		for ; g.stage(venice) == Insolvent; hours++ {
			g.hour()
		}
		if g.stage(venice) != InDebt {
			t.Fatalf("stage %d after %d hours, want in debt", g.stage(venice), hours)
		}
		for ; g.stage(venice) == InDebt; hours++ {
			if hours > 100 {
				t.Fatal("the debt is never paid back")
			}
			g.hour()
		}
		t.Logf("out of debt after %d hours", hours)
	})
}

// A break starts the 24 hours again.
func TestInsolvencyMustBeUnbroken(t *testing.T) {
	n := &nation{debt: 11, limit: 10}
	n.rate(300, 1000)
	n.rate(1200, 1000)
	if n.stage() != Insolvent || n.insolventSince != 300 {
		t.Fatalf("nation = %+v", n)
	}
	n.debt = 10
	n.rate(1500, 1000)
	if n.stage() != InDebt {
		t.Fatalf("at the limit: stage %d", n.stage())
	}
	n.debt = 11
	n.rate(1800, 1000)
	n.rate(2700, 1000)
	if n.stage() != Insolvent {
		t.Error("the time before the break counted")
	}
	n.rate(2800, 1000)
	if n.stage() != Bankrupt {
		t.Error("not bankrupt in time")
	}
}

func TestInsolventNationsDoNotBuild(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	g.give(nation, Money, 50_000)
	g.queue(nation, capital, "logging_camp", "")
	g.run()
	n := g.e.nation(nation)
	n.insolventSince = 300
	n.limit = -1 // Insolvent without any debt.
	if err := errors.Join(g.e.construct(g.w, g.l), g.e.construct(g.w, g.l)); err != nil {
		t.Fatal(err)
	}
	if q := g.e.Queue(capital); q[0].Done != 1 {
		t.Errorf("work went on: %+v", q)
	}
	n.insolventSince, n.limit = 0, 0
	g.run()
	if q := g.e.Queue(capital); q[0].Done != 2 {
		t.Errorf("work did not go on: %+v", q)
	}
}

func TestIncomeAndUpkeep(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.laborers = 7504 // 1500.8 thousandths of a ducat.
	p.buildings = []building{{kind: g.kind("port")}, {kind: g.kind("road")}}
	g.raise(nation, 2)
	g.give(nation, "gold", 250)
	g.give(nation, "silver", 1)
	g.run()
	if got, want := g.has(nation, Money), kernel.Quantity(1500+5000+8-350-200); got != want {
		t.Errorf("money = %d, want %d", got, want)
	}
	if g.has(nation, "gold") != 0 || g.l.Flow(Coinage, Money) != 5008 || g.l.Flow(Upkeep, Money) != 550 {
		t.Error("the metal was not coined")
	}
	if n := g.e.nation(nation); n.earned != 6508 {
		t.Errorf("earned = %d, want 6508", n.earned)
	}
}

func TestCredit(t *testing.T) {
	g := newLab(t)
	nation, _ := g.home("ming_china")
	n := g.e.nation(nation)
	n.earned, n.income = 3400, 1000
	for _, tt := range []struct {
		reputation            int64
		wantIncome, wantLimit kernel.Quantity
	}{
		{70, 1100, 26_400}, // A 24th of the way from 1000 to 3400.
		{100, 1054, 32_884},
		{0, 1010, 7272},
	} {
		g.govern(func(world.NationID) int64 { return tt.reputation })
		if n.income != tt.wantIncome || n.limit != tt.wantLimit || n.earned != 0 {
			t.Errorf("reputation %d: income %d and limit %d, want %d and %d",
				tt.reputation, n.income, n.limit, tt.wantIncome, tt.wantLimit)
		}
	}
	g.e.rules.balance.evenReputation = 200
	g.govern(goodName)
	if n.limit != 0 {
		t.Errorf("the worst reputation gives credit of %d", n.limit)
	}
}

func TestInterest(t *testing.T) {
	g := newLab(t)
	nation, _ := g.home("ming_china")
	n := g.e.nation(nation)
	if err := n.pay(g.l, 10_001, Upkeep); err != nil {
		t.Fatal(err)
	}
	g.govern(goodName)
	if n.debt != 10_102 || g.l.Flow(Interest, Money) != 101 { // 100.01, rounded against the debtor.
		t.Errorf("debt = %d, interest %d, want 10102 and 101", n.debt, g.l.Flow(Interest, Money))
	}
	g.give(nation, Money, 50) // Interest takes what is there before it borrows.
	g.govern(goodName)
	if n.debt != 10_102+102-50 || g.has(nation, Money) != 0 {
		t.Errorf("debt = %d, money %d", n.debt, g.has(nation, Money))
	}
}

func TestTreasuryRefusesOverflow(t *testing.T) {
	const most = kernel.Quantity(math.MaxInt64)
	tick := func(g *game) error { return g.e.settle(g.w, g.l, 300) }
	for name, tt := range map[string]struct {
		prepare func(*game, *nation, *province)
		run     func(*game) error
	}{
		"taxes": {func(g *game, _ *nation, p *province) { p.laborers, g.e.rules.balance.taxPerPopulation = most, 2000 }, tick},
		"upkeep": {func(g *game, _ *nation, p *province) {
			g.e.rules.buildings[0].upkeep, p.buildings = most, make([]building, 2)
		}, tick},
		"earnings": {func(_ *game, n *nation, p *province) { n.earned, p.laborers = most, 5000 }, tick},
		"money":    {func(g *game, n *nation, p *province) { g.give(n.id, Money, most); p.laborers = 5000 }, tick},
		"loans": {func(g *game, n *nation, _ *province) {
			g.give(n.id, Money, most)
			mustMove(g.T, g.l, Transfer{NationAccount(n.id), Outside, Money, most, Upkeep})
			g.raise(n.id, 1)
		}, tick},
		"debt":     {func(g *game, n *nation, _ *province) { n.debt = most; g.raise(n.id, 1) }, tick},
		"interest": {func(_ *game, n *nation, _ *province) { n.debt = most }, func(g *game) error { return g.e.Govern(g.w, g.l, goodName) }},
		"credit":   {func(_ *game, n *nation, _ *province) { n.income = most }, func(g *game) error { return g.e.Govern(g.w, g.l, goodName) }},
		"debts":    {func(g *game, _ *nation, _ *province) { g.e.nations[0].debt, g.e.nations[1].debt = most, most }, func(g *game) error { return g.e.checkDebts(g.l) }},
	} {
		g := newLab(t)
		nation, capital := g.home("ming_china")
		tt.prepare(g, g.e.nation(nation), g.e.province(capital))
		if err := tt.run(g); !errors.Is(err, kernel.ErrOverflow) {
			t.Errorf("%s: %v, want ErrOverflow", name, err)
		}
	}
}

func TestDebtsThatNobodyLent(t *testing.T) {
	g := newLab(t)
	g.e.nations[0].debt = 1_000_000
	if err := g.e.Run(g.w, g.l, 300); !errors.Is(err, ErrNotConserved) {
		t.Errorf("Run() = %v, want ErrNotConserved", err)
	}
	if g.e.Finances(g.l, 99) != (Finances{}) {
		t.Error("a missing nation has money")
	}
}

// An heir gets a debt and what credit there is, and the taxes of the hour stay with who took them.
func TestInherit(t *testing.T) {
	g, venice, _ := ruin(t)
	france, _ := g.home("france")
	g.run()
	from, to := *g.e.nation(venice), *g.e.nation(france)
	if from.debt == 0 || from.taxed == 0 || from.insolventSince == 0 {
		t.Fatalf("Venice is not in debt: %+v", from)
	}
	revision := g.e.Revision()
	if err := g.e.Inherit(venice, france); err != nil {
		t.Fatal(err)
	}
	g.check()
	left, heir := g.e.nation(venice), g.e.nation(france)
	if left.debt != 0 || left.taxed != 0 || left.earned != 0 || left.income != 0 || left.limit != 0 || left.insolventSince != 0 {
		t.Errorf("Venice still has %+v", left)
	}
	if heir.debt != from.debt+to.debt || heir.earned != from.earned+to.earned || heir.income != from.income+to.income ||
		heir.limit != from.limit+to.limit || heir.taxed != to.taxed || g.e.Revision() == revision {
		t.Errorf("France has %+v", heir)
	}
	for _, pair := range [][2]world.NationID{{venice, venice}, {venice, 99}, {99, venice}} {
		if err := g.e.Inherit(pair[0], pair[1]); !errors.Is(err, ErrState) {
			t.Errorf("%v: %v", pair, err)
		}
	}
	heir.income, left.income = math.MaxInt64, 1
	if g.e.Inherit(venice, france) == nil {
		t.Error("an income beyond all numbers")
	}
}
