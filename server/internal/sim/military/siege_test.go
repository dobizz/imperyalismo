package military

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// war is a game with nothing but sieges: everybody is hostile to everybody else.
type war struct {
	*game
	forts  map[world.ProvinceID]bool
	allies map[[2]world.NationID]bool
	// The towns that the tests besiege, of three nations: a plain one, one with a fort and a capital.
	plain, walled, capital world.ProvinceID
	// Nations without a town among the targets.
	armies []world.NationID
}

func newWar(t *testing.T) *war {
	t.Helper()
	g := &war{game: newLab(t), forts: map[world.ProvinceID]bool{}, allies: map[[2]world.NationID]bool{}}
	// Targets have to be far apart, so that a unit is at no more than one of them.
	pick := func(key string) (world.NationID, world.ProvinceID) {
		t.Helper()
		nation, capital := g.home(key)
		for p := range g.w.Provinces() {
			if p.Owner == nation && p.ID != capital && g.town(p.ID).Distance(g.town(capital)) > 4 {
				return nation, p.ID
			}
		}
		t.Fatalf("%s has no far province", key)
		return 0, 0
	}
	_, g.plain = pick("france")
	_, g.walled = pick("ming_china")
	g.forts[g.walled] = true
	_, g.capital = g.home("songhai")
	for _, key := range []string{"england", "castile_and_aragon", "ottoman_empire"} {
		nation, _ := g.home(key)
		g.armies = append(g.armies, nation)
	}
	return g
}

func (g *war) sight() Sight {
	return Sight{
		Hostile:   func(a, b world.NationID) bool { return a != b },
		Allied:    func(a, b world.NationID) bool { return g.allies[[2]world.NationID{a, b}] },
		Fortified: func(id world.ProvinceID) bool { return g.forts[id] },
	}
}

// tickSieges runs the sieges for some ticks.
func (g *war) tickSieges(ticks kernel.Tick) {
	g.Helper()
	sight := g.sight()
	for range ticks {
		g.tick++
		if err := g.m.Besiege(g.w, sight, g.tick); err != nil {
			g.Fatal(err)
		}
	}
}

// at adds a unit on or next to the town of a province: side 6 is the town itself.
func (g *war) at(owner world.NationID, kind string, id world.ProvinceID, side int) world.Unit {
	g.Helper()
	town := g.town(id)
	hex := append(town.Neighbours(), town)[side]
	unit, err := g.w.AddUnit(owner, kind, hex)
	if err != nil {
		g.Fatal(err)
	}
	u, _ := g.w.Unit(unit)
	return u
}

func (g *war) kill(u world.Unit) {
	g.Helper()
	g.m.forget(u.ID)
	if err := g.w.RemoveUnit(u.ID); err != nil {
		g.Fatal(err)
	}
}

func (g *war) holder(id world.ProvinceID) world.NationID {
	p, _ := g.w.Province(id)
	return p.Holder()
}

func (g *war) owner(id world.ProvinceID) world.NationID {
	p, _ := g.w.Province(id)
	return p.Owner
}

func (g *war) siege(id world.ProvinceID, besieger world.NationID) (world.Siege, bool) {
	for s := range g.m.Sieges() {
		if s.Province == id && s.Besieger == besieger {
			return s, true
		}
	}
	return world.Siege{}, false
}

func (g *war) occupy(id world.ProvinceID, occupier world.NationID) {
	g.Helper()
	if err := g.w.Occupy(id, occupier, g.tick); err != nil {
		g.Fatal(err)
	}
}

// The minimum times of the balance in ticks: 2 hours, 6 with a fort and 12 for a capital.
const (
	townTicks    = 2 * 60 * 60 * 5
	fortTicks    = 6 * 60 * 60 * 5
	capitalTicks = 12 * 60 * 60 * 5
)

// However large the force, a town falls after exactly the time that it needs.
func TestOverwhelmingForceTakesExactlyTheMinimumTime(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		target func(g *war) world.ProvinceID
		ticks  kernel.Tick
	}{
		"town":    {func(g *war) world.ProvinceID { return g.plain }, townTicks},
		"fort":    {func(g *war) world.ProvinceID { return g.walled }, fortTicks},
		"capital": {func(g *war) world.ProvinceID { return g.capital }, capitalTicks},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newWar(t)
			id, army := tt.target(g), g.armies[0]
			for side := range 7 {
				for _, kind := range []string{"bombards", "pikemen", "lancers"} {
					g.at(army, kind, id, side)
				}
			}
			before := g.holder(id)
			g.tickSieges(1) // The force arrives.
			arrived := g.tick
			g.tickSieges(tt.ticks - 1)
			if s, ok := g.siege(id, army); !ok || g.holder(id) != before || s.Progress != tt.ticks-1 || s.Needed != tt.ticks || s.Pace != 100 {
				t.Fatalf("one tick before the end: %+v, held by %d", s, g.holder(id))
			}
			g.tickSieges(1)
			p, _ := g.w.Province(id)
			if p.Occupier != army || p.Owner != before || p.Since != arrived+tt.ticks {
				t.Fatalf("province = %+v, want occupied by %d at %d", p, army, arrived+tt.ticks)
			}
			if _, ok := g.siege(id, army); ok {
				t.Error("the siege of a fallen town stays")
			}
			g.check()
		})
	}
}

// No mixture of besiegers, coming and going, in any numbers, takes a town sooner than after the time it needs.
// The times are shortened, so that there are many sieges.
func TestNoForceIsFasterThanTheMinimum(t *testing.T) {
	t.Parallel()
	const town, fort, capital = 20, 60, 120
	kinds := []string{"pikemen", "archers", "lancers", "bombards", "galleons"}
	falls := map[string]int{}
	for seed := range uint64(150) {
		g := newWar(t)
		random := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // A repeatable test.
		g.m.rules.siege.town, g.m.rules.siege.fort, g.m.rules.siege.capital = town, fort, capital
		targets := []world.ProvinceID{g.plain, g.walled, g.capital}
		owners := []world.NationID{g.owner(g.plain), g.owner(g.walled), g.owner(g.capital)}
		nations := append(slices.Clone(g.armies), owners...)
		type pair struct {
			province world.ProvinceID
			nation   world.NationID
		}
		began := map[pair]kernel.Tick{} // When each siege that goes on began.
		var units []world.Unit
		arrive := func(count int) {
			nation := nations[random.IntN(len(nations))]
			id := targets[random.IntN(len(targets))]
			kind := kinds[random.IntN(len(kinds))]
			for range count {
				units = append(units, g.at(nation, kind, id, random.IntN(7)))
			}
		}
		arrive(1 + random.IntN(100))
		for range 500 {
			switch roll := random.IntN(40); {
			case roll < 3:
				arrive(1 + random.IntN(20))
			case roll == 3:
				arrive(100 + random.IntN(400)) // A huge army.
			case roll < 8 && len(units) > 0:
				for range min(len(units), 1+random.IntN(60)) {
					i := random.IntN(len(units))
					g.kill(units[i])
					units = slices.Delete(units, i, i+1)
				}
			}
			before := map[world.ProvinceID]world.Province{}
			for _, id := range targets {
				before[id], _ = g.w.Province(id)
			}
			g.tickSieges(1)
			for _, id := range targets {
				now, _ := g.w.Province(id)
				was := before[id]
				if now.Holder() == was.Holder() {
					continue
				}
				winner := now.Holder()
				least, kind := kernel.Tick(town), "town"
				switch nation, _ := g.w.Nation(was.Owner); {
				case was.Occupier != 0 && winner == was.Owner:
					kind = "liberation"
				case was.Occupier == 0 && nation.Capital == id:
					least, kind = capital, "capital"
				case g.forts[id]:
					least, kind = fort, "fort"
				}
				falls[kind]++
				start, ok := began[pair{id, winner}]
				if !ok || g.tick-start < least {
					t.Fatalf("seed %d: the %s fell after %d ticks (%t), the minimum is %d", seed, kind, g.tick-start, ok, least)
				}
				for key := range began {
					if key.province == id {
						delete(began, key)
					}
				}
			}
			going := map[pair]bool{}
			for s := range g.m.Sieges() {
				key := pair{s.Province, s.Besieger}
				going[key] = true
				if _, ok := began[key]; !ok {
					began[key] = g.tick
				}
				if s.Progress > g.tick-began[key] || s.Progress > s.Needed || s.Pace > 100 {
					t.Fatalf("seed %d: %+v after %d ticks", seed, s, g.tick-began[key])
				}
			}
			for key := range began {
				if !going[key] {
					delete(began, key)
				}
			}
		}
		g.check()
	}
	for _, kind := range []string{"town", "fort", "capital", "liberation"} {
		if falls[kind] < 5 {
			t.Errorf("only %d falls of a %s: %v", falls[kind], kind, falls)
		}
	}
}

func TestSiegePace(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		fort      bool
		besiegers []string
		garrison  []string
		weaken    bool // The besiegers are down to a quarter of their strength.
		pace      int
	}{
		"one unit at a town":           {false, []string{"pikemen"}, nil, false, 100},
		"a weak unit at a town":        {false, []string{"pikemen"}, nil, true, 25},
		"one unit at a fort":           {true, []string{"pikemen"}, nil, false, 25},
		"a weak unit at a fort":        {true, []string{"pikemen"}, nil, true, 0},
		"artillery at a fort":          {true, []string{"bombards"}, nil, false, 50},
		"artillery at a town":          {false, []string{"bombards"}, nil, true, 25},
		"four units at a fort":         {true, []string{"pikemen", "pikemen", "pikemen", "pikemen"}, nil, false, 100},
		"a garrison as strong":         {false, []string{"pikemen"}, []string{"pikemen"}, false, 0},
		"a stronger garrison":          {false, []string{"pikemen"}, []string{"pikemen", "archers"}, false, 0},
		"a garrison a third as strong": {false, []string{"pikemen", "pikemen", "pikemen"}, []string{"pikemen"}, false, 100},
		"a strong garrison":            {false, []string{"pikemen", "pikemen", "pikemen"}, []string{"pikemen", "pikemen"}, false, 50},
	} {
		g := newWar(t)
		id := g.plain
		if tt.fort {
			id = g.walled
		}
		for i, kind := range tt.besiegers {
			u := g.at(g.armies[0], kind, id, i%7)
			if tt.weaken {
				if err := g.w.SetStrength(u.ID, u.FullStrength/4); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, kind := range tt.garrison {
			g.at(g.owner(id), kind, id, 6)
		}
		g.tickSieges(11)
		if s, ok := g.siege(id, g.armies[0]); !ok || s.Pace != tt.pace || s.Progress != kernel.Tick(10*tt.pace/100) {
			t.Errorf("%s: %+v (%t), want pace %d", name, s, ok, tt.pace)
		}
	}
}

// Ships, routed units and those who are not hostile do not besiege, and nobody holds the town of a province
// without an owner.
func TestWhoBesieges(t *testing.T) {
	t.Parallel()
	g := newWar(t)
	g.at(g.armies[0], "galleons", g.plain, 0)
	routed := g.at(g.armies[0], "pikemen", g.plain, 1)
	if err := g.w.SetMorale(routed.ID, 0); err != nil {
		t.Fatal(err)
	}
	g.m.RoutBroken(g.w)
	g.at(g.owner(g.plain), "pikemen", g.plain, 6)
	g.tickSieges(5)
	if got := slices.Collect(g.m.Sieges()); len(got) != 0 {
		t.Fatalf("sieges = %+v", got)
	}

	g.at(g.armies[1], "pikemen", g.walled, 0)
	if err := g.m.Besiege(g.w, Sight{}, g.tick+1); err != nil { // No war.
		t.Fatal(err)
	}
	if got := slices.Collect(g.m.Sieges()); len(got) != 0 {
		t.Fatalf("sieges without war = %+v", got)
	}
	g.tickSieges(5)
	if _, ok := g.siege(g.walled, g.armies[1]); !ok {
		t.Fatal("no siege")
	}
	g.conquer(g.walled, 0)
	g.tickSieges(1)
	if got := slices.Collect(g.m.Sieges()); len(got) != 0 {
		t.Fatalf("sieges of a town that nobody holds = %+v", got)
	}
}

// A relief holds the progress, and without besiegers it fades four times as fast as it rose.
func TestReliefAndDecay(t *testing.T) {
	t.Parallel()
	g := newWar(t)
	army, ally := g.armies[0], g.armies[1]
	owner := g.owner(g.plain)
	g.allies[[2]world.NationID{owner, ally}] = true
	besieger := g.at(army, "pikemen", g.plain, 0)
	g.tickSieges(101)
	relief := g.at(ally, "pikemen", g.plain, 6)
	g.tickSieges(50)
	if s, _ := g.siege(g.plain, army); s.Progress != 100 || s.Pace != 0 {
		t.Fatalf("relieved: %+v", s)
	}
	if _, ok := g.siege(g.plain, ally); ok {
		t.Fatal("an ally besieges")
	}
	g.kill(relief)
	g.kill(besieger)
	g.tickSieges(20)
	if s, ok := g.siege(g.plain, army); !ok || s.Progress != 20 || s.Pace != 0 {
		t.Fatalf("after 20 ticks without besiegers: %+v (%t)", s, ok)
	}
	g.tickSieges(5)
	if s, ok := g.siege(g.plain, army); ok {
		t.Fatalf("not forgotten: %+v", s)
	}
}

func TestSurrenderRoutsTheFormerHolder(t *testing.T) {
	t.Parallel()
	g := newWar(t)
	g.m.rules.siege.town = 5
	army, owner := g.armies[0], g.owner(g.plain)
	for side := range 4 {
		g.at(army, "lancers", g.plain, side)
	}
	inside := g.at(owner, "pikemen", g.plain, 6)
	beside := g.at(owner, "pikemen", g.plain, 5)
	victor := g.at(army, "pikemen", g.plain, 6)
	g.tickSieges(6)
	if g.holder(g.plain) != army {
		t.Fatal("the town did not fall")
	}
	in, _ := g.w.Unit(inside.ID)
	out, _ := g.w.Unit(beside.ID)
	won, _ := g.w.Unit(victor.ID)
	if in.Morale != 0 || in.Hex != inside.Hex || g.m.Obeys(in.ID) || out != beside || won != victor || !g.m.Obeys(out.ID) {
		t.Errorf("inside = %+v, beside = %+v, victor = %+v", in, out, won)
	}
}

// Of several besiegers whose time is up in the same tick, the town goes to the strongest, and of equal ones to
// the nation with the lowest ID.
func TestTwoBesiegersFinishTogether(t *testing.T) {
	t.Parallel()
	for name, strongest := range map[string]int{"equal": -1, "the second": 1} {
		g := newWar(t)
		g.m.rules.siege.town = 5
		low, high := min(g.armies[0], g.armies[1]), max(g.armies[0], g.armies[1])
		g.at(high, "pikemen", g.plain, 0)
		g.at(low, "pikemen", g.plain, 1)
		want := low
		if strongest == 1 {
			g.at(high, "pikemen", g.plain, 2)
			want = high
		}
		g.tickSieges(6)
		if got := g.holder(g.plain); got != want || len(slices.Collect(g.m.Sieges())) != 0 {
			t.Errorf("%s: held by %d, want %d, sieges %v", name, got, want, slices.Collect(g.m.Sieges()))
		}
	}
}

// The owner takes back its town in the time of a plain town, and another nation can take it from the occupier.
func TestLiberationAndAThirdNation(t *testing.T) {
	t.Parallel()
	g := newWar(t)
	first, second := g.armies[0], g.armies[1]
	_, capital := g.home("ming_china")
	g.forts[capital] = true
	owner := g.owner(capital)
	g.occupy(capital, first)
	// The walls of the fort still count, so one unit would go at a quarter of the pace.
	var relief []world.Unit
	for side := range 4 {
		relief = append(relief, g.at(owner, "lancers", capital, side))
	}
	g.tickSieges(1)
	if s, _ := g.siege(capital, owner); s.Needed != townTicks {
		t.Fatalf("the owner needs %d", s.Needed)
	}
	g.tickSieges(townTicks)
	p, _ := g.w.Province(capital)
	if p.Occupier != 0 || p.Since != 0 || p.Owner != owner {
		t.Fatalf("not liberated: %+v", p)
	}
	for _, u := range relief {
		g.kill(u)
	}

	g.occupy(capital, first)
	g.at(second, "lancers", capital, 0)
	g.tickSieges(1)
	if s, _ := g.siege(capital, second); s.Needed != fortTicks {
		t.Fatalf("a third nation needs %d", s.Needed)
	}
	g.tickSieges(4 * fortTicks) // One unit against a fort goes at a quarter of the pace.
	if p, _ := g.w.Province(capital); p.Occupier != second || p.Owner != owner {
		t.Fatalf("not taken: %+v", p)
	}
}

// A fort that is finished during a siege makes it longer.
func TestFortFinishedDuringASiege(t *testing.T) {
	t.Parallel()
	g := newWar(t)
	for side := range 6 {
		g.at(g.armies[0], "pikemen", g.plain, side)
	}
	g.tickSieges(1000)
	g.forts[g.plain] = true
	g.tickSieges(1)
	if s, _ := g.siege(g.plain, g.armies[0]); s.Needed != fortTicks || s.Progress != 1000 {
		t.Errorf("siege = %+v", s)
	}
	g.m.EndSieges(g.plain)
	if got := slices.Collect(g.m.Sieges()); len(got) != 0 {
		t.Errorf("sieges = %+v", got)
	}
}

// A fort strikes one hostile unit on or next to its town in each round, and a plain town none.
func TestFortFire(t *testing.T) {
	t.Parallel()
	a := newArena(t)
	enemy, _ := a.home("england")
	owner, _ := a.home("france")
	var coast world.ProvinceID
	var water world.Hex
	for p := range a.w.Provinces() {
		if p.Owner != owner {
			continue
		}
		for _, h := range a.town(p.ID).Neighbours() {
			if q, _ := a.w.Province(a.w.Tile(h).Province); q.Sea && coast == 0 {
				coast, water = p.ID, h
			}
		}
	}
	if coast == 0 {
		t.Fatal("France has no town by the sea")
	}
	forts := map[world.ProvinceID]bool{coast: true}
	fire := func() {
		t.Helper()
		sight := a.sight()
		sight.Fortified = func(id world.ProvinceID) bool { return forts[id] }
		for range 3 {
			a.tick += roundTicks - a.tick%roundTicks
			if err := a.m.Fight(a.w, sight, a.tick); err != nil {
				t.Fatal(err)
			}
		}
	}
	a.seed(1)
	ship := a.add(enemy, "galleons", water)
	fire()
	if !a.harmed(ship) {
		t.Error("the ship is not harmed")
	}
	a.clear()
	land := a.add(enemy, "pikemen", a.town(coast))
	forts[coast] = false
	fire()
	if a.harmed(land) {
		t.Error("a plain town strikes")
	}
	forts[coast] = true
	fire()
	if !a.harmed(land) {
		t.Error("the fort does not strike")
	}
	// The town is now held by the other side, so its fort is theirs.
	if err := a.w.Occupy(coast, enemy, a.tick); err != nil {
		t.Fatal(err)
	}
	a.clear()
	theirs := a.add(enemy, "pikemen", a.town(coast))
	ours := a.add(owner, "pikemen", a.town(coast))
	before := a.left(ours)
	a.m.SetStance(theirs, world.HoldStance)
	a.hostile = func(x, _ world.NationID) bool { return x == enemy }
	fire()
	if a.harmed(theirs) || a.left(ours) >= before {
		t.Errorf("theirs has %d and ours %d", a.left(theirs), a.left(ours))
	}
}

func TestSiegesAreSaved(t *testing.T) {
	t.Parallel()
	g := newWar(t)
	for _, army := range g.armies {
		g.at(army, "pikemen", g.plain, 0)
		g.at(army, "pikemen", g.walled, 0)
	}
	g.tickSieges(100)
	save := func(m *Military) []byte {
		loop, err := kernel.NewLoop([]byte(someSeed), saved{m})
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
	if _, err := kernel.DecodeState(data, saved{restored}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(save(restored), data) || !slices.Equal(slices.Collect(restored.Sieges()), slices.Collect(g.m.Sieges())) {
		t.Errorf("restored sieges differ: %v", slices.Collect(restored.Sieges()))
	}
	for range g.m.Sieges() {
		break // Whoever reads them may stop.
	}

	good := slices.Clone(g.m.sieges)
	for name, spoil := range map[string]func(s []siege){
		"out of order":      func(s []siege) { s[0], s[1] = s[1], s[0] },
		"twice":             func(s []siege) { s[1] = s[0] },
		"no province":       func(s []siege) { s[len(s)-1].province = 60_000 },
		"no besieger":       func(s []siege) { s[0].besieger = 0 },
		"of the holder":     func(s []siege) { s[0].besieger = g.owner(s[0].province) },
		"nothing needed":    func(s []siege) { s[0].needed = 0 },
		"negative progress": func(s []siege) { s[0].progress = -1 },
		"negative pace":     func(s []siege) { s[0].pace = -1 },
		"too fast":          func(s []siege) { s[0].pace = 101 },
	} {
		g.m.sieges = slices.Clone(good)
		spoil(g.m.sieges)
		if err := g.m.Validate(g.w, g.l); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// saved is the military with only its sieges as state.
type saved struct{ m *Military }

func (s saved) State(c *kernel.Coder) { s.m.StateSieges(c) }

// An occupied province trains nothing for its owner, is no home, and its town serves the occupier.
func TestOccupationAndTheArmies(t *testing.T) {
	t.Parallel()
	g := newWar(t)
	nation, capital := g.home("ming_china")
	army := g.armies[0]
	g.give(nation, "arms", 1000)
	g.give(nation, economy.Money, 60_000)
	g.settle(capital, 5000)
	g.recruit(nation, capital, "pikemen")
	g.occupy(capital, army)
	g.train()
	if q := g.m.Queue(capital); q[0].Done != 0 || q[0].People != 0 {
		t.Errorf("an occupied province trains: %+v", q)
	}

	u := g.at(nation, "pikemen", capital, 6)
	if atHome(g.w, u, false, &Sight{}) {
		t.Error("an occupied province is home to its owner")
	}
	if home := homeOf(g.w, u); home == 0 || home == capital {
		t.Errorf("people go to %d", home)
	}
	for p := range g.w.Provinces() {
		if p.Owner == nation && p.ID != capital {
			g.occupy(p.ID, army)
		}
	}
	if home := homeOf(g.w, u); home == 0 {
		t.Error("a nation with only occupied provinces has nowhere to send people")
	}

	town := g.town(capital)
	bases := make([]economy.SupplyBase, 0)
	for p := range g.w.Provinces() {
		bases = append(bases, economy.SupplyBase{Connected: p.Owner == army && !p.Sea})
	}
	supply := &supplier{Military: g.m, w: g.w, bases: bases}
	fleeing := &turn{Military: g.m, w: g.w}
	for name, list := range map[string][]world.Hex{
		"supply": supply.sources(army, false), "havens": fleeing.havens(army, false),
	} {
		if !slices.Contains(list, town) {
			t.Errorf("%s: the occupied town does not serve the occupier", name)
		}
	}
	for name, list := range map[string][]world.Hex{
		"sea supply": supply.sources(army, true), "supply of the owner": supply.sources(nation, false),
		"havens of the owner": fleeing.havens(nation, false),
	} {
		if slices.Contains(list, town) {
			t.Errorf("%s: it has the occupied town", name)
		}
	}
}

// A unit aboard is on the hex of its ship, which can be next to a town. It does not besiege the
// town until it has landed.
func TestNobodyBesiegesFromAShip(t *testing.T) {
	t.Parallel()
	g := newWar(t)
	army := g.armies[0]
	var target world.ProvinceID
	var water world.Hex
	for p := range g.w.Provinces() {
		if p.Sea || p.Owner == 0 || p.Owner == army || target != 0 {
			continue
		}
		sides := g.town(p.ID).Neighbours()
		if i := slices.IndexFunc(sides, func(h world.Hex) bool { return g.w.Tile(h).Terrain.IsSea() }); i >= 0 {
			target, water = p.ID, sides[i]
		}
	}
	if target == 0 {
		t.Fatal("no town at the sea")
	}
	add := func(kind string, at world.Hex) world.UnitID {
		id, err := g.w.AddUnit(army, kind, at)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ship, soldiers := add("galleons", water), add("pikemen", g.town(target))
	if err := g.w.Board(soldiers, ship); err != nil {
		t.Fatal(err)
	}
	g.tickSieges(5)
	if got := slices.Collect(g.m.Sieges()); len(got) != 0 {
		t.Fatalf("sieges from a ship = %+v", got)
	}
	if err := g.w.Land(soldiers, g.town(target)); err != nil {
		t.Fatal(err)
	}
	g.tickSieges(5)
	if _, ok := g.siege(target, army); !ok {
		t.Error("no siege after landing")
	}
}
