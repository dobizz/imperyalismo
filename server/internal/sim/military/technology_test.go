package military

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/effects"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// learn makes a nation know these technologies and no others.
func (g *game) learn(nation world.NationID, techs ...content.TechRef) {
	g.m.SetEffects(g.w, nation, effects.New(realContent(), techs))
}

func TestUnitsNeedTechnology(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	other, _ := g.home("venice")
	for _, unit := range []string{"arquebusiers", "bombards"} {
		if r := g.order(nation, capital, unit); r != kernel.NotAble {
			t.Errorf("%s without gunpowder: result %d, want NotAble", unit, r)
		}
		g.learn(other, "gunpowder")
		if r := g.order(nation, capital, unit); r != kernel.NotAble {
			t.Errorf("%s with the gunpowder of another nation: result %d, want NotAble", unit, r)
		}
	}
	g.learn(nation, "gunpowder")
	g.recruit(nation, capital, "arquebusiers")
	g.recruit(nation, capital, "bombards")
	g.learn(99)
	if g.m.rulesOf(0) != g.m.rules || g.m.rulesOf(99) != g.m.rules {
		t.Error("nobody has rules of its own")
	}
}

// A technology changes the cost and time of the next unit, and not of one that is in training.
func TestTechnologyChangesRecruitment(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	const unit = "lancers"
	u, ok := realContent().Units.Get(unit)
	if !ok || u.Class != "cavalry" {
		t.Fatalf("%s is no cavalry", unit)
	}
	money := kernel.Quantity(u.Cost.Money)
	stock := func() {
		g.give(nation, economy.Money, 10*money)
		for _, c := range u.Cost.Goods {
			g.give(nation, economy.Asset(c.Good), 10*kernel.Quantity(c.Amount))
		}
	}
	stock()
	g.settle(capital, 50_000)
	g.recruit(nation, capital, unit)
	g.train()
	g.learn(nation, "service_estate_cavalry") // A quarter cheaper, and a fifth faster.
	if q := g.m.Queue(capital); q[0].Time != u.RecruitTime {
		t.Errorf("a unit in training takes %d ticks now, want %d", q[0].Time, u.RecruitTime)
	}
	before := g.has(nation, economy.Money)
	if err := g.m.Cancel(g.e, g.l, capital, 1); err != nil {
		t.Fatal(err)
	}
	g.check()
	if back, want := g.has(nation, economy.Money)-before, money*kernel.Quantity(u.RecruitTime-1)/kernel.Quantity(u.RecruitTime); back != want {
		t.Errorf("refund of the old price = %d, want %d", back, want)
	}

	g.recruit(nation, capital, unit)
	time := u.RecruitTime * 80 / 100
	if q := g.m.Queue(capital); q[0].Time != time {
		t.Errorf("the next one takes %d ticks, want %d", q[0].Time, time)
	}
	before, flow := g.has(nation, economy.Money), g.l.Flow(economy.Recruitment, economy.Money)
	g.train()
	if paid := before - g.has(nation, economy.Money); paid != money*75/100 {
		t.Errorf("paid %d, want %d", paid, money*75/100)
	}
	g.learn(nation) // As if it had never known it.
	for range time - 2 {
		g.train()
	}
	if len(g.units()) != 0 {
		t.Error("ready too early")
	}
	g.train()
	if len(g.units()) != 1 || g.l.Flow(economy.Recruitment, economy.Money)-flow != money*75/100 {
		t.Errorf("%d units, used up %d", len(g.units()), g.l.Flow(economy.Recruitment, economy.Money)-flow)
	}
}

func TestTechnologyChangesSpeed(t *testing.T) {
	g := newLab(t)
	nation, _ := g.home("ming_china")
	g.learn(nation, "furusiyya")
	for key, u := range realContent().Units.All() {
		want := u.Speed
		if u.Class == "cavalry" {
			want = want * 120 / 100
		}
		if got := g.m.rulesOf(nation).movers[key]; got.speed != want || got.naval != u.Naval() ||
			got.fights != g.m.rules.movers[key].fights || got.rank != g.m.rules.movers[key].rank {
			t.Errorf("%s: %+v, want speed %d", key, got, want)
		}
	}
	land := g.inland(3)
	speeds := map[bool]kernel.Tick{}
	for _, fast := range []bool{false, true} {
		g.learn(nation)
		if fast {
			g.learn(nation, "furusiyya")
		}
		unit := g.add(nation, "lancers", land)
		g.send(land.Neighbours()[0], unit)
		g.advance(g.all)
		for m := range g.m.Marches() {
			if m.Unit == unit.ID {
				speeds[fast] = m.To - m.From
			}
		}
	}
	if speeds[true] == 0 || speeds[true] >= speeds[false] {
		t.Errorf("a step takes %v ticks", speeds)
	}
}

// Free goods leave no empty entries in the ledger.
func TestPriceOfNothing(t *testing.T) {
	rule := unitRule{cost: []amount{{economy.Money, 1000}, {"arms", 1}}}
	if got := rule.priced(50); !slices.Equal(got, []amount{{economy.Money, 500}}) {
		t.Errorf("priced(50) = %v", got)
	}
}
