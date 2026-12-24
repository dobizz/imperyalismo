package economy

import (
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/effects"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// learn makes a nation know these technologies and no others.
func (g *game) learn(nation world.NationID, techs ...content.TechRef) {
	g.e.SetEffects(nation, effects.New(realContent(), techs))
}

func TestTechnologyChangesTheTreasury(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	other, _ := g.home("venice")
	p := g.e.province(capital)
	p.laborers = 100_000
	base, _ := g.e.rules.tax(p)
	before := g.e.Revision()
	g.learn(nation, "double_entry_banking", "standing_cavalry_companies")
	if g.e.Revision() == before {
		t.Error("vision does not look again")
	}
	n := g.e.nation(nation)
	if got, _ := n.rules.tax(p); got != base*105/100 {
		t.Errorf("tax = %d, want 5%% more than %d", got, base)
	}
	if got, want := n.rules.balance.creditHours, g.e.rules.balance.creditHours*3/2; got != want {
		t.Errorf("credit for %d hours, want %d", got, want)
	}
	if n.rules.balance.creditHours == g.e.nation(other).rules.balance.creditHours {
		t.Error("another nation profits")
	}
	if got := g.e.TariffIncomePercent(nation); got != 105 {
		t.Errorf("tariff income = %d%%, want 105%%", got)
	}
	if a, b := g.e.TariffIncomePercent(other), g.e.TariffIncomePercent(99); a != 100 || b != 0 {
		t.Errorf("tariff income of others = %d%% and %d%%", a, b)
	}
	cavalry := 0
	for key, u := range realContent().Units.All() {
		want := kernel.Quantity(u.Upkeep)
		if u.Class == "cavalry" {
			cavalry++
			want = want * 80 / 100
		}
		if got := n.rules.unitUpkeep[key]; got != want {
			t.Errorf("%s costs %d, want %d", key, got, want)
		}
	}
	if cavalry == 0 {
		t.Error("no cavalry")
	}

	// The economy tick uses them.
	g.give(nation, "grain", 1_000_000)
	g.run()
	if got := g.has(nation, Money); got != base*105/100 {
		t.Errorf("%d ducats after a minute, want %d", got, base*105/100)
	}
	g.e.SetEffects(99, nil) // Nobody.
}

func TestTechnologyChangesOutput(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.laborers = 100_000
	p.buildings = []building{{kind: g.kind("weaving_shop")}, {kind: g.kind("weaving_shop")}}
	made := func() (kernel.Quantity, kernel.Quantity) {
		g.give(nation, "wool", 1_000_000)
		fabric, wool := g.has(nation, "fabric"), g.has(nation, "wool")
		g.produce()
		return g.has(nation, "fabric") - fabric, wool - g.has(nation, "wool")
	}
	before, input := made()
	g.learn(nation, "broadcloth_finishing")
	after, same := made()
	if before == 0 || after != before*135/100 || input != same {
		t.Errorf("%d fabric of %d wool, before %d of %d", after, same, before, input)
	}
	g.check()
}

func TestTechnologyChangesTransport(t *testing.T) {
	g := newGame(t, someSeed)
	nation, _ := g.home("venice")
	g.produce()
	g.learn(nation, "ocean_going_caravel", "river_grain_trade")
	n := g.e.nation(nation)
	if got, want := n.rules.balance.perWagon, g.e.rules.balance.perWagon*120/100; got != want || want == 0 {
		t.Errorf("a wagon carries %d, want %d", got, want)
	}
	if got, want := n.rules.balance.perShip, g.e.rules.balance.perShip*125/100; got != want || want == 0 {
		t.Errorf("a ship carries %d, want %d", got, want)
	}
	before := g.e.Report(g.w, g.l, nation).Transport
	g.run()
	after := g.e.Report(g.w, g.l, nation).Transport
	if after.Land <= before.Land {
		t.Errorf("transport over land = %d, was %d", after.Land, before.Land)
	}
}

func TestTechnologyChangesTraining(t *testing.T) {
	g := newLab(t)
	nation, _ := g.home("ming_china")
	g.learn(nation, "printing_press")
	n := g.e.nation(nation)
	if got, want := n.rules.artisanCost[0].amount, g.e.rules.artisanCost[0].amount*85/100; got != want {
		t.Errorf("an artisan costs %d, want %d", got, want)
	}
	if n.rules.artisanCost[1] != g.e.rules.artisanCost[1] || n.rules.masterCost[0] != g.e.rules.masterCost[0] {
		t.Error("another cost changed")
	}
}

func TestBuildingsNeedTechnology(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	canBuild := func(key string) bool {
		for _, b := range g.report(nation, capital).CanBuild {
			if b.Key == key {
				return true
			}
		}
		return false
	}
	for _, key := range []string{"powder_mill", "cannon_foundry"} {
		if r := g.order(nation, capital, key, ""); r != kernel.NotAble || canBuild(key) {
			t.Errorf("%s without gunpowder: result %d, listed %t", key, r, canBuild(key))
		}
	}
	g.learn(nation, "gunpowder")
	if !canBuild("powder_mill") {
		t.Error("the powder mill is not listed")
	}
	g.queue(nation, capital, "powder_mill", "")
	// What stands or is ordered stays without its technology, as after a conquest.
	g.e.province(capital).buildings = []building{{kind: g.kind("cannon_foundry")}}
	g.learn(nation)
	g.check()
	if len(g.e.Buildings(capital)) != 1 || len(g.ids(capital)) != 1 {
		t.Error("a building is gone")
	}
}

func TestLandNeighbours(t *testing.T) {
	g := newLab(t)
	some := 0
	for p := range g.w.Provinces() {
		for _, id := range g.e.LandNeighbours(p.ID) {
			some++
			next, _ := g.w.Province(id)
			back := false
			for _, other := range g.e.LandNeighbours(id) {
				back = back || other == p.ID
			}
			if p.Sea || next.Sea || !back || id == p.ID {
				t.Errorf("%s is next to %s", p.Key, next.Key)
			}
		}
	}
	if some == 0 || g.e.LandNeighbours(0) != nil || g.e.LandNeighbours(9999) != nil {
		t.Errorf("%d neighbours", some)
	}
}

// With what the nations know at the start, each still feeds its people and pays its way.
func TestStartIsViableWithTechnology(t *testing.T) {
	set := realContent()
	g := &game{T: t, w: newWorld(t, someSeed), l: NewLedger(set)}
	var err error
	if g.e, err = New(g.w); err != nil {
		t.Fatal(err)
	}
	for at := range g.w.Nations() {
		n, _ := set.Nations.Get(at.Key)
		g.learn(at.ID, set.StartingTechs(n)...)
	}
	if err := g.e.Start(g.w, g.l, weekYear); err != nil {
		t.Fatal(err)
	}
	for range 60 {
		g.run()
	}
	nations := 0
	for n := range g.w.Nations() {
		nations++
		if stage := g.e.Finances(g.l, n.ID).Stage; stage != Solvent {
			t.Errorf("%s: solvency stage %d", n.Key, stage)
		}
		for _, p := range g.e.Report(g.w, g.l, n.ID).Provinces {
			if p.People.Hunger != Fed {
				t.Errorf("%s: province %d is hungry", n.Key, p.ID)
			}
		}
	}
	if nations != 24 {
		t.Errorf("%d nations, want 24", nations)
	}
}

func TestNewNeedsTheTariffIncome(t *testing.T) {
	files := testFiles(t, "goods", "buildings", "balance")
	delete(files, "balance/technology.yaml")
	set, err := content.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.New(set, worldtest.Nations())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(w); err == nil {
		t.Error("no error without tariff_income_percent")
	}
}
