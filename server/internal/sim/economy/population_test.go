package economy

import (
	"errors"
	"math"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func (g *game) hunger(id world.ProvinceID) Hunger { return g.e.People(id).Hunger }

// people returns the population of a nation.
func (g *game) people(id world.NationID) kernel.Quantity {
	var total kernel.Quantity
	for p := range g.w.Provinces() {
		if p.Owner == id {
			total += g.e.Population(p.ID)
		}
	}
	return total
}

// TestFamine is the check of task P4-07: a nation without food goes through each stage at the stated time
// and recovers when fed.
func TestFamine(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.laborers, p.artisans, p.masters = 6000, 2000, 2000
	const riots, death = 4 * 60, 12 * 60 // Ticks.
	for tick := 1; tick <= death; tick++ {
		want := Hungry
		if tick >= death {
			want = Starving
		} else if tick >= riots {
			want = Rioting
		}
		taxes := g.l.Flow(Taxation, Money)
		g.run()
		if g.hunger(capital) != want {
			t.Fatalf("tick %d: stage %d, want %d", tick, g.hunger(capital), want)
		}
		if taxes = g.l.Flow(Taxation, Money) - taxes; taxes != map[bool]kernel.Quantity{true: 2000, false: 1000}[want == Hungry] {
			t.Fatalf("tick %d: taxes of %d", tick, taxes)
		}
		// Artisans and masters have no luxuries, so 10 workers do 10 labour, less what hunger costs.
		labour, err := g.e.labour(p)
		if err != nil || labour != map[bool]kernel.Quantity{true: 6000, false: 3000}[want == Hungry] {
			t.Fatalf("tick %d: labour %d, %v", tick, labour, err)
		}
		if tick%60 == 0 {
			g.govern(goodName)
		}
		if tick < death && p.population() != 10_000 {
			t.Fatalf("tick %d: somebody died too early", tick)
		}
	}
	// 5% die in every hour of starving, of each kind.
	if p.laborers != 5700 || p.artisans != 1900 || p.masters != 1900 {
		t.Fatalf("people = %+v after the first deaths", *p)
	}
	for range 60 {
		g.hour()
	}
	if p.population() < 1000 || p.population() > 1010 {
		t.Fatalf("%d people are left, want about 1000", p.population())
	}

	// Food for a few hours. One tick of it makes up for 4 of hunger.
	g.give(nation, "grain", 1_000_000)
	g.run()
	if g.hunger(capital) != Rioting {
		t.Fatalf("stage %d after a meal, want rioting", g.hunger(capital))
	}
	if labour, _ := g.e.labour(p); labour < 1000 {
		t.Errorf("fed people do only %d labour", labour)
	}
	ticks := 1
	for ; g.hunger(capital) == Rioting; ticks++ {
		g.run()
	}
	if ticks != 121 { // 720 - 4 × 121 = 236.
		t.Errorf("the riots went on for %d ticks, want 121", ticks)
	}
	for ; g.hunger(capital) == Hungry; ticks++ {
		g.run()
	}
	if ticks != death/4 {
		t.Errorf("recovered after %d ticks, want %d", ticks, death/4)
	}
	before := p.population()
	g.govern(goodName)
	g.give(nation, "grain", 1_000_000) // A surplus.
	g.govern(goodName)
	if p.population() <= before {
		t.Error("nobody is born after the famine")
	}
}

// A small shortage must be a small problem, or it would grow by itself.
func TestShortageIsShared(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	var other world.ProvinceID
	for p := range g.w.Provinces() {
		if p.Owner == nation && p.ID != capital {
			other = p.ID
		}
	}
	a, b := g.e.province(capital), g.e.province(other)
	a.laborers, b.laborers = 10_000, 5000
	g.give(nation, "fish", 1000)
	g.give(nation, "grain", 12_500) // 90% of what they need.
	g.run()
	for _, id := range []world.ProvinceID{capital, other} {
		if people := g.e.People(id); people.Unfed != 100 || people.Hunger != Hungry {
			t.Errorf("people = %+v, want 10%% unfed", people)
		}
	}
	if labour, _ := g.e.labour(a); labour != 9600 {
		t.Errorf("labour = %d, want 9600", labour)
	}
	a.hunger = 720
	g.e.rules.balance.bury(a)
	if a.laborers != 9950 {
		t.Errorf("%d people left, want 9950", a.laborers)
	}
}

func TestLuxuries(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.laborers, p.artisans, p.masters = 1000, 1000, 2000
	g.give(nation, "grain", 100_000)
	g.give(nation, "tea", 100)
	g.give(nation, "furniture", 700)
	for i, want := range []struct{ wanting, labour kernel.Quantity }{
		{0, 11_000}, {667, 6331}, {1000, 4000}, // 800 of 800 are left at first, then 200 of 600.
	} {
		if i == 1 {
			// 600 per tick: the first took 600 of 800.
			if left := g.has(nation, "tea") + g.has(nation, "furniture"); left != 200 {
				t.Fatalf("%d luxuries left, want 200", left)
			}
		}
		g.run()
		if labour, err := g.e.labour(p); p.wanting != want.wanting || labour != want.labour || err != nil {
			t.Errorf("tick %d: wanting %d and labour %d, want %+v", i+1, p.wanting, labour, want)
		}
	}
}

func TestTraining(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.laborers = 2500
	train := func(artisans, masters uint16) {
		if err := g.e.Train(g.l, nation, capital, artisans, masters); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(when string, want People) {
		t.Helper()
		got := g.e.People(capital)
		got.Unfed, got.Wanting, got.Hunger = 0, 0, 0
		if got != want {
			t.Errorf("%s: %+v, want %+v", when, got, want)
		}
	}
	g.give(nation, "grain", 1_000_000)
	train(5, 1)
	g.run()
	expect("without money", People{Laborers: 2500, TrainArtisans: 5, TrainMasters: 1})
	g.give(nation, Money, 10_000_000)
	g.give(nation, "paper", 6000)
	g.run() // The new artisan can go on to become a master at once.
	expect("with paper for both", People{Laborers: 1500, Masters: 1000, TrainArtisans: 4})
	if g.l.Flow(Training, "paper") != 6000 || g.l.Flow(Training, Money) != 400_000 {
		t.Error("the training was not paid")
	}
	g.give(nation, "paper", 100_000)
	p.hunger = 5
	g.run()
	expect("hungry", People{Laborers: 1500, Masters: 1000, TrainArtisans: 4})
	g.run() // Recovers in this tick.
	expect("fed again", People{Laborers: 500, Artisans: 1000, Masters: 1000, TrainArtisans: 3})
	g.run()
	expect("without a whole laborer", People{Laborers: 500, Artisans: 1000, Masters: 1000, TrainArtisans: 3})
	g.e.nation(nation).insolventSince = 300
	train(0, 1)
	if err := g.e.train(g.w, g.l); err != nil {
		t.Fatal(err)
	}
	expect("insolvent", People{Laborers: 500, Artisans: 1000, Masters: 1000, TrainMasters: 1})
	g.e.nation(nation).insolventSince = 0
	train(0, 0)
	g.run()
	expect("stopped", People{Laborers: 500, Artisans: 1000, Masters: 1000})

	// Free training takes nothing, and another owner starts without orders.
	g.e.rules.masterCost = []amount{{Money, 0}}
	train(3, 1)
	g.run()
	expect("free", People{Laborers: 500, Masters: 2000, TrainArtisans: 3})
	p.builder++
	g.run()
	expect("lost", People{Laborers: 500, Masters: 2000})
	if g.e.People(0) != (People{}) {
		t.Error("nowhere has people")
	}
}

func TestGrowthNeedsASurplus(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	n := g.e.nation(nation)
	for name, tt := range map[string]struct {
		before, after kernel.Quantity // The stock of food.
		hunger        uint16
		want          kernel.Quantity // Births among 100 units, of which 1% per year is 1785 per hour.
	}{
		"plenty":             {0, 1_000_000, 0, 1785},
		"a little":           {500, 60_500, 0, 1000}, // 60 food more in 60 ticks feed one.
		"none":               {500, 500, 0, 0},
		"less than before":   {500, 400, 0, 0},
		"plenty but no calm": {0, 1_000_000, 1, 0},
	} {
		p.laborers, p.hunger = 100_000, tt.hunger
		n.foodBefore = tt.before
		if left := g.has(nation, "grain"); left > 0 {
			mustMove(t, g.l, Transfer{NationAccount(nation), Outside, "grain", left, Consumption})
		}
		g.give(nation, "grain", tt.after)
		if err := g.e.grow(g.w, g.l); err != nil {
			t.Fatal(err)
		}
		if got := p.laborers - 100_000; got != tt.want || n.foodBefore != tt.after {
			t.Errorf("%s: %d births, want %d", name, got, tt.want)
		}
	}
	// In a match of 30 days a year is longer, so an hour has fewer births.
	g.e.ticksPerYear = monthYear
	p.laborers, p.hunger, n.foodBefore = 100_000, 0, 0
	g.give(nation, "fish", 1_000_000)
	if err := g.e.grow(g.w, g.l); err != nil || p.laborers != 100_416 {
		t.Errorf("%d births, %v, want 416", p.laborers-100_000, err)
	}
}

func TestPopulationRefusesOverflow(t *testing.T) {
	const most = kernel.Quantity(math.MaxInt64)
	for name, tt := range map[string]struct {
		prepare func(*game, world.NationID, *province)
		run     func(*game) error
	}{
		"food": {func(g *game, _ world.NationID, p *province) {
			p.laborers, g.e.rules.balance.foodPerPopulation = most, 2000
		}, func(g *game) error { return g.e.Run(g.w, g.l, 300) }},
		"luxuries": {func(g *game, _ world.NationID, p *province) {
			p.artisans, g.e.rules.balance.luxuriesPerArtisan = most, 2000
		}, func(g *game) error { return g.e.eat(g.w, g.l) }},
		"births": {func(g *game, _ world.NationID, p *province) {
			p.laborers, g.e.rules.balance.growthPercent = most, 1_000_000
		}, func(g *game) error { return g.e.Govern(g.w, g.l, goodName) }},
		"people": {func(g *game, id world.NationID, p *province) {
			p.laborers = most
			g.give(id, "grain", most)
		}, func(g *game) error { return g.e.grow(g.w, g.l) }},
	} {
		g := newLab(t)
		nation, capital := g.home("ming_china")
		tt.prepare(g, nation, g.e.province(capital))
		if err := tt.run(g); !errors.Is(err, kernel.ErrOverflow) {
			t.Errorf("%s: %v, want ErrOverflow", name, err)
		}
	}
}

func TestTrainingReportsABrokenLedger(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.laborers, p.newArtisans, p.builder = 1000, 1, nation
	g.give(nation, "grain", 1000)
	g.give(nation, Money, 5)
	g.e.rules.artisanCost = []amount{{Money, 5}, {Money, 5}} // Each can be paid, but not both.
	if err := g.e.Run(g.w, g.l, 300); !errors.Is(err, ErrInsufficient) {
		t.Errorf("Run() = %v, want ErrInsufficient", err)
	}
	p.queue, p.builder = []work{{id: 1, escrow: 99}}, nation+1
	if err := g.e.Train(g.l, nation, capital, 1, 1); !errors.Is(err, ErrInsufficient) {
		t.Errorf("Train() = %v, want ErrInsufficient", err)
	}
}

// Every nation must get through a day without orders: no hunger, no debt, and no more growth than its
// first farms can feed. The numbers in content/balance were chosen with this test.
func TestPassiveDay(t *testing.T) {
	for name, year := range map[string]int64{"7 days": weekYear, "30 days": monthYear} {
		t.Run(name, func(t *testing.T) {
			g := newGame(t, someSeed)
			g.e.ticksPerYear = year
			before := map[world.NationID]kernel.Quantity{}
			for n := range g.w.Nations() {
				before[n.ID] = g.people(n.ID)
			}
			for hour := range 24 {
				g.hour()
				for p := range g.w.Provinces() {
					if g.hunger(p.ID) != Fed {
						t.Fatalf("hour %d: %s is hungry", hour+1, p.Key)
					}
				}
				for n := range g.w.Nations() {
					if g.stage(n.ID) != Solvent {
						t.Fatalf("hour %d: %s is not solvent", hour+1, n.Key)
					}
				}
			}
			for n := range g.w.Nations() {
				var food kernel.Quantity
				for _, f := range g.e.rules.food {
					food += g.has(n.ID, f)
				}
				now, money := g.people(n.ID), g.has(n.ID, Money)
				t.Logf("%-22s people %6d to %6d, ducats %6d, food %6d, timber %5d", n.Key, before[n.ID], now,
					money/1000, food/1000, g.has(n.ID, "timber")/1000)
				if now <= before[n.ID] || now*100 > before[n.ID]*150 {
					t.Errorf("%s went from %d to %d people", n.Key, before[n.ID], now)
				}
				if money <= 2*g.e.rules.balance.startMoney || money > 50*g.e.rules.balance.startMoney {
					t.Errorf("%s has %d money", n.Key, money)
				}
			}
		})
	}
}
