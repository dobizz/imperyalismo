package vision

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

func TestIssuerIsReversible(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // Any numbers will do.
	issuer, other := newIssuer(Secret{1}), newIssuer(Secret{2})
	seen := map[uint64]bool{}
	check := func(viewer world.NationID, serial uint64) {
		t.Helper()
		id := issuer.id(viewer, serial)
		if v, s := issuer.serial(id); v != viewer || s != serial {
			t.Fatalf("ID %x of viewer %d, number %d is read as %d, %d", id, viewer, serial, v, s)
		}
		if seen[id] {
			t.Fatalf("ID %x comes twice", id)
		}
		seen[id] = true
		if other.id(viewer, serial) == id {
			t.Fatalf("viewer %d, number %d has the same ID with another secret", viewer, serial)
		}
	}
	for viewer := range world.NationID(20) {
		for serial := range uint64(1000) {
			check(viewer, serial)
		}
		check(viewer, 1<<serialBits-1)
		check(viewer, maxSerial+1+random.Uint64N(maxSerial-1))
	}
}

// visibleIDs returns the ID that a nation has for each unit it sees.
func visibleIDs(t testing.TB, v *Vision, nation world.NationID) map[world.UnitID]uint64 {
	t.Helper()
	ids := map[world.UnitID]uint64{}
	view := snapshot(t, v, nation)
	for _, u := range view.GetUnits() {
		unit, ok := v.Unit(nation, u.GetId())
		if _, double := ids[unit]; !ok || double {
			t.Fatalf("nation %d cannot name the unit %v", nation, u)
		}
		ids[unit] = u.GetId()
	}
	for _, u := range view.GetLastSeenUnits() {
		if u.GetId() != 0 {
			t.Fatalf("nation %d remembers the ID of %v", nation, u)
		}
	}
	return ids
}

// This is the check that task P3-03 asks for.
func TestIDs(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(3, 5)) //nolint:gosec // Any numbers will do.
	w := worldtest.New()
	const nations = 4
	var units []world.UnitID
	for i := range 60 {
		units = append(units, addUnit(t, w, world.NationID(i%nations+1), at(90+random.IntN(20), 135+random.IntN(15)))) //nolint:gosec // At most 4.
	}
	v := start(w, ranges(2))
	owners := map[uint64]world.NationID{} // Who has ever got each ID.
	var before [nations + 1]map[world.UnitID]uint64
	returned := 0
	met := map[[2]uint32]bool{} // Which nation has ever seen which unit.
	for tick := range 60 {
		if tick > 0 {
			skirmish(t, w, random, units)
			if tick%10 == 0 {
				units = append(units, addUnit(t, w, 1, at(100, 140)))
			}
			v.Update(kernel.Tick(tick))
		}
		for n := world.NationID(1); n <= nations; n++ {
			now := visibleIDs(t, v, n)
			for unit, id := range now {
				old, stayed := before[n][unit]
				if stayed && id != old {
					t.Fatalf("tick %d: nation %d gets another ID for a unit that it still sees", tick, n)
				}
				if owner := owners[id]; !stayed && owner != 0 {
					t.Fatalf("tick %d: nation %d gets an ID that nation %d had", tick, n, owner)
				}
				key := [2]uint32{uint32(n), uint32(unit)}
				if !stayed && met[key] {
					returned++
				}
				met[key] = true
				owners[id] = n
			}
			for unit := range before[n] {
				if u, alive := w.Unit(unit); alive && u.Owner == n && now[unit] == 0 {
					t.Fatalf("tick %d: nation %d lost the ID of its own unit", tick, n)
				}
			}
			before[n] = now
		}
		// An ID works only for the player who has it, and only while the unit is in view.
		for id, owner := range owners {
			for n := world.NationID(1); n <= nations; n++ {
				unit, ok := v.Unit(n, id)
				current := n == owner && before[n][unit] == id
				if ok != current || !ok && unit != 0 {
					t.Fatalf("tick %d: nation %d gets %d, %v for an ID of nation %d", tick, n, unit, ok, owner)
				}
			}
		}
	}
	if returned < 100 {
		t.Errorf("units came back into view only %d times, so this tests little", returned)
	}
}

func TestUnknownIDs(t *testing.T) {
	w := worldtest.New()
	addUnit(t, w, 1, far)
	enemy := addUnit(t, w, 2, at(101, 142))
	v := start(w, ranges(2))
	id := visibleIDs(t, v, 1)[enemy]
	refused := func(when string, nation world.NationID, id uint64) {
		t.Helper()
		if unit, ok := v.Unit(nation, id); ok || unit != 0 {
			t.Errorf("%s: nation %d gets unit %d, %v", when, nation, unit, ok)
		}
	}
	for _, invented := range []uint64{0, 1, 2, id + 1, 1<<64 - 1, v.issuer.id(1, 0), v.issuer.id(1, 3)} {
		refused("invented", 1, invented)
	}
	refused("of another player", 2, id)
	refused("without a nation", 0, id)
	refused("without a nation", 17, id)
	refused("without a nation", 1<<16+1, id)

	moveUnit(t, w, enemy, at(120, 142))
	v.Update(1)
	refused("out of sight", 1, id)
	moveUnit(t, w, enemy, at(101, 142))
	v.Update(2)
	refused("back in sight", 1, id)
	if again := visibleIDs(t, v, 1)[enemy]; again == 0 || again == id {
		t.Errorf("the unit has ID %x after it came back, and %x before", again, id)
	} else {
		id = again
	}
	removeUnit(t, w, enemy)
	v.Update(3)
	refused("dead", 1, id)
}

// Vision has one moment per tick. What happens in between is not seen, so it must not show in the IDs.
func TestIDsWithinOneTick(t *testing.T) {
	w := worldtest.New()
	addUnit(t, w, 1, far)
	near, away := at(101, 142), at(120, 142)
	visitor, passer := addUnit(t, w, 2, near), addUnit(t, w, 2, away)
	v := start(w, ranges(2))
	before := visibleIDs(t, v, 1)

	moveUnit(t, w, visitor, away)
	moveUnit(t, w, visitor, at(99, 142))
	moveUnit(t, w, passer, near)
	moveUnit(t, w, passer, away)
	v.Update(1)
	if now := visibleIDs(t, v, 1); len(now) != 2 || now[visitor] != before[visitor] {
		t.Errorf("IDs %v, want still %v", now, before)
	}
	if v.nations[1].issued != 2 {
		t.Errorf("%d numbers given, want none for a unit that nobody saw", v.nations[1].issued)
	}
}

// Units that look the same are listed by an ID that is random, because their real order tells their
// age.
func TestEqualUnitsAreInRandomOrder(t *testing.T) {
	w := worldtest.New()
	addUnit(t, w, 1, far)
	for range 20 {
		addUnit(t, w, 2, far)
	}
	v := start(w, ranges(1))
	var ids []uint64
	var units []world.UnitID
	for _, u := range foreign(snapshot(t, v, 1)) {
		unit, _ := v.Unit(1, u.GetId())
		ids, units = append(ids, u.GetId()), append(units, unit)
	}
	if len(ids) != 20 || !slices.IsSorted(ids) || slices.IsSorted(units) {
		t.Errorf("IDs %v for units %v", ids, units)
	}
}

func TestIDsSurviveARestart(t *testing.T) {
	w := worldtest.New()
	addUnit(t, w, 1, far)
	near, edge := addUnit(t, w, 2, at(101, 142)), addUnit(t, w, 2, at(103, 142))
	hidden := addUnit(t, w, 2, at(104, 142))
	v := start(w, ranges(3))
	before := visibleIDs(t, v, 1)
	restore := func(sight int) (*Vision, map[world.UnitID]uint64) {
		t.Helper()
		restored, err := Restore(w, ranges(sight), v.AppendMemory(nil))
		if err != nil {
			t.Fatal(err)
		}
		return restored, visibleIDs(t, restored, 1)
	}
	if _, ids := restore(3); len(ids) != 3 || ids[near] != before[near] || ids[edge] != before[edge] {
		t.Errorf("IDs %v after a restart, want %v", ids, before)
	}
	// A new version may see further or less far. A unit that is no longer in range has lost its ID.
	if _, ids := restore(4); len(ids) != 4 || ids[near] != before[near] || ids[hidden] == 0 {
		t.Errorf("IDs %v with a longer range, want one more than %v", ids, before)
	}
	restored, ids := restore(1)
	if _, ok := restored.Unit(1, before[edge]); ok || len(ids) != 2 || ids[near] != before[near] {
		t.Errorf("IDs %v with a shorter range, before %v", ids, before)
	}
}
