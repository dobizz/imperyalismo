package state

import (
	"slices"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// In a match an army eats from the stock of its nation, one that is far from home does not, only its owner learns how it
// is, and a match that is read from a snapshot goes on in the same way.
func TestSupplyInAMatch(t *testing.T) {
	t.Parallel()
	m := duel(t)
	england := nationAt(t, m, 1)
	near, err := m.State().Military.AddUnit(m.State().World, england, "pikemen", townOf(t, m, england))
	if err != nil {
		t.Fatal(err)
	}
	// In the town of the other nation.
	far, err := m.State().Military.AddUnit(m.State().World, england, "pikemen", townOf(t, m, nationAt(t, m, 2)))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.vision.Attach(m.State().World, m.State().books()); err != nil {
		t.Fatal(err)
	}
	feed, ok := m.Feed(1)
	if !ok {
		t.Fatal("no feed")
	}
	feed.Next()
	last := 11 * kernel.Tick(kernel.Economy)
	told := []pb.SupplyStage{}
	for m.Tick() < last {
		steps(t, m, m.Tick()+1)
		for _, move := range feed.Next().GetViewDelta().GetMovedUnits() {
			if move.Supply != nil {
				told = append(told, move.GetSupply())
			}
		}
	}
	want := []pb.SupplyStage{pb.SupplyStage_SUPPLY_STAGE_RATIONS, pb.SupplyStage_SUPPLY_STAGE_SHORT}
	if !slices.Equal(told, want) {
		t.Errorf("the owner is told %v, want %v", told, want)
	}
	for id, morale := range map[world.UnitID]kernel.Quantity{near: world.FullMorale, far: world.FullMorale - 10} {
		if u, _ := m.State().World.Unit(id); u.Morale != morale {
			t.Errorf("unit %d has morale %d, want %d", id, u.Morale, morale)
		}
	}
	if eaten := m.State().Ledger.Flow(economy.MilitaryStock, "grain") +
		m.State().Ledger.Flow(economy.MilitaryStock, "fish"); eaten == 0 {
		t.Error("the army near home ate nothing")
	}
	if u := strengths(t, m, 2)["england"]; u.GetSupply() != 0 {
		t.Errorf("another nation sees %v", u)
	}

	restored, err := Restore(snapshot(t, m), playersOnly())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []*Match{m, restored} {
		steps(t, x, last+3*kernel.Tick(kernel.Economy))
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the restored match went differently")
	}
}

// In a match from before there were embassies and supply, there are no embassies and all units are supplied.
func TestReadsVersion6(t *testing.T) {
	t.Parallel()
	m := duel(t)
	data := encoded(t, m.State())
	added := len(encoded(t, embassies{m.State().Treaties})) + len(encoded(t, shortages{m.State().Military})) +
		addedIn8(t, m.State()) - 2*len(encoded(t, nothing{}))
	old := slices.Concat(data[:len(data)-chanceSize-added], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(6, beforeMinors(m.State(), old), s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) || len(slices.Collect(s.Military.SupplyStages())) != 0 {
		t.Error("the state differs")
	}
}

// A match from before there were subsidies, loans, transport and sieges has none of them.
func TestReadsVersion7(t *testing.T) {
	t.Parallel()
	m := duel(t)
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn8(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(7, beforeMinors(m.State(), old), s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) || len(s.Treaties.Contracts(nationAt(t, m, 1))) != 0 ||
		len(slices.Collect(s.Military.Sieges())) != 0 {
		t.Error("the state differs")
	}
}
