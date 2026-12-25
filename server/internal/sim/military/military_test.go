package military

import (
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"sync"
	"testing"
	"unsafe"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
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

const (
	someSeed = "a seed for the military"
	weekYear = 10_080 // The game year of a match of 7 days, in ticks.
)

// game is the part of a match that the military needs.
type game struct {
	*testing.T
	w *world.World
	l *economy.Ledger
	e *economy.Economy
	m *Military

	tick kernel.Tick // The last economy tick.
}

// newLab returns a game of all nations on the real map, in which nobody has money and no province has
// people. No nation gets any credit, so one that cannot pay is insolvent at once.
func newLab(t *testing.T) *game {
	t.Helper()
	var nations []string
	for key := range realContent().Nations.All() {
		nations = append(nations, key)
	}
	g := &game{T: t, l: economy.NewLedger(realContent())}
	var err error
	if g.w, err = world.New(realContent(), nations); err != nil {
		t.Fatal(err)
	}
	if g.e, err = economy.New(g.w); err != nil {
		t.Fatal(err)
	}
	if g.m, err = New(g.w); err != nil {
		t.Fatal(err)
	}
	return g
}

// newGame returns the start of a match.
func newGame(t *testing.T) *game {
	t.Helper()
	g := newLab(t)
	random, err := kernel.NewStream([]byte(someSeed), world.DepositStream)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(g.w.PlaceDeposits(random), g.e.Start(g.w, g.l, weekYear)); err != nil {
		t.Fatal(err)
	}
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

func (g *game) town(id world.ProvinceID) world.Hex {
	p, _ := g.w.Province(id)
	town, _ := g.w.Town(p.Town)
	return town.Hex
}

func (g *game) give(id world.NationID, asset economy.Asset, q kernel.Quantity) {
	g.Helper()
	g.move(economy.Transfer{From: economy.Outside, To: economy.NationAccount(id), Asset: asset, Amount: q, Reason: economy.Endowment})
}

func (g *game) move(t economy.Transfer) {
	g.Helper()
	if err := g.l.Move(t); err != nil {
		g.Fatal(err)
	}
}

func (g *game) has(id world.NationID, asset economy.Asset) kernel.Quantity {
	return g.l.Balance(economy.NationAccount(id), asset)
}

func (g *game) settle(id world.ProvinceID, people kernel.Quantity) {
	g.Helper()
	if err := g.e.Discharge(id, people); err != nil {
		g.Fatal(err)
	}
}

func (g *game) check() {
	g.Helper()
	if err := errors.Join(g.l.Check(), g.m.Validate(g.w, g.l)); err != nil {
		g.Fatal(err)
	}
}

// train is one economy tick of the military alone.
func (g *game) train() {
	g.Helper()
	if err := g.m.Run(g.w, g.e, g.l, Sight{}); err != nil {
		g.Fatal(err)
	}
	g.check()
}

// run is one economy tick.
func (g *game) run() {
	g.Helper()
	g.tick += kernel.Tick(kernel.Economy)
	if err := g.e.Run(g.w, g.l, g.tick); err != nil {
		g.Fatal(err)
	}
	g.train()
}

func (g *game) order(nation world.NationID, id world.ProvinceID, unit string) kernel.Result {
	g.Helper()
	result, err := g.m.Recruit(g.e, g.l, nation, id, unit)
	if err != nil {
		g.Fatal(err)
	}
	g.check()
	return result
}

func (g *game) recruit(nation world.NationID, id world.ProvinceID, unit string) {
	g.Helper()
	if result := g.order(nation, id, unit); result != kernel.Accepted {
		g.Fatalf("%s: result %d", unit, result)
	}
}

func (g *game) units() []world.Unit { return slices.Collect(g.w.Units()) }

// conquer gives a province another owner. No rule does that yet, so the test reaches into the world.
func (g *game) conquer(id world.ProvinceID, owner world.NationID) {
	field := reflect.ValueOf(g.w).Elem().FieldByName("provinces").FieldByName("rows")
	rows := unsafe.Slice((*world.Province)(field.UnsafePointer()), field.Len()) //nolint:gosec // See above.
	rows[id-1].Owner = owner
}

func TestRecruitment(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	g.recruit(nation, capital, "pikemen") // 60 ducats, 1 arms and 1 unit of people for 15 ticks.
	waits := func(missing string) {
		t.Helper()
		before := [2]kernel.Quantity{g.has(nation, economy.Money), g.e.Population(capital)}
		g.train()
		after := [2]kernel.Quantity{g.has(nation, economy.Money), g.e.Population(capital)}
		if q := g.m.Queue(capital); len(q) != 1 || q[0] != (Recruits{ID: 1, Unit: "pikemen", Time: 15}) || before != after {
			t.Fatalf("without %s: queue %+v, money and people %v, were %v", missing, q, after, before)
		}
	}
	waits("anything")
	g.give(nation, economy.Money, 60_000)
	waits("arms and people")
	g.give(nation, "arms", 1000)
	waits("people")
	g.settle(capital, 1999)
	waits("enough people to leave one behind")
	g.settle(capital, 1)
	for done := range int64(14) {
		g.train()
		if q := g.m.Queue(capital); q[0].Done != done+1 || q[0].People != 1000 || len(g.units()) != 0 {
			t.Fatalf("after %d ticks: %+v", done+1, q)
		}
	}
	if g.has(nation, economy.Money) != 0 || g.has(nation, "arms") != 0 || g.e.Population(capital) != 1000 {
		t.Error("the cost and the people were not set aside")
	}
	g.train()
	want := world.Unit{ID: 1, Owner: nation, Type: "pikemen", Hex: g.town(capital), Morale: world.FullMorale, Strength: 10_000, FullStrength: 10_000}
	if u := g.units(); len(u) != 1 || u[0] != want || len(g.m.Queue(capital)) != 0 {
		t.Fatalf("units = %+v, want %+v", u, want)
	}
	if g.l.Flow(economy.Recruitment, economy.Money) != 60_000 || g.l.Flow(economy.Recruitment, "arms") != 1000 || len(g.l.Accounts()) != 0 {
		t.Error("the cost was not used up once")
	}
}

// Only laborers join. Trained workers stay, even if the province has more than enough of them.
func TestOnlyLaborersAreRecruited(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	g.settle(capital, 4000)
	for _, asset := range []economy.Asset{economy.Money, "paper", "arms", "grain"} {
		g.give(nation, asset, 9_000_000)
	}
	if err := g.e.Train(g.l, nation, capital, 4, 0); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := g.e.Run(g.w, g.l, 300); err != nil {
			t.Fatal(err)
		}
	}
	g.recruit(nation, capital, "pikemen")
	g.recruit(nation, capital, "pikemen")
	for range 20 {
		g.train()
	}
	if p := g.e.People(capital); p.Laborers != 0 || p.Artisans != 3000 || len(g.units()) != 1 || g.m.Queue(capital)[0].People != 0 {
		t.Errorf("people = %+v with %d units", p, len(g.units()))
	}
}

func TestCancelRefunds(t *testing.T) {
	for _, tt := range []struct {
		ticks       int
		money, arms kernel.Quantity
	}{
		{0, 60_000, 1000}, // Nothing was set aside.
		{1, 56_000, 933},
		{14, 4000, 66},
	} {
		g := newLab(t)
		nation, capital := g.home("ming_china")
		g.give(nation, economy.Money, 60_000)
		g.give(nation, "arms", 1000)
		g.settle(capital, 5000)
		g.recruit(nation, capital, "pikemen")
		for range tt.ticks {
			g.train()
		}
		if err := g.m.Cancel(g.e, g.l, capital, 1); err != nil {
			t.Fatal(err)
		}
		g.check()
		if g.has(nation, economy.Money) != tt.money || g.has(nation, "arms") != tt.arms || g.e.Population(capital) != 5000 || len(g.m.Queue(capital)) != 0 {
			t.Errorf("after %d ticks: %d money, %d arms and %d people, want %d, %d and all",
				tt.ticks, g.has(nation, economy.Money), g.has(nation, "arms"), g.e.Population(capital), tt.money, tt.arms)
		}
	}
}

func TestReorder(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	g.give(nation, economy.Money, 50_000)
	g.give(nation, "lumber", 2000)
	g.settle(capital, 9000)
	for range 3 {
		g.recruit(nation, capital, "archers")
	}
	g.train()
	for _, tt := range []struct {
		entry    uint32
		position int
		want     []uint32
	}{
		{1, 1, []uint32{2, 1, 3}},
		{1, math.MaxUint32, []uint32{2, 3, 1}},
		{3, 0, []uint32{3, 2, 1}},
		{2, 1, []uint32{3, 2, 1}},
	} {
		g.m.MoveInQueue(capital, tt.entry, tt.position)
		g.check()
		var got []uint32
		for _, r := range g.m.Queue(capital) {
			got = append(got, r.ID)
		}
		if !slices.Equal(got, tt.want) {
			t.Fatalf("moving %d to %d gives %v, want %v", tt.entry, tt.position, got, tt.want)
		}
	}
	g.train() // The front has no money, and those in training wait for their turn.
	if q := g.m.Queue(capital); q[0].Done != 0 || q[2].People == 0 || q[2].Done != 1 {
		t.Errorf("queue = %+v", q)
	}
}

func TestRecruitRefuses(t *testing.T) {
	g := newLab(t)
	ming, coast := g.home("ming_china")
	songhai, desert := g.home("songhai")
	for key, u := range realContent().Units.All() {
		wantCoast, wantInland := kernel.Accepted, kernel.Accepted
		if u.Naval() {
			wantInland = kernel.InvalidTarget
		}
		if len(u.Requires) > 0 {
			wantCoast, wantInland = kernel.NotAble, max(wantInland, kernel.InvalidTarget)
			if !u.Naval() {
				wantInland = kernel.NotAble
			}
		}
		g.m.province(coast).queue = nil
		g.m.province(desert).queue = nil
		if got := g.order(ming, coast, key); got != wantCoast {
			t.Errorf("%s on the coast: result %d, want %d", key, got, wantCoast)
		}
		if got := g.order(songhai, desert, key); got != wantInland {
			t.Errorf("%s inland: result %d, want %d", key, got, wantInland)
		}
	}
	if got := g.order(ming, coast, "laser"); got != kernel.Malformed {
		t.Errorf("no such unit: result %d", got)
	}
	g.m.province(coast).queue = nil
	for range 8 {
		g.recruit(ming, coast, "archers")
	}
	if got := g.order(ming, coast, "archers"); got != kernel.NotAble {
		t.Errorf("a ninth unit: result %d", got)
	}
	if g.m.Queue(0) != nil || g.m.Queued(ming, 0, 1) || g.m.Queued(ming, coast, 99) || g.m.Queued(songhai, coast, 1) {
		t.Error("something is queued that is not")
	}
}

func TestHarbours(t *testing.T) {
	g := newLab(t)
	with, without := 0, 0
	for p := range g.w.Provinces() {
		h := g.m.rules.harbours[p.ID-1]
		if !h.exists {
			without++
			continue
		}
		with++
		if p.Sea || !g.w.Tile(h.hex).Terrain.IsSea() || !slices.ContainsFunc(h.hex.Neighbours(), func(n world.Hex) bool {
			return g.w.Tile(n).Province == p.ID
		}) {
			t.Errorf("the harbour of %s is not at its coast", p.Key)
		}
	}
	if with < 100 || without < 100 {
		t.Errorf("%d provinces with a harbour and %d without", with, without)
	}
	// Every hex of the sea next to the land of one province, the slow way.
	_, capital := g.home("venice")
	town := g.town(capital)
	nearest := math.MaxInt
	for row := range world.Height {
		for col := range world.Width {
			h, _ := world.HexAt(col, row)
			if g.w.Tile(h).Province != capital {
				continue
			}
			for _, n := range h.Neighbours() {
				if g.w.Tile(n).Terrain.IsSea() {
					nearest = min(nearest, town.Distance(n))
				}
			}
		}
	}
	if got := town.Distance(g.m.rules.harbours[capital-1].hex); got != nearest {
		t.Errorf("the harbour of Venice is %d hexes from the town, want %d", got, nearest)
	}
}

func TestShipsAppearAtSea(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("venice")
	for _, asset := range []economy.Asset{economy.Money, "lumber", "fabric"} {
		g.give(nation, asset, 200_000)
	}
	g.settle(capital, 5000)
	g.recruit(nation, capital, "galleys")
	for range 40 {
		g.train()
	}
	u := g.units()
	if len(u) != 1 || !g.w.Tile(u[0].Hex).Terrain.IsSea() || u[0].Hex != g.m.rules.harbours[capital-1].hex {
		t.Errorf("units = %+v", u)
	}
}

// A nation that lost a province gets back its money, and the people stay at home.
func TestLostProvinceDropsTheQueue(t *testing.T) {
	for _, reorder := range []bool{false, true} {
		g := newLab(t)
		nation, capital := g.home("ming_china")
		venice, _ := g.home("venice")
		g.give(nation, economy.Money, 60_000)
		g.give(nation, "arms", 1000)
		g.settle(capital, 5000)
		g.recruit(nation, capital, "pikemen")
		for range 3 {
			g.train()
		}
		g.conquer(capital, venice)
		if reorder { // The new owner may be faster than the economy tick.
			g.recruit(venice, capital, "archers")
		} else {
			g.train()
		}
		if q := g.m.Queue(capital); reorder && (len(q) == 0 || q[0].ID != 1) {
			t.Errorf("queue %+v, want numbers that start again", q)
		}
		if g.has(nation, economy.Money) != 48_000 || g.e.Population(capital) != 5000 ||
			len(g.m.Queue(capital)) != map[bool]int{false: 0, true: 1}[reorder] {
			t.Errorf("%d money back, %d people, queue %+v", g.has(nation, economy.Money), g.e.Population(capital), g.m.Queue(capital))
		}
	}
}

// The second half of the check of task P5-02, and the effect of insolvency on recruitment.
func TestUnpaidUnitsLoseMorale(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	venice, lagoon := g.home("venice")
	g.settle(capital, 5000)
	g.recruit(nation, capital, "archers")
	for _, u := range []struct {
		owner world.NationID
		at    world.ProvinceID
	}{{nation, capital}, {nation, capital}, {venice, lagoon}} {
		for range 10 {
			if _, err := g.w.AddUnit(u.owner, "swordsmen", g.town(u.at)); err != nil {
				t.Fatal(err)
			}
		}
	}
	g.give(nation, "lumber", 2000)
	g.give(nation, "grain", 1_000_000_000) // Hunger is another matter, see supply_test.go.
	g.give(venice, "grain", 1_000_000_000)
	g.give(venice, economy.Money, 1_000_000_000)
	morale := func(want kernel.Quantity) {
		t.Helper()
		for _, u := range g.units() {
			if u.Owner == venice && u.Morale != world.FullMorale || u.Owner == nation && u.Morale != want {
				t.Fatalf("morale of %s = %d, want %d", u.Type, u.Morale, want)
			}
		}
	}
	for n := range kernel.Quantity(20) {
		g.run()
		morale(world.FullMorale - (n + 1))
	}
	if g.e.Finances(g.l, nation).Stage != economy.Insolvent || g.m.Queue(capital)[0].People != 0 {
		t.Error("the nation is not insolvent, or recruits")
	}
	g.give(nation, economy.Money, 1_000_000_000)
	g.run()
	morale(world.FullMorale) // 20 thousandths come back within a minute of peace.
	for range 5 {
		g.run()
	}
	if g.m.Queue(capital)[0].Done != 6 {
		t.Error("recruitment did not go on")
	}
	// Money for the training is set aside, and still the training rests.
	insolvent := map[world.NationID]bool{nation: true}
	if err := g.m.train(g.w, g.e, g.l, insolvent); err != nil || g.m.Queue(capital)[0].Done != 6 {
		t.Errorf("an insolvent nation trains: %v", err)
	}
	for range 1100 {
		if err := g.m.pay(g.w, insolvent, nil, Sight{}); err != nil {
			t.Fatal(err)
		}
	}
	morale(0)
	// Units without morale rout, and obey nobody until they are paid.
	for _, u := range g.units() {
		if u.Owner == nation && g.m.Obeys(u.ID) {
			t.Fatalf("an unpaid unit does not rout: %+v", u)
		}
	}
}

func TestCiviliansHaveNoMorale(t *testing.T) {
	g := newLab(t)
	nation, _ := g.home("venice")
	id, err := g.w.AddUnit(nation, "pikemen", world.Hex{})
	if err != nil {
		t.Fatal(err)
	}
	g.m.rules.units = nil // As if pikemen had no class.
	if err := g.m.pay(g.w, map[world.NationID]bool{nation: true}, nil, Sight{}); err != nil {
		t.Fatal(err)
	}
	u, _ := g.w.Unit(id)
	if result, err := g.m.Disband(g.w, g.e, u); u.Morale != world.FullMorale || result != kernel.NotAble || err != nil {
		t.Errorf("unit = %+v, disbanding gives %d, %v", u, result, err)
	}
}

func TestDisband(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	_, abroad := g.home("japan")
	province := capital
	for p := range g.w.Provinces() { // Another one, to see that people do not always go to the capital.
		if p.Owner == nation && p.ID != capital {
			province = p.ID
		}
	}
	nearest, distance := world.ProvinceID(0), math.MaxInt
	for p := range g.w.Provinces() {
		if d := g.town(p.ID).Distance(g.town(abroad)); p.Owner == nation && d < distance {
			nearest, distance = p.ID, d
		}
	}
	for name, tt := range map[string]struct {
		at   world.Hex
		want world.ProvinceID
	}{
		"in the capital":   {g.town(capital), capital},
		"in a province":    {g.town(province), province},
		"in a foreign one": {g.town(abroad), nearest},
	} {
		id, err := g.w.AddUnit(nation, "lancers", tt.at)
		if err != nil {
			t.Fatal(err)
		}
		u, _ := g.w.Unit(id)
		before := g.e.Population(tt.want)
		if result, err := g.m.Disband(g.w, g.e, u); result != kernel.Accepted || err != nil {
			t.Fatalf("%s: result %d, %v", name, result, err)
		}
		if _, ok := g.w.Unit(id); ok || g.e.Population(tt.want) != before+2000 {
			t.Errorf("%s: unit exists %v, %d people", name, ok, g.e.Population(tt.want)-before)
		}
	}
	if len(g.l.Accounts()) != 0 {
		t.Error("disbanding gave something back")
	}

	u := world.Unit{Owner: nation, Type: "lancers", Hex: g.town(capital)}
	if _, err := g.m.Disband(g.w, g.e, u); !errors.Is(err, world.ErrNoUnit) {
		t.Errorf("a missing unit: %v", err)
	}
	g.settle(capital, math.MaxInt64-g.e.Population(capital))
	if _, err := g.m.Disband(g.w, g.e, u); !errors.Is(err, kernel.ErrOverflow) {
		t.Errorf("a full province: %v", err)
	}
	for p := range g.w.Provinces() {
		if p.Owner == nation {
			g.conquer(p.ID, 0)
		}
	}
	id, _ := g.w.AddUnit(nation, "lancers", g.town(capital))
	u, _ = g.w.Unit(id)
	if result, err := g.m.Disband(g.w, g.e, u); result != kernel.NotAble || err != nil {
		t.Errorf("a nation without land: result %d, %v", result, err)
	}
	g.run() // Neither its units nor its queues stop the match.
}

// people counts everybody: at home, in training and in units.
func (g *game) people() kernel.Quantity {
	var total kernel.Quantity
	for p := range g.w.Provinces() {
		total += g.e.Population(p.ID)
		for _, r := range g.m.Queue(p.ID) {
			total += r.People
		}
	}
	for u := range g.w.Units() {
		rule, _ := realContent().Units.Get(u.Type)
		total += kernel.Quantity(rule.Population)
	}
	return total
}

// used returns the part of a cost that some recruits have used up.
func used(r Recruits, cost int64) kernel.Quantity {
	if r.People == 0 {
		return 0
	}
	return kernel.Quantity(cost - cost*(r.Time-r.Done)/r.Time)
}

// The first half of the check of task P5-02: people, goods and money are conserved whatever happens. What
// recruitment used up must be exactly the cost of the units that were finished, and of the training that
// was cancelled.
func TestRandomRecruitmentConserves(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 2)) //nolint:gosec // A fixed seed repeats the test.
	g := newGame(t)
	var owned []world.ProvinceID
	for p := range g.w.Provinces() {
		if p.Owner != 0 && len(owned) < 60 {
			owned = append(owned, p.ID)
		}
	}
	nations := world.NationID(realContent().Nations.Len()) //nolint:gosec // Few.
	assets := g.l.Assets()
	for n := range nations {
		for _, asset := range assets {
			g.give(n+1, asset, 2_000_000)
		}
	}
	var kinds []string
	for key := range realContent().Units.All() {
		kinds = append(kinds, key)
	}
	g.m.rules.supply.starveLoss = 0 // Units that starve take their people with them.
	people := g.people()
	spent := map[economy.Asset]kernel.Quantity{}
	spend := func(r Recruits) {
		u, _ := realContent().Units.Get(r.Unit)
		spent[economy.Money] += used(r, u.Cost.Money)
		for _, c := range u.Cost.Goods {
			spent[economy.Asset(c.Good)] += used(r, c.Amount)
		}
	}
	done := map[string]int{}
	for tick := range 1500 {
		for range 4 {
			id := owned[random.IntN(len(owned))]
			p, _ := g.w.Province(id)
			queue := g.m.Queue(id)
			switch action := random.IntN(20); {
			case action < 10:
				if g.m.province(id).recruiter != p.Owner { // The order drops the queue.
					for _, r := range queue {
						spend(r)
					}
				}
				if g.order(p.Owner, id, kinds[random.IntN(len(kinds))]) == kernel.Accepted {
					done["recruited"]++
				}
			case action == 10:
				g.conquer(id, 1+world.NationID(random.IntN(int(nations)))) //nolint:gosec // Few.
				done["conquered"]++
			case action == 11:
				if units := g.units(); len(units) > 0 {
					result, err := g.m.Disband(g.w, g.e, units[random.IntN(len(units))])
					if err != nil {
						t.Fatal(err)
					}
					if result == kernel.Accepted {
						done["disbanded"]++
					}
				}
			case len(queue) == 0 || !g.m.Queued(p.Owner, id, queue[0].ID):
			case action < 15:
				g.m.MoveInQueue(id, queue[random.IntN(len(queue))].ID, random.IntN(10))
			case action == 15:
				r := queue[random.IntN(len(queue))]
				spend(r)
				if err := g.m.Cancel(g.e, g.l, id, r.ID); err != nil {
					t.Fatal(err)
				}
				done["cancelled"]++
			}
		}
		if tick%2 == 0 {
			newest := world.UnitID(0)
			for u := range g.w.Units() {
				newest = u.ID
			}
			for _, id := range owned {
				if p, _ := g.w.Province(id); g.m.province(id).recruiter != p.Owner {
					for _, r := range g.m.Queue(id) {
						spend(r)
					}
				}
			}
			g.run()
			for u := range g.w.Units() {
				if u.ID > newest {
					spend(Recruits{Unit: u.Type, Done: 1, Time: 1, People: 1})
					done["finished"]++
				}
			}
		}
		g.check()
		if now := g.people(); now != people {
			t.Fatalf("tick %d: %d people, want %d", tick, now, people)
		}
		for _, asset := range assets {
			if got := g.l.Flow(economy.Recruitment, asset); got != spent[asset] {
				t.Fatalf("tick %d: recruitment used %d of %s, want %d", tick, got, asset, spent[asset])
			}
		}
	}
	t.Log(done)
	for _, what := range []string{"recruited", "conquered", "disbanded", "cancelled", "finished"} {
		if done[what] < 20 {
			t.Errorf("%s only %d times", what, done[what])
		}
	}
	if err := g.e.Validate(g.w, g.l); err != nil {
		t.Error(err)
	}
}

func TestNewNeedsTheBalance(t *testing.T) {
	if _, err := New(worldtest.New()); !errors.Is(err, ErrBalance) {
		t.Errorf("New() = %v, want ErrBalance", err)
	}
}

func TestRunReportsABrokenLedger(t *testing.T) {
	for name, act := range map[string]func(*game, world.NationID, world.ProvinceID) error{
		"finish": func(g *game, _ world.NationID, id world.ProvinceID) error {
			g.m.province(id).queue[0].done = 14
			return g.m.Run(g.w, g.e, g.l, Sight{})
		},
		"cancel": func(g *game, _ world.NationID, id world.ProvinceID) error { return g.m.Cancel(g.e, g.l, id, 1) },
		"lose": func(g *game, _ world.NationID, id world.ProvinceID) error {
			g.conquer(id, 0)
			return g.m.Run(g.w, g.e, g.l, Sight{})
		},
		"take": func(g *game, nation world.NationID, id world.ProvinceID) error {
			_, err := g.m.Recruit(g.e, g.l, nation+1, id, "archers")
			return err
		},
	} {
		g := newLab(t)
		nation, capital := g.home("ming_china")
		g.give(nation, economy.Money, 60_000)
		g.give(nation, "arms", 1000)
		g.settle(capital, 5000)
		g.recruit(nation, capital, "pikemen")
		g.train()
		g.move(economy.Transfer{
			From: economy.RecruitmentAccount(1), To: economy.Outside, Asset: economy.Money, Amount: 1, Reason: economy.Recruitment,
		})
		if err := act(g, nation, capital); !errors.Is(err, economy.ErrInsufficient) {
			t.Errorf("%s: %v, want ErrInsufficient", name, err)
		}
	}
	g := newLab(t)
	nation, capital := g.home("ming_china")
	g.give(nation, economy.Money, 60_000)
	g.give(nation, "arms", 1000)
	g.settle(capital, 5000)
	g.recruit(nation, capital, "pikemen")
	g.m.lastEscrow = math.MaxUint32
	if err := g.m.Run(g.w, g.e, g.l, Sight{}); !errors.Is(err, economy.ErrAccount) {
		t.Errorf("out of accounts: %v, want ErrAccount", err)
	}
}

func TestValidate(t *testing.T) {
	inland := func(g *game) world.ProvinceID { _, id := g.home("songhai"); return id }
	for name, damage := range map[string]func(g *game, p *province){
		"recruiter that does not exist": func(_ *game, p *province) { p.recruiter = 99 },
		"recruits at sea": func(g *game, p *province) {
			for at := range g.w.Provinces() {
				if at.Sea {
					*g.m.province(at.ID), *p = *p, province{}
					return
				}
			}
		},
		"too many":         func(_ *game, p *province) { p.queue = make([]recruits, 9) },
		"no ID":            func(_ *game, p *province) { p.queue[1].id = 0 },
		"ID not given out": func(_ *game, p *province) { p.queue[1].id = 3 },
		"ID twice":         func(_ *game, p *province) { p.queue[1].id = 1 },
		"no such unit":     func(_ *game, p *province) { p.queue[1].kind = 99 },
		"negative unit":    func(_ *game, p *province) { p.queue[1].kind = -1 },
		"locked unit":      func(g *game, p *province) { p.queue[1].kind, _ = g.m.rules.find("bombards") },
		"ship inland": func(g *game, p *province) {
			p.queue[1].kind, _ = g.m.rules.find("junks")
			*g.m.province(inland(g)), *p = *p, province{}
		},
		"negative progress":    func(_ *game, p *province) { p.queue[0].done = -1 },
		"too much progress":    func(_ *game, p *province) { p.queue[0].done = 15 },
		"progress for free":    func(_ *game, p *province) { p.queue[1].done = 1 },
		"account twice":        func(_ *game, p *province) { p.queue[1].escrow = 1 },
		"account not given":    func(_ *game, p *province) { p.queue[0].escrow = 2 },
		"money without queue":  func(_ *game, p *province) { p.queue = nil },
		"cost of another unit": func(g *game, p *province) { p.queue[0].kind, _ = g.m.rules.find("archers") },
		"price too high":       func(_ *game, p *province) { p.queue[0].price = highestPrice + 1 },
		"negative price":       func(_ *game, p *province) { p.queue[0].price = -1 },
		"price of nothing":     func(_ *game, p *province) { p.queue[1].price = 100 },
		"time of nothing":      func(_ *game, p *province) { p.queue[1].time = 15 },
		"another price":        func(_ *game, p *province) { p.queue[0].price = 50 },
		"part of the cost": func(g *game, _ *province) {
			g.move(economy.Transfer{From: economy.RecruitmentAccount(1), To: economy.Outside, Asset: "arms", Amount: 1000, Reason: economy.Recruitment})
		},
	} {
		g := newLab(t)
		nation, capital := g.home("ming_china")
		g.give(nation, economy.Money, 60_000)
		g.give(nation, "arms", 1000)
		g.settle(capital, 5000)
		g.recruit(nation, capital, "pikemen")
		g.recruit(nation, capital, "archers")
		g.train()
		damage(g, g.m.province(capital))
		if err := g.m.Validate(g.w, g.l); !errors.Is(err, ErrState) {
			t.Errorf("%s: Validate() = %v, want ErrState", name, err)
		}
	}
}

func TestSavedMilitaryCarriesOn(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	g.give(nation, economy.Money, 60_000)
	g.give(nation, "arms", 1000)
	g.settle(capital, 5000)
	g.recruit(nation, capital, "pikemen")
	g.recruit(nation, capital, "junks")
	g.train()
	save := func(m *Military) []byte {
		loop, err := kernel.NewLoop([]byte(someSeed), m)
		if err != nil {
			t.Fatal(err)
		}
		data, err := kernel.EncodeState(loop)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	restored, err := New(g.w)
	if err != nil {
		t.Fatal(err)
	}
	data := save(g.m)
	if _, err := kernel.DecodeState(data, restored); err != nil {
		t.Fatal(err)
	}
	if err := restored.Validate(g.w, g.l); err != nil || !slices.Equal(save(restored), data) ||
		!slices.Equal(restored.Queue(capital), g.m.Queue(capital)) {
		t.Errorf("the restored queues differ: %v", err)
	}
}

// A province that changes hands trains no units any more: the recruits go home, and the nation gets back
// the part of the cost for the training that is not done.
func TestHandOverSendsTheRecruitsHome(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	g.settle(capital, 2000)
	g.give(nation, economy.Money, 60_000)
	g.give(nation, "arms", 1000)
	g.recruit(nation, capital, "pikemen")
	g.train()
	if err := g.m.HandOver(g.e, g.l, capital); err != nil {
		t.Fatal(err)
	}
	// One of 15 ticks was done.
	if got := g.has(nation, economy.Money); got != 56_000 || len(g.m.Queue(capital)) != 0 || g.e.Population(capital) != 2000 {
		t.Errorf("money %d, queue %v, people %d", got, g.m.Queue(capital), g.e.Population(capital))
	}
	g.check()
}
