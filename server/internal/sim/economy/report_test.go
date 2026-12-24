package economy

import (
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// report returns what a nation learns about one of its provinces.
func (g *game) report(nation world.NationID, id world.ProvinceID) ProvinceReport {
	g.Helper()
	for _, p := range g.e.Report(g.w, g.l, nation).Provinces {
		if p.ID == id {
			return p
		}
	}
	g.Fatalf("nation %d has no report about province %d", nation, id)
	return ProvinceReport{}
}

func TestReportOfANation(t *testing.T) {
	g := newGame(t, someSeed)
	nation, _ := g.home("ming_china")
	g.run()
	r := g.e.Report(g.w, g.l, nation)
	if r.Money != g.has(nation, Money) || r.Debt != 0 || r.Finances != g.e.Finances(g.l, nation) || r.BankruptAt != 0 {
		t.Errorf("finances = %+v", r)
	}
	stock := 0
	for _, a := range g.l.Assets() {
		if a != Money && g.has(nation, a) > 0 {
			if r.Stock[stock] != (Amount{a, g.has(nation, a)}) {
				t.Errorf("stock %d = %v", stock, r.Stock[stock])
			}
			stock++
		}
	}
	if len(r.Stock) != stock || !slices.Equal(r.Flows, g.l.LastFlows(nation)) || len(r.Flows) == 0 {
		t.Errorf("%d goods and %d flows", len(r.Stock), len(r.Flows))
	}
	var own, reported []world.ProvinceID
	for p := range g.w.Provinces() {
		if p.Owner == nation {
			own = append(own, p.ID)
		}
	}
	for _, p := range r.Provinces {
		reported = append(reported, p.ID)
	}
	if !slices.Equal(own, reported) || len(own) < 2 {
		t.Errorf("provinces %v, want %v", reported, own)
	}
	for _, nobody := range []world.NationID{0, 9999} {
		if r := g.e.Report(g.w, g.l, nobody); !reflect.DeepEqual(r, Report{}) {
			t.Errorf("nation %d has %+v", nobody, r)
		}
	}
}

func TestReportOfBuildings(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.buildings = []building{
		{kind: g.kind("grain_farm")},
		{kind: g.kind("port")},
		{kind: g.kind("sawmill")},
		{kind: g.kind("weaving_shop")},
		{kind: g.kind("logging_camp")},
	}
	for _, b := range g.report(nation, capital).Buildings {
		if !b.New || b.Limit != NoProduct || b.Level != 0 || b.Made != nil {
			t.Errorf("a building that has not run did %+v", b)
		}
	}
	// The farm takes 2 of the labour, the camp half of 2, and then none is left.
	p.laborers = 3000
	g.produce()
	r := g.report(nation, capital)
	want := []BuildingReport{
		{Building: Building{"grain_farm", "grain"}, Level: 1000, Limit: NoLimit, Made: []Amount{{"grain", 5000}}},
		{Building: Building{"port", ""}, Limit: NoProduct},
		{Building: Building{"sawmill", ""}, Limit: LackOfLabour},
		{Building: Building{"weaving_shop", ""}, Limit: LackOfLabour},
		{Building: Building{"logging_camp", "timber"}, Level: 500, Limit: LackOfLabour, Made: []Amount{{"timber", 2000}}},
	}
	if !reflect.DeepEqual(r.Buildings, want) || r.Labour != 3000 || r.LabourUsed != 3000 {
		t.Errorf("report = %+v\nwant %+v", r, want)
	}

	p.laborers = 20_000
	g.produce() // The timber is enough for the mill. No wool, cotton or anything else to weave.
	r = g.report(nation, capital)
	if mill := r.Buildings[2]; mill.Limit != NoLimit || mill.Level != 1000 || mill.Made[0] != (Amount{"lumber", 1000}) {
		t.Errorf("the mill did %+v", mill)
	}
	if shop := r.Buildings[3]; shop.Limit != LackOfInput || shop.Level != 0 || shop.Lacking != "wool" || shop.Made != nil {
		t.Errorf("the weavers did %+v", shop)
	}
	if r.LabourUsed != 5000 {
		t.Errorf("%d labour used, want 5000", r.LabourUsed)
	}
	g.give(nation, "wool", 1000)
	g.produce()
	if shop := g.report(nation, capital).Buildings[3]; shop.Limit != LackOfInput || shop.Level != 500 || shop.Lacking != "wool" {
		t.Errorf("with half of the wool the weavers did %+v", shop)
	}

	// Too little for any output is nothing.
	p.buildings, p.laborers = []building{{kind: g.kind("sawmill")}}, 1000
	mustMove(t, g.l, Transfer{NationAccount(nation), Outside, "timber", g.has(nation, "timber") - 1, Loss})
	g.produce()
	if mill := g.report(nation, capital).Buildings[0]; mill.Level != 0 || mill.Limit != LackOfInput || mill.Made != nil {
		t.Errorf("with a thousandth of a log the mill did %+v", mill)
	}
}

func TestReportOfLabour(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	*p = province{laborers: 2000, artisans: 1000, masters: 1000, unfed: 500, wanting: 1000, hunger: 1}
	r := g.report(nation, capital)
	all := *p
	all.unfed, all.wanting = 0, 0
	best, err := g.e.labour(&all)
	if err != nil {
		t.Fatal(err)
	}
	if r.Labour+r.LostToHunger+r.LostToWants != best || min(r.Labour, r.LostToHunger, r.LostToWants) <= 0 {
		t.Errorf("labour %d, lost %d and %d, of %d", r.Labour, r.LostToHunger, r.LostToWants, best)
	}
	if r.People != g.e.People(capital) || r.People.Hunger != Hungry {
		t.Errorf("people = %+v", r.People)
	}
}

func TestReportSaysWhyOrdersWait(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	g.queue(nation, capital, "grain_farm", "")
	g.queue(nation, capital, "logging_camp", "")
	p := g.e.province(capital)
	if err := g.e.Train(g.l, nation, capital, 2, 1); err != nil {
		t.Fatal(err)
	}
	g.give(nation, Money, 30_000)
	check := func(when string, wants ...Wait) ProvinceReport {
		t.Helper()
		r := g.report(nation, capital)
		if got := []Wait{r.Queue[0].Wait, r.Queue[1].Wait, r.Artisans.Wait, r.Masters.Wait}; !slices.Equal(got, wants) {
			t.Errorf("%s: waits %v, want %v", when, got, wants)
		}
		return r
	}
	r := check("no money", WaitForGoods, WaitForTurn, WaitForWorkers, WaitForWorkers)
	if !slices.Equal(r.Queue[0].Missing, []Amount{{Money, 50_000}, {"timber", 5000}}) || r.Queue[1].Missing != nil {
		t.Errorf("missing %v and %v", r.Queue[0].Missing, r.Queue[1].Missing)
	}
	if r.Slots != g.e.rules.balance.slots || r.FreeSlots != r.Slots-2 {
		t.Errorf("%d of %d slots free", r.FreeSlots, r.Slots)
	}

	p.laborers, p.hunger = 5000, 1
	check("hungry", WaitForGoods, WaitForTurn, WaitForFood, WaitForFood)
	p.hunger = 0
	r = check("no paper", WaitForGoods, WaitForTurn, WaitForGoods, WaitForWorkers)
	if !slices.ContainsFunc(r.Artisans.Missing, func(a Amount) bool { return a.Asset == "paper" }) {
		t.Errorf("training lacks %v", r.Artisans.Missing)
	}
	g.give(nation, Money, 1_000_000)
	g.give(nation, "paper", 90_000)
	g.give(nation, "timber", 5000)
	p.artisans = 1000
	check("all there", NoWait, NoWait+WaitForTurn, NoWait, NoWait)

	n := g.e.nation(nation)
	n.insolventSince = 600
	check("insolvent", WaitForCredit, WaitForTurn, WaitForCredit, WaitForCredit)
	if at := g.e.Report(g.w, g.l, nation).BankruptAt; at != 600+g.e.rules.balance.bankruptcy {
		t.Errorf("bankrupt at %d", at)
	}
	n.insolventSince = 0

	// What the report says about the next tick must come true.
	g.give(nation, "grain", 90_000)
	g.run()
	r = g.report(nation, capital)
	if r.Queue[0].Done != 1 || !r.Queue[0].Paid || r.People.TrainArtisans != 1 || r.People.TrainMasters != 0 {
		t.Errorf("after a tick: %+v", r)
	}
	if r.Masters.Wait != NoWait {
		t.Error("nobody is to be trained, but it waits")
	}
}

// What the old owner ordered and made is not the business of the new one.
func TestReportOfAConqueredProvince(t *testing.T) {
	g := newGame(t, someSeed)
	nation, capital := g.home("ming_china")
	venice, _ := g.home("venice")
	g.queue(nation, capital, "logging_camp", "")
	if err := g.e.Train(g.l, nation, capital, 9, 9); err != nil {
		t.Fatal(err)
	}
	g.run()
	if r := g.report(nation, capital); len(r.Queue) != 1 || r.Artisans.Wait == NoWait && r.People.TrainArtisans == 0 || r.Buildings[0].New {
		t.Fatalf("the owner sees %+v", r)
	}
	p := g.e.province(capital) // As if Venice had ordered and lost it.
	p.builder, p.worker = venice, venice
	r := g.report(nation, capital)
	if r.Queue != nil || r.People.TrainArtisans+r.People.TrainMasters != 0 || r.LabourUsed != 0 || r.Slots-r.FreeSlots != len(r.Buildings) {
		t.Errorf("the new owner sees orders: %+v", r)
	}
	for _, b := range r.Buildings {
		if !b.New || b.Made != nil {
			t.Errorf("the new owner sees that a building made %+v", b)
		}
	}
	// A new order is number 1, whatever the old owner did.
	p.lastWork = 77
	g.queue(nation, capital, "port", "")
	if ids := g.ids(capital); !slices.Equal(ids, []uint32{1}) {
		t.Errorf("the first order of the new owner has number %v", ids)
	}
}

// The choices must be exactly what the rules accept, in every province of every nation.
func TestCanBuildIsWhatIsAccepted(t *testing.T) {
	g := newGame(t, someSeed)
	deposits, hidden, locked := 0, 0, 0
	knows, _ := g.home("ming_china")
	g.learn(knows, "gunpowder", "porcelain")
	for d := range g.w.Deposits() {
		if d.Hidden {
			hidden++
		}
	}
	for n := range g.w.Nations() {
		for _, r := range g.e.Report(g.w, g.l, n.ID).Provinces {
			var want []Building
			for kind, rule := range g.e.nation(n.ID).rules.buildings {
				if rule.locked {
					locked++
					continue
				}
				for choice := range max(1, len(rule.options)) {
					if choice > 0 && !rule.extracts {
						break
					}
					site, ok := g.e.findSite(g.w, n.ID, r.ID, small[uint16](kind), small[uint8](choice))
					if !ok {
						continue
					}
					b := Building{Key: rule.key}
					if rule.extracts {
						b.Good = rule.options[choice].outputs[0].asset
					}
					want = append(want, b)
					if site != 0 {
						deposits++
					}
				}
			}
			if !slices.Equal(r.CanBuild, want) {
				t.Errorf("province %d can build %v, want %v", r.ID, r.CanBuild, want)
			}
		}
	}
	if deposits == 0 || hidden == 0 || locked == 0 {
		t.Errorf("%d visible deposits, %d hidden ones and %d locked buildings, so this proves little", deposits, hidden, locked)
	}
}

func TestValidateRuns(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.buildings = []building{{kind: g.kind("sawmill")}, {kind: g.kind("grain_farm")}, {kind: g.kind("port")}}
	g.produce()
	for name, damage := range map[string]func(*province){
		"work of nobody":   func(p *province) { p.worker = 0 },
		"too many":         func(p *province) { p.runs = append(p.runs, run{}) },
		"a port that runs": func(p *province) { p.runs[2].level = 1 },
		"unknown option":   func(p *province) { p.runs[0].option = 99 },
		"another good":     func(p *province) { p.runs[1].option = 1 },
		"more than all":    func(p *province) { p.runs[0].level = 1001 },
		"below zero":       func(p *province) { p.runs[0].level = -1 },
		"full for nothing": func(p *province) { p.runs[0] = run{limit: NoLimit} },
		"full and limited": func(p *province) { p.runs[0] = run{limit: LackOfLabour, level: kernel.One} },
		"unknown input":    func(p *province) { p.runs[0] = run{limit: LackOfInput, input: 9} },
		"sabotage at work": func(p *province) { p.runs[0] = run{limit: Sabotaged, level: 1} },
		"unknown limit":    func(p *province) { p.runs[0] = run{limit: 9} },
		"no limit":         func(p *province) { p.runs[0] = run{} },
	} {
		runs, worker := slices.Clone(p.runs), p.worker
		damage(p)
		if err := g.e.Validate(g.w, g.l); err == nil {
			t.Errorf("%s: accepted", name)
		}
		p.runs, p.worker = runs, worker
	}
	g.check()
	if p.worker != nation || len(p.runs) != 3 {
		t.Error("the test did not put the province back")
	}
}

func TestTrainingCosts(t *testing.T) {
	g := newLab(t)
	artisan, master := TrainingCosts(realContent())
	for i, cost := range [][]amount{g.e.rules.artisanCost, g.e.rules.masterCost} {
		var want []Amount
		for _, c := range cost {
			want = append(want, Amount{c.asset, c.amount})
		}
		if got := [][]Amount{artisan, master}[i]; !slices.Equal(got, want) || len(got) != 2 {
			t.Errorf("cost %d = %v, want %v", i, got, want)
		}
	}
}
