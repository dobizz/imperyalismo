package vision

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
	"google.golang.org/protobuf/proto"
)

func snapshot(t testing.TB, v *Vision, nation world.NationID) *pb.ViewSnapshot {
	t.Helper()
	view, ok := v.Snapshot(nation)
	if !ok {
		t.Fatalf("no view for nation %d", nation)
	}
	return view
}

// unitAt describes a unit of nation_b, the usual foreigner in these tests.
func unitAt(h world.Hex) *pb.Unit {
	col, row := position(indexOf(h))
	return &pb.Unit{Column: col, Row: row, Owner: "nation_b", Type: worldtest.UnitType}
}

// checkUnits compares units without their IDs, which TestIDs is about.
func checkUnits(t *testing.T, when string, got []*pb.Unit, want ...*pb.Unit) {
	t.Helper()
	if !slices.EqualFunc(got, want, func(a, b *pb.Unit) bool {
		return a.GetColumn() == b.GetColumn() && a.GetRow() == b.GetRow() &&
			a.GetOwner() == b.GetOwner() && a.GetType() == b.GetType()
	}) {
		t.Errorf("%s: units %v, want %v", when, got, want)
	}
}

// foreign returns the units in a view that are not the viewer's.
func foreign(view *pb.ViewSnapshot) []*pb.Unit {
	return slices.DeleteFunc(slices.Clone(view.GetUnits()), func(u *pb.Unit) bool {
		return u.GetOwner() == view.GetNation()
	})
}

// runAt returns the run that holds a hex, or nil if the view does not have the hex.
func runAt(view *pb.ViewSnapshot, h world.Hex) *pb.HexRun {
	col, row := position(indexOf(h))
	for _, run := range view.GetHexes() {
		if run.GetRow() == row && col >= run.GetColumn() && col < run.GetColumn()+uint32(len(run.GetTerrain())) { //nolint:gosec // At most 360.
			return run
		}
	}
	return nil
}

func TestTerrainNumbersMatch(t *testing.T) {
	if len(pb.Terrain_name) != world.TerrainCount {
		t.Errorf("the protocol has %d kinds of terrain, the world %d", len(pb.Terrain_name), world.TerrainCount)
	}
	for i := world.Plains; i < world.TerrainCount; i++ {
		if got := pb.Terrain(i).String(); got != "TERRAIN_"+strings.ToUpper(i.String()) {
			t.Errorf("%v is sent as %s", i, got)
		}
	}
}

func TestSnapshotHasExactlyTheKnownHexes(t *testing.T) {
	w := worldtest.New()
	id := addUnit(t, w, 1, at(359, 140))
	v := start(w, ranges(3))
	moveUnit(t, w, id, at(2, 141))
	v.Update(7)
	view := snapshot(t, v, 1)
	if view.GetNation() != "nation_a" || view.GetTick() != 7 || view.GetSequence() != 0 {
		t.Errorf("header %q, tick %d, sequence %d", view.GetNation(), view.GetTick(), view.GetSequence())
	}

	next := int32(0) // Every hex before this one was in a run or is unexplored.
	skipTo := func(end int32) {
		for ; next < end; next++ {
			if v.nations[1].level(next) != Unexplored {
				t.Fatalf("%v is known but not in the view", hexAt(next))
			}
		}
	}
	for _, run := range view.GetHexes() {
		if int(run.GetColumn())+len(run.GetTerrain()) > world.Width {
			t.Fatalf("run %v crosses the edge of the map", run)
		}
		skipTo(indexOf(at(int(run.GetColumn()), int(run.GetRow()))))
		for _, terrain := range run.GetTerrain() {
			h := hexAt(next)
			tile := w.Tile(h)
			p, _ := w.Province(tile.Province)
			owner, _ := w.Nation(p.Owner)
			if world.Terrain(terrain) != tile.Terrain || run.GetProvince() != p.Key || run.GetOwner() != owner.Key { //nolint:gosec // Few values.
				t.Fatalf("%v is sent as %v in %v", h, terrain, run)
			}
			switch v.Level(1, h) {
			case Visible:
				if !run.GetVisible() || run.GetLastSeenTick() != 0 {
					t.Fatalf("visible %v is in %v", h, run)
				}
			case Explored:
				if run.GetVisible() || run.GetLastSeenTick() != 0 { // Last seen at tick 0.
					t.Fatalf("explored %v is in %v", h, run)
				}
			case Unexplored:
				t.Fatalf("the view has %v, which is unexplored", h)
			}
			next++
		}
	}
	skipTo(hexCount)

	var towns []*pb.Town
	for i := range int32(hexCount) {
		for town := range w.Towns() {
			if town.Hex == hexAt(i) && v.Level(1, town.Hex) != Unexplored {
				col, row := position(i)
				towns = append(towns, &pb.Town{Column: col, Row: row})
			}
		}
	}
	if len(towns) < 2 || !slices.EqualFunc(view.GetTowns(), towns, func(a, b *pb.Town) bool { return proto.Equal(a, b) }) {
		t.Errorf("towns %v, want %v", view.GetTowns(), towns)
	}
}

func TestNoViewWithoutANation(t *testing.T) {
	v := start(worldtest.New(), ranges(1))
	for _, id := range []world.NationID{0, 17} {
		if view, ok := v.Snapshot(id); ok || view != nil {
			t.Errorf("nation %d has a view", id)
		}
		if terrain, passable := v.Known(id, nil)(at(0, 22)); terrain != world.UnknownTerrain || !passable {
			t.Errorf("nation %d knows %v, %v", id, terrain, passable)
		}
	}
}

// The view says what was there when a hex was last visible, whatever happened to it since.
func TestLastSeenState(t *testing.T) {
	w := worldtest.New()
	scout := addUnit(t, w, 1, far)
	h, away := at(101, 142), at(150, 142)
	enemy := addUnit(t, w, 2, h)
	v := start(w, ranges(2))
	view := snapshot(t, v, 1)
	checkUnits(t, "in sight", foreign(view), unitAt(h))
	checkUnits(t, "in sight", view.GetLastSeenUnits())

	v.Update(1)
	moveUnit(t, w, scout, at(120, 142))
	v.Update(2)
	remembered := func(when string) {
		t.Helper()
		view := snapshot(t, v, 1)
		checkUnits(t, when, foreign(view))
		checkUnits(t, when, view.GetLastSeenUnits(), unitAt(h))
		if run := runAt(view, h); run.GetVisible() || run.GetLastSeenTick() != 1 {
			t.Errorf("%s: the hex is in %v, want last seen at tick 1", when, run)
		}
	}
	remembered("after the scout left")
	moveUnit(t, w, enemy, away)
	addUnit(t, w, 3, h)
	v.Update(3)
	remembered("after the enemy left and another came")
	removeUnit(t, w, enemy)
	v.Update(4)
	remembered("after the enemy was destroyed")

	moveUnit(t, w, scout, far)
	v.Update(5)
	view = snapshot(t, v, 1)
	want := unitAt(h)
	want.Owner = "nation_c"
	checkUnits(t, "after a second look", foreign(view), want)
	checkUnits(t, "after a second look", view.GetLastSeenUnits())
}

func TestLastSeenUnitsAreSorted(t *testing.T) {
	w := worldtest.New()
	scout := addUnit(t, w, 1, far)
	for _, owner := range []world.NationID{3, 2, 4, 2} {
		addUnit(t, w, owner, far)
	}
	v := start(w, ranges(0))
	var owners []string
	for _, u := range foreign(snapshot(t, v, 1)) {
		owners = append(owners, u.GetOwner())
	}
	moveUnit(t, w, scout, at(120, 142))
	v.Update(1)
	var last []string
	for _, u := range snapshot(t, v, 1).GetLastSeenUnits() {
		last = append(last, u.GetOwner())
	}
	want := []string{"nation_b", "nation_b", "nation_c", "nation_d"}
	if !slices.Equal(owners, want) || !slices.Equal(last, want) {
		t.Errorf("visible %v and last seen %v, want %v", owners, last, want)
	}
}

// A nation that watches a unit go from one hex to another does not also remember it on the first. A
// unit that comes back into view is another matter: nothing may tell that it is the same one.
func TestUnitSeenLeavingIsNotRemembered(t *testing.T) {
	w := worldtest.New()
	scout := addUnit(t, w, 1, far)
	from, to := at(99, 142), at(103, 142)
	enemy := addUnit(t, w, 2, from)
	v := start(w, ranges(2))
	moveUnit(t, w, scout, at(102, 142))
	moveUnit(t, w, enemy, to)
	v.Update(1)
	view := snapshot(t, v, 1)
	checkUnits(t, "after both moved", foreign(view), unitAt(to))
	checkUnits(t, "after both moved", view.GetLastSeenUnits())

	moveUnit(t, w, scout, at(120, 142))
	v.Update(2)
	moveUnit(t, w, enemy, at(121, 142))
	v.Update(3)
	view = snapshot(t, v, 1)
	checkUnits(t, "after it came back", foreign(view), unitAt(at(121, 142)))
	checkUnits(t, "after it came back", view.GetLastSeenUnits(), unitAt(to))
}

func TestOwnUnitsAreNotRemembered(t *testing.T) {
	w := worldtest.New()
	id := addUnit(t, w, 1, far)
	v := start(w, ranges(1))
	removeUnit(t, w, id)
	v.Update(1)
	checkUnits(t, "after the loss of a unit", snapshot(t, v, 1).GetLastSeenUnits())
}

func TestLastSeenOwner(t *testing.T) {
	w := worldtest.New()
	town := at(0, 22) // Of nation 2.
	scout := addUnit(t, w, 1, town)
	params := ranges(1)
	v := start(w, params)
	moveUnit(t, w, scout, far)
	next := observe(w, params, state{})
	next.owners[w.Tile(town).Province] = 3 // In the same tick, so the scout does not see it.
	v.advance(1, next)
	if run := runAt(snapshot(t, v, 1), town); run.GetOwner() != "nation_b" || run.GetVisible() {
		t.Errorf("nation 1 has %v, want the owner that it saw", run)
	}
	if run := runAt(snapshot(t, v, 3), town); run.GetOwner() != "nation_c" || !run.GetVisible() {
		t.Errorf("nation 3 has %v, want itself as the owner", run)
	}
}

// The view must not follow units that move after the update, because vision has not caught up.
func TestSnapshotIsFromTheLastUpdate(t *testing.T) {
	w := worldtest.New()
	addUnit(t, w, 1, far)
	enemy := addUnit(t, w, 2, at(150, 142))
	v := start(w, ranges(2))
	moveUnit(t, w, enemy, far)
	checkUnits(t, "before the update", foreign(snapshot(t, v, 1)))
	v.Update(1)
	checkUnits(t, "after the update", foreign(snapshot(t, v, 1)), unitAt(far))
}

func TestKnown(t *testing.T) {
	w := worldtest.New()
	scout := addUnit(t, w, 1, far)
	near, distant := at(101, 142), at(121, 142)
	addUnit(t, w, 2, near)
	addUnit(t, w, 3, distant)
	v := start(w, ranges(2))
	enemies := func(owner world.NationID) bool { return owner == 2 }
	check := func(when string, blocks func(world.NationID) bool, h world.Hex, known, passable bool) {
		t.Helper()
		want := world.UnknownTerrain
		if known {
			want = w.Tile(h).Terrain
		}
		if terrain, ok := v.Known(1, blocks)(h); terrain != want || ok != passable {
			t.Errorf("%s: %v is %v, %v; want %v, %v", when, h, terrain, ok, want, passable)
		}
	}
	check("in sight", enemies, far, true, true)
	check("in sight", enemies, near, true, false)
	check("nothing blocks", nil, near, true, true)
	check("unexplored", enemies, distant, false, true)

	moveUnit(t, w, scout, at(120, 142))
	v.Update(1)
	check("last seen", enemies, near, true, false)
	check("nothing blocks", nil, near, true, true)
	check("a friend", enemies, distant, true, true)
	check("the viewer's own", func(world.NationID) bool { return true }, at(120, 142), true, true)
}

// Two worlds that differ only where nation 1 cannot see must give it the same bytes. Task P3-05 does
// this at random and for everything else that a player receives.
func TestHiddenThingsChangeNothing(t *testing.T) {
	play := func(hidden bool) (messages []byte, path world.Path) {
		w := worldtest.New()
		var army []world.UnitID
		if hidden { // First, so that it also shifts the IDs of all other units.
			for i := range 50 {
				army = append(army, addUnit(t, w, 2, at(40+i%5, 142)))
			}
		}
		scout := addUnit(t, w, 1, far)
		addUnit(t, w, 2, at(101, 142))
		addUnit(t, w, 3, at(99, 142))
		v := start(w, ranges(3))
		feed := newFeed(t, v, 1)
		send := func(message proto.Message) {
			data, err := proto.MarshalOptions{Deterministic: true}.Marshal(message)
			if err != nil {
				t.Fatal(err)
			}
			messages = append(messages, data...)
		}
		for tick := 1; tick <= 20; tick++ {
			moveUnit(t, w, scout, at(100+tick, 142))
			for i, id := range army {
				// In the end some stand on hexes that nation 1 has explored but no longer sees.
				moveUnit(t, w, id, at(min(40+3*tick, 100)+i%5, 142))
			}
			v.Update(kernel.Tick(tick))
			send(feed.Next())
			for _, id := range army {
				if u, _ := w.Unit(id); v.Level(1, u.Hex) == Visible {
					t.Fatalf("the army is seen at %v in tick %d, so this tests nothing", u.Hex, tick)
				}
			}
		}
		send(snapshot(t, v, 1))
		costs := world.Costs{}
		for i := range costs {
			costs[i] = 1
		}
		path, err := new(world.Pathfinder).Find(at(120, 142), far, v.Known(1, func(world.NationID) bool { return true }), &costs)
		if err != nil {
			t.Fatal(err)
		}
		return messages, path
	}
	quiet, quietPath := play(false)
	busy, busyPath := play(true)
	if !bytes.Equal(quiet, busy) {
		t.Error("a hidden army changes the view")
	}
	if !slices.Equal(quietPath.Hexes, busyPath.Hexes) {
		t.Error("a hidden army changes a path")
	}
}

// skirmish moves units about at random, close enough together that they often meet.
func skirmish(t testing.TB, w *world.World, random *rand.Rand, ids []world.UnitID) {
	for _, id := range ids {
		u, ok := w.Unit(id)
		if !ok {
			continue
		}
		next := u.Hex.Neighbours()
		moveUnit(t, w, id, next[random.IntN(len(next))])
		if random.IntN(200) == 0 {
			removeUnit(t, w, id)
		}
	}
}

func TestMemorySurvivesARestart(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(3, 2)) //nolint:gosec // Any numbers will do.
	w := worldtest.New()
	var ids []world.UnitID
	for i := range 60 {
		ids = append(ids, addUnit(t, w, world.NationID(i%4+1), at(90+random.IntN(20), 135+random.IntN(15)))) //nolint:gosec // At most 4.
	}
	v := start(w, ranges(2))
	same := func(tick int, other *Vision) {
		t.Helper()
		if !bytes.Equal(v.AppendMemory(nil), other.AppendMemory(nil)) {
			t.Fatalf("tick %d: the memory differs", tick)
		}
		if tick%5 != 0 {
			return // Building all views takes long with the race detector.
		}
		for n := range w.Nations() {
			if !proto.Equal(snapshot(t, v, n.ID), snapshot(t, other, n.ID)) {
				t.Fatalf("tick %d: the view of nation %d differs", tick, n.ID)
			}
		}
	}
	var restored *Vision
	for tick := 1; tick <= 60; tick++ {
		skirmish(t, w, random, ids)
		v.Update(kernel.Tick(tick))
		if restored != nil {
			restored.Update(kernel.Tick(tick))
			same(tick, restored)
		}
		if tick%20 == 0 {
			var err error
			prefix := []byte("other state")
			data := v.AppendMemory(prefix)
			if restored, err = Restore(w, ranges(2), data[len(prefix):]); err != nil {
				t.Fatal(err)
			}
			same(tick, restored)
		}
	}
	if len(snapshot(t, v, 1).GetLastSeenUnits()) == 0 {
		t.Error("nation 1 remembers no units, so this tested little")
	}
}

func TestRestoreWithShorterRanges(t *testing.T) {
	w := worldtest.New()
	addUnit(t, w, 1, far)
	edge := at(103, 142)
	addUnit(t, w, 2, edge)
	v := start(w, ranges(3))
	v.Update(9)
	restored, err := Restore(w, ranges(1), v.AppendMemory(nil))
	if err != nil {
		t.Fatal(err)
	}
	view := snapshot(t, restored, 1)
	if run := runAt(view, edge); run.GetVisible() || run.GetLastSeenTick() != 9 {
		t.Errorf("the hex is in %v, want last seen at tick 9", run)
	}
	checkUnits(t, "out of range", foreign(view))
	checkUnits(t, "out of range", view.GetLastSeenUnits(), unitAt(edge))
}

// binaryNumbers encodes numbers as saved memory does.
func binaryNumbers(numbers ...uint64) []byte {
	var data []byte
	for _, n := range numbers {
		data = binary.AppendUvarint(data, n)
	}
	return data
}

func TestRestoreRejectsDamage(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	scout := addUnit(t, w, 1, far)
	addUnit(t, w, 2, far)
	v := start(w, ranges(1))
	moveUnit(t, w, scout, at(120, 142))
	v.Update(1)
	good := v.AppendMemory(nil)
	refused := func(name string, w *world.World, data []byte) {
		t.Helper()
		if v, err := Restore(w, ranges(1), data); v != nil || err == nil || !errors.Is(err, ErrMemory) {
			t.Errorf("%s: error %v", name, err)
		}
	}
	refused("too long", w, append(slices.Clone(good), 0))
	refused("another version", w, append([]byte{99}, good[1:]...))
	refused("cut off in the secret", w, good[:9])
	two, err := world.New(worldtest.Content(), worldtest.Nations()[:2])
	if err != nil {
		t.Fatal(err)
	}
	refused("fewer nations", two, good)
	for _, length := range []int{0, 1, 16, 17, 18, 19, 20, 21, 40, len(good) / 2, len(good) - 1} {
		refused("cut off", w, good[:length])
	}

	// A map that is all unexplored, and then what follows it.
	unexplored := binaryNumbers(hexCount, markUnexplored)
	header := append([]byte{memoryVersion}, make([]byte, len(Secret{}))...)
	start := slices.Concat(header, binaryNumbers(1, 16, 1))
	refused("wrong nation", w, slices.Concat(header, binaryNumbers(1, 16, 2)))
	refused("empty stretch", w, slices.Concat(start, binaryNumbers(0, markVisible)))
	refused("seen in the future", w, slices.Concat(start, binaryNumbers(hexCount, markExplored+2, 0)))
	refused("unknown owner", w, slices.Concat(start, binaryNumbers(hexCount, markExplored, 17)))
	refused("unit on an unexplored hex", w, slices.Concat(start, unexplored, binaryNumbers(1, 5, 2, 1, 'x')))
	refused("unit of nobody", w, slices.Concat(start, binaryNumbers(hexCount, markExplored, 0, 1, 5, 0, 1, 'x')))
	refused("long type", w, slices.Concat(start, binaryNumbers(hexCount, markExplored, 0, 1, 5, 2, 9, 'x')))

	// The world has the units 1 and 2. What follows for a nation that remembers none: the last serial
	// number, the number of units, and their IDs and serial numbers.
	for _, tt := range []struct {
		name    string
		numbers []uint64
	}{
		{"endless serial numbers", []uint64{maxSerial + 1, 0}},
		{"more units than there are", []uint64{9, 3, 1, 1, 2, 2, 3, 3}},
		{"unknown unit", []uint64{9, 1, 3, 1}},
		{"unit twice", []uint64{9, 2, 1, 1, 1, 2}},
		{"units out of order", []uint64{9, 2, 2, 1, 1, 2}},
		{"unit without a number", []uint64{9, 1, 1, 0}},
		{"number from the future", []uint64{9, 1, 1, 10}},
		{"two units with one number", []uint64{9, 2, 1, 5, 2, 5}},
	} {
		units := slices.Concat(start, unexplored, binaryNumbers(0), binaryNumbers(tt.numbers...))
		refused(tt.name, w, units)
	}

	// Whatever else is wrong, nothing panics and no unit is remembered on an unexplored hex.
	random := rand.New(rand.NewPCG(3, 3)) //nolint:gosec // Any numbers will do.
	for range 200 {
		data := slices.Clone(good)
		data[random.IntN(len(data))] = byte(random.IntN(256)) //nolint:gosec // Fits.
		damaged, err := Restore(w, ranges(1), data)
		if err != nil {
			continue
		}
		for n := range w.Nations() {
			for _, u := range snapshot(t, damaged, n.ID).GetLastSeenUnits() {
				if damaged.Level(n.ID, at(int(u.GetColumn()), int(u.GetRow()))) != Explored {
					t.Fatalf("nation %d remembers %v", n.ID, u)
				}
			}
		}
	}
}
