package military

import (
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// depot is a game in which France holds only its capital province, so that all supply comes from one town.
type depot struct {
	*game
	france, england world.NationID
	capital         world.ProvinceID
	town            world.Hex
	// ground is what France takes every hex of the map for, unless it knows the real map.
	ground world.Terrain
	mapped bool
}

func newDepot(t *testing.T) *depot {
	t.Helper()
	d := &depot{game: newLab(t), ground: world.Plains}
	d.france, d.capital = d.home("france")
	d.england, _ = d.home("england")
	d.town = d.game.town(d.capital)
	for _, p := range slices.Collect(d.w.Provinces()) {
		if p.Owner == d.france && p.ID != d.capital {
			d.conquer(p.ID, 0)
		}
	}
	return d
}

func (d *depot) sight() Sight {
	if d.mapped {
		return Sight{Known: d.all}
	}
	return Sight{Known: func(world.NationID) world.Knowledge {
		return func(world.Hex) (world.Terrain, bool) { return d.ground, true }
	}}
}

// minute is one economy tick of the military.
func (d *depot) minute() {
	d.Helper()
	if err := d.m.Run(d.w, d.e, d.l, d.sight()); err != nil {
		d.Fatal(err)
	}
	d.check()
}

// away returns a hex outside the capital province that is a distance from the town.
func (d *depot) away(distance int) world.Hex {
	d.Helper()
	for _, h := range d.town.Range(distance) {
		if tile := d.w.Tile(h); h.Distance(d.town) == distance && !tile.Terrain.IsSea() && tile.Province != d.capital {
			return h
		}
	}
	d.Fatalf("no land at %d", distance)
	return world.Hex{}
}

func (d *depot) stored(kind string, at world.Hex) world.UnitID {
	d.Helper()
	id, err := d.m.AddUnit(d.w, d.france, kind, at)
	if err != nil {
		d.Fatal(err)
	}
	return id
}

func (d *depot) move(id world.UnitID, to world.Hex) {
	d.Helper()
	if err := d.w.MoveUnit(id, to); err != nil {
		d.Fatal(err)
	}
}

// overland returns a hex outside the capital province that is a distance from the town and has a way there.
func (d *depot) overland(distance int) world.Hex {
	d.Helper()
	for _, h := range d.town.Range(distance) {
		if h.Distance(d.town) == distance && !d.w.Tile(h).Terrain.IsSea() {
			if _, err := d.m.finder.Find(h, d.town, d.all(d.france), &d.m.rules.land); err == nil {
				return h
			}
		}
	}
	d.Fatalf("no way over land from %d away", distance)
	return world.Hex{}
}

// state is what a test expects of a unit after a minute.
type unitState struct {
	stage            world.SupplyStage
	morale, strength kernel.Quantity
	fighting         int64
}

func (d *depot) look(id world.UnitID) unitState {
	d.Helper()
	u := d.unit(id)
	return unitState{d.m.stage(id), u.Morale, u.Strength, d.m.fighting(id)}
}

// The check of task P5-06: an army beyond supply weakens on the schedule of "Supply" in docs/design/gameplay.md. It
// is followed minute by minute until it is gone.
func TestArmyBeyondSupply(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	d.give(d.france, "grain", 1_000_000) // It is not food that the army lacks, but a way to it.
	army := []world.UnitID{d.stored("pikemen", d.away(30)), d.stored("pikemen", d.away(30))}
	phases := []struct {
		from, to int // Minutes.
		stage    world.SupplyStage
		// morale and strength are those after the first minute of the phase, and lose what each later one takes.
		morale, loseMorale     kernel.Quantity
		strength, loseStrength kernel.Quantity
		fighting               int64
	}{
		{1, 10, world.OnRations, 1000, 0, 10_000, 0, 100},
		{11, 60, world.ShortOfSupply, 990, 10, 10_000, 0, 75},
		{61, 110, world.StarvingUnit, 490, 10, 9900, 100, 50},
		{111, 159, world.StarvingUnit, 0, 0, 4900, 100, 50},
	}
	minute := 0
	for _, p := range phases {
		for n := range kernel.Quantity(p.to - p.from + 1) {
			d.minute()
			minute++
			want := unitState{p.stage, p.morale - n*p.loseMorale, p.strength - n*p.loseStrength, p.fighting}
			for _, id := range army {
				if got := d.look(id); got != want {
					t.Fatalf("minute %d: %+v, want %+v", minute, got, want)
				}
			}
			if routed := !d.m.Obeys(army[0]); routed != (minute >= 110) {
				t.Fatalf("minute %d: routed = %t", minute, routed)
			}
		}
	}
	d.minute()
	if minute != 159 || len(d.units()) != 0 || len(d.m.shortages) != 0 || d.m.find(army[0]) != nil {
		t.Errorf("at minute 160 the army is still there: %v", d.units())
	}
	if d.has(d.france, "grain") != 1_000_000 {
		t.Error("an army out of reach drew food")
	}
}

func TestArmyComesBackIntoSupply(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	d.give(d.france, "grain", 1_000_000)
	id := d.stored("pikemen", d.away(30))
	for range 61 {
		d.minute()
	}
	if got := d.look(id); got != (unitState{world.StarvingUnit, 490, 9900, 50}) {
		t.Fatalf("before it comes back: %+v", got)
	}
	d.move(id, d.town)
	for minute := 1; minute <= 20; minute++ {
		d.minute()
		want := unitState{world.Supplied, min(490+kernel.Quantity(minute-12)*100, 1000), 9900, 100}
		switch {
		case minute <= 10: // Ticks 56 down to 11.
			want = unitState{world.ShortOfSupply, 490, 9900, 75}
		case minute <= 12: // 6 and 1.
			want = unitState{world.OnRations, 490, 9900, 100}
		}
		if got := d.look(id); got != want {
			t.Fatalf("%d minutes after it came back: %+v, want %+v", minute, got, want)
		}
	}
	if len(d.m.shortages) != 0 || d.has(d.france, "grain") != 1_000_000-20_000 {
		t.Errorf("shortages %v, grain %d", d.m.shortages, d.has(d.france, "grain"))
	}
}

// An army that is beyond supply for good routs and flees. At a town of its nation it is fed again, and it rallies
// when it has recovered.
func TestCutOffArmyRoutsHomeAndRallies(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	d.give(d.france, "grain", 1_000_000)
	d.mapped = true
	id := d.stored("pikemen", d.overland(30))
	routed, rallied := 0, 0
	for tick := kernel.Tick(1); tick <= 300*200 && rallied == 0; tick++ {
		if err := d.m.Advance(d.w, d.sight(), tick); err != nil {
			t.Fatal(err)
		}
		if tick%kernel.Tick(kernel.Economy) == 0 {
			d.minute()
		}
		switch minute := int(tick / kernel.Tick(kernel.Economy)); {
		case routed == 0 && !d.m.Obeys(id):
			routed = minute
		case routed != 0 && d.m.Obeys(id):
			rallied = minute
		}
	}
	if u := d.unit(id); routed != 110 || rallied == 0 || u.Hex != d.town || rallied != 164 || u.Strength != 1100 {
		t.Errorf("routed at minute %d and rallied at %d: %+v", routed, rallied, u)
	}
	t.Logf("routed at minute %d and rallied at %d", routed, rallied)
}

func TestSupplyRange(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		ground world.Terrain
		reach  int
	}{
		{"plains", world.Plains, 12},
		{"forest", world.Forest, 8},
		{"hills", world.Hills, 6},
		{"mountains", world.Mountains, 4},
		{"jungle", world.Jungle, 4},
		{"unexplored", world.UnknownTerrain, 6},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d := newDepot(t)
			d.ground = tt.ground
			d.give(d.france, "grain", 1_000_000)
			var near, far world.UnitID
			if tt.reach > 6 { // Beyond the capital province.
				near, far = d.stored("pikemen", d.away(tt.reach)), d.stored("pikemen", d.away(tt.reach+1))
			} else { // The province itself is always in reach, so ask the search.
				area := d.m.area(d.france, byLand, []world.Hex{d.town}, d.sight().Known(d.france))
				for _, h := range d.town.Range(tt.reach + 2) {
					if got := area.has(h); got != (h.Distance(d.town) <= tt.reach) {
						t.Fatalf("a hex %d away: %t", h.Distance(d.town), got)
					}
				}
				return
			}
			d.minute()
			if d.m.stage(near) != world.Supplied || d.m.stage(far) != world.OnRations {
				t.Errorf("stages %d and %d", d.m.stage(near), d.m.stage(far))
			}
		})
	}
}

// Every land province that is connected to the capital is in reach all over, and so is the neighbourhood of the
// towns of allies.
func TestSupplyFromProvincesAndAllies(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	d.give(d.france, "grain", 1_000_000)
	japan, edo := d.home("japan")
	id := d.stored("pikemen", d.game.town(edo))
	sight := d.sight()
	sight.Allied = func(a, b world.NationID) bool { return a == d.france && b == japan }
	sight.Owner = func(_ world.NationID, p world.ProvinceID) (world.NationID, bool) {
		x, _ := d.w.Province(p)
		return x.Owner, true
	}
	if err := d.m.Run(d.w, d.e, d.l, sight); err != nil || d.m.stage(id) != world.Supplied {
		t.Errorf("at the town of an ally: stage %d, %v", d.m.stage(id), err)
	}
	d.minute() // Without the alliance.
	if d.m.stage(id) != world.OnRations {
		t.Errorf("at a foreign town: stage %d", d.m.stage(id))
	}
	// Without a sight, a nation has explored nothing.
	if err := d.m.Run(d.w, d.e, d.l, Sight{}); err != nil || d.m.stage(id) != world.OnRations {
		t.Errorf("stage %d, %v", d.m.stage(id), err)
	}
	// Without the capital, the armies draw from where the trade goes from.
	d.conquer(d.capital, d.england)
	other := d.anyLand(d.capital)
	d.conquer(other, d.france)
	d.move(id, d.game.town(other))
	for range 3 {
		d.minute()
	}
	if d.m.stage(id) != world.Supplied {
		t.Errorf("at its only province: stage %d", d.m.stage(id))
	}
}

// anyLand returns a land province of nobody that is not this one.
func (d *depot) anyLand(not world.ProvinceID) world.ProvinceID {
	for p := range d.w.Provinces() {
		if !p.Sea && p.Owner == 0 && p.ID != not {
			return p.ID
		}
	}
	d.Fatal("no free province")
	return 0
}

// The search is made again only when it would go another way.
func TestSupplyAreaIsKept(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	seen := map[world.Hex]bool{}
	known := func(h world.Hex) (world.Terrain, bool) {
		if seen[h] {
			return world.Hills, true
		}
		return world.UnknownTerrain, true
	}
	search := func() int {
		d.m.finder.Within(nil, 0, known, &d.m.rules.land, func(world.Hex) {}) // Clears what the last search cost.
		d.m.area(d.france, byLand, []world.Hex{d.town}, known)
		return d.m.finder.Expanded()
	}
	if search() == 0 {
		t.Error("no first search")
	}
	seen[d.away(30)] = true // Far from what the search met.
	if search() != 0 {
		t.Error("searched again for a hex that does not matter")
	}
	seen[d.town.Neighbours()[0]] = true
	if search() == 0 {
		t.Error("a hex that was guessed is explored, and nothing happened")
	}
	before := d.m.finder.Expanded()
	d.m.area(d.france, byLand, []world.Hex{d.town, d.away(30)}, known)
	if d.m.finder.Expanded() <= before {
		t.Error("other sources, and no other search")
	}
}

func TestSupplyShares(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	a, b := d.stored("pikemen", d.town), d.stored("pikemen", d.town)
	d.give(d.france, "grain", 1000)
	d.give(d.france, "fish", 500)
	d.minute()
	if d.m.stage(a) != world.OnRations || d.m.stage(b) != world.OnRations {
		t.Errorf("stages %d and %d", d.m.stage(a), d.m.stage(b))
	}
	eaten := d.l.Flow(economy.MilitaryStock, "grain") + d.l.Flow(economy.MilitaryStock, "fish")
	if eaten != 1500 || d.has(d.france, "grain") != 0 || d.has(d.france, "fish") != 0 {
		t.Errorf("the army ate %d", eaten)
	}
}

// A merchant ship eats like a unit, but nothing happens to it if it gets nothing.
func TestMerchantShipsEat(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	sea := d.m.rules.harbours[d.capital-1].hex
	ship := d.stored("merchant_ships", sea)
	for range 3 {
		d.minute()
	}
	if len(d.m.shortages) != 0 || d.unit(ship).Morale != world.FullMorale {
		t.Errorf("shortages %v", d.m.shortages)
	}
	// It draws food where it is in reach: at a port of the nation.
	fed := newGame(t)
	for n := range fed.w.Nations() {
		bases := fed.e.SupplyBases(fed.w)
		for p := range fed.w.Provinces() {
			if p.Owner != n.ID || !bases[p.ID-1].Port {
				continue
			}
			id, err := fed.m.AddUnit(fed.w, n.ID, "merchant_ships", fed.m.rules.harbours[p.ID-1].hex)
			if err != nil {
				t.Fatal(err)
			}
			before := fed.l.Flow(economy.MilitaryStock, "grain")
			fed.train()
			after := fed.l.Flow(economy.MilitaryStock, "grain")
			if after-before == 0 {
				t.Errorf("the ship %d ate nothing", id)
			}
			return
		}
	}
	t.Fatal("no nation starts with a port")
}

func TestGunpowder(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	d.give(d.france, "grain", 1_000_000)
	id := d.stored("arquebusiers", d.town)
	want := func(when string, stage world.SupplyStage, fighting int64) {
		t.Helper()
		d.minute()
		if got := d.look(id); got.stage != stage || got.fighting != fighting || got.strength != 12_000 {
			t.Fatalf("%s: %+v", when, got)
		}
	}
	want("without powder", world.Supplied, 50)
	d.give(d.france, "gunpowder", 49)
	want("with too little", world.Supplied, 50)
	if d.has(d.france, "gunpowder") != 0 {
		t.Error("what there was is not used")
	}
	d.give(d.france, "gunpowder", 50)
	want("with enough", world.Supplied, 100)
	d.move(id, d.away(30))
	want("out of reach with powder", world.OnRations, 100)
	d.move(id, d.town)
	want("back without powder", world.Supplied, 50)
	d.move(id, d.away(30))
	want("out of reach without", world.OnRations, 50)
	for range 9 {
		d.minute()
	}
	want("short and without", world.ShortOfSupply, 50) // The lower of 75 and 50.
}

// A unit that lacks its supplies strikes weaker, and what is equal but for supply does not depend on server IDs.
func TestSupplyInCombat(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	from := world.Unit{ID: 1, Strength: 10_000, FullStrength: 10_000, Morale: world.FullMorale}
	full := d.m.rules.combat.hit(from, 100, 100, 100, 100)
	if half := d.m.rules.combat.hit(from, 100, 100, 50, 100); 2*half != full {
		t.Errorf("half supplied deals %d of %d", half, full)
	}
	id := d.stored("pikemen", d.town)
	for ticks, want := range map[int64]int64{0: 100, 10: 100, 11: 75, 60: 75, 61: 50} {
		d.m.shortages = []shortage{{unit: id, ticks: ticks}}
		if got := d.m.fighting(id); got != want {
			t.Errorf("after %d ticks it deals %d, want %d", ticks, got, want)
		}
	}
}

func TestValidateShortages(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	pikes := d.stored("pikemen", d.town)
	guns := d.stored("arquebusiers", d.town)
	ship := d.stored("merchant_ships", d.town)
	for name, list := range map[string][]shortage{
		"out of order": {{unit: guns, ticks: 1}, {unit: pikes, ticks: 1}},
		"twice":        {{unit: pikes, ticks: 1}, {unit: pikes, ticks: 1}},
		"no unit":      {{unit: 99, ticks: 1}},
		"a ship":       {{unit: ship, ticks: 1}},
		"too long":     {{unit: pikes, ticks: 62}},
		"negative":     {{unit: pikes, ticks: -1, dry: true}},
		"nothing":      {{unit: pikes}},
		"no powder":    {{unit: pikes, dry: true}},
	} {
		d.m.shortages = list
		if err := d.m.Validate(d.w, d.l); !errors.Is(err, ErrState) {
			t.Errorf("%s: %v", name, err)
		}
	}
	d.m.shortages = []shortage{{unit: pikes, ticks: 61}, {unit: guns, dry: true}}
	if err := d.m.Validate(d.w, d.l); err != nil {
		t.Error(err)
	}
	var stages []world.Supply
	for s := range d.m.SupplyStages() {
		stages = append(stages, s)
		break
	}
	if !slices.Equal(stages, []world.Supply{{Unit: pikes, Stage: world.StarvingUnit}}) {
		t.Errorf("stages %v", stages)
	}
	stages = slices.Collect(d.m.SupplyStages())
	if len(stages) != 2 || stages[1] != (world.Supply{Unit: guns, Stage: world.Supplied, Dry: true}) {
		t.Errorf("stages %v, want one that only lacks powder", stages)
	}
	// A unit that goes takes its shortage with it.
	d.m.bury(pikes)
	if len(d.m.shortages) != 1 {
		t.Errorf("shortages %v", d.m.shortages)
	}
}

// An order or a stance must not feed a unit: it starves on, whatever its owner tells it.
func TestOrdersDoNotEndAShortage(t *testing.T) {
	t.Parallel()
	d := newDepot(t)
	id := d.stored("arquebusiers", d.away(30))
	starving := shortage{unit: id, ticks: 61, dry: true}
	d.m.shortages = []shortage{starving}
	for name, act := range map[string]func(){
		"a stance":            func() { d.m.SetStance(d.unit(id), world.HoldStance) },
		"the usual stance":    func() { d.m.SetStance(d.unit(id), world.DefensiveStance) },
		"a stop":              func() { d.m.Halt(id) },
		"a move and a stop":   func() { d.send(d.town, d.unit(id)); d.m.Halt(id) },
		"a stance and a stop": func() { d.m.SetStance(d.unit(id), world.HoldStance); d.m.Halt(id) },
	} {
		act()
		if !slices.Equal(d.m.shortages, []shortage{starving}) {
			t.Fatalf("after %s: %+v", name, d.m.shortages)
		}
	}
}
