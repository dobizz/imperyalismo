package economy

import (
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/effects"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// newRealm returns a lab in which the nation owns only its capital and the given provinces, and is as capable
// as the content says.
func newRealm(t *testing.T, key string, others ...world.ProvinceID) (g *game, nation world.NationID, capital world.ProvinceID) {
	t.Helper()
	g = newLab(t)
	g.e.rules.balance.capacityBase = 100
	nation, capital = g.home(key)
	var drop []world.ProvinceID
	for p := range g.w.Provinces() {
		if p.Owner != 0 && !p.Sea && p.ID != capital && !slices.Contains(others, p.ID) {
			drop = append(drop, p.ID)
		}
	}
	for _, id := range drop {
		g.own(id, 0)
	}
	for _, id := range others {
		g.own(id, nation)
	}
	return g, nation, capital
}

func (g *game) own(id world.ProvinceID, nation world.NationID) {
	g.Helper()
	if err := g.w.SetOwner(id, nation); err != nil {
		g.Fatal(err)
	}
}

// crowd gives a province so many units of laborers that it adds the load to its owner, beside its other parts.
func (g *game) crowd(id world.ProvinceID, owner world.NationID, load int64) {
	g.Helper()
	g.e.links(g.w)
	p := g.e.province(id)
	p.laborers = 0
	rest := load - g.e.load(owner, id).Total()
	if rest < 0 {
		g.Fatalf("a load of %d is too little", load)
	}
	p.laborers = kernel.Quantity(rest) * kernel.One
}

// These are the rows of the table in the Governance section of docs/design/gameplay.md.
func TestGovernanceTable(t *testing.T) {
	const port, road, pikemen = "port", "road", "pikemen"
	for _, row := range []struct {
		name                                  string
		load                                  int64 // With a capacity of 100.
		overextension, tax, unrest, army      int64
		taxes, upkeepOfTheArmy, upkeepOfBuilt int64 // Per economy tick. Unit and building upkeep are below.
	}{
		{name: "0%", load: 100, tax: 100, army: 100},
		{name: "25%", load: 125, overextension: 25, tax: 75, unrest: 2, army: 112},
		{name: "50%", load: 150, overextension: 50, tax: 50, unrest: 5, army: 125},
		{name: "80%", load: 180, overextension: 80, tax: 20, unrest: 8, army: 140},
		{name: "more than 80%", load: 300, overextension: 200, tax: 20, unrest: 20, army: 200},
	} {
		t.Run(row.name, func(t *testing.T) {
			g, nation, capital := newRealm(t, "ming_china")
			p := g.e.province(capital)
			p.buildings = []building{{kind: g.kind(port)}, {kind: g.kind(road)}}
			g.crowd(capital, nation, row.load)
			town, _ := g.w.Town(1)
			if _, err := g.w.AddUnit(nation, pikemen, town.Hex); err != nil {
				t.Fatal(err)
			}
			got := g.e.Governance(g.w, nation)
			want := Governance{
				Load: row.load, Capacity: 100, Overextension: row.overextension, TaxEfficiency: row.tax, ArmyUpkeep: row.army,
			}
			if got != want {
				t.Errorf("Governance() = %+v, want %+v", got, want)
			}
			if rate := g.e.nation(nation).rules.balance.unrestRate(got); rate != row.unrest {
				t.Errorf("unrest rises by %d, want %d", rate, row.unrest)
			}

			g.give(nation, Money, 1_000_000)
			if err := g.e.settle(g.w, g.l, 300); err != nil {
				t.Fatal(err)
			}
			taxes := p.population() / kernel.One * 200 * kernel.Quantity(row.tax) / 100
			if got := g.l.Flow(Taxation, Money); got != taxes {
				t.Errorf("taxes of %d, want %d", got, taxes)
			}
			// The army pays more, rounded against the nation, and buildings what they always do.
			unit, _ := realContent().Units.Get(pikemen)
			army := (kernel.Quantity(unit.Upkeep)*kernel.Quantity(row.army) + 99) / 100
			built := g.e.rules.buildings[g.kind(port)].upkeep + g.e.rules.buildings[g.kind(road)].upkeep
			if got := g.l.Flow(Upkeep, Money); got != army+built {
				t.Errorf("upkeep of %d, want %d", got, army+built)
			}

			g.e.Agitate(g.w)
			if got := g.e.Unrest(capital); got != int(row.unrest) {
				t.Errorf("unrest after an hour = %d, want %d", got, row.unrest)
			}
			g.check()
		})
	}
}

// Hunger and overextension both take taxes, one after the other.
func TestRiotingAndOverextendedProvincesPayOnBothAccounts(t *testing.T) {
	g, nation, capital := newRealm(t, "ming_china")
	g.crowd(capital, nation, 150)
	g.e.province(capital).hunger = 300
	if err := g.e.settle(g.w, g.l, 300); err != nil {
		t.Fatal(err)
	}
	// Population 140 at 0.2 ducats is 28, half for the riots and half of that for the administration.
	if got := g.l.Flow(Taxation, Money); got != 7000 {
		t.Errorf("taxes of %d, want 7000", got)
	}
}

func TestJudgeKeepsInRange(t *testing.T) {
	b := &newLab(t).e.rules.balance
	for load, want := range map[int64]int64{0: 0, 1 << 62: mostOverextension, 100_000_000: mostOverextension} {
		if got := b.judge(load, 1).Overextension; got != want {
			t.Errorf("judge(%d, 1) = %d%%, want %d%%", load, got, want)
		}
	}
	if up, err := scaleUp(1, 112); up != 2 || err != nil {
		t.Errorf("scaleUp(1, 112) = %d, %v", up, err)
	}
	if _, err := scaleUp(1<<62, 300); err == nil {
		t.Error("no overflow")
	}
}

// landOf returns the provinces of a nation besides its capital.
func (g *game) landOf(nation world.NationID, capital world.ProvinceID) (list []world.ProvinceID) {
	for p := range g.w.Provinces() {
		if p.Owner == nation && p.ID != capital {
			list = append(list, p.ID)
		}
	}
	return list
}

// path returns a province next to the capital and one next to that, both on land.
func path(g *game, capital world.ProvinceID) (near, far world.ProvinceID) {
	g.Helper()
	for _, near := range g.e.LandNeighbours(capital) {
		for _, far := range g.e.LandNeighbours(near) {
			if far != capital && !slices.Contains(g.e.LandNeighbours(capital), far) {
				return near, far
			}
		}
	}
	g.Fatal("no path")
	return 0, 0
}

func (g *game) hexes(a, b world.ProvinceID) int64 {
	return int64(g.e.rules.routes.towns[a-1].Distance(g.e.rules.routes.towns[b-1]))
}

func TestLoadByItsParts(t *testing.T) {
	probe := newLab(t)
	_, capital := probe.home("ming_china")
	near, far := path(probe, capital)
	g, nation, _ := newRealm(t, "ming_china", near, far)
	road := []building{{kind: g.kind("road")}}
	g.e.province(near).buildings, g.e.province(far).buildings = road, road
	g.e.province(far).laborers = 7999
	load := func(id world.ProvinceID) Load {
		t.Helper()
		_, loads := g.e.administration(g.w)
		return loads[id-1]
	}
	foreign := func(id world.ProvinceID) int64 {
		if g.e.accepts(nation, id) {
			return 0
		}
		return 5
	}
	if got, want := load(far), (Load{
		Base: 10, Population: 7, Distance: (g.hexes(capital, near) + g.hexes(near, far)) / 5, Culture: foreign(far),
	}); got != want {
		t.Errorf("along the road: %+v, want %+v", got, want)
	}
	// Without a road it is measured in a straight line.
	g.e.province(near).buildings = nil
	if got, want := load(far).Distance, g.hexes(capital, far)/5; got != want {
		t.Errorf("cut off: %d, want %d", got, want)
	}
	// A nation without its capital measures from the first of its provinces.
	g.own(capital, 0)
	first := min(near, far)
	for _, id := range []world.ProvinceID{near, far} {
		if got, want := load(id).Distance, g.hexes(first, id)/5; got != want {
			t.Errorf("without a capital: %d, want %d", got, want)
		}
	}
	g.e.province(far).acquired = 1
	if got := load(far); got.New != 10 || got.Total() != got.Base+got.Population+got.Distance+10+got.Culture {
		t.Errorf("a new province: %+v", got)
	}
}

// A sea stretch counts half of its length.
func TestLoadOverSea(t *testing.T) {
	g := newGame(t, someSeed)
	nation, capital := g.home("venice")
	links := g.e.links(g.w)
	found := 0
	for _, id := range g.landOf(nation, capital) {
		if links[id-1] != BySea {
			continue
		}
		found++
		sea := int64(g.e.rules.routes.overSea(capital, []world.ProvinceID{id})[id-1])
		if sea == 0 || g.e.network.lengths[id-1] > sea*50 {
			t.Errorf("province %d: %d hundredths for %d hexes of sea", id, g.e.network.lengths[id-1], sea)
		}
	}
	if found == 0 {
		t.Fatal("no province by sea")
	}
}

// A search ends with the last province that it was asked for. What it says must not depend on what was asked before.
func TestOverSeaStopsEarly(t *testing.T) {
	t.Parallel()
	g := newGame(t, someSeed)
	_, capital := g.home("venice")
	var all []world.ProvinceID
	for p := range g.w.Provinces() {
		if !p.Sea && p.ID != capital {
			all = append(all, p.ID)
		}
	}
	whole := newRoutes(g.w, len(g.e.provinces))
	want := whole.overSea(capital, all)
	step := newRoutes(g.w, len(g.e.provinces))
	reached, inland := 0, 0
	for i := 0; i < len(all); i += 9 {
		id := all[i]
		got := step.overSea(capital, []world.ProvinceID{id})[id-1]
		if got != want[id-1] || (got > 0) != step.shareWater(capital, id) {
			t.Errorf("province %d is %d hexes away, want %d", id, got, want[id-1])
		}
		if got > 0 {
			reached++
		} else {
			inland++
		}
	}
	if reached == 0 || inland == 0 {
		t.Errorf("%d provinces by sea and %d without", reached, inland)
	}
	near := all[0]
	for _, id := range all {
		if want[id-1] > 0 && (want[near-1] == 0 || want[id-1] < want[near-1]) {
			near = id
		}
	}
	short := newRoutes(g.w, len(g.e.provinces))
	if furthest := slices.Max(short.overSea(capital, []world.ProvinceID{near})); furthest != want[near-1] {
		t.Errorf("it went on to a province %d hexes away for one at %d", furthest, want[near-1])
	}
}

// A nation that starts with more than it can govern gets seats for it, and keeps a free slot everywhere.
func TestStartNeedsNoMoreThanItGoverns(t *testing.T) {
	g := newGame(t, someSeed)
	seat := g.kind("governor_seat")
	seated := 0
	for n := range g.w.Nations() {
		got := g.e.Governance(g.w, n.ID)
		if got.Overextension != 0 || got.Load > got.Capacity {
			t.Errorf("%s: %+v", n.Key, got)
		}
		seats := 0
		for _, id := range ownedBy(g.w, n) {
			p := g.e.province(id)
			if len(p.buildings) >= 8 {
				t.Errorf("%s: no free slot in province %d", n.Key, id)
			}
			for _, b := range p.buildings {
				if b.kind == seat {
					seats++
				}
			}
		}
		if seats > 0 && got.Load <= got.Capacity-25 {
			t.Errorf("%s: a seat too many: %+v", n.Key, got)
		}
		seated += seats
	}
	if seated == 0 {
		t.Error("no seats at all")
	}
}

// With too little room, the seats take the last slots too.
func TestStartSeatsFillWhatIsLeft(t *testing.T) {
	g, nation, capital := newRealm(t, "ming_china")
	p := g.e.province(capital)
	p.laborers = 1_000_000
	p.buildings = slices.Repeat([]building{{kind: g.kind("road")}}, 5)
	n, _ := g.w.Nation(nation)
	g.e.startSeats(g.w, n)
	if len(p.buildings) != 8 {
		t.Errorf("%d buildings", len(p.buildings))
	}
	// Without the content of a seat, or a way to build one, nothing happens.
	seat := g.kind("governor_seat")
	p.buildings = nil
	g.e.nation(nation).rules.buildings[seat].locked = true
	g.e.startSeats(g.w, n)
	g.e.rules.buildings[seat].governor = false
	g.e.startSeats(g.w, n)
	if len(p.buildings) != 0 {
		t.Errorf("%d buildings", len(p.buildings))
	}
}

func TestTechnologyRaisesTheCapacity(t *testing.T) {
	g, nation, capital := newRealm(t, "austria")
	g.e.province(capital).buildings = []building{{kind: g.kind("governor_seat")}}
	before := g.e.Governance(g.w, nation).Capacity
	austria, _ := realContent().Nations.Get("austria")
	g.e.SetEffects(nation, effects.New(realContent(), realContent().StartingTechs(austria)))
	if after := g.e.Governance(g.w, nation).Capacity; before != 125 || after != 140 {
		t.Errorf("capacity %d, then %d, want 125 and 140", before, after)
	}
}

func TestUnrestRisesAndFalls(t *testing.T) {
	g, nation, capital := newRealm(t, "ming_china")
	g.crowd(capital, nation, 150) // +5 an hour.
	g.e.province(capital).unrest = 90
	for _, want := range []int{95, 99, 99} { // The capital never rebels.
		if rebels := g.e.Agitate(g.w); len(rebels) != 0 || g.e.Unrest(capital) != want {
			t.Fatalf("unrest %d and rebels %v, want %d", g.e.Unrest(capital), rebels, want)
		}
	}
	g.crowd(capital, nation, 100) // Nothing raises it.
	g.e.province(capital).unrest = 7
	for _, want := range []int{2, 0, 0} {
		if g.e.Agitate(g.w); g.e.Unrest(capital) != want {
			t.Fatalf("unrest %d, want %d", g.e.Unrest(capital), want)
		}
	}
	// A bankrupt nation is left alone.
	g.e.province(capital).unrest = 7
	g.e.nation(nation).bankrupt = true
	if g.e.Agitate(g.w); g.e.Unrest(capital) != 7 {
		t.Errorf("unrest %d", g.e.Unrest(capital))
	}
	if g.e.Unrest(0) != 0 || g.e.Governance(g.w, 99) != (Governance{}) {
		t.Error("nothing is not nothing")
	}
}

// A province rebels at the hour at which its unrest reaches 100, one at a time, the one with the greatest load
// first, and of equal ones that with the lowest ID.
func TestRebellion(t *testing.T) {
	probe := newLab(t)
	nationID, capital := probe.home("ming_china")
	land := probe.landOf(nationID, capital)[:3]
	g, nation, _ := newRealm(t, "ming_china", land...)
	g.crowd(capital, nation, 60)
	for _, id := range land {
		g.crowd(id, nation, 50)
	}
	g.crowd(land[1], nation, 60)
	g.crowd(capital, nation, 60) // Load 220, 120% overextension: 12 an hour.
	for _, id := range append([]world.ProvinceID{capital}, land...) {
		g.e.province(id).unrest = 100 - 3*12 // Three hours to go.
	}
	for range 2 {
		if rebels := g.e.Agitate(g.w); len(rebels) != 0 {
			t.Fatalf("too early: %v", rebels)
		}
	}
	rebels := g.e.Agitate(g.w)
	if !slices.Equal(rebels, []world.ProvinceID{land[1]}) { // The greatest load.
		t.Fatalf("rebels = %v, want %v", rebels, land[1])
	}
	for _, id := range land {
		if g.e.Unrest(id) != 99 {
			t.Errorf("province %d holds %d", id, g.e.Unrest(id))
		}
	}
	// The others wait until the next hour. Without the one that left the load is 160, so 6 an hour.
	if err := g.e.HandOver(g.l, land[1], 0, 1); err != nil {
		t.Fatal(err)
	}
	g.own(land[1], 0)
	if rebels := g.e.Agitate(g.w); !slices.Equal(rebels, []world.ProvinceID{min(land[0], land[2])}) {
		t.Fatalf("rebels = %v", rebels)
	}
}

func TestHandOver(t *testing.T) {
	probe := newLab(t)
	ming, capital := probe.home("ming_china")
	land := probe.landOf(ming, capital)[0]
	g, nation, _ := newRealm(t, "ming_china", land)
	other, _ := g.home("japan")
	p := g.e.province(land)
	p.laborers, p.hunger, p.unfed, p.wanting = 9000, 5, 500, 500
	p.runs, p.worker = []run{{}}, nation
	p.buildings = []building{{kind: g.kind("road")}}
	g.give(nation, Money, 10_000_000)
	g.give(nation, "timber", 100_000)
	g.queue(nation, land, "logging_camp", "")
	g.queue(nation, land, "fort", "")
	if _, err := g.e.ProspectProvince(g.l, nation, land); err != nil {
		t.Fatal(err)
	}
	if err := g.e.Train(g.l, nation, land, 1, 0); err != nil {
		t.Fatal(err)
	}
	g.run()
	p.unrest = 50
	money := g.has(nation, Money)
	if err := g.e.HandOver(g.l, land, other, 900); err != nil {
		t.Fatal(err)
	}
	g.own(land, other)
	if g.has(nation, Money) <= money || len(p.queue) != 0 || p.survey != (survey{}) || p.newArtisans != 0 || p.lastWork != 0 {
		t.Errorf("orders remain, or no refund: %+v", p)
	}
	if p.unrest != 0 || p.acquired != 900 || p.builder != 0 || p.runs != nil || p.hunger == 0 || len(p.buildings) == 0 {
		t.Errorf("the province is %+v", p)
	}
	g.check()
	// A province that was got a day ago is not new any more.
	day := kernel.Tick(24 * kernel.Governance)
	g.e.settleIn(899 + day)
	if p.acquired == 0 {
		t.Error("settled in too early")
	}
	g.e.settleIn(900 + day)
	if p.acquired != 0 {
		t.Error("still new")
	}
	// Nobody has to feed a province without an owner.
	if err := g.e.HandOver(g.l, land, 0, 900); err != nil {
		t.Fatal(err)
	}
	g.own(land, 0)
	if p.hunger != 0 || p.unfed != 0 || p.wanting != 0 || p.acquired != 0 || p.laborers == 0 {
		t.Errorf("the province is %+v", p)
	}
	g.check()
}

func TestSetUnrest(t *testing.T) {
	g := newLab(t)
	_, capital := g.home("ming_china")
	before := g.e.Revision()
	for set, want := range map[int]int{-1: 0, 40: 40, 1000: 99} {
		if !g.e.SetUnrest(g.w, capital, set) || g.e.Unrest(capital) != want {
			t.Errorf("SetUnrest(%d) leaves %d, want %d", set, g.e.Unrest(capital), want)
		}
	}
	if g.e.Revision() == before {
		t.Error("not noted")
	}
	if g.e.SetUnrest(g.w, 0, 1) {
		t.Error("no province has unrest")
	}
}

func TestGovernanceIsSavedAndChecked(t *testing.T) {
	g := newGame(t, someSeed)
	_, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.unrest, p.acquired = 42, 300
	read, err := New(g.w)
	if err != nil {
		t.Fatal(err)
	}
	old := encodeGovernance(t, g.e)
	if _, err := kernel.DecodeState(old, governanceState{read}); err != nil {
		t.Fatal(err)
	}
	if got := read.province(capital); got.unrest != 42 || got.acquired != 300 {
		t.Errorf("read %+v", got)
	}
	g.check()
	for name, damage := range map[string]func(p *province){
		"a rebellion that did not happen": func(p *province) { p.unrest = 100 },
		"a time before the match":         func(p *province) { p.acquired = -1 },
		"unrest of nobody":                func(p *province) { p.unrest = 1 },
		"a new province of nobody":        func(p *province) { p.acquired = 1 },
	} {
		g := newGame(t, someSeed)
		id := capital
		if name == "unrest of nobody" || name == "a new province of nobody" {
			for at := range g.w.Provinces() {
				if !at.Sea && at.Owner == 0 {
					id = at.ID
				}
			}
		}
		damage(g.e.province(id))
		if err := g.e.Validate(g.w, g.l); !errors.Is(err, ErrState) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type governanceState struct{ e *Economy }

func (s governanceState) State(c *kernel.Coder) { s.e.StateGovernance(c) }

func encodeGovernance(t *testing.T, e *Economy) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), governanceState{e})
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestReportTellsTheGovernance(t *testing.T) {
	g, nation, capital := newRealm(t, "ming_china")
	g.crowd(capital, nation, 150)
	g.e.province(capital).unrest = 3
	r := g.e.Report(g.w, g.l, nation)
	if r.Governance.Overextension != 50 || len(r.Provinces) != 1 {
		t.Fatalf("report = %+v", r.Governance)
	}
	if p := r.Provinces[0]; p.Unrest != 3 || p.UnrestPerHour != 5 || p.Load.Total() != 150 {
		t.Errorf("province = %+v", p)
	}
	g.crowd(capital, nation, 100)
	if p := g.e.Report(g.w, g.l, nation).Provinces[0]; p.UnrestPerHour != -3 {
		t.Errorf("it falls by %d", p.UnrestPerHour)
	}
}
