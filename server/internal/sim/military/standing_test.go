package military

import (
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func TestMuster(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, capital := g.home("ming_china")
	japan, _ := g.home("japan")
	look := func(unit string) Muster { return g.m.Muster(g.e, nation, capital, unit) }
	price := []economy.Amount{{Asset: economy.Money, Amount: 60_000}, {Asset: "arms", Amount: 1000}}

	got := look("pikemen")
	if got.Waiting != 0 || got.Room != g.m.rules.queueLimit || got.Hands != 0 || got.Inland || got.Locked || !slices.Equal(got.Cost, price) {
		t.Errorf("an empty queue: %+v", got)
	}
	// 1000 people always stay, and each unit takes 1000.
	g.settle(capital, 4999)
	if got = look("pikemen"); got.Hands != 3 {
		t.Errorf("hands for %d, want 3", got.Hands)
	}
	g.recruit(nation, capital, "pikemen")
	g.recruit(nation, capital, "archers")
	g.recruit(nation, capital, "pikemen")
	got = look("pikemen")
	if got.Waiting != 2 || got.Room != g.m.rules.queueLimit-3 || got.Hands != 0 {
		t.Errorf("a queue of three: %+v", got)
	}
	if got.First.Paid || got.First.Ruled || !got.First.Manned || !slices.Equal(got.First.Cost, price) {
		t.Errorf("the first entry: %+v", got.First)
	}
	// Once it is paid, its people have left the province.
	g.give(nation, economy.Money, 60_000)
	g.give(nation, "arms", 1000)
	g.train()
	if got = look("archers"); !got.First.Paid || got.Waiting != 1 || got.Hands != 0 {
		t.Errorf("after the first is paid: %+v", got)
	}
	g.settle(capital, 1_000_000)
	if got = look("archers"); got.Hands != got.Room {
		t.Errorf("hands for %d of %d", got.Hands, got.Room)
	}
	// Another owner does not see what the last one ordered.
	g.conquer(capital, japan)
	if got := g.m.Muster(g.e, japan, capital, "pikemen"); got.Waiting != 0 || got.Room != g.m.rules.queueLimit || got.First.Cost != nil {
		t.Errorf("after a conquest: %+v", got)
	}

	if !look("knights").Locked || !g.m.Muster(g.e, nation, 0, "pikemen").Locked {
		t.Error("a unit or province that does not exist can be recruited")
	}
	inland := world.ProvinceID(0)
	for p := range g.w.Provinces() {
		if !p.Sea && !g.m.Harbour(p.ID) {
			inland = p.ID
		}
	}
	if !g.m.Muster(g.e, nation, inland, "galleys").Inland || g.m.Muster(g.e, nation, inland, "pikemen").Inland {
		t.Error("ships need a coast, and only ships")
	}
}

// The reserves bind what a rule ordered, and nothing else.
func TestReservesBindRuledRecruits(t *testing.T) {
	t.Parallel()
	g := newLab(t)
	nation, capital := g.home("ming_china")
	reserve := kernel.Quantity(1000)
	g.e.Keep(func(_ world.NationID, asset economy.Asset) kernel.Quantity {
		if asset == "arms" {
			return reserve
		}
		return 0
	})
	g.settle(capital, 10_000)
	g.give(nation, economy.Money, 1_000_000)
	g.give(nation, "arms", 1900)
	revision := g.m.Revision()
	g.recruit(nation, capital, "pikemen")
	g.m.BindRecruit(capital)
	if g.m.Revision() == revision || !g.m.Muster(g.e, nation, capital, "pikemen").First.Ruled {
		t.Error("nobody can tell that a rule ordered it")
	}
	want := []economy.Amount{{Asset: economy.Money, Amount: 60_000}, {Asset: "arms", Amount: 1000}}
	if got := g.m.Commit(g.w, nation, nil); !slices.Equal(got, want) {
		t.Errorf("committed %v, want %v", got, want)
	}
	// Another one of the player's own commits nothing.
	g.recruit(nation, capital, "pikemen")
	if got := g.m.Commit(g.w, nation, []economy.Amount{{Asset: "arms", Amount: 5}}); got[len(got)-1].Amount != 1005 {
		t.Errorf("committed %v", got)
	}
	g.train()
	if r := g.reported(nation, capital)[0]; r.Paid || r.Wait != economy.WaitForGoods ||
		!slices.Equal(r.Missing, []economy.Amount{{Asset: "arms", Amount: 100}}) {
		t.Errorf("below the reserve: %+v", r)
	}
	g.give(nation, "arms", 100)
	if r := g.reported(nation, capital)[0]; r.Wait != economy.NoWait || r.Missing != nil {
		t.Errorf("with enough: %+v", r)
	}
	g.train()
	if r := g.reported(nation, capital)[0]; !r.Paid || g.has(nation, "arms") != reserve || len(g.m.Commit(g.w, nation, nil)) != 0 {
		t.Errorf("not paid: %+v", r)
	}
	// The player's own takes from the reserve.
	for range 15 {
		g.train()
	}
	if len(g.units()) != 1 || !g.reported(nation, capital)[0].Paid || g.has(nation, "arms") != 0 {
		t.Errorf("%d units, %d arms", len(g.units()), g.has(nation, "arms"))
	}
}

type ruledOnly struct{ m *Military }

func (r ruledOnly) State(c *kernel.Coder) { r.m.StateRuled(c) }

func TestRuledRecruitsAreSaved(t *testing.T) {
	t.Parallel()
	build := func() *game {
		g := newLab(t)
		nation, capital := g.home("ming_china")
		for range 3 {
			g.recruit(nation, capital, "pikemen")
		}
		return g
	}
	g, read := build(), build()
	_, capital := g.home("ming_china")
	g.m.province(capital).queue[1].ruled = true
	loop, err := kernel.NewLoop([]byte(someSeed), ruledOnly{g.m})
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.DecodeState(data, ruledOnly{read.m}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(read.m.province(capital).queue, g.m.province(capital).queue) {
		t.Errorf("read %+v", read.m.province(capital).queue)
	}
}

func TestGarrisons(t *testing.T) {
	t.Parallel()
	p := newPort(t)
	here := p.w.Tile(p.land).Province
	pike := p.add(p.france, "pikemen", p.land)
	p.add(p.france, "pikemen", p.land)
	p.add(p.england, "pikemen", p.land)
	ship := p.add(p.france, "galleys", p.sea)
	p.add(p.france, "galleys", p.offshore(2))
	count := func(nation world.NationID, unit string) int { return Garrisons(p.w)[Post{nation, here, unit}] }
	if a, b, c := count(p.france, "pikemen"), count(p.england, "pikemen"), count(p.france, "galleys"); a != 2 || b != 1 || c != 1 {
		t.Errorf("%d and %d pikemen, %d galleys", a, b, c)
	}
	// Aboard a ship at the coast it still counts, once for each province there.
	p.load(ship, pike)
	if count(p.france, "pikemen") != 2 {
		t.Error("a unit aboard at the coast does not count")
	}
	total := 0
	for post, n := range Garrisons(p.w) {
		if post.Unit == "galleys" {
			total += n
		}
	}
	coasts := map[world.ProvinceID]bool{}
	for _, h := range p.sea.Neighbours() {
		if at := p.w.Tile(h); !at.Terrain.IsSea() {
			coasts[at.Province] = true
		}
	}
	if total != len(coasts) {
		t.Errorf("a ship counts %d times by %d provinces", total, len(coasts))
	}
}

func TestBorders(t *testing.T) {
	t.Parallel()
	f := newField(t)
	for p := range f.w.Provinces() {
		if !p.Sea {
			f.conquer(p.ID, 0)
		}
	}
	home := f.w.Tile(f.centre).Province
	next := f.m.rules.touching[home-1]
	if len(next) < 2 {
		t.Fatalf("province %d touches %v", home, next)
	}
	for _, id := range next {
		if !slices.Contains(f.m.rules.touching[id-1], home) {
			t.Errorf("%d touches %d, but not the other way round", home, id)
		}
	}
	f.conquer(home, f.france)
	f.conquer(next[0], f.france)
	sight := f.sight()
	borders := func(want ...world.ProvinceID) {
		t.Helper()
		slices.Sort(want)
		if got := f.m.Borders(f.w, sight, f.france); !slices.Equal(got, want) {
			t.Errorf("borders %v, want %v", got, want)
		}
	}
	borders() // By land that nobody owns.
	f.conquer(next[1], f.england)
	if !slices.Contains(f.m.Borders(f.w, sight, f.france), home) {
		t.Fatal("a foreign neighbour is no border")
	}
	// It must know of it.
	f.unknown = map[world.ProvinceID]bool{next[1]: true}
	borders()
	f.unknown = nil
	sight.Allied = func(_, other world.NationID) bool { return other == f.england }
	borders()
	// An occupier counts as the holder, also in its own land.
	venice, _ := f.home("venice")
	sight.Occupier = func(_ world.NationID, id world.ProvinceID) world.NationID {
		if id == next[1] {
			return venice
		}
		return 0
	}
	if !slices.Contains(f.m.Borders(f.w, sight, f.france), home) {
		t.Error("a town that an enemy occupies is no border")
	}
	sight.Occupier = func(_ world.NationID, id world.ProvinceID) world.NationID {
		if id == next[1] {
			return f.france
		}
		return 0
	}
	borders()
	sight.Owner = nil
	borders()
}

func TestTroops(t *testing.T) {
	t.Parallel()
	p := newPort(t)
	idle := p.add(p.france, "pikemen", p.land)
	bold := p.add(p.france, "archers", p.land)
	ship := p.add(p.france, "galleys", p.sea)
	trader := p.add(p.france, "merchant_ships", p.sea)
	aboard := p.add(p.france, "pikemen", p.land)
	other := p.add(p.england, "pikemen", p.land)
	p.load(trader, aboard)
	p.m.SetStance(bold, world.AggressiveStance)
	p.m.obtain(bold).unrest = 1
	list := p.m.Troops(p.w)
	own := list[p.france-1]
	if len(own) != 3 || own[0].Unit.ID != idle.ID || own[1].Unit.ID != bold.ID || own[2].Unit.ID != ship.ID || len(list[p.england-1]) != 1 {
		t.Fatalf("troops %+v", own)
	}
	if own[0].Stance != world.DefensiveStance || own[0].Hit || own[0].Leaving || own[0].Naval || own[0].Province != p.w.Tile(p.land).Province {
		t.Errorf("an idle unit: %+v", own[0])
	}
	if own[1].Stance != world.AggressiveStance || !own[1].Hit || !own[2].Naval || own[2].Province != p.w.Tile(p.sea).Province {
		t.Errorf("troops %+v", own)
	}
	p.accept(p.embark(trader, idle))
	p.send(p.inlandOf(p.land, 2), bold)
	if own = p.m.Troops(p.w)[p.france-1]; !own[0].Leaving || !own[1].Leaving {
		t.Errorf("units with orders do not leave: %+v", own)
	}
	p.m.Halt(bold.ID)
	if own = p.m.Troops(p.w)[p.france-1]; own[1].Leaving {
		t.Error("a unit that stopped leaves")
	}

	// Struck has the whole stack of one that was hit, and nobody else's.
	struck := p.m.Struck(p.w)
	if got := struck[p.france-1]; len(got) != 2 || got[0].Unit.ID != idle.ID || got[1].Unit.ID != bold.ID || len(struck[p.england-1]) != 0 {
		t.Errorf("struck %+v", struck)
	}
	p.broken(other)
	p.m.obtain(other).unrest = 1
	p.m.obtain(bold).unrest = 0
	if got := p.m.Struck(p.w); got != nil {
		t.Errorf("only a routed unit was hit, but %+v", got)
	}
}
