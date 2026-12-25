package economy

import (
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// provincesOf returns the provinces of a nation other than its capital.
func (g *game) provincesOf(nation world.NationID, capital world.ProvinceID) (list []world.ProvinceID) {
	for p := range g.w.Provinces() {
		if p.Owner == nation && p.ID != capital {
			list = append(list, p.ID)
		}
	}
	return list
}

func (g *game) occupy(id world.ProvinceID, occupier world.NationID) {
	g.Helper()
	if err := g.w.Occupy(id, occupier, g.tick); err != nil {
		g.Fatal(err)
	}
}

// An occupied province gives its owner nothing and loses nothing: no goods are made, no tax is paid, no work goes
// on, and nobody is born, starves or rebels. It works again when the occupation ends.
func TestOccupiedProvinceRests(t *testing.T) {
	t.Parallel()
	g := newGame(t, someSeed)
	nation, capital := g.home("ming_china")
	enemy, _ := g.home("japan")
	for _, asset := range []Asset{Money, "lumber", "paper", "grain", "fish", "iron", "arms", "tools"} {
		g.give(nation, asset, 9_000_000)
	}
	var id world.ProvinceID
	for _, p := range g.provincesOf(nation, capital) {
		if len(g.e.Buildings(p)) > 0 {
			id = p
			break
		}
	}
	if id == 0 {
		t.Fatal("no province with a building")
	}
	for range 3 {
		g.run()
	}
	if err := g.e.Train(g.l, nation, id, 1, 0); err != nil {
		t.Fatal(err)
	}
	p := g.e.province(id)
	p.builder = nation
	p.queue = append(p.queue, work{building: building{kind: g.kind("fort")}, id: 1})
	p.lastWork = 1
	p.survey = survey{ordered: true}
	p.unrest = 30
	g.occupy(id, enemy)

	// The owner learns why nothing goes on.
	if r := g.report(nation, id); r.Queue[0].Wait != WaitForLiberation || r.Artisans.Wait != WaitForLiberation ||
		r.Masters.Wait != NoWait || r.Survey.Wait != WaitForLiberation {
		t.Errorf("the owner is told %+v", r)
	}

	people, work, unrest := g.e.People(id), p.queue[0], p.unrest
	bases := g.e.SupplyBases(g.w)
	if bases[id-1].Connected || bases[id-1].Port {
		t.Errorf("the occupied province is a base: %+v", bases[id-1])
	}
	for range 30 {
		g.run()
	}
	if err := g.e.grow(g.w, g.l); err != nil {
		t.Fatal(err)
	}
	g.check()
	if got := g.e.People(id); got != people || p.queue[0] != work || p.survey.escrow != 0 || p.survey.done != 0 {
		t.Errorf("the province changed: people %+v were %+v, work %+v, survey %+v", got, people, p.queue[0], p.survey)
	}
	for _, r := range p.runs {
		if r.level != 0 {
			t.Errorf("it produces: %+v", r)
		}
	}
	if rebels := g.e.Agitate(g.w); len(rebels) != 0 && rebels[0] == id || p.unrest != unrest {
		t.Errorf("unrest is %d, was %d, rebels %v", p.unrest, unrest, rebels)
	}
	for _, r := range g.e.Report(g.w, g.l, nation).Provinces {
		if r.ID == id && r.UnrestPerHour != 0 {
			t.Errorf("unrest moves by %d in an hour", r.UnrestPerHour)
		}
	}

	g.occupy(id, 0)
	g.run()
	if p.queue[0] == work || !g.e.SupplyBases(g.w)[id-1].Connected && bases[capital-1].Connected && g.e.links(g.w)[id-1] != NoLink {
		t.Errorf("it does not work again: %+v", p.queue[0])
	}
}

// Taxes of a nation are lower by what the occupied province paid, its seats serve nobody, and its roads and
// ports carry nothing.
func TestOccupationCostsIncome(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, capital := g.home("ming_china")
	enemy, _ := g.home("japan")
	id := g.provincesOf(nation, capital)[0]
	g.e.province(id).laborers = 10_000
	g.e.province(capital).laborers = 10_000
	g.e.province(id).buildings = []building{{kind: g.kind("governor_seat")}, {kind: g.kind("road")}}
	g.give(nation, Money, 1_000_000)
	g.give(nation, "grain", 1_000_000)
	measure := func() (taxes kernel.Quantity, seats, land int64) {
		t.Helper()
		before := g.l.Flow(Taxation, Money)
		g.run()
		governance, _ := g.e.administration(g.w)
		n, _ := g.e.position(nation)
		return g.l.Flow(Taxation, Money) - before, governance[n].Capacity, int64(g.e.nations[n].transport.Land)
	}
	taxes, seats, land := measure()
	g.occupy(id, enemy)
	lessTaxes, fewerSeats, lessLand := measure()
	if lessTaxes >= taxes || lessTaxes == 0 || fewerSeats >= seats || lessLand >= land {
		t.Errorf("taxes %d were %d, capacity %d was %d, land %d was %d", lessTaxes, taxes, fewerSeats, seats, lessLand, land)
	}
}

// A nation whose capital is occupied has no connections. The first province that is not occupied stands in for
// it, and if every one is, the first that the nation owns.
func TestOccupiedCapital(t *testing.T) {
	t.Parallel()
	g := newGame(t, someSeed)
	nation, capital := g.home("ming_china")
	enemy, _ := g.home("japan")
	n, _ := g.w.Nation(nation)
	rest := g.provincesOf(nation, capital)
	home := func() world.ProvinceID {
		g.e.links(g.w)
		return homeOf(g.e.network.nodes, n)
	}
	if home() != capital {
		t.Fatalf("home is %d", home())
	}
	g.occupy(capital, enemy)
	g.occupy(rest[0], enemy)
	first := home()
	if first == capital || first == rest[0] || first == 0 {
		t.Errorf("home is %d", first)
	}
	bases := g.e.SupplyBases(g.w)
	for p := range g.w.Provinces() {
		if p.Owner == nation && bases[p.ID-1].Connected != (p.ID == first) {
			t.Errorf("province %d: connected = %t", p.ID, bases[p.ID-1].Connected)
		}
	}
	for _, id := range rest {
		g.occupy(id, enemy)
	}
	if got := home(); got != min(capital, rest[0]) {
		t.Errorf("with everything occupied home is %d", got)
	}
	for _, id := range append(rest, capital) {
		if g.e.SupplyBases(g.w)[id-1].Connected {
			t.Errorf("province %d is a base", id)
		}
	}
	g.run()
}

func TestFortified(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	_, capital := g.home("ming_china")
	if g.e.Fortified(capital) || g.e.Fortified(60_000) {
		t.Error("fortified without a fort")
	}
	g.e.province(capital).buildings = []building{{kind: g.kind("road")}, {kind: g.kind("fort")}}
	if !g.e.Fortified(capital) {
		t.Error("the fort does not count")
	}
}
