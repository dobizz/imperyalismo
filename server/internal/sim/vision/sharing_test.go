package vision

import (
	"bytes"
	"cmp"
	"math/rand/v2"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// leagues are the alliances of a test, by nation ID.
type leagues [17]uint64

func (l *leagues) allies(n world.NationID) uint64 { return l[n] }

// set begins or ends the alliance of two nations.
func (l *leagues) set(a, b world.NationID, allied bool) {
	l[a], l[b] = l[a]&^(1<<b), l[b]&^(1<<a)
	if allied {
		l[a], l[b] = l[a]|1<<b, l[b]|1<<a
	}
}

func (l *leagues) params(unit int) Params {
	p := ranges(unit)
	p.Allies = l.allies
	return p
}

// targets returns the foreign units that a nation sees, by their server IDs, with their numbers.
func targets(v *Vision, nation world.NationID) map[world.UnitID]uint64 {
	seen := map[world.UnitID]uint64{}
	for id, c := range v.Targets(nation) {
		seen[id] = c.Number
	}
	return seen
}

func TestAlliesSeeWithTheirOwnEyes(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	// Three places out of sight of each other. A foreign unit stands with that of nation 2, and one with that of 3.
	here, there, beyond := at(60, 142), at(100, 142), at(140, 142)
	addUnit(t, w, 1, here)
	friend := addUnit(t, w, 2, there)
	stranger := addUnit(t, w, 4, at(101, 142))
	addUnit(t, w, 3, beyond)
	other := addUnit(t, w, 4, at(141, 142))
	var l leagues
	var watched []world.Watch
	params := l.params(3)
	params.Watched = func(yield func(world.Watch) bool) { slices.Values(watched)(yield) }
	v := start(w, params)
	home := func(n world.NationID) world.ProvinceID { x, _ := w.Nation(n); return x.Capital }
	check := func(when string, nation world.NationID, h world.Hex, want Level) {
		t.Helper()
		if got := v.Level(nation, h); got != want {
			t.Errorf("%s: nation %d has level %d of %v, want %d", when, nation, got, h, want)
		}
	}
	check("alone", 1, there, Unexplored)

	// Nation 2 has explored a place, and has a spy in the land of nation 5.
	was := there
	moveUnit(t, w, friend, at(110, 142))
	v.Update(1)
	moveUnit(t, w, friend, was)
	watched = []world.Watch{{Nation: 2, Province: home(5)}}
	v.Update(2)
	check("before", 2, at(112, 142), Explored)

	l.set(1, 2, true)
	l.set(2, 3, true)
	v.Update(3)
	check("allied", 1, there, Visible)
	check("allied", 2, here, Visible)
	check("allied", 2, beyond, Visible)
	check("allied", 1, beyond, Unexplored)       // An ally of the ally.
	check("allied", 1, at(112, 142), Unexplored) // What the ally only remembers.
	spied := hexAt(v.tiles[home(5)][0])
	check("allied", 2, spied, Visible)
	check("allied", 1, spied, Unexplored)
	for _, i := range v.areas[home(2)] {
		check("allied", 1, hexAt(i), Visible)
	}
	if owner, known := v.KnownOwner(1, home(2)); !known || owner != 2 {
		t.Errorf("owner %d of the capital of the ally, known %t", owner, known)
	}

	// Each has numbers of its own, and learns of the other's units what it learns of any foreign one.
	mine, theirs := targets(v, 1), targets(v, 2)
	if len(mine) != 2 || mine[friend] == 0 || mine[stranger] == 0 || theirs[stranger] == 0 || theirs[other] == 0 {
		t.Errorf("nation 1 sees %v and nation 2 %v", mine, theirs)
	}
	view := snapshot(t, v, 1)
	ids := visibleIDs(t, v, 2)
	for _, u := range foreign(view) {
		if u.Morale != nil || u.GetStrength() > 4 || u.GetFullStrength() != 0 || u.GetRoute() != nil {
			t.Errorf("too much is said of %v", u)
		}
		for _, id := range ids {
			if id == u.GetId() {
				t.Error("two allies have the same ID for a unit")
			}
		}
	}

	// The alliance ends while the units go on. Nation 1 remembers them as they were, and learns nothing of the last step.
	before := mine[stranger]
	l.set(1, 2, false)
	moveUnit(t, w, friend, at(100, 141))
	moveUnit(t, w, stranger, at(104, 142))
	v.Update(4)
	check("after", 1, there, Explored)
	check("after", 1, at(100, 138), Unexplored) // Nation 2 sees this only now.
	check("after", 2, at(100, 138), Visible)
	check("after", 2, here, Explored)
	view = snapshot(t, v, 1)
	if run := runAt(view, there); run.GetVisible() || run.GetLastSeenTick() != 3 {
		t.Errorf("the place is in %v, want last seen at tick 3", run)
	}
	kept := unitAt(at(101, 142))
	kept.Owner = v.nationKey(4)
	ally := unitAt(there)
	ally.Owner = v.nationKey(2)
	checkUnits(t, "after", foreign(view))
	checkUnits(t, "after", view.GetLastSeenUnits(), ally, kept)
	if _, ok := v.Contact(1, v.issuer.id(1, before)); ok {
		t.Error("the ID of a unit that only the former ally sees still works")
	}
	feed := connect(t, v, 1)
	feed.receive(t)
	moveUnit(t, w, stranger, at(103, 142))
	removeUnit(t, w, friend)
	v.Update(5)
	quiet := proto.CloneOf(snapshot(t, v, 1))
	if quiet.Tick = view.GetTick(); !proto.Equal(quiet, view) {
		t.Error("the view changes with what only the former ally sees")
	}
	if d := feed.receive(t); d == nil || len(d.GetChangedHexes())+len(d.GetNewHexes())+len(d.GetMovedUnits())+len(d.GetRemovedUnits()) > 0 {
		t.Errorf("the delta says %v", d)
	}

	// Seen again, it is another unit.
	l.set(1, 2, true)
	addUnit(t, w, 2, there)
	v.Update(6)
	if again := targets(v, 1)[stranger]; again == 0 || again == before {
		t.Errorf("number %d again, and it was %d", again, before)
	}
}

// Ways, reactions, retreats, standing orders and causes for war go by what Known, Contacts, KnownOwner and KnownOccupier say. That
// is the joint sight, and nothing that an ally knows otherwise.
func TestWaysFollowTheJointSight(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	home := func(n world.NationID) world.ProvinceID { x, _ := w.Nation(n); return x.Capital }
	town := func(n world.NationID) world.Hex {
		p, _ := w.Province(home(n))
		x, _ := w.Town(p.Town)
		return x.Hex
	}
	there, beyond := at(100, 142), at(140, 142)
	scouts := []world.UnitID{addUnit(t, w, 1, beyond), addUnit(t, w, 1, town(5))}
	addUnit(t, w, 2, there)
	addUnit(t, w, 3, beyond)
	var l leagues
	l.set(1, 2, true)
	l.set(2, 3, true)
	params := l.params(3)
	// Nation 1 has explored the land of nation 5, and not that of nation 4. Spies of nation 2 show both.
	params.Watched = func(yield func(world.Watch) bool) {
		_ = yield(world.Watch{Nation: 2, Province: home(4)}) && yield(world.Watch{Nation: 2, Province: home(5)})
	}
	v := start(w, params)
	for _, id := range scouts {
		removeUnit(t, w, id)
	}
	v.Update(1)

	// Nation 4 has a unit beside that of nation 2, one beside that of nation 3, and one where only the spy looks.
	shown, byOthers, bySpy := at(101, 142), at(141, 142), town(5)
	units := map[world.UnitID]bool{}
	for _, h := range []world.Hex{shown, byOthers, bySpy} {
		units[addUnit(t, w, 4, h)] = h == shown
	}
	occupy(t, w, home(5), 4)
	v.Update(2)
	if v.Level(2, byOthers) != Visible || v.KnownOccupier(2, home(5)) != 4 || v.Level(1, byOthers) != Explored || v.Level(1, bySpy) != Explored {
		t.Fatal("the ally does not see these places, or nation 1 has not explored them, so this tests nothing")
	}
	blocks := func(owner world.NationID) bool { return owner == 4 }
	check := func(when string) {
		t.Helper()
		known := v.Known(1, blocks)
		for h, want := range map[world.Hex]bool{shown: false, byOthers: true, bySpy: true} {
			if _, passable := known(h); passable != want {
				t.Errorf("%s: nation 1 can pass %v: %t, want %t", when, h, passable, want)
			}
		}
		if _, known := v.KnownOwner(1, home(4)); known || v.KnownOccupier(1, home(5)) != 0 {
			t.Errorf("%s: nation 1 knows who holds the land that only a spy of its ally shows", when)
		}
	}
	check("allied")
	if owner, known := v.KnownOwner(1, home(2)); !known || owner != 2 {
		t.Errorf("nation 1 knows nation %d to hold the capital of its ally: %t", owner, known)
	}
	seen := targets(v, 1)
	for id, want := range units {
		if (seen[id] != 0) != want {
			t.Errorf("nation 1 can react to unit %d: %t, want %t", id, seen[id] != 0, want)
		}
	}
	v.books.Wars = claims{&fakeWars{}, home(4)}
	v.Update(3)
	for nation, want := range map[world.NationID]int{1: 0, 2: 1} {
		if got := snapshot(t, v, nation).GetWarfare().GetCauses(); len(got) != want {
			t.Errorf("nation %d has the causes %v, want %d", nation, got, want)
		}
	}

	// Once the alliance is over the unit still blocks where it was last seen, even if it is gone, and nothing more is learnt.
	l.set(1, 2, false)
	gone := at(100, 141)
	for id, was := range units {
		if was {
			moveUnit(t, w, id, gone)
		}
	}
	occupy(t, w, home(2), 4)
	v.Update(4)
	check("afterwards")
	if _, passable := v.Known(1, blocks)(gone); !passable {
		t.Error("nation 1 knows where the unit went")
	}
	if got := v.KnownOccupier(1, home(2)); got != 0 {
		t.Errorf("nation 1 knows that nation %d occupies the capital of its former ally", got)
	}
}

// claims gives every nation a cause against nation 4 while it knows that one to own a province.
type claims struct {
	*fakeWars
	province world.ProvinceID
}

func (c claims) Causes(_ kernel.Tick, _ world.NationID, owner diplomacy.KnownOwner) uint64 {
	if holder, known := owner(c.province); known && holder == 4 {
		return 1 << 4
	}
	return 0
}

func TestPassengersOfAnAllyAreUnseen(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	addUnit(t, w, 2, far)
	passenger, ship := addUnit(t, w, 2, far), addUnit(t, w, 2, far)
	if err := w.Board(passenger, ship); err != nil {
		t.Fatal(err)
	}
	var l leagues
	l.set(1, 2, true)
	v := start(w, l.params(2))
	if seen := targets(v, 1); len(seen) != 2 || seen[passenger] != 0 {
		t.Errorf("nation 1 sees %v, with unit %d aboard", seen, passenger)
	}
}

// Somebody aboard does not count for ways either. The ship is of a nation that does not block, and its passenger of one that does.
func TestPassengersDoNotBlock(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	addUnit(t, w, 1, far)
	near := at(101, 142)
	passenger, ship := addUnit(t, w, 3, near), addUnit(t, w, 2, near)
	v := start(w, ranges(2))
	passable := func() bool {
		_, ok := v.Known(1, func(owner world.NationID) bool { return owner == 3 })(near)
		return ok
	}
	if passable() {
		t.Fatal("the unit does not block on land, so this tests nothing")
	}
	if err := w.Board(passenger, ship); err != nil {
		t.Fatal(err)
	}
	v.Update(1)
	if !passable() {
		t.Error("a unit aboard blocks the hex, which tells that it is there")
	}
}

// oracle is a second, slow implementation of vision with allies. It works out from the start of each tick what each
// nation sees, and what it remembers from that and the tick before.
type oracle struct {
	w       *world.World
	params  Params
	land    [][]bool // By nation ID: what it sees from its land. Nil until it is needed again.
	visible [][]bool
	known   [][]hexState
	units   []map[int32][]seenUnit // The foreign units that it remembers, by hex.
	last    state
}

func newOracle(w *world.World, params Params, nations int) *oracle {
	o := &oracle{w: w, params: params, land: make([][]bool, nations+1), visible: make([][]bool, nations+1)}
	for range nations + 1 {
		o.known = append(o.known, make([]hexState, hexCount))
		o.units = append(o.units, map[int32][]seenUnit{})
	}
	return o
}

// see returns what a nation sees by its own eyes.
func (o *oracle) see(s state, nation world.NationID) []bool {
	if o.land[nation] == nil {
		o.land[nation] = watched(o.w, s, o.params, nation)
	}
	seen := slices.Clone(o.land[nation])
	for _, u := range s.units {
		if u.Owner == nation && u.Carrier == 0 {
			look(seen, u.Hex, o.params.Unit(u.Unit))
		}
	}
	return seen
}

func (o *oracle) update(tick kernel.Tick) {
	s := observe(o.w, o.params, state{})
	if !slices.Equal(s.owners, o.last.owners) {
		clear(o.land)
	}
	towns := map[int32]world.ProvinceID{}
	for town := range o.w.Towns() {
		towns[indexOf(town.Hex)] = town.Province
	}
	eyes := make([][]bool, len(o.land))
	for n := 1; n < len(eyes); n++ {
		eyes[n] = o.see(s, world.NationID(n)) //nolint:gosec // Small.
	}
	now := map[world.UnitID]int32{}
	for _, u := range s.units {
		if u.Carrier == 0 {
			now[u.ID] = u.index
		}
	}
	for n := 1; n < len(eyes); n++ {
		nation := world.NationID(n) //nolint:gosec // Small.
		seen := slices.Clone(eyes[n])
		for ally := 1; ally < len(eyes); ally++ {
			for i := range seen {
				seen[i] = seen[i] || o.params.Allies(nation)&(1<<ally) != 0 && eyes[ally][i]
			}
		}
		for x := range o.params.Watched {
			for i := range int32(hexCount) {
				seen[i] = seen[i] || x.Nation == nation && o.w.Tile(hexAt(i)).Province == x.Province
			}
		}
		before, memory := o.visible[n], o.units[n]
		for i := range int32(hexCount) {
			switch {
			case seen[i]:
				o.known[n][i] = hexState{mark: markVisible}
				delete(memory, i)
			case before != nil && before[i]:
				o.known[n][i] = hexState{
					markExplored + uint32(tick) - 1, o.last.owners[o.w.Tile(hexAt(i)).Province], o.last.occupiers[towns[i]], //nolint:gosec // Small.
				}
			}
		}
		for _, u := range o.last.units {
			if before == nil || !before[u.index] || seen[u.index] || u.Owner == nation || u.Carrier != 0 {
				continue
			}
			if at, there := now[u.ID]; !there || !seen[at] { // Otherwise it was seen to go.
				memory[u.index] = append(memory[u.index], u.seen())
				slices.SortFunc(memory[u.index], compareSeen)
			}
		}
		o.visible[n] = seen
	}
	o.last = s
}

// check compares what a nation knows with what it should.
func (o *oracle) check(t *testing.T, v *Vision, nation world.NationID) {
	t.Helper()
	s := v.nations[nation]
	for i := range int32(hexCount) {
		want := o.known[nation][i]
		if got := (hexState{s.mark(i), s.lastOwner[i], s.lastOccupier[i]}); got != want {
			t.Fatalf("tick %d: nation %d knows %+v of %v, want %+v", v.tick, nation, got, hexAt(i), want)
		}
	}
	memory := o.units[nation]
	if len(memory) != len(s.lastUnits) {
		t.Fatalf("tick %d: nation %d remembers units on %d hexes, want %d", v.tick, nation, len(s.lastUnits), len(memory))
	}
	for i, units := range memory {
		if !slices.Equal(units, s.lastUnits[i]) {
			t.Fatalf("tick %d: nation %d remembers %v on %v, want %v", v.tick, nation, s.lastUnits[i], hexAt(i), units)
		}
	}
	seen := targets(v, nation)
	for _, u := range o.last.units {
		want := u.Owner != nation && u.Carrier == 0 && o.visible[nation][u.index]
		if got := seen[u.ID] != 0; got != want {
			t.Fatalf("tick %d: nation %d sees unit %d: %t, want %t", v.tick, nation, u.ID, got, want)
		}
	}
}

// pageant is a small world in which units, provinces, spies and alliances come and go at random.
type pageant struct {
	random  *rand.Rand
	w       *world.World
	l       leagues
	watched []world.Watch
	units   []world.UnitID
	near    []world.ProvinceID
	params  Params
	// begun and ended count alliances.
	begun, ended int
}

const pageantNations = 5

func newPageant(t testing.TB, seed uint64) *pageant {
	p := &pageant{random: rand.New(rand.NewPCG(6, seed)), w: worldtest.New()} //nolint:gosec // Any numbers will do.
	for i := range 40 {
		p.units = append(p.units, addUnit(t, p.w, world.NationID(i%pageantNations+1), p.somewhere())) //nolint:gosec // Small.
	}
	for x := range p.w.Provinces() {
		if town, ok := p.w.Town(x.Town); ok && town.Hex.Distance(at(0, 120)) < 40 {
			p.near = append(p.near, x.ID)
		}
	}
	p.params = p.l.params(0)
	p.params.Unit = func(u world.Unit) int { return int(u.ID % 5) }
	p.params.Watched = func(yield func(world.Watch) bool) { slices.Values(p.watched)(yield) }
	return p
}

func (p *pageant) somewhere() world.Hex {
	return at((p.random.IntN(70)-35+world.Width)%world.Width, 90+p.random.IntN(60))
}

func (p *pageant) nation() world.NationID { return world.NationID(p.random.IntN(pageantNations) + 1) } //nolint:gosec // Small.

// change does what happens in one tick.
func (p *pageant) change(t testing.TB) {
	for _, id := range p.units {
		u, ok := p.w.Unit(id)
		if !ok || p.random.IntN(3) > 0 {
			continue
		}
		next := u.Hex.Neighbours()
		moveUnit(t, p.w, id, next[p.random.IntN(len(next))])
		if p.random.IntN(150) == 0 {
			removeUnit(t, p.w, id)
			p.units = append(p.units, addUnit(t, p.w, u.Owner, p.somewhere()))
		}
	}
	if p.random.IntN(4) == 0 {
		for a, b := p.nation(), p.nation(); a != b; b = a {
			allied := p.l[a]&(1<<b) == 0
			p.l.set(a, b, allied)
			if allied {
				p.begun++
			} else {
				p.ended++
			}
		}
	}
	place := p.near[p.random.IntN(len(p.near))]
	switch p.random.IntN(12) {
	case 0:
		if err := p.w.Occupy(place, 0, 0); err != nil {
			t.Fatal(err)
		}
		if err := p.w.SetOwner(place, p.nation()); err != nil {
			t.Fatal(err)
		}
	case 1:
		if x, _ := p.w.Province(place); x.Owner != 0 {
			if err := p.w.Occupy(place, x.Owner%pageantNations+1, 1); err != nil {
				t.Fatal(err)
			}
		}
	case 2:
		p.watched = nil
		for range p.random.IntN(3) {
			p.watched = append(p.watched, world.Watch{Nation: p.nation(), Province: p.near[p.random.IntN(len(p.near))]})
		}
		slices.SortFunc(p.watched, func(a, b world.Watch) int {
			return cmp.Or(cmp.Compare(a.Nation, b.Nation), cmp.Compare(a.Province, b.Province))
		})
		p.watched = slices.Compact(p.watched)
	}
}

// This is the check of task P6-05 for vision itself.
func TestSharedVisionEqualsRecomputed(t *testing.T) {
	t.Parallel()
	for seed := range uint64(4) {
		p := newPageant(t, seed)
		v, o := start(p.w, p.params), newOracle(p.w, p.params, pageantNations)
		o.update(0)
		numbers := make([]map[world.UnitID]uint64, pageantNations+1)
		highest := make([]uint64, pageantNations+1)
		for tick := kernel.Tick(1); tick <= 100; tick++ {
			p.change(t)
			v.Update(tick)
			o.update(tick)
			for n := world.NationID(1); n <= pageantNations; n++ {
				o.check(t, v, n)
				// A unit keeps its number as long as it is in sight, and then never gets it again.
				now := targets(v, n)
				for id, number := range now {
					if before := numbers[n][id]; before != 0 && number != before || before == 0 && number <= highest[n] {
						t.Fatalf("tick %d: nation %d has number %d for unit %d, and had %d", tick, n, number, id, before)
					}
				}
				numbers[n], highest[n] = now, v.nations[n].issued
			}
		}
		if p.begun < 5 || p.ended < 5 {
			t.Errorf("only %d alliances began and %d ended", p.begun, p.ended)
		}
	}
}

// A restart at any time, during an alliance and after it, changes nothing.
func TestSharedVisionSurvivesARestart(t *testing.T) {
	t.Parallel()
	p := newPageant(t, 9)
	v := start(p.w, p.params)
	var restored *Vision
	during := 0
	for tick := kernel.Tick(1); tick <= 60; tick++ {
		p.change(t)
		v.Update(tick)
		if restored != nil {
			restored.Update(tick)
		}
		data := v.AppendMemory(nil)
		if restored != nil && !bytes.Equal(restored.AppendMemory(nil), data) {
			t.Fatalf("tick %d: the memory differs", tick)
		}
		if tick%3 != 0 {
			continue
		}
		if p.l != (leagues{}) {
			during++
		}
		var err error
		if restored, err = Restore(p.w, p.params, data); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(restored.AppendMemory(nil), data) {
			t.Fatalf("tick %d: the memory differs at once", tick)
		}
		for n := world.NationID(1); n <= pageantNations; n++ {
			if !proto.Equal(snapshot(t, restored, n), snapshot(t, v, n)) {
				t.Fatalf("tick %d: the view of nation %d differs", tick, n)
			}
		}
	}
	if during < 5 || p.ended < 5 {
		t.Errorf("%d restarts during an alliance, and %d alliances ended", during, p.ended)
	}
}

// The clients check with every delta that it leads to the full view.
func TestDeltasFollowAlliances(t *testing.T) {
	t.Parallel()
	p := newPageant(t, 11)
	v := start(p.w, p.params)
	var connections []*connection
	for i := range 2 * pageantNations {
		connections = append(connections, connect(t, v, world.NationID(i%pageantNations+1))) //nolint:gosec // Small.
	}
	deltas := 0
	for tick := kernel.Tick(1); tick <= 150; tick++ {
		p.change(t)
		v.Update(tick)
		for i, c := range connections {
			if i >= pageantNations && p.random.IntN(8) != 0 { // The second ones are often behind.
				continue
			}
			if c.receive(t) != nil {
				deltas++
			}
		}
	}
	if deltas < 300 || p.begun < 5 || p.ended < 5 {
		t.Errorf("%d deltas, %d alliances began and %d ended", deltas, p.begun, p.ended)
	}
}

// A match that starts or goes on shares from the first tick.
func TestAttachShares(t *testing.T) {
	t.Parallel()
	m := newMarket(t)
	armies := m.withArmies()
	armies.allies = 1 << 2
	s := NewSystem(ranges(2))
	loop, err := kernel.NewLoop([]byte("0123456789abcdef"), m.w, s.Kernel())
	if err != nil {
		t.Fatal(err)
	}
	home, _ := m.w.Nation(2)
	for _, when := range []string{"new", "restored"} {
		if err := s.Attach(m.w, m.books); err != nil {
			t.Fatal(err)
		}
		if owner, known := s.Vision().KnownOwner(1, home.Capital); !known || owner != 2 {
			t.Errorf("%s: owner %d, known %t", when, owner, known)
		}
		data, err := world.EncodeSnapshot(loop)
		if err != nil {
			t.Fatal(err)
		}
		s = NewSystem(ranges(2))
		if loop, err = world.DecodeSnapshot(data, world.Blank(m.w.Content()), s.Kernel()); err != nil {
			t.Fatal(err)
		}
	}
}
