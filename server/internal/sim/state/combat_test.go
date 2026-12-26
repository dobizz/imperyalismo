package state

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// battlefield returns a match with a unit of each of two nations at one town, and the units.
func battlefield(t *testing.T) (*Match, [2]world.UnitID) {
	t.Helper()
	m := duel(t)
	var units [2]world.UnitID
	at := townOf(t, m, nationAt(t, m, 1))
	for i := range units {
		id, err := m.State().Military.AddUnit(m.State().World, nationAt(t, m, kernel.Seat(i+1)), "pikemen", at) //nolint:gosec // Two.
		if err != nil {
			t.Fatal(err)
		}
		units[i] = id
	}
	if err := m.vision.Attach(m.State().World, m.State().books()); err != nil {
		t.Fatal(err)
	}
	return m, units
}

func nationAt(t *testing.T, m *Match, seat kernel.Seat) world.NationID {
	t.Helper()
	nation := m.State().seats[seat-1] // It may have lost.
	if nation == 0 {
		t.Fatalf("no nation in seat %d", seat)
	}
	return nation
}

// strengths returns those of the units in the view of a seat, by the nation that owns them.
func strengths(t *testing.T, m *Match, seat kernel.Seat) map[string]*pb.Unit {
	t.Helper()
	view, ok := m.View(seat)
	if !ok {
		t.Fatal("no view")
	}
	units := map[string]*pb.Unit{}
	for _, u := range view.GetUnits() {
		units[u.GetOwner()] = u
	}
	return units
}

// In peace an order to attack is refused, and nobody is harmed. With war the units fight, each player sees
// what is allowed, and a match that is read from a snapshot goes on in the same way.
func TestCombatInAMatch(t *testing.T) {
	t.Parallel()
	m, units := battlefield(t)
	enemy := strengths(t, m, 1)["france"].GetId()
	own := strengths(t, m, 1)["england"].GetId()
	if got := sendAll(t, m, 1, attackCommand(enemy, own)); !slices.Equal(got, []kernel.Result{kernel.NotAble}) {
		t.Fatal(got)
	}
	steps(t, m, 400)
	for _, id := range units {
		if u, ok := m.State().World.Unit(id); !ok || u.Strength != u.FullStrength {
			t.Fatalf("harmed without war: %+v", u)
		}
	}

	war := func(_, _ world.NationID) bool { return true }
	m.State().atWar = war
	steps(t, m, 500)
	for seat, names := range map[kernel.Seat][2]string{1: {"england", "france"}, 2: {"france", "england"}} {
		seen := strengths(t, m, seat)
		if u := seen[names[0]]; u.GetStrength() >= 10_000 || u.GetStrength() < 5000 || u.Morale == nil || u.GetMorale() >= 1000 {
			t.Errorf("seat %d sees its own unit as %v", seat, u)
		}
		if u := seen[names[1]]; u.GetStrength() < 3 || u.GetStrength() > 4 || u.Morale != nil {
			t.Errorf("seat %d sees the other unit as %v", seat, u)
		}
	}

	restored, err := Restore(snapshot(t, m), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	restored.State().atWar = war
	for _, x := range []*Match{m, restored} {
		steps(t, x, 1600)
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the restored match went differently")
	}
	left := 0 // Those that still stand and fight.
	for _, id := range units {
		if _, ok := m.State().World.Unit(id); ok && m.State().Military.Obeys(id) {
			left++
		}
	}
	if left > 1 {
		t.Error("the fight has no end")
	}
}

// The strength of a unit from before version 5 is that of a new one, with what the nation knows.
func TestUnitsOfVersion4(t *testing.T) {
	t.Parallel()
	m := duel(t)
	nation := nationAt(t, m, 1)
	var tech string
	percent := int64(0)
	for key, x := range playersOnly().Techs.All() {
		for _, e := range x.Effects {
			if e.Stat == content.StatStrength && e.Class == content.ClassInfantry {
				tech, percent = key, e.Percent
			}
		}
	}
	if err := m.State().Tech.Learn(0, nation, content.TechRef(tech)); err != nil {
		t.Fatal(err)
	}
	id, err := m.State().Military.AddUnit(m.State().World, nation, "pikemen", townOf(t, m, nation))
	if err != nil {
		t.Fatal(err)
	}
	set := func(strength kernel.Quantity) []byte {
		if err := m.State().World.SetStrength(id, strength); err != nil {
			t.Fatal(err)
		}
		return encoded(t, m.State())
	}
	data, other := set(9000), set(9001)
	start := 0
	for data[start] == other[start] {
		start++
	}
	const length = 3 + 3 // The strength, and the full strength of more than 8,191.
	old := slices.Delete(slices.Clone(data[:len(data)-addedSince(t, m, 4)]), start, start+length)
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(4, beforeMinors(m.State(), old), s); err != nil {
		t.Fatal(err)
	}
	want := kernel.Quantity(10_000 * (100 + percent) / 100)
	if u, ok := s.World.Unit(id); !ok || u.Strength != want || u.FullStrength != want || s.Military.HasChance() {
		t.Errorf("read %+v, want a strength of %d", u, want)
	}
	// Units that an event gives are as strong.
	given, err := s.eventMatch().AddUnit(nation, "pikemen", townOf(t, m, nation))
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := s.World.Unit(given); u.Strength != want {
		t.Errorf("an event gives %+v, want a strength of %d", u, want)
	}
}
