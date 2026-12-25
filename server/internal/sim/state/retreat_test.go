package state

import (
	"slices"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// A unit that loses the last of its morale in a match takes no orders, only its owner learns why, and a match that is
// read from a snapshot goes on in the same way.
func TestRoutInAMatch(t *testing.T) {
	t.Parallel()
	m, units := battlefield(t)
	if err := m.State().World.SetMorale(units[1], 1); err != nil {
		t.Fatal(err)
	}
	feed, ok := m.Feed(2)
	if !ok {
		t.Fatal("no feed")
	}
	feed.Next()
	war := func(_, _ world.NationID) bool { return true }
	m.State().atWar = war
	routed, told := func() bool { return !m.State().Military.Obeys(units[1]) }, false
	for m.Tick() < 20 {
		steps(t, m, m.Tick()+1)
		for _, move := range feed.Next().GetViewDelta().GetMovedUnits() {
			told = told || move.GetRouted()
		}
	}
	if !routed() || !told {
		t.Fatalf("routed = %t, told = %t", routed(), told)
	}
	if u := strengths(t, m, 2)["france"]; !u.GetRouted() {
		t.Errorf("the owner sees %v", u)
	}
	if u := strengths(t, m, 1)["france"]; u.GetRouted() {
		t.Errorf("another nation sees %v", u)
	}

	own := strengths(t, m, 2)["france"].GetId()
	there := townOf(t, m, nationAt(t, m, 1))
	got := sendAll(t, m, 2, marchCommand(there, own), stopCommand(own),
		stanceCommand(pb.Stance_STANCE_HOLD, own))
	if want := []kernel.Result{kernel.NotAble, kernel.NotAble, kernel.Accepted}; !slices.Equal(got, want) {
		t.Errorf("results = %v, want %v", got, want)
	}
	if !routed() {
		t.Error("a command ended the rout")
	}

	restored, err := Restore(snapshot(t, m), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	restored.State().atWar = war
	last := m.Tick() + 400
	for _, x := range []*Match{m, restored} {
		steps(t, x, last)
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the restored match went differently")
	}
}

// Units that had no morale left before there was a rout do so when the match is read.
func TestUnitsWithoutMoraleInVersion5(t *testing.T) {
	t.Parallel()
	m := duel(t)
	nation := nationAt(t, m, 1)
	id, err := m.State().Military.AddUnit(m.State().World, nation, "pikemen", townOf(t, m, nation))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.State().World.SetMorale(id, 0); err != nil {
		t.Fatal(err)
	}
	// No unit has a march, so version 5 wrote the same except for the governance, embassies, supply and sieges
	// before the chance.
	state := encoded(t, m.State())
	chance := len(state) - chanceSize
	added := len(encoded(t, governance{m.State().Economy})) + len(encoded(t, embassies{m.State().Treaties})) +
		len(encoded(t, shortages{m.State().Military})) - 3*len(encoded(t, nothing{})) + addedIn8(t, m.State())
	old := slices.Concat(state[:chance-added], state[chance:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(5, beforeMinors(m.State(), old), s); err != nil {
		t.Fatal(err)
	}
	if s.Military.Obeys(id) {
		t.Error("it does not rout")
	}
	s = blank(playersOnly())
	if _, err := kernel.DecodeState(state, s); err != nil || !s.Military.Obeys(id) {
		t.Errorf("a state of now is changed: %v", err)
	}
}
