package economy

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"unsafe"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The provinces of the tables: 1 is the capital, 2 to 4 follow each other on land, and 5 and 6 are far away.
// 1, 2, 5 and 6 touch water 1, and 4 and 6 also the lake 2.
func tableRoutes() routes {
	return routes{
		land:   [][]world.ProvinceID{{2}, {1, 3}, {2, 4}, {3}, nil, nil},
		river:  make([][]world.ProvinceID, 6),
		waters: [][]uint16{{1}, {1}, nil, {2}, {1}, {1, 2}},
		bodies: 2,
	}
}

func TestConnections(t *testing.T) {
	const (
		road = 1 << iota
		port
		blockaded
		foreign
	)
	for name, test := range map[string]struct {
		built [6]int
		river [2]world.ProvinceID
		want  [6]Connection
	}{
		"nothing":                    {want: [6]Connection{ByCapital}},
		"roads, the capital has one": {built: [6]int{1: road, 2: road}, want: [6]Connection{ByCapital, ByLand, ByLand}},
		"a road missing":             {built: [6]int{2: road, 3: road}, want: [6]Connection{ByCapital}},
		"through land of others":     {built: [6]int{1: road | foreign, 2: road}, want: [6]Connection{ByCapital}},
		"a river": {
			river: [2]world.ProvinceID{1, 5}, built: [6]int{},
			want: [6]Connection{0: ByCapital, 4: ByLand},
		},
		"a river to land of others": {river: [2]world.ProvinceID{1, 5}, built: [6]int{4: foreign}, want: [6]Connection{ByCapital}},
		"ports on one water":        {built: [6]int{0: port, 4: port}, want: [6]Connection{0: ByCapital, 4: BySea}},
		"no port in the capital":    {built: [6]int{4: port, 5: port}, want: [6]Connection{ByCapital}},
		"a port of others":          {built: [6]int{0: port, 4: port | foreign}, want: [6]Connection{ByCapital}},
		"a port on a lake":          {built: [6]int{0: port, 3: port}, want: [6]Connection{ByCapital}},
		"from water to water": {
			built: [6]int{0: port, 3: port, 5: port},
			want:  [6]Connection{0: ByCapital, 3: BySea, 5: BySea},
		},
		"a port reached by road": {
			built: [6]int{1: road | port, 4: port},
			want:  [6]Connection{0: ByCapital, 1: ByLand, 4: ByLandAndSea},
		},
		"land before sea": {
			built: [6]int{0: port, 1: road | port, 4: port},
			want:  [6]Connection{0: ByCapital, 1: ByLand, 4: BySea},
		},
		"sea before both": {
			built: [6]int{0: port, 1: road | port, 2: road, 3: port},
			want:  [6]Connection{0: ByCapital, 1: ByLand, 2: ByLand},
		},
		"a blockaded port": {built: [6]int{0: port, 4: port | blockaded}, want: [6]Connection{0: ByCapital, 4: Blockaded}},
		"a blockaded capital": {
			built: [6]int{0: port | blockaded, 4: port},
			want:  [6]Connection{0: ByCapital, 4: Blockaded},
		},
		"a blockade does not stop roads": {
			built: [6]int{0: port | blockaded, 1: road | port | blockaded},
			want:  [6]Connection{0: ByCapital, 1: ByLand},
		},
		"the capital is lost": {built: [6]int{0: foreign, 1: road, 4: port}},
	} {
		r := tableRoutes()
		if a, b := test.river[0], test.river[1]; a != 0 {
			r.river[a-1], r.river[b-1] = []world.ProvinceID{b}, []world.ProvinceID{a}
		}
		var nodes []node
		for _, built := range test.built {
			n := node{owner: 1, road: built&road != 0, port: built&port != 0, blockaded: built&blockaded != 0}
			if built&foreign != 0 {
				n.owner = 2
			}
			nodes = append(nodes, n)
		}
		links := make([]Connection, 6)
		r.connect(nodes, links, 1, 1)
		if !slices.Equal(links, test.want[:]) {
			t.Errorf("%s: %v, want %v", name, links, test.want)
		}
	}
}

// id returns the ID of a province.
func (g *game) id(key string) world.ProvinceID {
	g.Helper()
	for p := range g.w.Provinces() {
		if p.Key == key {
			return p.ID
		}
	}
	g.Fatalf("no province %s", key)
	return 0
}

func TestRoutesOfTheMap(t *testing.T) {
	g := newLab(t)
	r := &g.e.rules.routes
	beijing, jinan, cairo, qus := g.id("beijing"), g.id("jinan"), g.id("cairo"), g.id("qus")
	if !slices.Contains(r.river[beijing-1], jinan) || !slices.Contains(r.river[qus-1], cairo) {
		t.Error("the Grand Canal or the Nile is missing")
	}
	if !slices.Contains(r.land[beijing-1], jinan) || !slices.Contains(r.land[jinan-1], beijing) {
		t.Error("neighbours do not know each other")
	}
	// Astrakhan is on the Caspian Sea, which is a lake, and Lisbon on the ocean.
	caspian, ocean := r.waters[g.id("astrakhan")-1], r.waters[g.id("lisbon")-1]
	if len(caspian) == 0 || len(ocean) == 0 || slices.ContainsFunc(caspian, func(b uint16) bool { return slices.Contains(ocean, b) }) {
		t.Errorf("the Caspian Sea %v and the ocean %v are one", caspian, ocean)
	}
	if !slices.Equal(r.waters[g.id("lisbon")-1], r.waters[g.id("london")-1]) && !slices.Contains(r.waters[g.id("london")-1], ocean[0]) {
		t.Error("Lisbon and London are on different water")
	}
}

func TestDivide(t *testing.T) {
	for name, test := range map[string]struct {
		land, sea kernel.Quantity
		need      demand
		want      shares
	}{
		"enough":             {10, 10, demand{5, 5, 5}, shares{1000, 1000, 1000}},
		"nothing wanted":     {0, 0, demand{}, shares{1000, 1000, 1000}},
		"land is short":      {10, 100, demand{land: 20, sea: 5}, shares{land: 500, sea: 1000, both: 500}},
		"sea is short":       {100, 10, demand{land: 5, sea: 20}, shares{land: 1000, sea: 500, both: 500}},
		"what both leave":    {100, 10, demand{land: 180, both: 20}, shares{land: 500, sea: 500, both: 500}},
		"and of the sea":     {10, 100, demand{sea: 180, both: 20}, shares{land: 1000, sea: 500, both: 500}},
		"land gets the rest": {100, 10, demand{land: 100, both: 100}, shares{land: 900, sea: 100, both: 100}},
		"sea gets the rest":  {10, 100, demand{sea: 100, both: 100}, shares{land: 100, sea: 900, both: 100}},
	} {
		got := divide(test.land*kernel.One, test.sea*kernel.One, demand{
			test.need.land * kernel.One, test.need.sea * kernel.One, test.need.both * kernel.One,
		})
		if got != test.want {
			t.Errorf("%s: %+v, want %+v", name, got, test.want)
		}
	}
}

// chain is a lab with farms in a nation's capital, in a province next to it, in one behind that, and in
// another one next to the capital, all joined by roads.
type chain struct {
	*game
	nation                       world.NationID
	capital, near, behind, aside world.ProvinceID
}

func newChain(t *testing.T) *chain {
	t.Helper()
	g := newLab(t)
	g.withoutUpkeep()
	c := &chain{game: g}
	c.nation, c.capital = g.home("inca_empire") // No river and, without ports, no sea.
	r := &g.e.rules.routes
	owned := func(id world.ProvinceID) bool {
		p, _ := g.w.Province(id)
		return p.Owner == c.nation && id != c.capital
	}
	for _, near := range r.land[c.capital-1] {
		for _, behind := range r.land[near-1] {
			if owned(near) && owned(behind) && !slices.Contains(r.land[c.capital-1], behind) && c.near == 0 {
				c.near, c.behind = near, behind
			}
		}
	}
	for _, aside := range r.land[c.capital-1] {
		if owned(aside) && aside != c.near {
			c.aside = aside
		}
	}
	if c.near == 0 || c.aside == 0 {
		t.Fatal("no chain of provinces")
	}
	for _, id := range []world.ProvinceID{c.capital, c.near, c.behind, c.aside} {
		p := g.e.province(id)
		p.laborers = 8000
		p.buildings = []building{{kind: g.kind("grain_farm")}}
		if id != c.capital {
			p.buildings = append(p.buildings, building{kind: g.kind("road")})
		}
	}
	return c
}

// made produces once and returns what the farm of each province made.
func (c *chain) made() (made [4]kernel.Quantity) {
	c.Helper()
	before := c.has(c.nation, "grain")
	c.produce()
	c.check()
	var sum kernel.Quantity
	for i, id := range []world.ProvinceID{c.capital, c.near, c.behind, c.aside} {
		r := c.e.province(id).runs[0]
		made[i] = part(5*kernel.One, r.level)
		sum += made[i]
	}
	if got := c.has(c.nation, "grain") - before; got != sum {
		c.Errorf("%d grain arrived, and the farms made %d", got, sum)
	}
	return made
}

func TestCutRoadStopsWhatUsedIt(t *testing.T) {
	c := newChain(t)
	all := [4]kernel.Quantity{5000, 5000, 5000, 5000}
	if got := c.made(); got != all {
		t.Fatalf("made %v, want %v", got, all)
	}
	p := c.e.province(c.near)
	road := p.buildings[1]
	p.buildings = p.buildings[:1]
	if got, want := c.made(), [4]kernel.Quantity{5000, 0, 0, 5000}; got != want {
		t.Errorf("without the road: made %v, want %v", got, want)
	}
	report := c.report(c.nation, c.behind)
	if report.Connection != NoLink || report.Buildings[0].Limit != LackOfTransport || report.LabourUsed != 0 {
		t.Errorf("the province behind the cut: %+v", report)
	}
	p.buildings = append(p.buildings, road)
	if got := c.made(); got != all {
		t.Errorf("with the road again: made %v, want %v", got, all)
	}
	if got := c.report(c.nation, c.behind).Connection; got != ByLand {
		t.Errorf("connection %d, want by land", got)
	}
}

func TestLostProvinceBreaksTheChain(t *testing.T) {
	c := newChain(t)
	other, _ := c.home("ming_china")
	c.conquer(c.near, other)
	c.made()
	if got := c.report(c.nation, c.behind).Connection; got != NoLink {
		t.Errorf("behind the lost province: %d", got)
	}
	if got := c.report(c.nation, c.aside).Connection; got != ByLand {
		t.Errorf("aside: %d", got)
	}
}

// conquer gives a province to a nation. The world has no way to do that yet, so the test reaches into it.
func (g *game) conquer(id world.ProvinceID, nation world.NationID) {
	field := reflect.ValueOf(g.w).Elem().FieldByName("provinces").FieldByName("rows")
	rows := unsafe.Slice((*world.Province)(field.UnsafePointer()), field.Len()) //nolint:gosec // See above.
	rows[id-1].Owner = nation
}

// Every building that needs a capacity gets the same share, whatever its number.
func TestShortCapacityIsShared(t *testing.T) {
	c := newChain(t)
	b := &c.e.rules.balance
	b.wagonsBase, b.wagonsPerRoad, b.perWagon = 9, 0, kernel.One
	if got, want := c.made(), [4]kernel.Quantity{5000, 3000, 3000, 3000}; got != want {
		t.Errorf("made %v, want %v", got, want)
	}
	if got := c.e.nation(c.nation).transport; got != (Transport{LandUsed: 9000, Land: 9000, Sea: 0}) {
		t.Errorf("carried %+v", got)
	}
	report := c.report(c.nation, c.near)
	if report.Buildings[0].Limit != LackOfTransport || report.LabourUsed != 1200 {
		t.Errorf("a farm that could send a part: %+v", report)
	}
	// A third of a thousandth is lost to rounding, never more than there is.
	b.wagonsBase = 1
	if got := c.made(); got[1] != 330 || got[2] != 330 || got[3] != 330 {
		t.Errorf("made %v", got)
	}
}

// Food goes first, then other goods from the land, then workshops, which use inputs only for what they can send.
func TestPriority(t *testing.T) {
	c := newChain(t)
	b := &c.e.rules.balance
	b.wagonsBase, b.wagonsPerRoad, b.perWagon = 5, 0, kernel.One
	c.e.province(c.near).buildings[0] = building{kind: c.kind("logging_camp")}
	c.e.province(c.behind).buildings[0] = building{kind: c.kind("sawmill")}
	c.e.province(c.aside).buildings[0] = building{kind: c.kind("sawmill")}
	c.give(c.nation, "timber", 100*kernel.One)
	c.produce()
	c.check()
	levels := func(id world.ProvinceID) (kernel.Quantity, Limit) {
		r := c.e.province(id).runs[0]
		return r.level, r.limit
	}
	// The camp makes 4 timber, which leaves 1 of 5 for the two sawmills.
	if level, limit := levels(c.near); level != kernel.One || limit != NoLimit {
		t.Errorf("the camp: %d, %d", level, limit)
	}
	for _, id := range []world.ProvinceID{c.behind, c.aside} {
		if level, limit := levels(id); level != 500 || limit != LackOfTransport {
			t.Errorf("a sawmill: %d, %d", level, limit)
		}
	}
	if got := c.has(c.nation, "timber"); got != 100_000+4000-2000 {
		t.Errorf("timber = %d", got)
	}
}

// A building that can be carried in part keeps the other reason if that is what holds it up more.
func TestOtherLimitsStay(t *testing.T) {
	c := newChain(t)
	b := &c.e.rules.balance
	b.wagonsBase, b.wagonsPerRoad, b.perWagon = 100, 0, kernel.One
	c.e.province(c.near).laborers = 1000
	c.e.province(c.behind).buildings[0] = building{kind: c.kind("sawmill")}
	c.made()
	if r := c.e.province(c.near).runs[0]; r.level != 500 || r.limit != LackOfLabour {
		t.Errorf("too little labour: %+v", r)
	}
	if r := c.e.province(c.behind).runs[0]; r.level != 0 || r.limit != LackOfInput {
		t.Errorf("no timber: %+v", r)
	}
}

func TestBlockadeStopsThePort(t *testing.T) {
	g := newLab(t)
	g.withoutUpkeep()
	nation, capital := g.home("venice")
	var others []world.ProvinceID
	for p := range g.w.Provinces() {
		if p.Owner == nation && p.ID != capital && g.e.suits(p.ID, g.e.linkBuilding(false)) {
			others = append(others, p.ID)
		}
	}
	if len(others) < 2 {
		t.Fatal("too few coasts")
	}
	first, second := others[0], others[1]
	for _, id := range []world.ProvinceID{capital, first, second} {
		p := g.e.province(id)
		p.laborers, p.buildings = 8000, []building{{kind: g.kind("fishery")}, {kind: g.kind("port")}}
	}
	made := func() (made [3]kernel.Quantity) {
		g.produce()
		g.check()
		for i, id := range []world.ProvinceID{capital, first, second} {
			made[i] = g.e.province(id).runs[0].level
		}
		return made
	}
	full := [3]kernel.Quantity{1000, 1000, 1000}
	if got := made(); got != full {
		t.Fatalf("made %v", got)
	}
	if used := g.e.nation(nation).transport.SeaUsed; used == 0 || used > g.e.nation(nation).transport.Sea {
		t.Errorf("sea used %d", used)
	}
	revision := g.e.Revision()
	if !g.e.SetBlockade(g.w, first, true) || g.e.Revision() == revision {
		t.Fatal("no blockade")
	}
	if got, want := made(), [3]kernel.Quantity{1000, 0, 1000}; got != want {
		t.Errorf("blockaded: made %v, want %v", got, want)
	}
	if got := g.report(nation, first).Connection; got != Blockaded {
		t.Errorf("connection %d", got)
	}
	// The blockade is saved.
	loaded, err := load(g.w, g.l, g.save())
	if err != nil || !loaded.province(first).blockaded {
		t.Errorf("loaded: %v", err)
	}
	revision = g.e.Revision()
	if !g.e.SetBlockade(g.w, first, true) || g.e.Revision() != revision {
		t.Error("the same blockade again is a change")
	}
	g.e.SetBlockade(g.w, first, false)
	if got := made(); got != full {
		t.Errorf("lifted: made %v", got)
	}
	var sea world.ProvinceID
	for p := range g.w.Provinces() {
		if p.Sea {
			sea = p.ID
		}
	}
	if g.e.SetBlockade(g.w, sea, true) || g.e.SetBlockade(g.w, 9999, true) {
		t.Error("blockaded what has no port")
	}
}

func TestCapacity(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("venice")
	other, _ := g.home("ming_china")
	p := g.e.province(capital)
	p.buildings = []building{{kind: g.kind("road")}, {kind: g.kind("road")}, {kind: g.kind("port")}}
	town, _ := g.w.Province(capital)
	at, _ := g.w.Town(town.Town)
	for unit, owner := range map[string]world.NationID{"merchant_ships": nation, "pikemen": nation} {
		for _, owner := range []world.NationID{owner, other} {
			if _, err := g.w.AddUnit(owner, unit, at.Hex); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := g.e.refill(g.w); err != nil {
		t.Fatal(err)
	}
	// The other nation has only its base and one ship.
	for id, want := range map[world.NationID]Transport{
		nation: {Land: 6 * 10_000, Sea: 2 * 50_000}, other: {Land: 4 * 10_000, Sea: 50_000},
	} {
		if got := g.e.nation(id).transport; got != want {
			t.Errorf("capacity of nation %d: %+v, want %+v", id, got, want)
		}
	}
	// A ship with units aboard carries no goods.
	units := map[string]world.UnitID{}
	for u := range g.w.Units() {
		if u.Owner == nation {
			units[u.Type] = u.ID
		}
	}
	if err := g.w.Board(units["pikemen"], units["merchant_ships"]); err != nil {
		t.Fatal(err)
	}
	if err := g.e.refill(g.w); err != nil {
		t.Fatal(err)
	}
	if got := g.e.nation(nation).transport.Sea; got != 50_000 {
		t.Errorf("with its ship loaded a nation carries %d by sea", got)
	}
	for name, damage := range map[string]func(*balance){
		"wagons": func(b *balance) { b.perWagon = 1 << 62 },
		"ships":  func(b *balance) { b.perShip = 1 << 62 },
	} {
		broken := newLab(t)
		damage(&broken.e.rules.balance)
		_, home := broken.home("venice")
		broken.e.province(home).buildings = []building{{kind: broken.kind("port")}, {kind: broken.kind("port")}}
		if err := broken.e.produce(broken.w, broken.l); !errors.Is(err, kernel.ErrOverflow) {
			t.Errorf("%s: %v", name, err)
		}
		broken.e.province(home).buildings = nil // A start builds on empty land.
		if err := broken.e.Start(broken.w, broken.l, weekYear); !errors.Is(err, kernel.ErrOverflow) {
			t.Errorf("%s at the start: %v", name, err)
		}
	}
}

func TestValidateTransport(t *testing.T) {
	for name, damage := range map[string]func(*game){
		"more than there is": func(g *game) { g.e.nations[0].transport.LandUsed = 1 },
		"below zero":         func(g *game) { g.e.nations[0].transport = Transport{SeaUsed: -1} },
		"a blockade at sea": func(g *game) {
			for p := range g.w.Provinces() {
				if p.Sea {
					g.e.province(p.ID).blockaded = true
				}
			}
		},
	} {
		g := newLab(t)
		damage(g)
		if err := g.e.Validate(g.w, g.l); !errors.Is(err, ErrState) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A content without roads or ports gives a nation none.
func TestStartWithoutLinkBuildings(t *testing.T) {
	g := newLab(t)
	for i := range g.e.rules.buildings {
		g.e.rules.buildings[i].road, g.e.rules.buildings[i].port = false, false
	}
	if err := g.e.Start(g.w, g.l, weekYear); err != nil {
		t.Fatal(err)
	}
	for p := range g.w.Provinces() {
		for _, b := range g.e.Buildings(p.ID) {
			if b.Key == "road" || b.Key == "port" {
				t.Fatalf("%s has a %s", p.Key, b.Key)
			}
		}
	}
}

// A workshop can have less input than was planned, if the one before it could not send all that it makes.
// Then that, not transport, is what holds it up.
func TestCarriedWithLessInput(t *testing.T) {
	rule := &buildingRule{options: []option{{
		inputs: []amount{{"timber", 2000}}, outputs: []amount{{"lumber", 1000}}, labour: 1000,
	}}}
	have := func(Asset) kernel.Quantity { return 500 }
	got := carried(have, rule, run{level: kernel.One, limit: NoLimit}, kernel.One, 800)
	if want := (run{level: 250, limit: LackOfInput}); got != want {
		t.Errorf("run %+v, want %+v", got, want)
	}
}
