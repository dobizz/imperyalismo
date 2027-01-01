package vision

import (
	"math/rand/v2"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// skirmishes is a world in which a test says who strikes whom.
type skirmishes struct {
	t    *testing.T
	w    *world.World
	v    *Vision
	news *fakeNews
}

func newSkirmishes(t *testing.T, params Params) *skirmishes {
	t.Helper()
	f := &skirmishes{t: t, w: worldtest.New(), news: &fakeNews{}}
	f.v = start(f.w, params)
	f.v.books.News = f.news
	return f
}

// to goes on to a tick, in which these strikes happen.
func (f *skirmishes) to(tick kernel.Tick, strikes ...military.Strike) {
	f.t.Helper()
	for f.v.tick < tick {
		if f.v.tick+1 == tick {
			f.news.strikes = strikes
		}
		f.v.Update(f.v.tick + 1)
	}
}

// ends removes a unit in the next tick.
func (f *skirmishes) ends(unit world.UnitID, why military.EndReason) {
	f.t.Helper()
	removeUnit(f.t, f.w, unit)
	f.news.ended = append(f.news.ended, military.Ended{Unit: unit, Why: why})
}

func (f *skirmishes) connect(nations ...world.NationID) (list []*connection) {
	f.t.Helper()
	for _, nation := range nations {
		c := connect(f.t, f.v, nation)
		c.receive(f.t)
		list = append(list, c)
	}
	return list
}

func strike(unit, target world.UnitID) military.Strike {
	return military.Strike{Unit: unit, Target: target}
}

// wantStrikes checks who struck whom, by the units of the server.
func (f *skirmishes) wantStrikes(c *connection, want ...military.Strike) {
	f.t.Helper()
	var got []military.Strike
	sent := c.receive(f.t).GetStrikes()
	for _, x := range sent {
		unit, known := f.v.Unit(c.feed.nation, x.GetUnit())
		target, seen := f.v.Unit(c.feed.nation, x.GetTarget())
		if !known || !seen {
			f.t.Fatalf("nation %d is told of %v, which is not in its view", c.feed.nation, x)
		}
		got = append(got, strike(unit, target))
	}
	if !slices.IsSortedFunc(sent, func(a, b *pb.Strike) int {
		if a.GetUnit() < b.GetUnit() {
			return -1
		}
		return 1
	}) {
		f.t.Errorf("the order is not that of the IDs of the nation: %v", sent)
	}
	slices.SortFunc(got, func(a, b military.Strike) int { return int(a.Unit) - int(b.Unit) }) //nolint:gosec // Small.
	if !slices.Equal(got, want) {
		f.t.Errorf("tick %d: nation %d is told of the strikes %v, want %v", f.v.tick, c.feed.nation, got, want)
	}
}

// Only the owner of a unit is told whom it struck, and not the owner of the target, an ally, or somebody who watches.
func TestStrikesAreForTheOwnerOfTheStriker(t *testing.T) {
	t.Parallel()
	allies := &leagues{}
	f := newSkirmishes(t, allies.params(3))
	allies.set(1, 3, true)
	own, second := addUnit(t, f.w, 1, far), addUnit(t, f.w, 1, far)
	foe := addUnit(t, f.w, 2, at(101, 142))
	watcher := addUnit(t, f.w, 4, at(100, 143))
	hidden := addUnit(t, f.w, 2, at(160, 142))
	f.to(4)
	c := f.connect(1, 2, 3, 4)
	for _, x := range c {
		if _, sees := f.v.Unit(x.feed.nation, visibleIDs(t, f.v, x.feed.nation)[own]); !sees {
			t.Fatalf("nation %d does not see the fight, so this tests nothing", x.feed.nation)
		}
	}
	f.to(5, strike(own, foe), strike(second, foe), strike(foe, own), strike(watcher, foe), strike(hidden, own))
	f.wantStrikes(c[0], strike(own, foe), strike(second, foe))
	f.wantStrikes(c[1], strike(foe, own), strike(hidden, own))
	f.wantStrikes(c[2])
	f.wantStrikes(c[3], strike(watcher, foe))

	// A target that the nation does not see is left out, and nothing says so.
	f.to(10, strike(own, hidden))
	f.wantStrikes(c[0])
	f.to(15)
	if delta := c[0].receive(t); !proto.Equal(delta, &pb.ViewDelta{Sequence: delta.GetSequence(), Tick: 15}) {
		t.Errorf("without a strike the delta is %v", delta)
	}
}

// Whether a strike on a unit that is gone is missing, or there was none, must not show. So near a foreign unit that went out
// of view nobody is said to strike, whoever it struck.
func TestNoStrikesNearAUnitThatIsGone(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		gone, step world.Hex // Where the unit that goes was, and where the one that strikes goes in the same tick.
		owner      world.NationID
		told       bool
	}{
		"next to it":         {at(101, 142), far, 2, false},
		"on the same hex":    {far, far, 2, false},
		"two hexes away":     {at(102, 142), far, 2, false},
		"three hexes away":   {at(103, 142), far, 2, true},
		"away after a step":  {at(102, 142), at(99, 142), 2, true},
		"near after a step":  {at(103, 142), at(101, 142), 2, false},
		"one of the nation":  {at(101, 142), far, 1, true},
		"one of a bystander": {at(101, 142), far, 3, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, died := range []bool{true, false} {
				f := newSkirmishes(t, ranges(8))
				own := addUnit(t, f.w, 1, far)
				foe := addUnit(t, f.w, 2, at(100, 143))
				gone := addUnit(t, f.w, tt.owner, tt.gone)
				f.to(4)
				c := f.connect(1)[0]
				if died || tt.owner == 1 {
					f.ends(gone, military.Fell)
				} else {
					moveUnit(t, f.w, gone, at(150, 142))
				}
				if tt.step != far {
					moveUnit(t, f.w, own, tt.step)
				}
				f.to(5, strike(own, foe))
				if tt.told {
					f.wantStrikes(c, strike(own, foe))
				} else {
					f.wantStrikes(c)
				}
				f.to(10, strike(own, foe)) // In the next round it is long gone.
				f.wantStrikes(c, strike(own, foe))
			}
		})
	}
}

// A nation is told how its own units went, and nothing about those of others, allies or not.
func TestHowAUnitWentIsForTheOwner(t *testing.T) {
	t.Parallel()
	allies := &leagues{}
	f := newSkirmishes(t, allies.params(3))
	allies.set(1, 3, true)
	reasons := map[world.UnitID]pb.UnitEnd{}
	why := []military.EndReason{military.Fell, military.Starved, military.Disbanded, military.WentDown}
	for _, want := range []pb.UnitEnd{
		pb.UnitEnd_UNIT_END_FELL, pb.UnitEnd_UNIT_END_STARVED, pb.UnitEnd_UNIT_END_DISBANDED, pb.UnitEnd_UNIT_END_WENT_DOWN,
	} {
		reasons[addUnit(t, f.w, 1, far)] = want
	}
	addUnit(t, f.w, 1, at(99, 142)) // It stays, so that the view does.
	addUnit(t, f.w, 2, at(101, 142))
	f.to(1)
	c := f.connect(1, 2, 3)
	want := map[uint64]pb.UnitEnd{}
	own := visibleIDs(t, f.v, 1)
	i := 0
	for id := range world.UnitID(5) {
		if reason, ok := reasons[id]; ok {
			want[own[id]] = reason
			f.ends(id, why[i])
			i++
		}
	}
	f.to(2)
	delta := c[0].receive(t)
	if len(delta.GetLostUnits()) != 4 || len(delta.GetRemovedUnits()) != 4 {
		t.Fatalf("the owner is told %v of %v", delta.GetLostUnits(), delta.GetRemovedUnits())
	}
	for i, x := range delta.GetLostUnits() {
		// In the same order as the list of all that are gone, so that it tells nothing else.
		if x.GetReason() != want[x.GetUnit()] || x.GetUnit() != delta.GetRemovedUnits()[i] {
			t.Errorf("unit %d: %v, want %v", x.GetUnit(), x.GetReason(), want[x.GetUnit()])
		}
	}
	for _, other := range c[1:] {
		if delta := other.receive(t); len(delta.GetRemovedUnits()) != 4 || len(delta.GetLostUnits()) != 0 {
			t.Errorf("nation %d is told %v of %v", other.feed.nation, delta.GetLostUnits(), delta.GetRemovedUnits())
		}
	}
	f.to(3)
	if delta := c[0].receive(t); len(delta.GetLostUnits()) != 0 {
		t.Errorf("told twice: %v", delta.GetLostUnits())
	}
}

// A client that is behind gets the strikes of the last round that it missed, and how all units went, once. What is in no
// view that it has is left out.
func TestFightsForAClientThatIsBehind(t *testing.T) {
	t.Parallel()
	f := newSkirmishes(t, ranges(3))
	own, second, lost := addUnit(t, f.w, 1, far), addUnit(t, f.w, 1, far), addUnit(t, f.w, 1, far)
	foe, leaves := addUnit(t, f.w, 2, at(101, 142)), addUnit(t, f.w, 2, at(100, 143))
	f.to(1)
	c := f.connect(1)[0]
	f.to(5, strike(second, foe))
	f.ends(lost, military.Fell)
	f.to(10, strike(own, foe), strike(second, leaves))
	moveUnit(t, f.w, leaves, at(150, 142))
	f.to(12)
	late := addUnit(t, f.w, 1, far) // It comes and goes between two messages.
	f.to(13)
	f.ends(late, military.Starved)
	f.to(14)
	lostID := uint64(0)
	for id, u := range c.units {
		if _, there := f.v.Unit(1, id); !there && u.owner == f.v.nationKey(1) {
			lostID = id
		}
	}
	message := proto.CloneOf(c.feed.Next().GetViewDelta())
	ids := visibleIDs(t, f.v, 1)
	if want := []*pb.Strike{{Unit: ids[own], Target: ids[foe]}}; !slices.EqualFunc(message.GetStrikes(), want, func(a, b *pb.Strike) bool { return proto.Equal(a, b) }) {
		t.Errorf("strikes %v, want %v", message.GetStrikes(), want)
	}
	if x := message.GetLostUnits(); len(x) != 1 || x[0].GetUnit() != lostID || x[0].GetReason() != pb.UnitEnd_UNIT_END_FELL {
		t.Errorf("lost %v, want %d", x, lostID)
	}
	if again := c.feed.Next().GetViewDelta(); len(again.GetStrikes())+len(again.GetLostUnits()) != 0 {
		t.Errorf("told twice: %v", again)
	}

	// Nothing is kept for ever.
	f.to(13 + endedTicks)
	if len(f.v.ended) != 1 {
		t.Errorf("%d units are kept, want the one that went last", len(f.v.ended))
	}
	f.to(14 + endedTicks)
	if len(f.v.ended) != 0 {
		t.Errorf("%d units are kept", len(f.v.ended))
	}
}

// What the feeds tell of fights is not state: it is not saved, and a new client gets a snapshot without it, also right after
// a round.
func TestFightsAreNotState(t *testing.T) {
	t.Parallel()
	play := func(told bool) []byte {
		f := newSkirmishes(t, ranges(3))
		own, lost, foe := addUnit(t, f.w, 1, far), addUnit(t, f.w, 1, far), addUnit(t, f.w, 2, at(101, 142))
		f.to(4)
		removeUnit(t, f.w, lost)
		if told {
			f.news.ended = []military.Ended{{Unit: lost, Why: military.Fell}}
			f.to(5, strike(own, foe))
		} else {
			f.to(5)
		}
		c := f.connect(1)[0]
		if again := c.feed.Next().GetViewDelta(); again == nil || len(again.GetStrikes())+len(again.GetLostUnits()) != 0 {
			t.Errorf("a new client is told of the time before: %v", again)
		}
		return f.v.AppendMemory(nil)
	}
	if !slices.Equal(play(true), play(false)) {
		t.Error("a strike or the end of a unit is in the memory")
	}
}

// A unit that gets another owner in the tick in which it struck is no business of either.
func TestStrikeOfAUnitWithANewOwner(t *testing.T) {
	t.Parallel()
	f := newSkirmishes(t, ranges(3))
	own, foe := addUnit(t, f.w, 1, far), addUnit(t, f.w, 2, at(101, 142))
	f.to(4)
	c := f.connect(1, 3)
	if err := f.w.SetUnitOwner(own, 3); err != nil {
		t.Fatal(err)
	}
	f.to(5, strike(own, foe), strike(99, foe))
	f.wantStrikes(c[0])
	f.wantStrikes(c[1])
}

// In any crowd, a nation is told of a strike exactly if the unit is its own, and it sees all foreign units near it that it
// saw before.
func TestStrikesOfACrowd(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(13, 8)) //nolint:gosec // Any numbers will do.
	f := newSkirmishes(t, ranges(2))
	somewhere := func() world.Hex { return at(95+random.IntN(12), 138+random.IntN(8)) }
	for i := range 60 {
		addUnit(t, f.w, world.NationID(i%3+1), somewhere()) //nolint:gosec // At most 3.
	}
	f.to(1)
	c := f.connect(1, 2, 3)
	told, kept := 0, 0
	for tick := kernel.Tick(5); tick <= 300; tick += 5 {
		f.to(tick - 1)
		before := map[world.NationID]map[world.UnitID]uint64{}
		for _, x := range c {
			x.receive(t)
			before[x.feed.nation] = visibleIDs(t, f.v, x.feed.nation)
		}
		places := map[world.UnitID]world.Unit{}
		for u := range f.w.Units() {
			places[u.ID] = u
		}
		all := slices.Collect(f.w.Units())
		if random.IntN(2) == 0 {
			if gone := all[random.IntN(len(all))]; len(all) > 20 {
				f.ends(gone.ID, military.Fell)
			}
		}
		moved := all[random.IntN(len(all))]
		if _, there := f.w.Unit(moved.ID); there {
			moveUnit(t, f.w, moved.ID, moved.Hex.Neighbours()[random.IntN(len(moved.Hex.Neighbours()))])
		}
		var strikes []military.Strike
		for _, u := range all {
			if target := all[random.IntN(len(all))]; target.Owner != u.Owner && random.IntN(2) == 0 {
				strikes = append(strikes, strike(u.ID, target.ID))
			}
		}
		f.to(tick, strikes...)
		for _, x := range c {
			nation := x.feed.nation
			now := visibleIDs(t, f.v, nation)
			var want []military.Strike
			for _, s := range strikes {
				u, alive := f.w.Unit(s.Unit)
				if !alive || u.Owner != nation || now[s.Target] == 0 {
					continue
				}
				near := false
				for id := range before[nation] {
					near = near || places[id].Owner != nation && now[id] == 0 && places[id].Hex.Distance(u.Hex) <= 2
				}
				if near {
					kept++
				} else {
					told++
					want = append(want, s)
				}
			}
			f.wantStrikes(x, want...)
		}
	}
	if told < 300 || kept < 20 {
		t.Errorf("%d strikes were told and %d kept, so this tests little", told, kept)
	}
}
