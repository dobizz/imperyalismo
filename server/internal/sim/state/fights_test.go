package state

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// watch returns a feed of a seat whose client has the view of now.
func watch(t *testing.T, m *Match, seat kernel.Seat) *vision.Feed {
	t.Helper()
	feed, ok := m.Feed(seat)
	if !ok {
		t.Fatalf("seat %d has no feed", seat)
	}
	feed.Next()
	return feed
}

// Two units fight until one is gone. Each player is told of the strikes of its own unit, by IDs in its view, and the one whose
// unit falls is told that it fell. A match from a snapshot tells the same, whichever tick the snapshot is of.
func TestFightsInTheFeeds(t *testing.T) {
	t.Parallel()
	for _, saved := range []kernel.Tick{10, 13} { // Just after a round, and between two.
		m, units := battlefield(t)
		war := func(_, _ world.NationID) bool { return true }
		m.State().atWar = war
		if err := m.State().World.SetStrength(units[1], 800); err != nil {
			t.Fatal(err)
		}
		steps(t, m, saved)
		restored, err := Restore(snapshot(t, m), playersOnly())
		if err != nil {
			t.Fatal(err)
		}
		restored.State().atWar = war
		matches := []*Match{m, restored}
		strikes, lost := map[kernel.Seat]int{}, map[kernel.Seat][]*pb.LostUnit{}
		own := map[kernel.Seat]uint64{1: unitIDs(t, m, 1, "england")[0], 2: unitIDs(t, m, 2, "france")[0]}
		foe := map[kernel.Seat]uint64{1: unitIDs(t, m, 1, "france")[0], 2: unitIDs(t, m, 2, "england")[0]}
		feeds := map[kernel.Seat][2]*vision.Feed{}
		for seat := range own {
			feeds[seat] = [2]*vision.Feed{watch(t, m, seat), watch(t, restored, seat)}
		}
		for m.Tick() < 1500 {
			for _, x := range matches {
				steps(t, x, x.Tick()+1)
			}
			for seat, pair := range feeds {
				delta, same := pair[0].Next().GetViewDelta(), pair[1].Next().GetViewDelta()
				if !proto.Equal(delta, same) {
					t.Fatalf("tick %d: %v, and %v after a restart", m.Tick(), delta, same)
				}
				if x := delta.GetStrikes(); len(x) > 0 {
					strikes[seat]++
					if m.Tick()%military.RoundTicks != 0 || len(x) != 1 || x[0].GetUnit() != own[seat] || x[0].GetTarget() != foe[seat] {
						t.Fatalf("tick %d: seat %d is told of %v", m.Tick(), seat, x)
					}
				}
				lost[seat] = append(lost[seat], delta.GetLostUnits()...)
			}
		}
		if strikes[1] < 5 || strikes[2] == 0 {
			t.Errorf("told of %v strikes", strikes)
		}
		if _, alive := m.State().World.Unit(units[1]); !alive {
			if len(lost[1]) != 0 || len(lost[2]) != 1 || lost[2][0].GetUnit() != own[2] || lost[2][0].GetReason() != pb.UnitEnd_UNIT_END_FELL {
				t.Errorf("told of the losses %v", lost)
			}
		} else {
			t.Error("nobody fell")
		}
	}
}

// A foreign unit that falls and one that its nation disbands in the same tick look the same, also if another one is there
// that the player's unit strikes if the first is gone before the round.
func TestAStrikeDoesNotTellThatItsTargetFell(t *testing.T) {
	t.Parallel()
	play := func(falls bool) (*pb.ViewDelta, kernel.Quantity) {
		m := duel(t)
		s := m.State()
		england, france := nationAt(t, m, 1), nationAt(t, m, 2)
		declare(t, m, 1, 2)
		at := wilderness(t, m)
		next := at.Neighbours()
		addUnits(t, m, england, "pikemen", at, 1)
		addUnits(t, m, france, "pikemen", next[0], 1)
		var other world.UnitID
		for u := range s.World.Units() {
			if u.Hex == next[0] {
				other = u.ID
			}
		}
		addUnits(t, m, france, "pikemen", next[1], 1)
		var weak world.Unit
		for u := range s.World.Units() {
			if u.Hex == next[1] {
				weak = u
			}
		}
		if err := s.World.SetStrength(weak.ID, 1); err != nil {
			t.Fatal(err)
		}
		reattach(t, m)
		var id uint64
		view, _ := m.View(2)
		for _, u := range view.GetUnits() {
			if u.GetOwner() == "france" && u.GetStrength() == 1 {
				id = u.GetId()
			}
		}
		// It is on its way, so it strikes nobody, and the player's unit loses the same whether it is there or not.
		mustAccept(t, m, 2, marchCommand(next[1].Neighbours()[0], id))
		steps(t, m, military.RoundTicks-kernel.MinDelay)
		if !falls {
			// It runs in the tick of the round, before the units fight.
			if receipt, err := m.Submit(2, kernel.CommandID{15: 99}, mustPack(t, disbandCommand(id))); err != nil || receipt.Tick != military.RoundTicks {
				t.Fatal(receipt, err)
			}
		}
		steps(t, m, military.RoundTicks-1)
		feed := watch(t, m, 1)
		steps(t, m, military.RoundTicks)
		if _, there := s.World.Unit(weak.ID); there {
			t.Fatal("the weak unit is still there")
		}
		u, _ := s.World.Unit(other)
		return feed.Next().GetViewDelta(), u.Strength
	}
	fell, whole := play(true)
	left, struck := play(false)
	if whole <= struck {
		t.Fatalf("the other unit has %d and %d left, so the player's unit did not strike it only if the first was gone", whole, struck)
	}
	// The points of the war tell on purpose that it fell. Nothing else does.
	if points := fell.GetPeaceTalks().GetPoints(); len(points) != 1 || points[0].GetOwn() == 0 {
		t.Errorf("the points are %v", points)
	}
	fell.PeaceTalks = nil
	if len(fell.GetRemovedUnits()) != 1 || !proto.Equal(fell, left) {
		t.Errorf("the player gets %v if the unit falls, and %v if it is disbanded", fell, left)
	}
}

func mustPack(t *testing.T, command *pb.Command) []byte {
	t.Helper()
	data, err := proto.Marshal(command)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// An order of the player to disband a unit is the reason that it is told.
func TestDisbandedInTheFeed(t *testing.T) {
	t.Parallel()
	m, _ := battlefield(t)
	feeds := []*vision.Feed{watch(t, m, 1), watch(t, m, 2)}
	id := unitIDs(t, m, 1, "england")[0]
	mustAccept(t, m, 1, disbandCommand(id))
	mine, theirs := feeds[0].Next().GetViewDelta(), feeds[1].Next().GetViewDelta()
	want := &pb.LostUnit{Unit: id, Reason: pb.UnitEnd_UNIT_END_DISBANDED}
	if x := mine.GetLostUnits(); len(x) != 1 || !proto.Equal(x[0], want) || !slices.Contains(mine.GetRemovedUnits(), id) {
		t.Errorf("the owner is told %v", x)
	}
	if len(theirs.GetLostUnits()) != 0 || len(theirs.GetRemovedUnits()) != 1 {
		t.Errorf("the other nation is told %v of %v", theirs.GetLostUnits(), theirs.GetRemovedUnits())
	}
}
