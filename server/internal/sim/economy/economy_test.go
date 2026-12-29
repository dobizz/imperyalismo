package economy

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// realContent returns the content that ships with the game. Everyone shares it.
var realContent = sync.OnceValue(func() *content.Set {
	root, err := os.OpenRoot("../../../../content")
	if err != nil {
		panic(err)
	}
	defer func() { _ = root.Close() }()
	set, err := content.Load(root.FS())
	if err != nil {
		panic(err)
	}
	return set
})

// game is the part of a match that the economy needs.
type game struct {
	*testing.T
	w *world.World
	l *Ledger
	e *Economy

	tick kernel.Tick // The last economy tick.
}

// newGame returns the start of a match of all nations on the real map.
func newGame(t *testing.T, seed string) *game {
	t.Helper()
	g := &game{T: t, w: newWorld(t, seed)}
	g.l = NewLedger(realContent())
	var err error
	if g.e, err = New(g.w); err != nil {
		t.Fatal(err)
	}
	if err := g.e.Start(g.w, g.l, weekYear); err != nil {
		t.Fatal(err)
	}
	return g
}

func newWorld(t testing.TB, seed string) *world.World {
	t.Helper()
	var nations []string
	for key := range realContent().Playable() {
		nations = append(nations, key)
	}
	w, err := world.New(realContent(), nations)
	if err != nil {
		t.Fatal(err)
	}
	random, err := kernel.NewStream([]byte(seed), world.DepositStream)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.PlaceDeposits(random); err != nil {
		t.Fatal(err)
	}
	return w
}

const (
	someSeed = "a seed for the economy"
	// The game years of a match of 7 days, and of 30 days, in ticks.
	weekYear  = 10_080
	monthYear = 43_200
)

// newLab returns a game in which nobody owns anything and no province has people or buildings.
func newLab(t *testing.T) *game {
	t.Helper()
	g := &game{T: t, w: newWorld(t, someSeed), l: NewLedger(realContent())}
	var err error
	if g.e, err = New(g.w); err != nil {
		t.Fatal(err)
	}
	g.e.ticksPerYear = weekYear
	// Nations hold many provinces, so that without this they would all be overextended. See governance_test.go.
	g.e.rules.balance.capacityBase = largeNumber
	return g
}

// home returns a nation and its capital.
func (g *game) home(key string) (world.NationID, world.ProvinceID) {
	g.Helper()
	for n := range g.w.Nations() {
		if n.Key == key {
			return n.ID, n.Capital
		}
	}
	g.Fatalf("no nation %s", key)
	return 0, 0
}

func (g *game) kind(key string) uint16 {
	g.Helper()
	i := slices.IndexFunc(g.e.rules.buildings, func(b buildingRule) bool { return b.key == key })
	if i < 0 {
		g.Fatalf("no building %s", key)
	}
	return small[uint16](i)
}

// small converts a position in a short list.
func small[T uint8 | uint16](i int) T { return T(i) } //nolint:gosec // See above.

// give creates goods or money.
func (g *game) give(id world.NationID, asset Asset, q kernel.Quantity) {
	g.Helper()
	mustMove(g.T, g.l, Transfer{Outside, NationAccount(id), asset, q, Endowment})
}

func (g *game) has(id world.NationID, asset Asset) kernel.Quantity {
	return g.l.Balance(NationAccount(id), asset)
}

// check fails if goods appeared from nowhere or the economy broke its rules.
func (g *game) check() {
	g.Helper()
	if err := errors.Join(g.l.Check(), g.e.Validate(g.w, g.l)); err != nil {
		g.Fatal(err)
	}
}

// run is one economy tick.
func (g *game) run() {
	g.Helper()
	g.tick += kernel.Tick(kernel.Economy)
	if err := g.e.Run(g.w, g.l, g.tick); err != nil {
		g.Fatal(err)
	}
	g.check()
}

func (g *game) produce() {
	g.Helper()
	if err := g.e.produce(g.w, g.l); err != nil {
		g.Fatal(err)
	}
	g.check()
}

// TestEveryRecipe is the check of task P4-05. It runs everything that a building can do: with enough of
// everything, with each input and the labour at half and at none, and with all of them scarce.
func TestEveryRecipe(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	account := NationAccount(nation)
	p := g.e.province(capital)
	for kind, rule := range g.e.rules.buildings {
		for choice, o := range rule.options {
			name := rule.key + " makes " + string(o.outputs[0].asset)
			for scarce := -1; scarce <= len(o.inputs); scarce++ { // -1 for nothing, 0 for labour.
				for _, percent := range []kernel.Quantity{50, 0} {
					p.buildings = []building{{kind: small[uint16](kind)}}
					if rule.extracts {
						p.buildings[0].option = small[uint8](choice)
					}
					p.laborers = o.labour // One labour each.
					if scarce == 0 {
						p.laborers = o.labour * percent / 100
					}
					want := map[Asset]kernel.Quantity{} // The change.
					level := kernel.Quantity(100)
					if scarce >= 0 {
						level = percent
					}
					for i, in := range o.inputs {
						stock := in.amount
						if i+1 == scarce {
							stock = stock * percent / 100
						}
						if stock > 0 {
							g.give(nation, in.asset, stock)
						}
						want[in.asset] -= in.amount * level / 100
					}
					for _, out := range o.outputs {
						want[out.asset] += out.amount * level / 100
					}
					before := map[Asset]kernel.Quantity{}
					for _, a := range g.l.Assets() {
						before[a] = g.has(nation, a)
					}
					if err := g.e.produce(g.w, g.l); err != nil {
						t.Fatal(err)
					}
					for _, a := range g.l.Assets() {
						if got := g.has(nation, a) - before[a]; got != want[a] {
							t.Errorf("%s, scarce %d at %d%%: %s changed by %d, want %d", name, scarce, percent, a, got, want[a])
						}
					}
					for _, a := range g.l.Assets() { // An empty stockpile for the next.
						if q := g.has(nation, a); q > 0 {
							mustMove(t, g.l, Transfer{account, Outside, a, q, Construction})
						}
					}
				}
			}
		}
	}
	if err := g.l.Check(); err != nil {
		t.Error(err)
	}
}

func TestSmallRunsNeverGain(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("venice")
	p := g.e.province(capital)
	p.buildings, p.laborers = []building{{kind: g.kind("sawmill")}}, 1000
	g.give(nation, "timber", 1)
	g.produce()
	if g.has(nation, "timber") != 1 || g.has(nation, "lumber") != 0 {
		t.Error("a run without output used its input")
	}
	g.give(nation, "timber", 1002) // 1003 of 2000: 50.1%, which is 1002 timber for 501 lumber.
	g.produce()
	if got := [2]kernel.Quantity{g.has(nation, "timber"), g.has(nation, "lumber")}; got != [2]kernel.Quantity{1, 501} {
		t.Errorf("timber and lumber = %v, want 1 and 501", got)
	}
}

func TestWorkshopRunsItsBestRecipe(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("france")
	p := g.e.province(capital)
	p.buildings, p.laborers = []building{{kind: g.kind("weaving_shop")}}, 2000
	g.give(nation, "wool", 200)
	g.give(nation, "cotton", 2000)
	g.produce()
	if g.has(nation, "wool") != 0 { // Cotton is listed after wool, but gives more now.
		if g.has(nation, "fabric") != 1000 || g.has(nation, "cotton") != 0 || g.has(nation, "wool") != 200 {
			t.Error("the shop did not weave the cotton")
		}
	} else {
		t.Error("the shop used both recipes")
	}
	g.give(nation, "wool", 1800)
	g.give(nation, "cotton", 2000)
	g.produce()
	if g.has(nation, "wool") != 0 || g.has(nation, "cotton") != 2000 {
		t.Error("with equal chances the first recipe must run")
	}
}

func TestLabourGoesToFoodFirst(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	p := g.e.province(capital)
	p.buildings = []building{{kind: g.kind("sawmill")}, {kind: g.kind("logging_camp")}, {kind: g.kind("grain_farm")}, {kind: g.kind("port")}}
	p.laborers = 4500 // The farm and the camp take 2000 each, so the mill gets half of its 1000.
	g.produce()
	if got := []kernel.Quantity{g.has(nation, "grain"), g.has(nation, "timber"), g.has(nation, "lumber")}; !slices.Equal(got, []kernel.Quantity{5000, 3000, 500}) {
		t.Errorf("grain, timber, lumber = %v, want 5000, 3000, 500: the mill saws wood of the same tick", got)
	}
}

func TestNobodyWorksInAFreeProvince(t *testing.T) {
	g := newLab(t)
	for p := range g.w.Provinces() {
		if !p.Sea && p.Owner == 0 {
			*g.e.province(p.ID) = province{laborers: 4000, buildings: []building{{kind: g.kind("grain_farm")}}}
		}
	}
	g.produce()
	if len(g.l.Accounts()) != 0 {
		t.Error("somebody got the goods")
	}
}

// Every nation must be able to live from its own land, for many seeds.
func TestStartIsViable(t *testing.T) {
	for _, seed := range []string{someSeed, "another seed, 16+", "and a third seed 3"} {
		g := newGame(t, seed)
		g.check()
		food := map[world.NationID]kernel.Quantity{}
		for n := range g.w.Players() {
			for _, f := range g.e.rules.food {
				food[n.ID] -= g.has(n.ID, f)
			}
			if g.has(n.ID, Money) == 0 || g.has(n.ID, "timber") == 0 {
				t.Errorf("%s starts with nothing", n.Key)
			}
		}
		g.produce()
		for n := range g.w.Players() {
			var eats kernel.Quantity
			camps := 0
			for p := range g.w.Provinces() {
				if p.Owner != n.ID {
					continue
				}
				eats += g.e.Population(p.ID)
				for _, b := range g.e.Buildings(p.ID) {
					if b.Good == "timber" {
						camps++
					}
				}
			}
			for _, f := range g.e.rules.food {
				food[n.ID] += g.has(n.ID, f)
			}
			// Three provinces of Muscovy can make no food at the start, so it gets a little less than 125%.
			if least := map[bool]kernel.Quantity{true: 120, false: 125}[n.Key == "muscovy"]; food[n.ID]*100 < eats*least {
				t.Errorf("%s makes %d food for %d people", n.Key, food[n.ID], eats)
			}
			if camps != 1 {
				t.Errorf("%s has %d logging camps", n.Key, camps)
			}
		}
	}
}

func TestStartRefusesOverflow(t *testing.T) {
	for name, change := range map[string]func(*rules){
		"what one province eats": func(r *rules) { r.balance.startCapital = math.MaxInt64; r.balance.foodPerPopulation = 2000 },
		"what the nation eats":   func(r *rules) { r.balance.startCapital = math.MaxInt64 },
		"the taxes of an hour":   func(r *rules) { r.balance.taxPerPopulation = 10_000_000_000_000_000 },
		"the credit limit":       func(r *rules) { r.balance.creditHours = 1_000_000_000_000_000 },
		"the target":             func(r *rules) { r.balance.startFoodPercent = math.MaxInt64 },
		"the stock of food":      func(r *rules) { r.balance.startFoodTicks = math.MaxInt64 },
		"the money":              func(r *rules) { r.balance.startMoney = math.MaxInt64 },
		"the paper":              func(r *rules) { r.balance.startPaper = math.MaxInt64 },
	} {
		g := newLab(t)
		change(g.e.rules)
		if err := g.e.Start(g.w, g.l, weekYear); !errors.Is(err, kernel.ErrOverflow) {
			t.Errorf("%s: %v, want ErrOverflow", name, err)
		}
	}
}

func TestStartWithNothing(t *testing.T) {
	g := newLab(t)
	b := &g.e.rules.balance
	b.startMoney, b.startStaples, b.startPaper, b.startFoodTicks, b.startBuildingsLimit = 0, 0, 0, 0, 0
	if err := g.e.Start(g.w, g.l, weekYear); err != nil {
		t.Fatal(err)
	}
	_, capital := g.home("venice")
	links := func(b Building) bool { return b.Key == "road" || b.Key == "port" }
	if len(g.l.Accounts()) != 0 || slices.ContainsFunc(g.e.Buildings(capital), func(b Building) bool { return !links(b) }) {
		t.Error("a nation starts with something")
	}
}

func TestRunRefusesOverflow(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("venice")
	p := g.e.province(capital)
	p.buildings, p.laborers = []building{{kind: g.kind("grain_farm")}}, 2000
	g.give(nation, "grain", math.MaxInt64)
	if err := g.e.Run(g.w, g.l, 300); !errors.Is(err, kernel.ErrOverflow) {
		t.Errorf("too much grain: %v", err)
	}
	p.laborers, g.e.rules.balance.labourPerLaborer = math.MaxInt64, 2000
	if err := g.e.Run(g.w, g.l, 300); !errors.Is(err, kernel.ErrOverflow) {
		t.Errorf("too much labour: %v", err)
	}
}

// A building may stand on a guaranteed deposit on any terrain, but on no other land that does not suit it.
func TestSites(t *testing.T) {
	g := newLab(t)
	province := func(key string) world.ProvinceID {
		for p := range g.w.Provinces() {
			if p.Key == key {
				return p.ID
			}
		}
		t.Fatalf("no province %s", key)
		return 0
	}
	// Songhai has no forest, so the match gives it a deposit of timber.
	songhai, _ := g.home("songhai")
	var wood world.Deposit
	for d := range g.w.Deposits() {
		if owner, _ := g.w.Province(g.w.Tile(d.Hex).Province); d.Good == "timber" && owner.Owner == songhai {
			wood = d
		}
	}
	site := g.w.Tile(wood.Hex).Province
	camp := g.kind("logging_camp")
	got, ok := g.e.findSite(g.w, 0, site, camp, 0)
	if !ok || got != wood.ID || wood.ID == 0 {
		t.Fatalf("a camp on guaranteed timber: %d, %v, want deposit %d", got, ok, wood.ID)
	}
	p := g.e.province(site)
	p.buildings = []building{{kind: camp, deposit: got}}
	g.check()
	if _, ok := g.e.findSite(g.w, 0, site, camp, 0); ok {
		t.Error("two camps on one deposit")
	}
	if _, ok := g.e.findSite(g.w, 0, province("london"), g.kind("sawmill"), 0); !ok {
		t.Error("no place for a sawmill")
	}
	if _, ok := g.e.findSite(g.w, 0, province("london"), g.kind("port"), 0); !ok {
		t.Error("no place for a port in London")
	}
	if _, ok := g.e.findSite(g.w, 0, province("acoma"), g.kind("port"), 0); ok {
		t.Error("a port in the desert")
	}
	// A mineral stays a secret until task P4-04 lets nations find it.
	for d := range g.w.Deposits() {
		if !d.Hidden {
			continue
		}
		for choice, o := range g.e.rules.buildings[g.kind("mine")].options {
			if _, ok := g.e.findSite(g.w, 0, g.w.Tile(d.Hex).Province, g.kind("mine"), small[uint8](choice)); ok {
				t.Errorf("a mine for %s stands on a hidden deposit", o.outputs[0].asset)
			}
		}
	}
}

// TestRandomEconomiesConserve builds random provinces, with people of every kind, on random stockpiles.
func TestRandomEconomiesConserve(t *testing.T) {
	random := rand.New(rand.NewPCG(4, 5)) //nolint:gosec // A fixed seed repeats the test.
	g := newLab(t)
	debtor, _ := g.home("ming_china")
	g.raise(debtor, 1000)
	for round := range 20 {
		for p := range g.w.Provinces() {
			if p.Sea || g.w.IsMinor(p.Owner) {
				continue
			}
			at := g.e.province(p.ID)
			*at = province{
				laborers: kernel.Quantity(random.Int64N(12_000)),
				artisans: kernel.Quantity(random.Int64N(3000)), masters: kernel.Quantity(random.Int64N(3000)),
				newArtisans: small[uint16](random.IntN(3)), newMasters: small[uint16](random.IntN(3)),
				hunger:  small[uint16](random.IntN(int(g.e.rules.balance.starveTicks) + 1)),
				builder: max(p.Owner, 1), // The orders for free land lapse.
			}
			if random.IntN(2) == 0 {
				at.hunger = 0
			}
			if random.IntN(4) != 0 { // Most can send their goods to the capital.
				at.buildings = append(at.buildings, building{kind: g.kind("road")}, building{kind: g.kind("port")})
			}
			for range random.IntN(g.e.rules.balance.slots - len(at.buildings) + 1) {
				b := building{kind: small[uint16](random.IntN(len(g.e.rules.buildings)))}
				if rule := g.e.rules.buildings[b.kind]; rule.extracts {
					b.option = small[uint8](random.IntN(len(rule.options)))
				}
				at.buildings = append(at.buildings, b)
			}
		}
		for n := range g.w.Players() {
			for _, a := range g.l.Assets() {
				if q := random.Int64N(9000) - 4000; q > 0 {
					g.give(n.ID, a, kernel.Quantity(q))
				}
			}
			if n.ID%2 == 0 { // Some can pay for training. The others run into debt.
				g.give(n.ID, Money, 500_000)
				g.give(n.ID, "grain", 500_000)
			}
		}
		for range 10 {
			if err := errors.Join(g.e.Run(g.w, g.l, 300), g.l.Check()); err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
		if err := errors.Join(g.e.Govern(g.w, g.l, goodName), g.l.Check(), g.e.checkDebts(g.l)); err != nil {
			t.Fatalf("round %d, after the hour: %v", round, err)
		}
	}
	for _, reason := range []Reason{Extraction, Production, RecipeInput, Consumption, Training, Borrowing} {
		moved := false
		for _, a := range g.l.Assets() {
			moved = moved || g.l.Flow(reason, a) != 0
		}
		if !moved {
			t.Errorf("no %s happened", reason)
		}
	}
}

func TestNoSuchProvince(t *testing.T) {
	g := newLab(t)
	for _, id := range []world.ProvinceID{0, 9999} {
		if g.e.Population(id) != 0 || g.e.Buildings(id) != nil {
			t.Errorf("province %d has something", id)
		}
	}
}

func TestValidateNations(t *testing.T) {
	for name, damage := range map[string]func(*nation){
		"debt that nobody lent": func(n *nation) { n.debt = 1 },
		"negative debt":         func(n *nation) { n.debt = -1 },
		"negative time":         func(n *nation) { n.insolventSince = -1 },
	} {
		g := newLab(t)
		damage(&g.e.nations[0])
		if err := g.e.Validate(g.w, g.l); !errors.Is(err, ErrState) {
			t.Errorf("%s: %v, want ErrState", name, err)
		}
	}
	g := newLab(t)
	g.e.ticksPerYear = 0
	if err := g.e.Validate(g.w, g.l); !errors.Is(err, ErrState) || !errors.Is(err, ErrYear) {
		t.Errorf("no year: %v", err)
	}
	if err := g.e.Start(g.w, g.l, 0); !errors.Is(err, ErrYear) {
		t.Errorf("Start() without a year = %v", err)
	}
	g.e.nations[0].id = 99
	if _, err := load(g.w, g.l, g.save()); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("another nation: %v, want ErrEncoding", err)
	}
}

func TestValidate(t *testing.T) {
	g := newGame(t, someSeed)
	_, capital := g.home("ming_china")
	p := g.e.province(capital)
	saved := *p
	var sea *province
	var tea world.Deposit
	for at := range g.w.Provinces() {
		if at.Sea {
			sea = g.e.province(at.ID)
		}
	}
	for d := range g.w.Deposits() {
		if d.Good == "tea" {
			tea = d
		}
	}
	crops := g.kind("cash_crop_farm")
	teaChoice := small[uint8](slices.IndexFunc(g.e.rules.buildings[crops].options, func(o option) bool { return o.outputs[0].asset == "tea" }))
	teaFarm := building{crops, teaChoice, tea.ID}
	teaLand := g.e.province(g.w.Tile(tea.Hex).Province)
	for name, tt := range map[string]struct {
		at     *province
		damage func(*province)
	}{
		"nobody at all":     {p, func(p *province) { p.artisans = -1 }},
		"too many people":   {p, func(p *province) { p.artisans = math.MaxInt64 }},
		"too much hunger":   {p, func(p *province) { p.hunger = 721 }},
		"negative hunger":   {p, func(p *province) { p.unfed = -1 }},
		"more than all":     {p, func(p *province) { p.wanting = 1001 }},
		"too much training": {p, func(p *province) { p.newMasters, p.builder = 1001, 1 }},
		"training by none":  {p, func(p *province) { p.newMasters, p.builder = 1, 0 }},
		"negative people":   {p, func(p *province) { p.laborers = -1 }},
		"people at sea":     {sea, func(p *province) { p.laborers = 1 }},
		"too many":          {p, func(p *province) { p.buildings = make([]building, 9) }},
		"unknown building":  {p, func(p *province) { p.buildings = []building{{kind: 999}} }},
		"unknown good":      {p, func(p *province) { p.buildings = []building{{kind: crops, option: 99}} }},
		"no deposit":        {p, func(p *province) { p.buildings = []building{{kind: crops}} }},
		"missing deposit":   {p, func(p *province) { p.buildings = []building{{crops, teaChoice, 9999}} }},
		"one deposit twice": {teaLand, func(p *province) { p.buildings = []building{teaFarm, teaFarm} }},
		"queue at sea":      {sea, func(p *province) { p.queue = make([]work, 1) }},
		"queue without IDs": {p, func(p *province) { p.queue, p.builder = make([]work, 1), 1 }},
		"queue of nobody":   {p, func(p *province) { p.queue, p.lastWork = []work{{id: 1}}, 1 }},
		"too much done":     {p, func(p *province) { p.queue, p.lastWork, p.builder = []work{{id: 1, done: 99}}, 1, 1 }},
		"unknown account":   {p, func(p *province) { p.queue, p.lastWork, p.builder = []work{{id: 1, escrow: 1}}, 1, 1 }},
		"port with a good":  {p, func(p *province) { p.buildings = []building{{kind: g.kind("port"), option: 1}} }},
	} {
		before := *tt.at
		tt.damage(tt.at)
		if err := g.e.Validate(g.w, g.l); !errors.Is(err, ErrState) {
			t.Errorf("%s: %v, want ErrState", name, err)
		}
		*tt.at = before
	}
	teaLand.buildings = []building{teaFarm}
	g.check()
	if p.laborers != saved.laborers {
		t.Error("the test did not put the province back")
	}
}

// needsTech matches the technologies that a building requires. They name real nations, so they do not fit
// the invented map.
var needsTech = regexp.MustCompile(`(?m)^ *requires: .*$`)

// testFiles returns the real files of some directories over the invented map.
func testFiles(t *testing.T, dirs ...string) fstest.MapFS {
	t.Helper()
	files := worldtest.Files()
	root := os.DirFS("../../../../content")
	for _, dir := range dirs {
		names, err := fs.Glob(root, dir+"/*.yaml")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if name == "balance/technology.yaml" {
				continue
			}
			data, err := fs.ReadFile(root, name)
			if err != nil {
				t.Fatal(err)
			}
			files[name] = &fstest.MapFile{Data: needsTech.ReplaceAll(data, nil)}
		}
	}
	// The real file names technologies that the invented map lacks.
	files["balance/technology.yaml"] = &fstest.MapFile{Data: []byte("- {key: tariff_income_percent, value: 100}\n- {key: research_paper_per_value, value: 1000}\n")}
	return files
}

func TestNewRefuses(t *testing.T) {
	build := func(files fstest.MapFS) error {
		set, err := content.Load(files)
		if err != nil {
			t.Fatal(err)
		}
		w, err := world.New(set, worldtest.Nations())
		if err != nil {
			t.Fatal(err)
		}
		_, err = New(w)
		return err
	}
	if err := build(testFiles(t, "goods", "buildings", "balance")); err != nil {
		t.Fatalf("New() = %v", err)
	}
	if err := build(worldtest.Files()); !errors.Is(err, ErrBalance) || !strings.Contains(err.Error(), "province_building_slots") {
		t.Errorf("without balance: %v", err)
	}
	files := testFiles(t, "goods", "buildings", "balance")
	data := files["balance/economy.yaml"].Data
	hasty := bytes.Replace(data, []byte("until people die\n  value: 720"), []byte("until people die\n  value: 100"), 1)
	files["balance/economy.yaml"] = &fstest.MapFile{Data: hasty}
	if err := build(files); !errors.Is(err, ErrBalance) || !strings.Contains(err.Error(), "riot") {
		t.Errorf("death before riots: %v", err)
	}
	files["balance/economy.yaml"] = &fstest.MapFile{Data: data}
	files["buildings/both.yaml"] = &fstest.MapFile{Data: []byte(`
- {key: both, name: Both, cost: {money: 1}, build_time: 1, extracts: [{good: wool, amount: 1, labour: 1}],
   recipes: [{inputs: [{good: wool, amount: 1}], outputs: [{good: fabric, amount: 1}], labour: 1}]}
`)}
	if err := build(files); !errors.Is(err, ErrContent) {
		t.Errorf("a farm with a workshop: %v", err)
	}
}

// Minor nations have farms for whoever gets their land, but nothing happens on it until then.
func TestLandOfMinorNationsStandsStill(t *testing.T) {
	g := newGame(t, someSeed)
	var land []world.Province
	for p := range g.w.Provinces() {
		if g.w.IsMinor(p.Owner) {
			land = append(land, p)
		}
	}
	people := map[world.ProvinceID]People{}
	for _, p := range land {
		people[p.ID] = g.e.People(p.ID)
		if len(g.e.Buildings(p.ID)) == 0 || g.e.Population(p.ID) == 0 {
			t.Errorf("%s has no farms or no people", p.Key)
		}
		if goods := g.e.Yields(g.w, p.ID); len(goods) == 0 || !slices.IsSorted(goods) {
			t.Errorf("%s yields %v", p.Key, goods)
		}
	}
	want := 0
	for _, n := range g.w.Content().Nations.All() {
		if n.Minor {
			want += len(n.Provinces)
		}
	}
	if len(land) != want || want == 0 {
		t.Errorf("%d provinces, want %d", len(land), want)
	}
	for tick := range kernel.Tick(120) {
		if err := errors.Join(g.e.Run(g.w, g.l, tick*300), g.l.Check()); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.e.Govern(g.w, g.l, goodName); err != nil {
		t.Fatal(err)
	}
	for _, p := range land {
		if g.e.People(p.ID) != people[p.ID] {
			t.Errorf("the people of %s changed from %+v to %+v", p.Key, people[p.ID], g.e.People(p.ID))
		}
	}
	for n := range g.w.Minors() {
		if len(maps.Collect(g.l.Balances(NationAccount(n.ID)))) != 0 {
			t.Errorf("%s has goods", n.Key)
		}
	}
	if g.e.Yields(g.w, 0) != nil {
		t.Error("no province yields something")
	}
}

// A hidden deposit must not show in what a province yields.
func TestYieldsKeepDepositsHidden(t *testing.T) {
	g := newGame(t, someSeed)
	hidden := 0
	for d := range g.w.Deposits() {
		if !d.Hidden {
			continue
		}
		hidden++
		at := g.w.Tile(d.Hex).Province
		seen := slices.ContainsFunc(slices.Collect(g.w.Deposits()), func(o world.Deposit) bool {
			return !o.Hidden && o.Good == d.Good && g.w.Tile(o.Hex).Province == at
		})
		if got := slices.Contains(g.e.Yields(g.w, at), Asset(d.Good)); got != seen {
			t.Errorf("province %d yields %s: %t, want %t", at, d.Good, got, seen)
		}
	}
	if hidden == 0 {
		t.Error("no hidden deposit")
	}
}
