package economy

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// What a survey costs in the content: 100 ducats and 30 ticks.
const (
	surveyMoney = 100_000
	surveyTicks = 30
)

func (g *game) prospect(nation world.NationID, id world.ProvinceID) kernel.Result {
	g.Helper()
	result, err := g.e.ProspectProvince(g.l, nation, id)
	if err != nil {
		g.Fatal(err)
	}
	return result
}

// ticks runs economy ticks.
func (g *game) ticks(n int) {
	g.Helper()
	for range n {
		g.run()
	}
}

// hidden returns a province of a nation that has a hidden deposit, and that deposit.
func (g *game) hidden() (world.NationID, world.ProvinceID, world.Deposit) {
	g.Helper()
	for d := range g.w.Deposits() {
		p, _ := g.w.Province(g.w.Tile(d.Hex).Province)
		if d.Hidden && g.w.IsPlayer(p.Owner) {
			return p.Owner, p.ID, d
		}
	}
	g.Fatal("nobody has a hidden deposit")
	return 0, 0, world.Deposit{}
}

// another returns a nation that is not the one.
func (g *game) another(than world.NationID) world.NationID {
	g.Helper()
	for n := range g.w.Nations() {
		if n.ID != than {
			return n.ID
		}
	}
	g.Fatal("there is only one nation")
	return 0
}

func TestSurveyCost(t *testing.T) {
	cost, ticks := SurveyCost(realContent())
	if !slices.Equal(cost, []Amount{{Money, surveyMoney}}) || ticks != surveyTicks {
		t.Errorf("cost %v and %d ticks", cost, ticks)
	}
}

func TestSurveyWaitsPaysAndFinds(t *testing.T) {
	g := newLab(t)
	nation, id, deposit := g.hidden()
	if g.prospect(nation, id) != kernel.Accepted || !g.e.Prospecting(nation, id) {
		t.Fatal("the survey was not ordered")
	}
	if g.prospect(nation, id) != kernel.InvalidTarget {
		t.Error("two surveys of a province")
	}
	g.run()
	r := g.report(nation, id)
	want := []Amount{{Money, surveyMoney}}
	if r.Survey.Wait != WaitForGoods || !slices.Equal(r.Survey.Missing, want) || r.Survey.Done != 0 || r.Survey.Time != surveyTicks {
		t.Errorf("a survey that nobody can pay: %+v", r.Survey)
	}
	g.give(nation, Money, surveyMoney+5)
	g.ticks(surveyTicks - 1)
	r = g.report(nation, id)
	if r.Survey.Wait != NoWait || r.Survey.Done != surveyTicks-1 || g.has(nation, Money) != 5 {
		t.Errorf("a paid survey: %+v, %d money left", r.Survey, g.has(nation, Money))
	}
	if knows(r, deposit) {
		t.Error("the deposit shows before the survey ends")
	}
	g.check()
	g.run()
	r = g.report(nation, id)
	if !r.Survey.Finished || r.Survey.Ordered || !knows(r, deposit) || g.e.Prospecting(nation, id) {
		t.Errorf("after the survey: %+v, deposits %+v", r.Survey, r.Deposits)
	}
	if g.prospect(nation, id) != kernel.InvalidTarget {
		t.Error("the province can be surveyed again")
	}
	g.check()
}

// knows reports whether the report lists the deposit.
func knows(r ProvinceReport, d world.Deposit) bool {
	return slices.ContainsFunc(r.Deposits, func(seen DepositReport) bool { return seen.Hex == d.Hex && seen.Good == Asset(d.Good) })
}

func TestCancelledSurveyRefunds(t *testing.T) {
	g := newLab(t)
	nation, id, deposit := g.hidden()
	g.prospect(nation, id) // Cancelled before it is paid.
	if err := g.e.CancelProspecting(g.l, id); err != nil {
		t.Fatal(err)
	}
	g.give(nation, Money, surveyMoney)
	g.prospect(nation, id)
	g.ticks(7)
	before := g.e.Revision()
	if err := g.e.CancelProspecting(g.l, id); err != nil {
		t.Fatal(err)
	}
	// 23 of 30 ticks are not done: 76,666.6 rounded down.
	if g.has(nation, Money) != 76_666 || g.e.Prospecting(nation, id) || g.e.Revision() == before {
		t.Errorf("%d money back", g.has(nation, Money))
	}
	if knows(g.report(nation, id), deposit) {
		t.Error("a cancelled survey found something")
	}
	g.check()
}

func TestSurveyRestsWhileInsolvent(t *testing.T) {
	g := newLab(t)
	nation, id, _ := g.hidden()
	g.give(nation, Money, surveyMoney)
	g.prospect(nation, id)
	g.run()
	g.e.nation(nation).insolventSince = 1
	if err := g.e.prospect(g.w, g.l); err != nil {
		t.Fatal(err)
	}
	if r := g.report(nation, id); r.Survey.Wait != WaitForCredit || r.Survey.Done != 1 {
		t.Errorf("an insolvent nation: %+v", r.Survey)
	}
}

// A nation that lost the province gets its money back, and the new owner learns nothing.
func TestLostProvinceDropsTheSurvey(t *testing.T) {
	for _, command := range []bool{false, true} {
		g := newLab(t)
		nation, id, deposit := g.hidden()
		other := g.another(nation)
		g.give(other, Money, surveyMoney)
		g.prospect(nation, id)
		p := g.e.province(id)
		p.builder = other // As if the other nation had ordered it and lost the province.
		if g.e.Prospecting(nation, id) {
			t.Error("the new owner can cancel it")
		}
		p.survey = survey{ordered: true, done: 6, escrow: 1}
		g.e.lastEscrow = 1
		mustMove(t, g.l, Transfer{NationAccount(other), ConstructionAccount(1), Money, surveyMoney, Escrow})
		if r := g.report(nation, id); r.Survey.Ordered || r.Survey.Finished {
			t.Errorf("the new owner sees the survey: %+v", r.Survey)
		}
		if command {
			g.prospect(nation, id)
		} else {
			g.run()
		}
		if g.has(other, Money) != 80_000 || g.e.Prospecting(nation, id) != command || knows(g.report(nation, id), deposit) {
			t.Errorf("%d money back", g.has(other, Money))
		}
		g.check()
	}
}

// What a nation found stays its own: a later owner knows nothing, and it knows again if it gets the province
// back.
func TestFindingsBelongToTheNation(t *testing.T) {
	g := newLab(t)
	nation, id, deposit := g.hidden()
	other := g.another(nation)
	g.e.province(id).surveyedBy = []world.NationID{nation}
	if !knows(reportAs(g, nation, id), deposit) || knows(reportAs(g, other, id), deposit) {
		t.Error("the findings are not the nation's own")
	}
	// A later owner can survey it too, and then both know. The owner surveys, and the other has done so before.
	p := g.e.province(id)
	p.surveyedBy = []world.NationID{other}
	g.give(nation, Money, surveyMoney)
	g.prospect(nation, id)
	g.ticks(surveyTicks)
	want := []world.NationID{nation, other}
	slices.Sort(want)
	if !slices.Equal(p.surveyedBy, want) || !knows(g.report(nation, id), deposit) {
		t.Errorf("surveyed by %v", p.surveyedBy)
	}
	g.check()
}

// reportAs returns the report of a province as if a nation owned it.
func reportAs(g *game, nation world.NationID, id world.ProvinceID) ProvinceReport {
	g.Helper()
	var deposits []world.Deposit
	for d := range g.w.Deposits() {
		if g.w.Tile(d.Hex).Province == id {
			deposits = append(deposits, d)
		}
	}
	at, _ := g.w.Province(id)
	return g.e.reportProvince(g.l, nation, at, deposits)
}

func TestOwnerKnowsTheDepositUnderABuilding(t *testing.T) {
	g := newLab(t)
	nation, id, deposit := g.hidden()
	other := g.another(nation)
	mine := building{kind: g.kind("mine"), deposit: deposit.ID}
	for choice, o := range g.e.rules.buildings[mine.kind].options {
		if o.outputs[0].asset == Asset(deposit.Good) {
			mine.option = small[uint8](choice)
		}
	}
	g.e.province(id).buildings = []building{mine}
	r := reportAs(g, other, id)
	at := slices.IndexFunc(r.Deposits, func(d DepositReport) bool { return d.Hex == deposit.Hex })
	if at < 0 || !r.Deposits[at].Used || !r.Deposits[at].Hidden {
		t.Errorf("the deposit under a mine: %+v", r.Deposits)
	}
	if got := reportAs(g, nation, id); !knows(got, deposit) {
		t.Errorf("deposits %+v", got.Deposits)
	}
}

// A found deposit counts like any other: it can be built on, and until then nothing tells that it is there.
func TestFoundDepositHasRoomForOne(t *testing.T) {
	g := newLab(t)
	nation, id, deposit := g.hidden()
	offered := func() bool {
		return slices.Contains(g.report(nation, id).CanBuild, Building{Key: "mine", Good: Asset(deposit.Good)})
	}
	if offered() || g.order(nation, id, "mine", Asset(deposit.Good)) != kernel.InvalidTarget {
		t.Fatal("a mine on a deposit that nobody has found")
	}
	g.give(nation, Money, surveyMoney)
	g.prospect(nation, id)
	g.ticks(surveyTicks)
	if !offered() || g.order(nation, id, "mine", Asset(deposit.Good)) != kernel.Accepted {
		t.Fatal("the found deposit cannot be used")
	}
	r := g.report(nation, id)
	at := slices.IndexFunc(r.Deposits, func(d DepositReport) bool { return d.Hex == deposit.Hex })
	if at < 0 || !r.Deposits[at].Used {
		t.Errorf("a deposit with a mine in the queue: %+v", r.Deposits)
	}
}

func TestSurveyReportsABrokenLedger(t *testing.T) {
	for name, act := range map[string]func(*game, world.NationID, world.ProvinceID) error{
		"finish": func(g *game, _ world.NationID, id world.ProvinceID) error {
			g.e.province(id).survey.done = surveyTicks - 1
			return g.e.Run(g.w, g.l, 300)
		},
		"cancel": func(g *game, _ world.NationID, id world.ProvinceID) error { return g.e.CancelProspecting(g.l, id) },
		"lose": func(g *game, _ world.NationID, id world.ProvinceID) error {
			g.e.province(id).builder++
			return g.e.Run(g.w, g.l, 300)
		},
		"lose with a command": func(g *game, nation world.NationID, id world.ProvinceID) error {
			g.e.province(id).builder++
			_, err := g.e.ProspectProvince(g.l, nation, id)
			return err
		},
	} {
		g := newLab(t)
		nation, id, _ := g.hidden()
		g.give(nation, Money, surveyMoney)
		g.prospect(nation, id)
		g.run()
		mustMove(t, g.l, Transfer{ConstructionAccount(1), Outside, Money, 1, Construction})
		if err := act(g, nation, id); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestSavedSurveys(t *testing.T) {
	g := newLab(t)
	nation, id, _ := g.hidden()
	g.give(nation, Money, surveyMoney)
	g.prospect(nation, id)
	g.ticks(3)
	g.e.province(id).surveyedBy = []world.NationID{g.another(nation)}
	e, err := load(g.w, g.l, g.save())
	if err != nil {
		t.Fatal(err)
	}
	p, q := g.e.province(id), e.province(id)
	if p.survey != q.survey || !slices.Equal(p.surveyedBy, q.surveyedBy) {
		t.Errorf("loaded %+v %v, want %+v %v", q.survey, q.surveyedBy, p.survey, p.surveyedBy)
	}

	var sea world.ProvinceID
	for x := range g.w.Provinces() {
		if x.Sea {
			sea = x.ID
		}
	}
	for name, damage := range map[string]func(*province){
		"an unknown nation":  func(p *province) { p.surveyedBy = []world.NationID{999} },
		"twice":              func(p *province) { p.surveyedBy = []world.NationID{nation + 1, nation + 1} },
		"surveyed already":   func(p *province) { p.surveyedBy = []world.NationID{nation} },
		"work on nothing":    func(p *province) { p.survey.ordered = false },
		"nobody ordered":     func(p *province) { p.builder = 0 },
		"done":               func(p *province) { p.survey.done = surveyTicks },
		"less than none":     func(p *province) { p.survey.done = -1 },
		"work without money": func(p *province) { p.survey.escrow = 0 },
		"a future account":   func(p *province) { p.survey.escrow = 99 },
		"another account":    func(p *province) { p.survey.escrow = 0; p.survey.done = 0 },
	} {
		p := g.e.province(id)
		saved, surveyedBy := *p, slices.Clone(p.surveyedBy)
		damage(p)
		if err := g.e.Validate(g.w, g.l); err == nil {
			t.Errorf("%s: accepted", name)
		}
		*p = saved
		p.surveyedBy = surveyedBy
	}
	g.e.province(sea).surveyedBy = []world.NationID{nation}
	if err := g.e.Validate(g.w, g.l); err == nil {
		t.Error("a survey at sea: accepted")
	}
	g.e.province(sea).surveyedBy = nil
	g.check()

	// Two surveys cannot share an account, and it must hold the cost.
	for x := range g.w.Provinces() {
		if x.Owner == nation && x.ID != id {
			p := g.e.province(x.ID)
			p.builder, p.survey = nation, g.e.province(id).survey
			if err := g.e.Validate(g.w, g.l); err == nil {
				t.Error("a shared account: accepted")
			}
			p.survey = survey{}
			break
		}
	}
	mustMove(t, g.l, Transfer{ConstructionAccount(1), Outside, Money, 1, Construction})
	if err := g.e.Validate(g.w, g.l); err == nil {
		t.Error("a part of the cost: accepted")
	}
}
