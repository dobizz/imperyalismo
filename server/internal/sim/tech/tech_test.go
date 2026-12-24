package tech

import (
	"errors"
	"io/fs"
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
	"github.com/dobizz/imperyalismo/server/internal/sim/effects"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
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

const plenty = 1_000_000_000_000

// lengths are the match lengths in days.
var lengths = []int64{7, 14, 30}

// game is the part of a match that technology needs, with all nations on the real map.
type game struct {
	*testing.T
	w         *world.World
	l         *economy.Ledger
	e         *economy.Economy
	relations *diplomacy.Relations
	treaties  *diplomacy.Treaties
	tech      *Tech
	calendar  calendar.Calendar

	tick kernel.Tick // The last economy tick.
}

func newGame(t *testing.T, days int64) *game {
	t.Helper()
	var keys []string
	for key := range realContent().Nations.All() {
		keys = append(keys, key)
	}
	g := &game{T: t, l: economy.NewLedger(realContent())}
	var err error
	g.w, err = world.New(realContent(), keys)
	g.must(err)
	var ids []world.NationID
	for n := range g.w.Nations() {
		ids = append(ids, n.ID)
	}
	g.calendar, err = calendar.New(days)
	g.must(err)
	g.e, err = economy.New(g.w)
	g.must(err)
	g.relations, err = diplomacy.NewRelations(realContent(), ids)
	g.must(err)
	g.treaties, err = diplomacy.NewTreaties(realContent())
	g.must(err)
	g.tech, err = New(g.w, g.calendar)
	g.must(err)
	g.treaties.Teach(g.tech)
	return g
}

func (g *game) must(err error) {
	g.Helper()
	if err != nil {
		g.Fatal(err)
	}
}

func (g *game) nation(key string) *nation {
	g.Helper()
	for n := range g.w.Nations() {
		if n.Key == key {
			return g.tech.nation(n.ID)
		}
	}
	g.Fatalf("no nation %s", key)
	return nil
}

func (g *game) id(key content.TechRef) techID {
	g.Helper()
	id, ok := g.tech.rules.find(key)
	if !ok {
		g.Fatalf("no technology %s", key)
	}
	return id
}

// know makes a nation know a technology and all that it needs, whatever the year.
func (g *game) know(n *nation, id techID) {
	g.Helper()
	g.prepare(n, id)
	g.must(g.tech.learn(9999, n, id))
}

// prepare makes a nation know what a technology needs.
func (g *game) prepare(n *nation, id techID) {
	g.Helper()
	for _, p := range g.tech.rules.techs[id].prerequisites {
		g.know(n, p)
	}
}

// forget takes a technology away from a nation, which no rule can.
func (g *game) forget(n *nation, id techID) {
	n.known = slices.DeleteFunc(n.known, func(other techID) bool { return other == id })
}

func (g *game) give(n *nation, money, paperStock kernel.Quantity) {
	g.Helper()
	for asset, q := range map[economy.Asset]kernel.Quantity{economy.Money: money, paper: paperStock} {
		if q > 0 {
			g.must(g.l.Move(economy.Transfer{
				From: economy.Outside, To: economy.NationAccount(n.id), Asset: asset, Amount: q, Reason: economy.Endowment,
			}))
		}
	}
}

func (g *game) has(n *nation) Price {
	account := economy.NationAccount(n.id)
	return Price{g.l.Balance(account, economy.Money), g.l.Balance(account, paper)}
}

// run is one economy tick of technology alone, at a tick.
func (g *game) run(tick kernel.Tick) {
	g.Helper()
	g.must(g.tech.Run(g.w, g.e, g.l, g.treaties, tick))
	g.must(g.l.Check())
}

func (g *game) next() {
	g.Helper()
	g.tick += kernel.Tick(kernel.Economy)
	g.run(g.tick)
	g.must(g.tech.Validate(g.w))
}

func (g *game) queue(n *nation, keys ...content.TechRef) {
	g.Helper()
	for _, key := range keys {
		if r := g.tech.Queue(n.id, key); r != kernel.Accepted {
			g.Fatalf("Queue(%s) = %d", key, r)
		}
	}
}

func (g *game) report(n *nation) Report {
	return g.tech.Report(g.e, g.l, g.tick, n.id)
}

func (g *game) unknown(n *nation, key content.TechRef) UnknownReport {
	g.Helper()
	for _, u := range g.report(n).Unknown {
		if u.Key == string(key) {
			return u
		}
	}
	g.Fatalf("%s is known", key)
	return UnknownReport{}
}

// ally signs a treaty that stays in force between two nations.
func (g *game) ally(from, to *nation) {
	g.Helper()
	g.give(from, 1, 0)
	number, err := g.treaties.Propose(g.tick, g.l, from.id, to.id, []diplomacy.Term{
		&diplomacy.Payment{Payer: diplomacy.Proposer, Asset: economy.Money, Amount: 1, Hours: 24},
	})
	g.must(err)
	g.must(g.treaties.Accept(g.tick, g.l, g.relations, to.id, from.id, number))
}

// conquer gives a province another owner. No rule does that yet, so the test reaches into the world.
func (g *game) conquer(id world.ProvinceID, owner world.NationID) {
	field := reflect.ValueOf(g.w).Elem().FieldByName("provinces").FieldByName("rows")
	rows := unsafe.Slice((*world.Province)(field.UnsafePointer()), field.Len()) //nolint:gosec // See above.
	rows[id-1].Owner = owner
}

// isolate takes all land from everyone, so that nobody has a neighbour.
func (g *game) isolate() {
	for p := range g.w.Provinces() {
		if p.Owner != 0 {
			g.conquer(p.ID, 0)
		}
	}
}

func TestNationsStartWithTheirPackage(t *testing.T) {
	t.Parallel()
	g := newGame(t, 7)
	applied := map[world.NationID]*effects.Effects{}
	g.tech.Follow(func(id world.NationID, fx *effects.Effects) { applied[id] = fx })
	for at := range g.w.Nations() {
		n, _ := realContent().Nations.Get(at.Key)
		want := realContent().StartingTechs(n)
		slices.Sort(want)
		var got []content.TechRef
		for _, key := range g.tech.Report(g.e, g.l, 0, at.ID).Known {
			got = append(got, content.TechRef(key))
			if !g.tech.Knows(at.ID, content.TechRef(key)) {
				t.Errorf("%s does not know %s", at.Key, key)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s knows %v, want %v", at.Key, got, want)
		}
		if fx := applied[at.ID]; fx == nil || fx != g.tech.Effects(at.ID) || !fx.Allows(want) {
			t.Errorf("%s has no effects", at.Key)
		}
	}
	if len(applied) != 24 {
		t.Errorf("%d nations, want 24", len(applied))
	}
	g.must(g.tech.Validate(g.w))
	g.must(g.tech.ValidateYears(0))
}

// The first part of the check of task P6-12: no technology before its year, by any route. It tries every
// technology by every route at the last tick before its year and at the first tick of it.
func TestNothingBeforeItsYear(t *testing.T) {
	t.Parallel()
	for _, days := range lengths {
		g := newGame(t, days)
		giver, receiver, scholar := &g.tech.nations[0], &g.tech.nations[1], &g.tech.nations[2]
		year := g.calendar.YearLength()
		future := 0
		for i, rule := range g.tech.rules.techs {
			id := g.id(rule.key)
			g.give(scholar, plenty, plenty)
			g.know(giver, id)
			for _, n := range []*nation{receiver, scholar} {
				g.prepare(n, id)
				g.forget(n, id)
			}
			// The first year stands for the years before the match.
			first := max(0, kernel.Tick(rule.from-content.FirstYear)*year)
			terms := []diplomacy.Term{&diplomacy.Technology{Giver: diplomacy.Proposer, Tech: rule.key}}
			scholar.queue, scholar.begun = nil, nil
			g.queue(scholar, rule.key)

			if first > 0 {
				future++
				early := first - 1
				if err := g.tech.Learn(early, receiver.id, rule.key); !errors.Is(err, ErrTooEarly) {
					t.Errorf("%s can be learned early: %v", rule.key, err)
				}
				if _, err := g.treaties.Propose(early, g.l, giver.id, receiver.id, terms); !errors.Is(err, diplomacy.ErrKnowledge) {
					t.Errorf("%s can be promised early: %v", rule.key, err)
				}
				if err := g.tech.Advance(early, receiver.id, rule.key, 100); !errors.Is(err, ErrTooEarly) || len(receiver.begun) != 0 {
					t.Errorf("%s can be stolen early: %v", rule.key, err)
				}
				before := g.has(scholar)
				g.run(early)
				if len(scholar.begun) != 0 || g.has(scholar) != before {
					t.Errorf("%s is researched early", rule.key)
				}
				if g.tech.Available(early, rule.key) {
					t.Errorf("%s is there early", rule.key)
				}
			}

			number, err := g.treaties.Propose(first, g.l, giver.id, receiver.id, terms)
			g.must(err)
			if first > 0 {
				if err := g.treaties.Accept(first-1, g.l, g.relations, receiver.id, giver.id, number); !errors.Is(err, diplomacy.ErrKnowledge) {
					t.Errorf("%s can be accepted early: %v", rule.key, err)
				}
			}
			g.must(g.treaties.Accept(first, g.l, g.relations, receiver.id, giver.id, number))
			if !receiver.knows(id) || !giver.knows(id) {
				t.Errorf("%s is not transferred, or the giver lost it", rule.key)
			}

			for tick := first; !scholar.knows(id); tick += kernel.Tick(kernel.Economy) {
				g.run(tick)
				if tick > first+7*year {
					t.Fatalf("%s is never finished", rule.key)
				}
			}
			for _, n := range g.tech.nations {
				n.discounts[i] = 0
			}
		}
		if future < 10 {
			t.Errorf("only %d technologies come after the start", future)
		}
	}
}

// A whole match in which a rich nation researches all that it can.
func TestResearchOfAWholeMatch(t *testing.T) {
	t.Parallel()
	g := newGame(t, 7)
	n := &g.tech.nations[0]
	g.give(n, plenty, plenty)
	learned := len(n.known)
	for g.calendar.Year(g.tick) < 1800 {
		// Half of the queue is for what has to wait, and all of it is in front.
		n.queue = nil
		for _, waits := range []bool{true, false} {
			for i, rule := range g.tech.rules.techs {
				id := techID(i) //nolint:gosec // Few.
				if (g.tech.obstacle(n, id, g.calendar.Year(g.tick)) != NoWait) == waits && (!waits || len(n.queue) < 4) {
					g.tech.Queue(n.id, rule.key)
				}
			}
		}
		before := slices.Clone(n.known)
		g.tick += kernel.Tick(kernel.Economy)
		g.must(g.tech.Run(g.w, g.e, g.l, g.treaties, g.tick))
		for _, id := range n.known {
			if from := g.tech.rules.techs[id].from; !slices.Contains(before, id) && g.calendar.Year(g.tick) < from {
				t.Errorf("%s in %d, before %d", g.tech.rules.techs[id].key, g.calendar.Year(g.tick), from)
			}
		}
	}
	g.must(errors.Join(g.l.Check(), g.tech.Validate(g.w), g.tech.ValidateYears(g.tick)))
	if len(n.known) < learned+30 {
		t.Errorf("only %d technologies learned", len(n.known)-learned)
	}
}

func TestLearn(t *testing.T) {
	t.Parallel()
	g := newGame(t, 7)
	n := g.nation("venice")
	applied := 0
	g.tech.Follow(func(world.NationID, *effects.Effects) { applied++ })
	applied = 0
	late := 299 * g.calendar.YearLength()
	for _, tt := range []struct {
		nation world.NationID
		tech   content.TechRef
		want   error
	}{
		{99, "gunpowder", ErrUnknown}, {0, "gunpowder", ErrUnknown}, {n.id, "alchemy", ErrUnknown}, {n.id, "flintlock_and_bayonet", ErrPrerequisite},
	} {
		if err := g.tech.Learn(late, tt.nation, tt.tech); !errors.Is(err, tt.want) {
			t.Errorf("Learn(%d, %s) = %v, want %v", tt.nation, tt.tech, err, tt.want)
		}
	}
	if applied != 0 || g.tech.CanLearn(n.id, "flintlock_and_bayonet") || g.tech.CanLearn(99, "gunpowder") || g.tech.Knows(99, "gunpowder") {
		t.Error("a refusal changed something, or nobody knows something")
	}
	if g.tech.Effects(99) != nil || g.tech.Available(late, "alchemy") {
		t.Error("something exists that does not")
	}
	g.forget(n, g.id("gunpowder"))
	g.queue(n, "gunpowder")
	n.begun = []progress{{g.id("gunpowder"), 300}}
	if !g.tech.CanLearn(n.id, "gunpowder") {
		t.Error("gunpowder needs nothing")
	}
	revision := g.tech.Revision()
	for range 2 { // The second time it does nothing.
		g.must(g.tech.Learn(late, n.id, "gunpowder"))
	}
	if applied != 1 || g.tech.Revision() != revision+1 || len(n.queue) != 0 || len(n.begun) != 0 || !g.tech.Knows(n.id, "gunpowder") {
		t.Errorf("applied %d times, queue %v, work %v", applied, n.queue, n.begun)
	}
	if !g.tech.Effects(n.id).Allows([]content.TechRef{"gunpowder"}) {
		t.Error("it has no effect")
	}
}

// open returns technologies that exist at the start and that a nation could research at once.
func (g *game) open(n *nation, count int) []content.TechRef {
	g.Helper()
	var list []content.TechRef
	for i := range g.tech.rules.techs {
		id, rule := techID(i), &g.tech.rules.techs[i] //nolint:gosec // Few.
		if !n.knows(id) && g.tech.obstacle(n, id, content.FirstYear) == NoWait && len(list) < count {
			list = append(list, rule.key)
		}
	}
	if len(list) < count {
		g.Fatalf("only %d technologies are open", len(list))
	}
	return list
}

func TestQueue(t *testing.T) {
	t.Parallel()
	g := newGame(t, 7)
	n := g.nation("venice")
	if r := g.tech.Queue(n.id, "alchemy"); r != kernel.Malformed {
		t.Errorf("a technology that does not exist: %d", r)
	}
	if r := g.tech.Queue(n.id, g.tech.rules.techs[n.known[0]].key); r != kernel.NotAble {
		t.Errorf("a known technology: %d", r)
	}
	var all []content.TechRef
	for i, rule := range g.tech.rules.techs {
		if !n.knows(techID(i)) { //nolint:gosec // Few.
			all = append(all, rule.key)
		}
	}
	g.queue(n, all[:8]...)
	if a, b := g.tech.Queue(n.id, all[8]), g.tech.Queue(n.id, all[0]); a != kernel.NotAble || b != kernel.NotAble {
		t.Errorf("a full queue: %d, twice the same: %d", a, b)
	}
	order := func() (keys []content.TechRef) {
		for _, id := range n.queue {
			keys = append(keys, g.tech.rules.techs[id].key)
		}
		return keys
	}
	g.tech.Move(n.id, all[7], 0)
	g.tech.Move(n.id, all[0], 99)
	g.tech.Move(n.id, all[2], -1)
	want := []content.TechRef{all[2], all[7], all[1], all[3], all[4], all[5], all[6], all[0]}
	if !slices.Equal(order(), want) {
		t.Errorf("queue = %v, want %v", order(), want)
	}
	g.tech.Cancel(n.id, all[7])
	if g.tech.Queued(n.id, all[7]) || !g.tech.Queued(n.id, all[0]) || g.tech.Queued(n.id, "alchemy") || g.tech.Queued(99, all[0]) {
		t.Error("Queued() is wrong")
	}
}

// Work goes to the first entry that can proceed. What waits says why, and progress stays.
func TestWorkGoesOn(t *testing.T) {
	t.Parallel()
	g := newGame(t, 7)
	n := g.nation("venice")
	open := g.open(n, 2)
	g.queue(n, "atmospheric_engine", "flintlock_and_bayonet", open[0], open[1])
	waits := func() (list []Wait) {
		for _, q := range g.report(n).Queue {
			list = append(list, q.Wait)
		}
		return list
	}
	if got, want := waits(), []Wait{WaitForYear, WaitForYear, WaitForGoods, WaitForTurn}; !slices.Equal(got, want) {
		t.Errorf("without money: %v, want %v", got, want)
	}
	g.next()
	if len(n.begun) != 0 {
		t.Error("work without money")
	}
	g.give(n, plenty, 0)
	g.next()
	if len(n.begun) != 0 || g.has(n).Money != plenty {
		t.Error("work without paper")
	}
	g.give(n, 0, plenty)
	if got, want := waits(), []Wait{WaitForYear, WaitForYear, NoWait, WaitForTurn}; !slices.Equal(got, want) {
		t.Errorf("with money: %v, want %v", got, want)
	}
	g.next()
	g.next()
	r := g.report(n)
	if q := r.Queue[2]; q.Done != 2 || r.Needed != 202 { // 6 years of 33.6 minutes are 201.6.
		t.Errorf("%+v of %d", q, r.Needed)
	}
	g.tech.Move(n.id, open[1], 0)
	g.next()
	g.tech.Cancel(n.id, open[0])
	if u := g.unknown(n, open[0]); u.Done != 2 {
		t.Errorf("a cancelled technology: %+v", u)
	}
	if u := g.unknown(n, open[1]); u.Done != 1 {
		t.Errorf("the other one: %+v", u)
	}
	g.queue(n, open[0])
	if q := g.report(n).Queue[3]; q.Key != string(open[0]) || q.Done != 2 || q.Wait != WaitForTurn {
		t.Errorf("queued again: %+v", q)
	}

	// A prerequisite that is learned lets the next one go on.
	late := 299 * g.calendar.YearLength()
	if g.tech.Report(g.e, g.l, late, n.id).Queue[2].Wait != WaitForPrerequisite {
		t.Error("the bayonet needs no other technology")
	}
	if got := g.tech.Report(g.e, g.l, 0, 99); !reflect.DeepEqual(got, Report{}) {
		t.Errorf("nobody reports %+v", got)
	}
}

func TestInsolventNationsDoNoResearch(t *testing.T) {
	t.Parallel()
	g := newGame(t, 7)
	n := g.nation("venice")
	g.queue(n, g.open(n, 1)...)
	// Units that cost upkeep, and no income or credit.
	for p := range g.w.Provinces() {
		if town, ok := g.w.Town(p.Town); ok && p.Owner == n.id {
			_, err := g.w.AddUnit(n.id, "pikemen", town.Hex)
			g.must(err)
		}
	}
	g.must(g.e.Run(g.w, g.l, 300))
	if g.e.Finances(g.l, n.id).Stage < economy.Insolvent {
		t.Fatal("the nation is solvent")
	}
	g.give(n, plenty, plenty)
	before := g.has(n)
	g.next()
	if g.has(n) != before || len(n.begun) != 0 || g.report(n).Queue[0].Wait != WaitForCredit {
		t.Errorf("research goes on: %+v", g.report(n).Queue)
	}
}

// The third part of the check of task P6-12: the cost is the same share of an income in every match, and the
// nation pays exactly the price that it saw.
func TestCostScalesWithTheMatch(t *testing.T) {
	t.Parallel()
	// 201.6, 403.2 and 864 minutes of 300 ticks.
	work := map[int64]int64{7: 60_480, 14: 120_960, 30: 259_200}
	for _, days := range append(slices.Clone(lengths), 0) {
		g := newGame(t, days)
		g.isolate()
		year := g.calendar.YearLength()
		length := days
		if days == 0 {
			length = 30
		}
		if got := int64(g.tech.rules.work); got != work[length] {
			t.Errorf("%d days: a technology takes %d ticks, want %d", days, got, work[length])
		}
		for i, rule := range g.tech.rules.techs {
			value, _ := realContent().Balance.Get(content.TechValuePrefix + string(rule.key))
			// 6 ducats and 1 paper for each point and hour of a year.
			want := Price{
				kernel.Quantity(6000 * value.Value * int64(year) / 18_000), kernel.Quantity(1000 * value.Value * int64(year) / 18_000),
			}
			if rule.price != want || want.Money == 0 || want.Paper == 0 {
				t.Errorf("%d days: %s costs %+v, want %+v", days, rule.key, rule.price, want)
			}
			if i%7 != 0 { // Only some of them step by step.
				continue
			}
			n := &g.tech.nations[i%len(g.tech.nations)]
			id := techID(i) //nolint:gosec // Few.
			g.prepare(n, id)
			g.forget(n, id)
			n.queue, n.begun = nil, nil
			g.give(n, plenty, plenty)
			price := g.unknown(n, rule.key).Price
			before, late := g.has(n), 299*year
			g.queue(n, rule.key)
			ticks := kernel.Tick(0)
			for !n.knows(id) {
				g.run(late)
				ticks++
			}
			after := g.has(n)
			if paid := (Price{before.Money - after.Money, before.Paper - after.Paper}); paid != price {
				t.Errorf("%d days: %s took %+v, want %+v", days, rule.key, paid, price)
			}
			if want := (g.tech.rules.work + 299) / 300; ticks != want {
				t.Errorf("%d days: %s took %d ticks, want %d", days, rule.key, ticks, want)
			}
		}
	}
}

// A nation that has exactly the price can pay all of it, and one with a thousandth less cannot.
func TestExactPrice(t *testing.T) {
	t.Parallel()
	for _, short := range []kernel.Quantity{0, 1} {
		g := newGame(t, 7)
		g.isolate()
		n := g.nation("venice")
		key := g.open(n, 1)[0]
		price := g.unknown(n, key).Price
		g.give(n, price.Money-short, price.Paper)
		g.queue(n, key)
		for range 250 {
			g.next()
		}
		if knows := g.tech.Knows(n.id, key); knows != (short == 0) {
			t.Errorf("%d too little: knows it: %t", short, knows)
		}
		if short == 0 && g.has(n) != (Price{}) {
			t.Errorf("%+v is left", g.has(n))
		}
	}
}

func TestTechnologyMakesResearchCheaper(t *testing.T) {
	t.Parallel()
	g := newGame(t, 7)
	g.isolate()
	n := g.nation("venice")
	key := g.open(n, 1)[0]
	before := g.unknown(n, key).Price
	g.know(n, g.id("metal_movable_type"))
	if key == "metal_movable_type" {
		t.Fatal("the test needs another technology")
	}
	if got := g.unknown(n, key).Price; got.Money != before.Money*85/100 || got.Paper != before.Paper*85/100 {
		t.Errorf("price = %+v, want 15%% less than %+v", got, before)
	}
}

// The second part of the check of task P6-12: 10% for each contact, and never more than 50%.
func TestDiscount(t *testing.T) {
	t.Parallel()
	g := newGame(t, 7)
	g.isolate()
	n := &g.tech.nations[0]
	key := g.open(n, 1)[0]
	id := g.id(key)
	full := g.tech.rules.techs[id].price
	for i := range g.tech.nations {
		if other := &g.tech.nations[i]; other != n {
			g.forget(other, id)
		}
	}
	for partners := range 9 {
		if partners > 0 {
			other := &g.tech.nations[partners]
			g.know(other, id)
			g.tech.Meet(g.w, g.e, g.treaties)
			if got := g.unknown(n, key).Discount; got != min(partners-1, 5)*10 {
				t.Errorf("a stranger counts: %d%%", got)
			}
			g.ally(other, n)
		}
		g.tech.Meet(g.w, g.e, g.treaties)
		want := min(partners, 5) * 10
		u := g.unknown(n, key)
		if u.Discount != want || u.Price.Money != full.Money*kernel.Quantity(100-want)/100 {
			t.Errorf("%d partners: %+v, want %d%% off %+v", partners, u, want, full)
		}
	}
	revision := g.tech.Revision()
	g.tech.Meet(g.w, g.e, g.treaties)
	if g.tech.Revision() != revision {
		t.Error("the same contacts count as a change")
	}
	// What a nation knows has no discount, and a partner of a partner is none.
	if g.tech.nations[1].discounts[id] != 0 {
		t.Error("a known technology has a discount")
	}
	g.know(n, id)
	g.forget(&g.tech.nations[20], id)
	g.tech.Meet(g.w, g.e, g.treaties)
	if g.tech.nations[20].discounts[id] != 0 {
		t.Error("a nation without contacts has a discount")
	}
}

func TestNeighbours(t *testing.T) {
	t.Parallel()
	g := newGame(t, 7)
	g.isolate()
	a, b, c := &g.tech.nations[0], &g.tech.nations[1], &g.tech.nations[2]
	id := g.id(g.open(a, 1)[0])
	g.know(b, id)
	g.know(c, id)
	g.forget(a, id)
	// Three provinces, of which the first two and the last two touch, but not the first and the last.
	var line [3]world.ProvinceID
	for p := range g.w.Provinces() {
		for _, second := range g.e.LandNeighbours(p.ID) {
			for _, third := range g.e.LandNeighbours(second) {
				if third != p.ID && !slices.Contains(g.e.LandNeighbours(p.ID), third) {
					line = [3]world.ProvinceID{p.ID, second, third}
				}
			}
		}
	}
	discount := func(want uint8, when string) {
		t.Helper()
		g.tech.Meet(g.w, g.e, g.treaties)
		if a.discounts[id] != want {
			t.Errorf("%s: %d%%, want %d%%", when, a.discounts[id], want)
		}
	}
	g.conquer(line[0], a.id)
	g.conquer(line[2], b.id)
	discount(0, "with free land between them")
	g.conquer(line[1], b.id)
	discount(10, "next to it")
	g.ally(b, a)
	discount(10, "neighbour and partner")
	g.ally(a, c)
	discount(20, "and another partner")
	g.must(g.treaties.Break(0, g.l, g.relations, a.id, c.id, 1))
	discount(10, "after a broken treaty")
	g.conquer(line[1], a.id)
	g.conquer(line[2], 0)
	discount(10, "only a partner")
}

// The discount of a moment counts for the work of that moment.
func TestDiscountAppliesToTheWorkDone(t *testing.T) {
	t.Parallel()
	g := newGame(t, 14)
	g.isolate()
	n, other := &g.tech.nations[0], &g.tech.nations[1]
	key := g.open(n, 1)[0]
	id := g.id(key)
	g.know(other, id)
	g.give(n, plenty, plenty)
	g.queue(n, key)
	full := g.tech.rules.techs[id].price
	step := func() kernel.Quantity {
		before := g.has(n).Money
		g.next()
		return before - g.has(n).Money
	}
	first := step()
	g.ally(other, n)
	second := step()
	if want := full.Money / 403; first < want-1 || first > want+1 || second < want*9/10-1 || second > want*9/10+1 {
		t.Errorf("paid %d and then %d of %d", first, second, full.Money)
	}
}

func TestSavedTechnologyCarriesOn(t *testing.T) {
	t.Parallel()
	g := newGame(t, 7)
	n := g.nation("venice")
	g.give(n, plenty, plenty)
	g.queue(n, g.open(n, 3)...)
	g.queue(n, "atmospheric_engine")
	for range 210 {
		g.next()
	}
	save := func(tech *Tech) []byte {
		loop, err := kernel.NewLoop([]byte("sixteen byte seed"), tech)
		g.must(err)
		data, err := kernel.EncodeState(loop)
		g.must(err)
		return data
	}
	data := save(g.tech)
	restored, err := New(g.w, g.calendar)
	g.must(err)
	_, err = kernel.DecodeState(data, restored)
	g.must(err)
	g.must(errors.Join(restored.Validate(g.w), restored.ValidateYears(g.tick)))
	restored.Follow(func(world.NationID, *effects.Effects) {})
	if got, want := restored.Report(g.e, g.l, g.tick, n.id), g.report(n); !reflect.DeepEqual(got, want) || !slices.Equal(save(restored), data) {
		t.Errorf("restored %+v, want %+v", got, want)
	}
	for _, path := range kerneltest.Unencoded(g.tech, func() []byte { return save(g.tech) },
		"Tech.rules", "Tech.revision", "Tech.changed", "nation.fx") {
		t.Errorf("%s is not encoded", path)
	}
	// Another match has other nations.
	restored.nations[0].id = 99
	if _, err := kernel.DecodeState(data, restored); !errors.Is(err, kernel.ErrEncoding) {
		t.Errorf("a wrong nation: %v", err)
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(g *game, n *nation){
		"no such technology":      func(_ *game, n *nation) { n.known = append(n.known, 999) },
		"known twice":             func(_ *game, n *nation) { n.known = slices.Insert(n.known, 0, n.known[0]) },
		"forgotten":               func(_ *game, n *nation) { n.known = nil },
		"without prerequisite":    func(g *game, n *nation) { g.know(n, g.id("flintlock_and_bayonet")); g.forget(n, g.id("gunpowder")) },
		"long queue":              func(_ *game, n *nation) { n.queue = make([]techID, 9) },
		"queued twice":            func(_ *game, n *nation) { n.queue = append(n.queue, n.queue[0]) },
		"known in the queue":      func(_ *game, n *nation) { n.queue = append(n.queue, n.known[0]) },
		"nothing in the queue":    func(_ *game, n *nation) { n.queue = append(n.queue, 999) },
		"work of a negative time": func(_ *game, n *nation) { n.begun[0].done = -1 },
		"finished work":           func(g *game, n *nation) { n.begun[0].done = g.tech.rules.work },
		"work on the known":       func(_ *game, n *nation) { n.begun[0].tech = n.known[0] },
		"work twice":              func(_ *game, n *nation) { n.begun = append(n.begun, n.begun[0]) },
		"missing discount":        func(_ *game, n *nation) { n.discounts = n.discounts[1:] },
		"high discount":           func(_ *game, n *nation) { n.discounts[n.queue[0]] = 60 },
		"discount on the known":   func(_ *game, n *nation) { n.discounts[n.known[0]] = 10 },
	} {
		g := newGame(t, 7)
		n := g.nation("venice")
		g.queue(n, g.open(n, 1)...)
		g.give(n, plenty, plenty)
		g.next()
		damage(g, n)
		if err := g.tech.Validate(g.w); !errors.Is(err, ErrState) {
			t.Errorf("%s: %v, want ErrState", name, err)
		}
	}
	for name, damage := range map[string]func(g *game, n *nation){
		"known early":      func(g *game, n *nation) { g.know(n, g.id("atmospheric_engine")) },
		"researched early": func(g *game, n *nation) { n.begun = []progress{{g.id("atmospheric_engine"), 300}} },
	} {
		g := newGame(t, 7)
		damage(g, g.nation("venice"))
		if err := g.tech.ValidateYears(0); !errors.Is(err, ErrState) {
			t.Errorf("%s: %v, want ErrState", name, err)
		}
		g.must(g.tech.ValidateYears(299 * g.calendar.YearLength()))
	}
}

func TestNewRefuses(t *testing.T) {
	t.Parallel()
	c, err := calendar.New(7)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(worldtest.New(), c); !errors.Is(err, ErrBalance) || !strings.Contains(err.Error(), "research_years") {
		t.Errorf("without balance numbers: %v", err)
	}
	// A technology of the start that comes too late. Package content refuses that, so change it afterwards.
	g := newGame(t, 7)
	known := g.nation("venice").known[0]
	g.tech.rules.techs[known].from = 1600
	if err := g.tech.start(&nation{discounts: make([]uint8, 999)}, []techID{known}); !errors.Is(err, ErrTooEarly) {
		t.Errorf("a late start: %v", err)
	}
	files := fstest.MapFS{}
	root := os.DirFS("../../../../content")
	if err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root, name)
		data = []byte(strings.Replace(string(data), "- key: research_queue_limit # technologies in the queue of a nation\n  value: 8",
			"- key: research_queue_limit\n  value: 0", 1))
		files[name] = &fstest.MapFile{Data: data}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	set, err := content.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.New(set, []string{"venice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(w, c); !errors.Is(err, ErrBalance) || !strings.Contains(err.Error(), "research_queue_limit") {
		t.Errorf("a queue of 0: %v", err)
	}
}

// The first paper pays for any one technology, however long the match lasts, and not for two of the dearest.
func TestFirstPaperPaysForATechnology(t *testing.T) {
	t.Parallel()
	for _, days := range append(slices.Clone(lengths), 0) {
		g := newGame(t, days)
		g.must(g.e.Start(g.w, g.l, int64(g.calendar.YearLength())))
		var dearest kernel.Quantity
		for _, rule := range g.tech.rules.techs {
			dearest = max(dearest, rule.price.Paper)
		}
		for i := range g.tech.nations {
			if got := g.has(&g.tech.nations[i]).Paper; got != dearest || got == 0 {
				t.Errorf("%d days: nation %d starts with %d paper, want %d", days, i+1, got, dearest)
			}
		}
	}
}
