package espionage

import (
	"bytes"
	"errors"
	"io/fs"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"unsafe"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/tech"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// realContent returns the content that ships with the game. Everyone shares it.
var realContent = sync.OnceValue(func() *content.Set {
	set, err := content.Load(os.DirFS("../../../../content"))
	if err != nil {
		panic(err)
	}
	return set
})

const (
	thief  = world.NationID(1)
	victim = world.NationID(2)
	third  = world.NationID(3)
	start  = 1_000_000 // The money of everybody.
)

// game is a match of all nations on the real map, without its loop.
type game struct {
	*testing.T
	Match
	e      *Espionage
	random *kernel.Stream
	tick   kernel.Tick // The last economy tick.
}

func newGame(t *testing.T) *game {
	t.Helper()
	g := &game{T: t}
	var keys []string
	for key := range realContent().Playable() {
		keys = append(keys, key)
	}
	var err error
	g.World, err = world.New(realContent(), keys)
	g.must(err)
	var ids []world.NationID
	for n := range g.World.Nations() {
		ids = append(ids, n.ID)
	}
	g.Ledger = economy.NewLedger(realContent())
	g.Economy, err = economy.New(g.World)
	g.must(err)
	week, err := calendar.New(7)
	g.must(err)
	g.must(g.Economy.Start(g.World, g.Ledger, int64(week.YearLength())))
	g.Relations, err = diplomacy.NewRelations(realContent(), ids)
	g.must(err)
	g.Tech, err = tech.New(g.World, week)
	g.must(err)
	g.random, err = kernel.NewStream([]byte("a seed for the spies"), "test")
	g.must(err)
	g.e, err = New(g.World)
	g.must(err)
	for _, id := range ids {
		g.setMoney(id, start)
	}
	return g
}

func (g *game) must(err error) {
	g.Helper()
	if err != nil {
		g.Fatal(err)
	}
}

func (g *game) money(id world.NationID) kernel.Quantity {
	return g.Ledger.Balance(economy.NationAccount(id), economy.Money)
}

func (g *game) setMoney(id world.NationID, q kernel.Quantity) {
	g.Helper()
	x := economy.Transfer{From: economy.Outside, To: economy.NationAccount(id), Asset: economy.Money, Amount: q - g.money(id), Reason: economy.Endowment}
	if x.Amount < 0 {
		x.From, x.To, x.Amount, x.Reason = x.To, x.From, -x.Amount, economy.Upkeep
	}
	if x.Amount != 0 {
		g.must(g.Ledger.Move(x))
	}
}

// want fails unless the result is as expected.
func (g *game) want(name string, got kernel.Result, err error, want kernel.Result) {
	g.Helper()
	if got != want || err != nil {
		g.Errorf("%s: %d, %v, want %d", name, got, err, want)
	}
}

func (g *game) recruit(id world.NationID) {
	g.Helper()
	r, err := g.e.Recruit(g.Match, id)
	g.want("Recruit()", r, err, kernel.Accepted)
}

func (g *game) send(id world.NationID, number uint32, p Plan) {
	g.Helper()
	r, err := g.e.Send(g.Match, g.tick, id, number, p)
	g.want("Send()", r, err, kernel.Accepted)
}

// next runs an economy tick.
func (g *game) next() {
	g.Helper()
	g.tick += kernel.Tick(kernel.Economy)
	g.must(g.e.Run(g.Match, g.tick, g.random))
	g.must(g.e.Validate(g.World))
}

// until runs economy ticks up to a tick.
func (g *game) until(tick kernel.Tick) {
	g.Helper()
	for g.tick < tick {
		g.next()
	}
}

// conquer gives a province another owner. No rule does that yet, so the test reaches into the world.
func (g *game) conquer(id world.ProvinceID, owner world.NationID) {
	field := reflect.ValueOf(g.World).Elem().FieldByName("provinces").FieldByName("rows")
	rows := unsafe.Slice((*world.Province)(field.UnsafePointer()), field.Len()) //nolint:gosec // See above.
	rows[id-1].Owner = owner
}

func (g *game) capital(id world.NationID) world.ProvinceID {
	n, _ := g.World.Nation(id)
	return n.Capital
}

// secret returns a technology that the first nation could learn at once and the second knows.
func (g *game) secret(from, to world.NationID) content.TechRef {
	g.Helper()
	for key := range realContent().Techs.All() {
		ref := content.TechRef(key)
		if g.Tech.CanLearn(from, ref) && g.Tech.Available(g.tick, ref) && !g.Tech.Knows(to, ref) && g.Tech.CanLearn(to, ref) {
			g.must(g.Tech.Learn(g.tick, to, ref))
			return ref
		}
	}
	g.Fatal("no technology to steal")
	return ""
}

// always makes missions of a kind end in one way.
func (g *game) always(success, capture bool) {
	percent := map[bool]int64{true: 100}
	g.e.rules.mostSuccess, g.e.rules.mostCapture = 100, 100
	for m := range g.e.rules.missions {
		g.e.rules.missions[m].success, g.e.rules.missions[m].capture = percent[success], percent[capture]
	}
	g.e.rules.perSkill, g.e.rules.perCounter = 0, 0
}

func (g *game) last(id world.NationID) Entry {
	entries := g.e.Report(id).Entries
	if len(entries) == 0 {
		return Entry{}
	}
	return entries[len(entries)-1]
}

func (g *game) save() []byte {
	g.Helper()
	loop, err := kernel.NewLoop([]byte("a seed for the spies"), g.e)
	g.must(err)
	data, err := kernel.EncodeState(loop)
	g.must(err)
	return data
}

// near reports whether a rate is within 2 percentage points of a chance in hundredths of a percent. That is four
// standard deviations of the worst case with 10,000 trials.
func near(count, of int, chance int64) bool {
	difference := int64(count)*10_000/int64(of) - chance
	return -200 < difference && difference < 200
}

// This is the check of task P6-13: over 10,000 missions of every kind the rates are the chances that the player
// sees, and counter-spies change nothing about success.
func TestRatesMatchTheShownChances(t *testing.T) {
	t.Parallel()
	const trials = 10_000
	for mission := Scout; mission <= Sabotage; mission++ {
		for _, skill := range []uint8{1, 3, 5} {
			t.Run(missionNames[mission]+string('0'+rune(skill)), func(t *testing.T) {
				t.Parallel()
				g := newGame(t)
				job := spy{number: 1, skill: skill, duty: mission, target: victim, until: 1}
				if mission == Steal {
					job.technology = g.secret(thief, victim)
				} else {
					job.province = g.capital(victim)
				}
				shown := Chance{}
				g.e.nations[0].spies, g.e.nations[0].last = []spy{job}, 1
				for _, c := range g.e.Report(thief).Spies[0].Chances {
					if c.Mission == mission {
						shown = c
					}
				}
				var alone []bool
				for _, guards := range [][]uint8{nil, {2}, {1, 2}, {5, 5}} {
					g.random, _ = kernel.NewStream([]byte("a seed for the spies"), "trials")
					n := g.e.nation(victim)
					n.spies, n.last = nil, 9
					sum := int64(0)
					for i, s := range guards {
						n.spies = append(n.spies, spy{number: uint32(i + 1), skill: s, duty: Counter}) //nolint:gosec // Small.
						sum += int64(s)
					}
					var results []bool
					successes, captures, both := 0, 0, 0
					for range trials {
						g.e.nations[0].spies = append(g.e.nations[0].spies[:0], job)
						g.tick += 300
						g.must(g.e.Run(g.Match, g.tick, g.random))
						x := g.last(thief)
						ok := x.Outcome != Failure
						results = append(results, ok)
						if ok {
							successes++
						}
						if x.Captured {
							captures++
						}
						if ok && x.Captured {
							both++
						}
						if len(g.e.nations[0].spies) == 1 == x.Captured {
							t.Fatal("a captured spy came back, or another did not")
						}
					}
					if !near(successes, trials, shown.Success*100) {
						t.Errorf("guards %v: %d of %d succeed, and the player sees %d%%", guards, successes, trials, shown.Success)
					}
					if alone == nil {
						alone = results
					} else if !slices.Equal(results, alone) {
						t.Errorf("guards %v change which missions succeed", guards)
					}
					want := g.e.rules.capture(mission, sum)
					if want < shown.Capture || guards == nil && want != shown.Capture {
						t.Errorf("guards %v: the chance of capture is %d%%, and the player sees at least %d%%", guards, want, shown.Capture)
					}
					if !near(captures, trials, want*100) {
						t.Errorf("guards %v: %d of %d are caught, want %d%%", guards, captures, trials, want)
					}
					if !near(both, trials, shown.Success*want) {
						t.Errorf("guards %v: %d of %d succeed and are caught, so the draws are not separate", guards, both, trials)
					}
				}
			})
		}
	}
}

func TestChances(t *testing.T) {
	r := &rules{perSkill: 8, mostSuccess: 70, perCounter: 10, mostCapture: 60}
	r.missions[Scout] = missionRule{success: 50, capture: 10}
	for skill, want := range map[uint8]int64{1: 50, 2: 58, 3: 66, 4: 70, 5: 70} {
		if got := r.success(Scout, skill); got != want {
			t.Errorf("skill %d succeeds in %d%%, want %d%%", skill, got, want)
		}
	}
	for counter, want := range map[int64]int64{0: 10, 1: 20, 4: 50, 9: 60} {
		if got := r.capture(Scout, counter); got != want {
			t.Errorf("counter-spies of %d catch %d%%, want %d%%", counter, got, want)
		}
	}
}

// What the spies of others do must never change how a mission ends.
func TestDrawsAreIndependent(t *testing.T) {
	t.Parallel()
	play := func(others bool) []Entry {
		g := newGame(t)
		plan := Plan{Mission: Scout, Target: victim, Province: g.capital(victim)}
		g.recruit(third)
		for range 5 {
			g.e.rules.mostEntries = 1000
			if others {
				if len(g.e.nation(victim).spies) == 0 {
					g.recruit(victim)
				}
				g.send(victim, g.e.nation(victim).last, Plan{Mission: Scout, Target: thief, Province: g.capital(thief)})
				g.setMoney(victim, start)
			}
			if len(g.e.nation(third).spies) == 0 {
				g.recruit(third)
			}
			g.setMoney(third, start)
			g.send(third, g.e.nation(third).last, plan)
			g.until(g.tick + 9000)
		}
		return g.e.Report(third).Entries
	}
	if quiet, busy := play(false), play(true); !slices.Equal(quiet, busy) || len(quiet) != 5 {
		t.Errorf("without others %v, with them %v", quiet, busy)
	}
}

func TestRecruit(t *testing.T) {
	g := newGame(t)
	price := g.e.rules.recruitPrice
	if r := g.e.Report(thief); len(r.Spies) != 0 || r.RecruitPrice != price || r.MostSpies != 4 || len(r.Missions) != 3 {
		t.Errorf("at the start: %+v", r)
	}
	for i := range 4 {
		revision := g.e.Revision()
		g.recruit(thief)
		if g.e.Revision() == revision {
			t.Error("the revision stays")
		}
		if got := g.money(thief); got != start-price*kernel.Quantity(i+1) {
			t.Errorf("%d left after %d spies", got, i+1)
		}
	}
	if spent := g.Ledger.Flow(economy.Recruitment, economy.Money); spent != -4*price && spent != 4*price {
		t.Errorf("%d in the books", spent)
	}
	r, err := g.e.Recruit(g.Match, thief)
	g.want("a fifth spy", r, err, kernel.NotAble)
	g.e.Dismiss(thief, 2)
	g.recruit(thief)
	var numbers []uint32
	for _, s := range g.e.Report(thief).Spies {
		numbers = append(numbers, s.Number)
		if s.Skill != 1 || s.Duty != Idle {
			t.Errorf("a new spy is %+v", s)
		}
	}
	if !slices.Equal(numbers, []uint32{1, 3, 4, 5}) || g.e.Has(thief, 2) || !g.e.Has(thief, 5) || g.e.Has(victim, 1) || g.e.Has(99, 1) {
		t.Errorf("spies %v", numbers)
	}

	g.setMoney(victim, price-1)
	r, err = g.e.Recruit(g.Match, victim)
	g.want("without the money", r, err, kernel.NotAble)
	if g.money(victim) != price-1 {
		t.Error("a refusal costs money")
	}
	g.must(g.Ledger.Check())
	if r := g.e.Report(99); !reflect.DeepEqual(r, Report{}) {
		t.Errorf("a missing nation has %+v", r)
	}
}

func TestInsolventNationsHaveNoCredit(t *testing.T) {
	g := newGame(t)
	g.recruit(thief)
	// An army that it cannot pay.
	home, _ := g.World.Province(g.capital(thief))
	town, _ := g.World.Town(home.Town)
	for range 200 {
		_, err := g.World.AddUnit(thief, "pikemen", town.Hex)
		g.must(err)
	}
	g.setMoney(thief, 0)
	for tick := kernel.Tick(300); g.Economy.Finances(g.Ledger, thief).Stage < economy.Insolvent; tick += 300 {
		if tick > 48*18_000 {
			t.Fatal("the nation can pay an army of 200")
		}
		g.must(g.Economy.Run(g.World, g.Ledger, tick))
	}
	g.must(g.Ledger.Move(economy.Transfer{
		From: economy.Outside, To: economy.NationAccount(thief), Asset: economy.Money, Amount: start, Reason: economy.Endowment,
	}))
	r, err := g.e.Recruit(g.Match, thief)
	g.want("an insolvent nation", r, err, kernel.NotAble)
	r, err = g.e.Send(g.Match, 0, thief, 1, Plan{Mission: Scout, Target: victim, Province: g.capital(victim)})
	g.want("a mission of an insolvent nation", r, err, kernel.NotAble)
	g.send(thief, 1, Plan{Mission: Counter}) // It costs nothing.
}

func TestSendRefuses(t *testing.T) {
	g := newGame(t)
	g.recruit(thief)
	g.recruit(thief)
	secret := g.secret(thief, victim)
	var late, known content.TechRef
	for key := range realContent().Techs.All() {
		ref := content.TechRef(key)
		if g.Tech.Knows(thief, ref) {
			known = ref
		} else if !g.Tech.Available(0, ref) {
			late = ref
		}
	}
	steal := func(key content.TechRef) Plan { return Plan{Mission: Steal, Target: victim, Technology: key} }
	refuse := func(name string, number uint32, p Plan, want kernel.Result) {
		t.Helper()
		before, money := g.save(), g.money(thief)
		r, err := g.e.Send(g.Match, 0, thief, number, p)
		g.want(name, r, err, want)
		if !bytes.Equal(g.save(), before) || g.money(thief) != money {
			t.Errorf("%s: a refusal changes something", name)
		}
	}
	refuse("no such technology", 1, steal("alchemy"), kernel.Malformed)
	refuse("a known technology", 1, steal(known), kernel.NotAble)
	refuse("before its year", 1, steal(late), kernel.NotAble)
	g.send(thief, 1, steal(secret))
	if got := g.money(thief); got != start-2*g.e.rules.recruitPrice-g.e.rules.missions[Steal].price {
		t.Errorf("%d left after a mission", got)
	}
	refuse("busy", 1, steal(secret), kernel.NotAble)
	refuse("home without a recall", 1, Plan{Mission: Counter}, kernel.NotAble)
	g.send(thief, 2, Plan{Mission: Counter})
	refuse("on duty already", 2, Plan{Mission: Counter}, kernel.NotAble)
	g.setMoney(thief, g.e.rules.missions[Scout].price-1)
	refuse("without the money", 2, Plan{Mission: Scout, Target: victim, Province: g.capital(victim)}, kernel.NotAble)

	// Recalling gives nothing back.
	money := g.money(thief)
	for _, number := range []uint32{1, 2} {
		if r := g.e.Recall(thief, number); r != kernel.Accepted {
			t.Errorf("Recall(%d) = %d", number, r)
		}
		if r := g.e.Recall(thief, number); r != kernel.NotAble {
			t.Errorf("Recall(%d) of an idle spy = %d", number, r)
		}
	}
	g.until(60_000)
	if g.money(thief) != money || len(g.e.Report(thief).Entries) != 0 {
		t.Error("a recalled spy cost or did something")
	}
}

func TestScout(t *testing.T) {
	g := newGame(t)
	g.always(true, false)
	g.recruit(thief)
	g.tick = 300
	at := g.capital(victim)
	r, err := g.e.Send(g.Match, 450, thief, 1, Plan{Mission: Scout, Target: victim, Province: at})
	g.want("Send()", r, err, kernel.Accepted)
	end := 300 + g.e.rules.end(Scout, 0)
	if s := g.e.Report(thief).Spies[0]; s.Until != end || s.Duty != Scout || s.Province != at || s.Target != victim {
		t.Errorf("on its way: %+v", s)
	}
	watches := func() []world.Watch { return slices.Collect(g.e.Watches()) }
	g.until(end - 300)
	if len(watches()) != 0 || len(g.e.Report(thief).Entries) != 0 {
		t.Error("it ends early")
	}
	g.next()
	until := end + g.e.rules.sight
	if x := g.last(thief); x != (Entry{Number: 1, Tick: end, Outcome: Success, Mission: Scout, Nation: victim, Spy: 1, Province: at, Until: until}) {
		t.Errorf("report %+v", x)
	}
	if s := g.e.Report(thief).Spies[0]; s.Skill != 2 || s.Duty != Idle || s.Until != 0 || s.Target != 0 {
		t.Errorf("after the mission: %+v", s)
	}
	if got := watches(); !slices.Equal(got, []world.Watch{{Nation: thief, Province: at}}) {
		t.Errorf("sees %v", got)
	}
	if len(g.e.Report(victim).Entries) != 0 {
		t.Error("the victim hears of a spy that was not caught")
	}

	// Another visit makes it longer, and another province comes in order.
	g.send(thief, 1, Plan{Mission: Scout, Target: victim, Province: at})
	g.recruit(thief)
	g.send(thief, 2, Plan{Mission: Scout, Target: third, Province: g.capital(third)})
	g.until(until)
	second := g.last(thief).Until
	if got := watches(); len(got) != 2 || got[0].Province >= got[1].Province || second <= until {
		t.Errorf("sees %v up to %d", got, second)
	}
	for w := range g.e.Watches() { // Whoever asks may stop.
		if w.Nation != thief {
			t.Errorf("%v", w)
		}
		break
	}
	revision := g.e.Revision()
	g.until(second - 300)
	if len(watches()) != 2 || g.e.Revision() != revision {
		t.Error("the sight changes early")
	}
	g.next()
	if len(watches()) != 0 || g.e.Revision() == revision {
		t.Errorf("still sees %v", watches())
	}
}

func TestSteal(t *testing.T) {
	g := newGame(t)
	g.always(true, false)
	key := g.secret(thief, victim)
	g.recruit(thief)
	steal := func(target world.NationID) Entry {
		t.Helper()
		g.setMoney(thief, start)
		g.send(thief, 1, Plan{Mission: Steal, Target: target, Technology: key})
		g.until(g.e.rules.end(Steal, g.tick))
		return g.last(thief)
	}
	done := func() int64 {
		for _, u := range g.Tech.Report(g.Economy, g.Ledger, g.tick, thief).Unknown {
			if u.Key == string(key) {
				return int64(u.Done)
			}
		}
		return -1
	}
	if g.Tech.Knows(third, key) {
		t.Fatal("the test needs a nation without the technology")
	}
	if x := steal(third); x.Outcome != Nothing || x.Technology != key || x.Nation != third || done() != 0 {
		t.Errorf("from a nation without it: %+v, %d done", x, done())
	}
	if s := g.e.Report(thief).Spies[0]; s.Skill != 1 {
		t.Error("finding nothing teaches something")
	}
	needed := int64(g.Tech.Report(g.Economy, g.Ledger, g.tick, thief).Needed)
	for i := range int64(3) {
		if x := steal(victim); x.Outcome != Success || max(done()-(i+1)*needed*30/100, (i+1)*needed*30/100-done()) > 1 { // Both are rounded.
			t.Errorf("theft %d: %+v, %d of %d done", i+1, x, done(), needed)
		}
	}
	if x := steal(victim); x.Outcome != Success || !g.Tech.Knows(thief, key) || !g.Tech.Knows(victim, key) {
		t.Errorf("the last theft: %+v", x)
	}
	if s := g.e.Report(thief).Spies[0]; s.Skill != 5 {
		t.Errorf("skill %d after 4 successes", s.Skill)
	}
	// It learned the technology during another mission.
	g.e.nations[0].spies[0] = spy{number: 1, skill: 5, duty: Steal, target: victim, technology: key, until: g.tick + 300}
	g.next()
	if x := g.last(thief); x.Outcome != Nothing {
		t.Errorf("a known technology: %+v", x)
	}
}

func TestStealFromANationWithoutLand(t *testing.T) {
	g := newGame(t)
	g.always(true, false)
	key := g.secret(thief, victim)
	for p := range g.World.Provinces() {
		if p.Owner == victim {
			g.conquer(p.ID, third)
		}
	}
	g.recruit(thief)
	g.send(thief, 1, Plan{Mission: Steal, Target: victim, Technology: key})
	g.until(g.e.rules.end(Steal, 0))
	if x := g.last(thief); x.Outcome != Nothing {
		t.Errorf("report %+v", x)
	}
}

// Whatever a mission is after, no technology comes before its year.
func TestNoTheftBeforeTheYear(t *testing.T) {
	t.Parallel()
	g := newGame(t)
	g.always(true, false)
	g.recruit(thief)
	year := kernel.Tick(10_080)
	future := 0
	for key, x := range realContent().Techs.All() {
		ref := content.TechRef(key)
		first := kernel.Tick(x.AvailableFrom-content.FirstYear) * year
		if first <= 0 {
			continue
		}
		future++
		// Everybody knows what it needs. The victim, against all rules, knows the technology too.
		var learn func(id world.NationID, ref content.TechRef)
		learn = func(id world.NationID, ref content.TechRef) {
			x, _ := realContent().Techs.Get(string(ref))
			for _, p := range x.Prerequisites {
				learn(id, p)
			}
			if !g.Tech.Knows(id, ref) {
				g.must(g.Tech.Learn(math.MaxInt32, id, ref))
			}
		}
		learn(victim, ref)
		for _, p := range x.Prerequisites {
			learn(thief, p)
		}
		if g.Tech.Knows(thief, ref) {
			continue
		}
		early := first - 1
		g.setMoney(thief, start)
		r, err := g.e.Send(g.Match, early, thief, 1, Plan{Mission: Steal, Target: victim, Technology: ref})
		g.want(key, r, err, kernel.NotAble)
		// Even a mission that could never start finds nothing.
		g.e.nations[0].spies[0] = spy{number: 1, skill: 1, duty: Steal, target: victim, technology: ref, until: 1}
		for range 5 {
			g.must(g.e.Run(g.Match, early, g.random))
		}
		if out := g.last(thief); out.Outcome != Nothing || g.Tech.Knows(thief, ref) {
			t.Errorf("%s is stolen before its year: %+v", key, out)
		}
		g.send2(first, ref)
	}
	if future < 10 {
		t.Errorf("only %d technologies come after the start", future)
	}
}

// send2 starts a theft in the year of a technology, and calls it off.
func (g *game) send2(tick kernel.Tick, ref content.TechRef) {
	g.Helper()
	r, err := g.e.Send(g.Match, tick, thief, 1, Plan{Mission: Steal, Target: victim, Technology: ref})
	g.want(string(ref)+" in its year", r, err, kernel.Accepted)
	g.e.Recall(thief, 1)
}

func TestSabotage(t *testing.T) {
	g := newGame(t)
	g.always(true, false)
	g.recruit(thief)
	at := g.capital(victim)
	attack := func() Entry {
		t.Helper()
		g.setMoney(thief, start)
		g.send(thief, 1, Plan{Mission: Sabotage, Target: victim, Province: at})
		g.until(g.e.rules.end(Sabotage, g.tick))
		return g.last(thief)
	}
	stopped := func() (count int) {
		for _, p := range g.Economy.Report(g.World, g.Ledger, victim).Provinces {
			for _, b := range p.Buildings {
				if b.Limit == economy.Sabotaged {
					count++
				}
			}
		}
		return count
	}
	working := g.Economy.Working(at)
	if x := attack(); x.Outcome != Success || x.Province != at || x.Until != 0 || x.Technology != "" {
		t.Errorf("report %+v", x)
	}
	if g.Economy.Working(at) != working-1 || stopped() != 1 {
		t.Errorf("%d of %d still work, and the victim sees %d stopped", g.Economy.Working(at), working, stopped())
	}
	if len(g.e.Report(victim).Entries) != 0 {
		t.Error("the victim gets a report")
	}
	// It lasts the whole time and no longer.
	g.must(g.Economy.Run(g.World, g.Ledger, g.tick+g.e.rules.standstill))
	if stopped() != 1 {
		t.Error("the building works too early")
	}
	g.must(g.Economy.Run(g.World, g.Ledger, g.tick+g.e.rules.standstill+300))
	if stopped() != 0 {
		t.Error("the building does not work again")
	}

	for g.Economy.Working(at) > 0 {
		g.Economy.Sabotage(at, 0, 1_000_000)
	}
	if x := attack(); x.Outcome != Nothing {
		t.Errorf("without a working building: %+v", x)
	}
	g.must(g.Economy.Run(g.World, g.Ledger, 1_000_300))
	g.conquer(at, third)
	if x := attack(); x.Outcome != Nothing || g.Economy.Working(at) != working {
		t.Errorf("in a province of another nation now: %+v", x)
	}
}

func TestCapture(t *testing.T) {
	g := newGame(t)
	g.always(false, true)
	g.recruit(thief)
	g.recruit(thief)
	g.send(thief, 1, Plan{Mission: Scout, Target: victim, Province: g.capital(victim)})
	g.until(9000)
	x := g.last(thief)
	if x.Outcome != Failure || !x.Captured || x.Until != 0 || x.Spy != 1 {
		t.Errorf("the thief is told %+v", x)
	}
	if got := g.last(victim); got != (Entry{Number: 1, Tick: g.tick, Outcome: Caught, Mission: Scout, Nation: thief}) {
		t.Errorf("the victim is told %+v", got)
	}
	if g.e.Has(thief, 1) || !g.e.Has(thief, 2) {
		t.Error("the wrong spy is lost")
	}
	if value, _ := g.Relations.Relation(thief, victim); value >= 0 {
		t.Errorf("relation %d", value)
	}
	if causes := g.Relations.RelationCauses(thief, victim); len(causes) != 1 || causes[0].Cause != diplomacy.SpyCaught {
		t.Errorf("causes %v", causes)
	}
	if len(slices.Collect(g.e.Watches())) != 0 || len(g.e.Report(third).Entries) != 0 {
		t.Error("somebody learned more")
	}

	// A spy can do its work and be caught after that.
	g.always(true, true)
	g.send(thief, 2, Plan{Mission: Scout, Target: victim, Province: g.capital(victim)})
	g.until(2 * 9000)
	if x := g.last(thief); x.Outcome != Success || !x.Captured || g.e.Has(thief, 2) || len(slices.Collect(g.e.Watches())) != 1 {
		t.Errorf("success and capture: %+v", x)
	}
}

func TestOldReportsAreDropped(t *testing.T) {
	g := newGame(t)
	g.always(false, false)
	g.e.rules.mostEntries = 3
	g.recruit(thief)
	for range 5 {
		g.setMoney(thief, start)
		g.send(thief, 1, Plan{Mission: Scout, Target: victim, Province: g.capital(victim)})
		g.until(g.tick + 9000)
	}
	entries := g.e.Report(thief).Entries
	if len(entries) != 3 || entries[0].Number != 3 || entries[2].Number != 5 {
		t.Errorf("reports %+v", entries)
	}
}

// busy returns a game with something in every field.
func busy(t *testing.T) *game {
	t.Helper()
	g := newGame(t)
	g.always(true, true)
	for range 4 {
		g.setMoney(thief, start)
		g.recruit(thief)
	}
	secret := g.secret(thief, victim)
	g.send(thief, 1, Plan{Mission: Scout, Target: victim, Province: g.capital(victim)})
	g.until(9000)
	g.send(thief, 2, Plan{Mission: Steal, Target: victim, Technology: secret})
	g.setMoney(thief, start)
	g.send(thief, 3, Plan{Mission: Sabotage, Target: third, Province: g.capital(third)})
	g.send(thief, 4, Plan{Mission: Counter})
	return g
}

func TestSavedSpiesCarryOn(t *testing.T) {
	g := busy(t)
	data := g.save()
	e, err := New(g.World)
	g.must(err)
	if _, err := kernel.DecodeState(data, e); err != nil {
		t.Fatal(err)
	}
	g.must(e.Validate(g.World))
	if !reflect.DeepEqual(e.Report(thief).Entries, g.e.Report(thief).Entries) ||
		!slices.Equal(slices.Collect(e.Watches()), slices.Collect(g.e.Watches())) {
		t.Error("the restored spies differ")
	}
	g.e = e
	if !bytes.Equal(g.save(), data) {
		t.Error("the saved state differs")
	}
	// It is that of other nations.
	e.nations[0].id = 9
	if _, err := kernel.DecodeState(data, e); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("other nations: %v", err)
	}
}

func TestEveryFieldIsEncoded(t *testing.T) {
	g := busy(t)
	for _, path := range kerneltest.Unencoded(g.e, g.save, "Espionage.rules", "Espionage.revision") {
		t.Errorf("%s is not encoded", path)
	}
}

func TestValidate(t *testing.T) {
	g := busy(t)
	g.must(g.e.Validate(g.World))
	good := g.save()
	sea := world.ProvinceID(0)
	for p := range g.World.Provinces() {
		if p.Sea {
			sea = p.ID
		}
	}
	for name, damage := range map[string]func(n, victim *nation){
		"too many spies": func(n, _ *nation) {
			n.spies = append(n.spies, spy{number: 5, skill: 1}, spy{number: 6, skill: 1})
			n.last = 6
		},
		"too many reports":     func(n, _ *nation) { n.entries = slices.Repeat(n.entries, 21) },
		"spy 0":                func(n, _ *nation) { n.spies[0].number = 0 },
		"a number to come":     func(n, _ *nation) { n.last = 1 },
		"spies out of order":   func(n, _ *nation) { n.spies[1].number = 2 },
		"no skill":             func(n, _ *nation) { n.spies[0].skill = 0 },
		"too much skill":       func(n, _ *nation) { n.spies[0].skill = 6 },
		"an unknown duty":      func(n, _ *nation) { n.spies[0].duty = 9 },
		"at home with an end":  func(n, _ *nation) { n.spies[2].until = 300 },
		"a mission for ever":   func(n, _ *nation) { n.spies[0].until = 0 },
		"against itself":       func(n, _ *nation) { n.spies[0].target = n.id },
		"against nobody":       func(n, _ *nation) { n.spies[0].target = 99 },
		"unknown technology":   func(n, _ *nation) { n.spies[0].technology = "alchemy" },
		"theft in a province":  func(n, _ *nation) { n.spies[0].province = 1 },
		"sabotage at sea":      func(n, _ *nation) { n.spies[1].province = sea },
		"sabotage of a tech":   func(n, _ *nation) { n.spies[1].technology = n.spies[0].technology },
		"sight at sea":         func(n, _ *nation) { n.sights[0].province = sea },
		"sight of nothing":     func(n, _ *nation) { n.sights[0].province = 9999 },
		"sight without end":    func(n, _ *nation) { n.sights[0].until = 0 },
		"sight twice":          func(n, _ *nation) { n.sights = slices.Repeat(n.sights, 2) },
		"report 0":             func(n, _ *nation) { n.entries[0].Number = 0 },
		"a report to come":     func(n, _ *nation) { n.told = 0 },
		"reports twice":        func(n, _ *nation) { n.entries = slices.Repeat(n.entries, 2) },
		"a report of no tick":  func(n, _ *nation) { n.entries[0].Tick = 0 },
		"sight before time":    func(n, _ *nation) { n.entries[0].Until = -1 },
		"an unknown outcome":   func(n, _ *nation) { n.entries[0].Outcome = 9 },
		"a report of no spy":   func(n, _ *nation) { n.entries[0].Spy = 0 },
		"a spy to come":        func(n, _ *nation) { n.entries[0].Spy = 5 },
		"a report of duty":     func(n, _ *nation) { n.entries[0].Mission = Counter },
		"caught, and too much": func(_, v *nation) { v.entries[0].Province = 1 },
		"caught at home":       func(_, v *nation) { v.entries[0].Mission = Counter },
		"caught by itself":     func(_, v *nation) { v.entries[0].Nation = v.id },
	} {
		_, err := kernel.DecodeState(good, g.e)
		g.must(err)
		damage(&g.e.nations[0], &g.e.nations[1])
		if err := g.e.Validate(g.World); !errors.Is(err, ErrState) {
			t.Errorf("%s: %v, want ErrState", name, err)
		}
	}
}

func TestNewRefuses(t *testing.T) {
	w, err := world.New(worldtest.Content(), []string{"nation_a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(w); !errors.Is(err, ErrBalance) || !strings.Contains(err.Error(), "spy_steal_capture_percent") {
		t.Errorf("without balance numbers: %v", err)
	}
	// A base chance above the maximum would make the maximum a lie.
	files := fstest.MapFS{}
	root := os.DirFS("../../../../content")
	if err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root, name)
		files[name] = &fstest.MapFile{Data: bytes.Replace(data,
			[]byte("key: spy_success_maximum_percent # percent, the most that a mission can have\n  value: 95"),
			[]byte("key: spy_success_maximum_percent\n  value: 59"), 1)}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	set, err := content.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	if w, err = world.New(set, []string{"venice"}); err != nil {
		t.Fatal(err)
	}
	if _, err := New(w); !errors.Is(err, ErrBalance) || !strings.Contains(err.Error(), "spy_scout_success_percent") {
		t.Errorf("a chance above the maximum: %v", err)
	}
}

// Errors of the parts below must stop the match and not be lost.
func TestRunReportsErrors(t *testing.T) {
	g := busy(t)
	if err := g.e.Run(g.Match, 300, new(kernel.Stream)); !errors.Is(err, kernel.ErrStreamState) {
		t.Errorf("a stream that was never seeded: %v", err)
	}
	short := []byte("short")
	n := &g.e.nations[0]
	if err := g.e.finish(g.Match, 300, short, n, n.spies[0]); !errors.Is(err, kernel.ErrSeedTooShort) {
		t.Errorf("a short seed: %v", err)
	}
	if _, err := g.e.act(g.Match, 300, short, n, n.spies[1]); !errors.Is(err, kernel.ErrSeedTooShort) {
		t.Errorf("a short seed for a building: %v", err)
	}
	var err error
	if g.Relations, err = diplomacy.NewRelations(realContent(), []world.NationID{8, 9}); err != nil {
		t.Fatal(err)
	}
	if err := g.e.Run(g.Match, 1_000_000, g.random); err == nil || !strings.Contains(err.Error(), "of nation 1") {
		t.Errorf("relations of others: %v", err)
	}
}

func TestWithdraw(t *testing.T) {
	g := newGame(t)
	g.always(true, false)
	g.recruit(thief)
	g.recruit(third)
	g.tick = 300
	r, err := g.e.Send(g.Match, 450, thief, 1, Plan{Mission: Scout, Target: victim, Province: g.capital(victim)})
	g.want("Send()", r, err, kernel.Accepted)
	g.until(300 + g.e.rules.end(Scout, 0))
	if len(slices.Collect(g.e.Watches())) != 1 {
		t.Fatal("no sight")
	}
	revision := g.e.Revision()
	g.e.Withdraw(thief)
	if x := g.e.Report(thief); len(x.Spies) != 0 || len(x.Entries) != 1 || g.e.Revision() == revision {
		t.Errorf("left: %+v", x)
	}
	if len(slices.Collect(g.e.Watches())) != 0 || !g.e.Has(third, 1) {
		t.Error("the wrong spies are gone")
	}
}
