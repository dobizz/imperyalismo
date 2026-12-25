package vision

import (
	"iter"
	"math/rand/v2"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/espionage"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// spyMarket is a market in which nations have spies.
type spyMarket struct {
	*market
	spies  *espionage.Espionage
	random *kernel.Stream
}

func newSpyMarket(t *testing.T) *spyMarket {
	t.Helper()
	m := &spyMarket{market: newMarket(t)}
	var err error
	if m.spies, err = espionage.New(m.w); err != nil {
		t.Fatal(err)
	}
	if m.random, err = kernel.NewStream([]byte("sixteen byte seed"), "spies"); err != nil {
		t.Fatal(err)
	}
	m.books.Espionage = m.spies
	m.v.params.Watched = m.spies.Watches()
	m.v.Follow(m.books)
	return m
}

func (m *spyMarket) match() espionage.Match {
	return espionage.Match{World: m.w, Ledger: m.books.Ledger, Economy: m.books.Economy, Relations: m.relations, Tech: m.books.Tech}
}

// minute is one step at the next economy tick, with orders before it.
func (m *spyMarket) minute(orders func()) {
	m.Helper()
	m.tick += kernel.Tick(kernel.Economy) - 1
	m.step(func() {
		orders()
		if err := m.spies.Run(m.match(), m.tick, m.random); err != nil {
			m.Fatal(err)
		}
	})
}

func (m *spyMarket) must(r kernel.Result, err error) {
	m.Helper()
	if r != kernel.Accepted || err != nil {
		m.Fatal(r, err)
	}
}

func (m *spyMarket) view(nation world.NationID) *pb.Espionage {
	return m.v.viewEspionage(m.spies.Report(nation))
}

// Like the other parts, the view of the spies must always be what a fresh look gives, and deltas lead to it.
func TestEspionageOfABusyMatch(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(6, 13)) //nolint:gosec // Any numbers will do.
	m := newSpyMarket(t)
	const nations = 3
	var connections []*connection
	for i := range 2 * nations {
		connections = append(connections, connect(t, m.v, world.NationID(i%nations+1))) //nolint:gosec // At most 3.
	}
	var capitals []world.ProvinceID
	for n := range m.w.Players() {
		capitals = append(capitals, n.Capital)
	}
	reports, lost, dropped, caught, seen := 0, 0, 0, 0, 0
	for range 900 {
		m.minute(func() {
			for nation := world.NationID(1); nation <= nations; nation++ {
				spies := m.spies.Report(nation).Spies
				if len(spies) == 0 || len(spies) < 4 && random.IntN(20) == 0 {
					m.give(nation, economy.Money, 1_000_000)
					m.must(m.spies.Recruit(m.match(), nation))
					continue
				}
				s := spies[random.IntN(len(spies))]
				target := nation%nations + 1
				switch {
				case random.IntN(100) == 0:
					m.spies.Dismiss(nation, s.Number)
				case s.Duty == espionage.Idle && random.IntN(5) == 0:
					m.must(m.spies.Send(m.match(), m.tick, nation, s.Number, espionage.Plan{Mission: espionage.Counter}))
				case s.Duty == espionage.Idle:
					mission := espionage.Scout
					if random.IntN(3) == 0 {
						mission = espionage.Sabotage
					}
					m.give(nation, economy.Money, 1_000_000)
					m.must(m.spies.Send(m.match(), m.tick, nation, s.Number, espionage.Plan{
						Mission: mission, Target: target, Province: capitals[target-1],
					}))
				case s.Duty == espionage.Counter && random.IntN(50) == 0:
					m.must(m.spies.Recall(nation, s.Number), nil)
				}
			}
		})
		for i, c := range connections {
			if random.IntN(1+20*(i/nations)) != 0 {
				continue
			}
			d := c.receive(t)
			e := d.GetEspionage()
			lost += len(e.GetRemovedSpies())
			dropped += len(e.GetRemovedReports())
			for _, r := range e.GetReports() {
				reports++
				if r.GetOutcome() == pb.SpyOutcome_SPY_OUTCOME_CAUGHT {
					caught++
				}
				if r.GetUntilTick() != 0 {
					seen++
				}
			}
		}
		for n := range m.w.Players() {
			if !proto.Equal(m.v.nations[n.ID].espionage, m.view(n.ID)) {
				t.Fatalf("tick %d: %s has an old view of its spies", m.tick, n.Key)
			}
		}
	}
	if reports < 50 || lost < 5 || dropped < 10 || caught < 5 || seen < 10 {
		t.Errorf("%d reports, %d spies lost, %d reports dropped, %d caught and %d provinces seen, so this proves little",
			reports, lost, dropped, caught, seen)
	}
}

// Others hear nothing of a spy, and the player sees chances without the counter-spies of the target.
func TestSpiesOfOthersAreNotSent(t *testing.T) {
	t.Parallel()
	m := newSpyMarket(t)
	const nation, other = world.NationID(1), world.NationID(2)
	m.minute(func() {
		m.give(nation, economy.Money, 1_000_000)
		m.must(m.spies.Recruit(m.match(), nation))
	})
	one := connect(t, m.v, nation)
	one.receive(t)
	before := m.view(nation)
	m.minute(func() {
		m.give(other, economy.Money, 1_000_000)
		m.must(m.spies.Recruit(m.match(), other))
		m.must(m.spies.Recruit(m.match(), other))
		m.must(m.spies.Send(m.match(), m.tick, other, 1, espionage.Plan{Mission: espionage.Counter}))
		home, _ := m.w.Nation(nation)
		m.must(m.spies.Send(m.match(), m.tick, other, 2, espionage.Plan{
			Mission: espionage.Scout, Target: nation, Province: home.Capital,
		}))
	})
	if d := one.receive(t); d == nil || d.GetEspionage() != nil {
		t.Errorf("the spies of another nation send %v", d.GetEspionage())
	}
	if !proto.Equal(m.view(nation), before) || len(before.GetSpies()) != 1 || len(before.GetSpies()[0].GetChances()) != 3 {
		t.Errorf("the view is %v, and was %v", m.view(nation), before)
	}
}

func TestWatchedProvinceIsVisible(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	var watched []world.Watch
	params := ranges(3)
	params.Watched = slices.Values([]world.Watch(nil))
	v := start(w, params)
	v.params.Watched = func(yield func(world.Watch) bool) { slices.Values(watched)(yield) }
	theirs := world.Province{}
	for p := range w.Provinces() {
		if p.Owner == 2 {
			theirs = p
		}
	}
	level := func() Level { // The worst of the province, for nation 1.
		worst := Visible
		for _, i := range v.tiles[theirs.ID] {
			worst = min(worst, v.nations[1].level(i))
		}
		return worst
	}
	if _, known := v.KnownOwner(1, theirs.ID); known || level() != Unexplored {
		t.Fatal("the province is explored")
	}
	c := connect(t, v, 1)
	c.receive(t)
	known := v.nations[1].known
	watched = []world.Watch{{Nation: 1, Province: theirs.ID}}
	v.Update(1)
	c.receive(t)
	if owner, ok := v.KnownOwner(1, theirs.ID); !ok || owner != 2 || level() != Visible {
		t.Errorf("owner %d, %t, level %d while the spy shows it", owner, ok, level())
	}
	if more := v.nations[1].known - known; more != len(v.tiles[theirs.ID]) {
		t.Errorf("the spy shows %d hexes, and the province has %d", more, len(v.tiles[theirs.ID]))
	}

	// A restart in the middle changes nothing.
	again, err := Restore(w, v.params, v.AppendMemory(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(snapshot(t, again, 1), snapshot(t, v, 1)) {
		t.Error("the restored vision differs")
	}
	watched = nil
	v.Update(2)
	again.Update(2)
	c.receive(t)
	if level() != Explored || !proto.Equal(snapshot(t, again, 1), snapshot(t, v, 1)) {
		t.Errorf("level %d after the spy has gone", level())
	}
	if owner, ok := v.KnownOwner(1, theirs.ID); !ok || owner != 2 {
		t.Errorf("remembers owner %d, %t", owner, ok)
	}

	// The hex that was seen last counts.
	first, second := v.tiles[theirs.ID][0], v.tiles[theirs.ID][1]
	v.nations[1].lastSeen[first], v.nations[1].lastOwner[first] = 9, 1
	v.nations[1].lastOwner[second] = 0
	v.outdate(theirs.ID)
	if owner, _ := v.KnownOwner(1, theirs.ID); owner != 1 {
		t.Errorf("remembers owner %d, want the latest", owner)
	}
	if _, ok := v.KnownOwner(99, theirs.ID); ok {
		t.Error("a missing nation knows something")
	}
	if _, ok := v.KnownOwner(1, 9999); ok {
		t.Error("a missing province is known")
	}
}

func TestEspionageDelta(t *testing.T) {
	a := &pb.Espionage{Spies: []*pb.Spy{{Id: 1, Skill: 1}}}
	if d := espionageDelta(a, proto.CloneOf(a)); d != nil {
		t.Errorf("the same spies send %v", d)
	}
	if onlyGoneSpies(nil) != nil {
		t.Error("something is gone from nothing")
	}
}

func TestMissionsMatch(t *testing.T) {
	missions, outcomes := map[pb.SpyMission]bool{}, map[pb.SpyOutcome]bool{}
	for _, m := range viewMissions {
		missions[m] = true
	}
	for _, o := range viewOutcomes {
		outcomes[o] = true
	}
	if len(viewMissions) != len(pb.SpyMission_name) || len(missions) != len(viewMissions) {
		t.Errorf("%d missions become %d", len(viewMissions), len(missions))
	}
	if len(viewOutcomes) != len(pb.SpyOutcome_name)-1 || len(outcomes) != len(viewOutcomes) || outcomes[0] {
		t.Errorf("%d outcomes become %d", len(viewOutcomes), len(outcomes))
	}
}

// A match that starts or goes on shows what the spies show from the first tick.
func TestAttachWatches(t *testing.T) {
	t.Parallel()
	m := newSpyMarket(t)
	s := NewSystem(ranges(2))
	if _, err := kernel.NewLoop([]byte("0123456789abcdef"), m.w, s.Kernel()); err != nil {
		t.Fatal(err)
	}
	home, _ := m.w.Nation(2)
	m.books.Espionage = watching{m.spies, home.Capital}
	if err := s.Attach(m.w, m.books); err != nil {
		t.Fatal(err)
	}
	if owner, known := s.Vision().KnownOwner(1, home.Capital); !known || owner != 2 {
		t.Errorf("owner %d, known %t", owner, known)
	}
}

// watching shows the first nation a province.
type watching struct {
	*espionage.Espionage
	province world.ProvinceID
}

func (w watching) Watches() iter.Seq[world.Watch] {
	return slices.Values([]world.Watch{{Nation: 1, Province: w.province}})
}
