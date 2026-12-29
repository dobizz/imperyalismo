package state

import (
	"encoding/binary"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/hostile"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// These are the attacks of tests/load/README.md that need no server: forged commands go straight to the rules, which is far
// quicker, so many more of them can be tried.

// attackSeeds returns the seeds of an attack. Run one again with HOSTILE_SEED and its name.
func attackSeeds(t *testing.T, usual int) []uint64 {
	t.Helper()
	seeds, err := hostile.Seeds(usual)
	if err != nil {
		t.Fatal(err)
	}
	return seeds
}

// hostileCommands returns all kinds of commands but some. Whoever resigns can do nothing any more.
func hostileCommands(but ...string) []string {
	return slices.DeleteFunc(hostile.Kinds(), func(kind string) bool {
		name, ok := strings.CutPrefix(kind, "command.")
		return !ok || name == "resign" || slices.Contains(but, name)
	})
}

// richMatch is a match of four nations with money, goods and two units of each type, so that most kinds of commands can
// succeed.
func richMatch(t testing.TB) *Match {
	t.Helper()
	m, err := New(Config{
		Content: realContent(), Seed: []byte("sixteen byte seed"), Days: 7,
		Seats: map[kernel.Seat]string{1: "venice", 2: "austria", 3: "ottoman_empire", 4: "ming_china"},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := m.State()
	for seat := kernel.Seat(1); seat <= 4; seat++ {
		nation, _ := s.Nation(seat)
		give(t, m, nation, economy.Money, 1_000_000_000)
		for key := range s.World.Content().Goods.All() {
			give(t, m, nation, economy.Asset(key), 1_000_000_000)
		}
		for kind := range s.World.Content().Units.All() {
			for range 2 {
				// A ship finds no place in a town inland.
				_, _ = s.Military.AddUnit(s.World, nation, kind, townOf(t, m, nation))
			}
		}
	}
	if err := m.vision.Attach(s.World, s.books()); err != nil {
		t.Fatal(err)
	}
	return m
}

// attack lets three seats send all cases, which next makes with what a forger knows, and returns the results by kind. It
// checks the ledger after every tick, and not only after those of the economy as the server does.
func attack(t *testing.T, m *Match, seed uint64, next func(f *hostile.Forger) []hostile.Case) map[string]map[kernel.Result]int {
	t.Helper()
	const attackers, each = 3, 5 // In every tick.
	study := func() hostile.Known {
		own, _ := m.View(1)
		var others []*pb.ViewSnapshot
		for seat := kernel.Seat(2); seat <= 4; seat++ {
			view, _ := m.View(seat)
			others = append(others, view)
		}
		return hostile.Study(realContent(), own, others...)
	}
	f := hostile.NewForger(seed, study())
	results, kinds := map[string]map[kernel.Result]int{}, map[kernel.CommandID]string{}
	number := uint64(0)
	step := func() {
		if err := m.Step(); err != nil {
			t.Fatalf("seed %d, tick %d: the match is broken: %v", seed, m.Tick()+1, err)
		}
		if found := m.Audit(); len(found) > 0 {
			t.Fatalf("seed %d, tick %d: the ledger does not add up: %+v", seed, m.Tick(), found)
		}
		for _, o := range m.Outcomes() {
			kind := kinds[o.ID]
			if results[kind] == nil {
				results[kind] = map[kernel.Result]int{}
			}
			results[kind][o.Result]++
		}
	}
	for cases := next(f); len(cases) > 0; {
		for range min(attackers*each, len(cases)) {
			c := cases[0]
			cases = cases[1:]
			id := kernel.CommandID{}
			number++
			binary.BigEndian.PutUint64(id[:], number)
			kinds[id] = c.Kind
			payload := c.Data()
			if c.Readable() { // The gateway writes a command anew, without its envelope.
				var err error
				if payload, err = proto.Marshal(c.Message.GetCommand()); err != nil {
					t.Fatal(err)
				}
			}
			receipt, err := m.Submit(kernel.Seat(1+number%attackers), id, payload)
			if err != nil || receipt.Result != kernel.Waiting {
				t.Fatalf("seed %d: %s, %s: %+v, %v", seed, c.Kind, c.What, receipt, err)
			}
		}
		step()
		if m.Tick()%50 == 0 {
			f.Learn(study())
		}
	}
	for range kernel.Tick(kernel.Economy) + 10 { // Until all that was started is under way.
		step()
	}
	return results
}

// No command that anybody can make may break a match, or make or destroy goods or money.
func TestHostileCommandsHarmNothing(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	accepted := map[string]bool{}
	seeds := attackSeeds(t, 4)
	t.Run("seeds", func(t *testing.T) {
		for _, seed := range seeds {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				m := richMatch(t)
				swept := attack(t, m, seed, func(f *hostile.Forger) (cases []hostile.Case) {
					for _, kind := range hostileCommands() {
						cases = append(cases, f.Sweep(kind)...)
					}
					return cases
				})
				for _, kind := range hostileCommands() {
					if len(swept[kind]) == 0 {
						t.Errorf("%s got no result", kind)
					}
				}
				mixed := attack(t, m, seed+1<<32, func(f *hostile.Forger) (cases []hostile.Case) {
					for range 3000 {
						cases = append(cases, f.Random(hostileCommands()))
					}
					return cases
				})
				// What came of it can be saved and read again.
				restored, err := Restore(snapshot(t, m), realContent())
				if err != nil {
					t.Fatalf("seed %d: %v", seed, err)
				}
				if hash(t, restored) != hash(t, m) {
					t.Errorf("seed %d: the restored match is another one", seed)
				}
				mu.Lock()
				defer mu.Unlock()
				for _, results := range []map[string]map[kernel.Result]int{swept, mixed} {
					for kind, codes := range results {
						accepted[kind] = accepted[kind] || codes[kernel.Accepted] > 0
					}
				}
			})
		}
	})
	maps.DeleteFunc(accepted, func(_ string, ok bool) bool { return !ok })
	t.Logf("%d of %d kinds of commands were accepted at least once", len(accepted), len(hostileCommands()))
	if len(accepted) < 30 { // Or the attack only ever sees the first check.
		t.Errorf("only %d kinds of commands were ever accepted: %v", len(accepted), slices.Sorted(maps.Keys(accepted)))
	}
}

// tellsOnPurpose holds the commands after which a player is meant to learn what was hidden before, each with what. The
// matches of a pair differ in it, so an attacker that uses them can tell them apart, and may. TestNonInterference has these
// commands in cases in which there is nothing to learn.
var tellsOnPurpose = map[string]string{
	"declare_war":    "whoever joins a war is told of its conferences and refusals, and its allies are called",
	"propose_treaty": "a new partner that knows a technology makes it cheaper",
	"break_treaty":   "so does a lost one the other way round",
}

// This is TestNonInterference with a player who sends forged commands all the time, with the IDs of all units of all others,
// as their owners know them. Both matches get the same ones.
func TestHostilePlayerLearnsNothing(t *testing.T) {
	t.Parallel()
	set := eventContent(t, "embargo", quickMarches, quickFleets, withMinors) // No survey or mission ends, which would tell something.
	kinds := hostileCommands(slices.Collect(maps.Keys(tellsOnPurpose))...)
	slices.Sort(kinds)
	if len(kinds) != len(hostileCommands())-len(tellsOnPurpose) {
		t.Fatal("tellsOnPurpose names a command that does not exist")
	}
	// A mistake that only somebody who names hidden units can find.
	planted := map[string]leak{"another answer for a hidden unit": func(p *pair, s *side, batch []delivery) []delivery {
		return p.otherAnswer(s, batch, func(payload []byte) bool {
			c := &pb.Command{}
			if proto.Unmarshal(payload, c) != nil || c.GetDisbandUnit() == nil {
				return false
			}
			return p.existsForRival(s, walk(byViewerID, c.GetDisbandUnit().GetUnit(), 0))
		})
	}}
	seeds := attackSeeds(t, 16)
	var mu sync.Mutex
	ran, found := 0, 0
	t.Run("pairs", func(t *testing.T) {
		for _, seed := range seeds {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				p := newPair(t, set, seed)
				p.change()
				own, _ := p.plain.View(p.seat)
				var others []*pb.ViewSnapshot
				for _, rival := range p.rivals {
					for _, s := range []*side{p.plain, p.other} {
						view, _ := s.View(p.seats[rival])
						others = append(others, view)
					}
				}
				f := hostile.NewForger(seed, hostile.Study(set, own, others...))
				for i := range p.plan {
					p.plan[i].want = kernel.Waiting // The attack gets in the way of what was planned.
				}
				for tick := range kernel.Tick(kernel.Economy) + 10 {
					c := f.Random(kinds)
					p.plan = append(p.plan, planned{tick: tick, seat: p.seat, payload: p.pack(c.Message.GetCommand())})
				}
				slices.SortStableFunc(p.plan, func(a, b planned) int { return int(a.tick - b.tick) })
				p.play(shortRun, planted)
				if hash(t, p.plain.Match) == hash(t, p.other.Match) {
					t.Error("the matches are the same, so this proves nothing")
				}
				if difference := firstDifference(p.plain.got, p.other.got); difference != "" {
					t.Errorf("seed %d: %s can tell what is hidden: %s. Changes: %v",
						seed, p.keys[p.player], difference, slices.Sorted(maps.Keys(p.used)))
				}
				mu.Lock()
				defer mu.Unlock()
				ran++
				for name := range planted {
					if firstDifference(p.plain.leaked[name], p.other.leaked[name]) != "" {
						found++
					}
				}
			})
		}
	})
	t.Logf("the planted leak was found in %d of %d pairs", found, ran)
	if ran >= 16 && found == 0 {
		t.Error("nobody noticed the planted leak")
	}
}

// FuzzCommand gives any bytes to the rules as a command. Whatever they are, the match goes on and the ledger adds up.
func FuzzCommand(f *testing.F) {
	m := richMatch(f)
	own, _ := m.View(1)
	forger := hostile.NewForger(1, hostile.Study(realContent(), own))
	for _, kind := range hostileCommands() {
		data, err := proto.Marshal(forger.Plausible(kind).GetCommand())
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	start := snapshot(f, m)
	f.Fuzz(func(t *testing.T, payload []byte) {
		if _, err := decode(payload); err != nil {
			return // Refused before it gets near the match, which takes far longer to set up than to refuse it.
		}
		m, err := Restore(start, realContent())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Submit(1, kernel.CommandID{1}, payload); err != nil {
			t.Fatal(err)
		}
		for range kernel.MinDelay + 1 {
			if err := m.Step(); err != nil {
				t.Fatal(err)
			}
		}
		if found := m.Audit(); len(found) > 0 {
			t.Errorf("the ledger does not add up: %+v", found)
		}
	})
}
