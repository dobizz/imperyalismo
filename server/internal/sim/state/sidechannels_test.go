package state

import (
	"slices"
	"testing"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// These are the tests of side channels whose protection is where the state connects vision with the rules. The list of
// all is in sim/vision/sidechannels_test.go.

// The reach of supply is what follows from the hexes that the nation has explored, and not from the real map.
func TestReachIsByTheExploredMap(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	s := m.State()
	reach := func(nation world.NationID, known world.Knowledge) [2][]uint64 {
		sight := s.sight()
		if known != nil {
			sight.Known = func(world.NationID) world.Knowledge { return known }
		}
		r := s.Military.Reach(s.World, s.Economy, sight, nation)
		return [2][]uint64{slices.Clone(r.Land), slices.Clone(r.Sea)}
	}
	equal := func(a, b [2][]uint64) bool { return slices.Equal(a[0], b[0]) && slices.Equal(a[1], b[1]) }
	differs := false
	for seat := range kernel.Seat(3) {
		nation := nationAt(t, m, seat+1)
		sent := armyBook{s}.Reach(nation)
		got := [2][]uint64{slices.Clone(sent.Land), slices.Clone(sent.Sea)}
		explored := reach(nation, func(h world.Hex) (world.Terrain, bool) {
			if m.vision.Vision().Level(nation, h) == vision.Unexplored {
				return world.UnknownTerrain, true
			}
			return s.World.Tile(h).Terrain, true
		})
		if !equal(got, explored) {
			t.Errorf("the reach of nation %d does not follow from what it has explored", nation)
		}
		differs = differs || !equal(explored, reach(nation, func(h world.Hex) (world.Terrain, bool) { return s.World.Tile(h).Terrain, true }))
	}
	if !differs {
		t.Error("the real map gives the same reach, so this tests nothing")
	}
}

// A unit that the nation does not see is no reason to refuse an order. What comes of it shows on arrival.
func TestUnseenUnitsRefuseNothing(t *testing.T) {
	t.Parallel()
	answers := func(hidden bool) (results []kernel.Result) {
		m := newDuel(t)
		england, france := nationAt(t, m, 1), nationAt(t, m, 2)
		goal := townOf(t, m, france)
		addUnits(t, m, england, "pikemen", townOf(t, m, england), 1)
		if hidden {
			for _, h := range goal.Range(1) {
				if !m.State().World.Tile(h).Terrain.IsSea() {
					addUnits(t, m, france, "pikemen", h, 20)
				}
			}
		}
		declare(t, m, 1, 2)
		reattach(t, m)
		if m.vision.Vision().Level(england, goal) == vision.Visible {
			t.Fatal("England sees the goal, so this tests nothing")
		}
		own := unitIDs(t, m, 1, "england")
		for _, command := range []*pb.Command{
			marchCommand(goal, own...), chargeCommand(goal, own...), patrolCommand([]world.Hex{goal}, own...), guardCommand(goal, own...),
		} {
			results = append(results, send(t, m, 1, command))
		}
		return results
	}
	free, taken := answers(false), answers(true)
	if !slices.Equal(free, taken) || slices.ContainsFunc(taken, func(r kernel.Result) bool { return r != kernel.Accepted }) {
		t.Errorf("with hidden units the answers are %v, without them %v", taken, free)
	}
}

// A nation whose cargo is taken where it sees nothing learns that it is gone, and not who has it.
func TestUnseenRaiderIsNotNamed(t *testing.T) {
	t.Parallel()
	m, _ := channel(t, quickFleets, slowLand)
	s := m.State()
	england, france, portugal := nationAt(t, m, 1), nationAt(t, m, 2), nationAt(t, m, third)
	give(t, m, france, economy.Money, 100_000_000)
	give(t, m, portugal, "timber", 1_000_000)
	mustAccept(t, m, third, postCommand(pb.OfferSide_OFFER_SIDE_SELL, "timber", 7, 1000))
	mustAccept(t, m, 2, postCommand(pb.OfferSide_OFFER_SIDE_BUY, "timber", 7, 9000))
	steps(t, m, 300)

	// Somewhere on the way, out of sight of France.
	raid := kernel.Tick(0)
	var at world.Hex
	due := s.Market.Report(s.tradeMatch(), france).Arrivals[0].Due
	for tick := m.Tick() + military.RoundTicks; tick < due && raid == 0; tick++ {
		if tick%military.RoundTicks != 0 {
			continue
		}
		h := s.Market.Cargoes(s.World, tick)[0].Hex
		if s.World.Tile(h).Terrain.IsSea() && !slices.ContainsFunc(h.Range(1), func(n world.Hex) bool {
			return m.vision.Vision().Level(france, n) == vision.Visible
		}) {
			raid, at = tick, h
		}
	}
	if raid == 0 {
		t.Fatal("France sees the whole way of its cargo")
	}
	for range 4 {
		if _, err := s.Military.AddUnit(s.World, england, "galleons", at); err != nil {
			t.Fatal(err)
		}
	}
	reattach(t, m)
	steps(t, m, raid)
	if took := s.Market.Report(s.tradeMatch(), england).Raids; len(took) != 1 {
		t.Fatalf("England took %+v", took)
	}
	view, _ := m.View(2)
	if raids := view.GetMarket().GetRaids(); len(raids) != 1 || !raids[0].GetLost() || raids[0].GetRaider() != "" {
		t.Errorf("France reads %v", raids)
	}
	wantEntry(t, m, 2, vision.About{Kind: vision.CargoLost, Thing: "timber"})
}
