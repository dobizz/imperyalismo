package orders

import (
	"errors"
	"io/fs"
	"math/rand/v2"
	"os"
	"slices"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const tick = kernel.Tick(kernel.Economy)

func files(t *testing.T) fstest.MapFS {
	t.Helper()
	root, err := os.OpenRoot("../../../../content")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	list := fstest.MapFS{}
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root.FS(), name)
		list[name] = &fstest.MapFile{Data: data}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return list
}

var realContent = sync.OnceValues(func() (*content.Set, error) {
	root, err := os.OpenRoot("../../../../content")
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return content.Load(root.FS())
})

func newWorld(t *testing.T, set *content.Set) *world.World {
	t.Helper()
	w, err := world.New(set, []string{"england", "france"})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func newBook(t *testing.T) (*Book, *world.World) {
	t.Helper()
	set, err := realContent()
	if err != nil {
		t.Fatal(err)
	}
	w := newWorld(t, set)
	b, err := New(w)
	if err != nil {
		t.Fatal(err)
	}
	return b, w
}

// fake is a match with one province for each nation and rule.
type fake struct {
	stock     map[world.NationID]map[economy.Asset]kernel.Quantity
	committed map[world.NationID][]economy.Amount
	tenure    Tenure
	staff     economy.Staff
	result    kernel.Result
	fail      error
	trained   int
	market
	sites
	army
	foreign
}

func newFake() *fake {
	return &fake{
		stock:     map[world.NationID]map[economy.Asset]kernel.Quantity{1: {}, 2: {}},
		committed: map[world.NationID][]economy.Amount{},
		tenure:    Working, result: kernel.Accepted,
		market: market{free: 20, open: map[uint64]fakeOffer{}},
		staff:  economy.Staff{Source: 100 * kernel.One, Cost: []economy.Amount{{Asset: economy.Money, Amount: 10}}},
	}
}

func (f *fake) Held(n world.NationID, a economy.Asset) kernel.Quantity { return f.stock[n][a] }

func (f *fake) Committed(n world.NationID) []economy.Amount { return f.committed[n] }

func (f *fake) Tenure(world.NationID, world.ProvinceID) Tenure { return f.tenure }

func (f *fake) Staff(world.NationID, world.ProvinceID, economy.Level) economy.Staff { return f.staff }

func (f *fake) Train(_ world.NationID, _ world.ProvinceID, _ economy.Level, more int) (kernel.Result, error) {
	f.trained += more
	return f.result, f.fail
}

// greedy is a kind of rule for tests, which asks for a cost whatever the budget says.
type greedy struct {
	f      *fake
	nation world.NationID
	cost   []economy.Amount
}

func (*greedy) Kind() Kind                         { return 200 }
func (*greedy) Valid() bool                        { return true }
func (*greedy) Allowed(World, world.NationID) bool { return true }
func (*greedy) period() kernel.Tick                { return tick }
func (*greedy) fits(*world.World) bool             { return true }
func (*greedy) code(*kernel.Coder)                 {}

func (r *greedy) evaluate(World, turn, Budget) answer {
	return answer{cost: r.cost, act: func() (kernel.Result, error) {
		for _, c := range r.cost {
			r.f.stock[r.nation][c.Asset] -= c.Amount
		}
		return kernel.Accepted, nil
	}}
}

func train(count uint16) *TrainWorkers {
	return &TrainWorkers{Province: 1, Level: economy.Artisans, Count: count}
}

// This is the check of task P7-01: whatever the rules ask and in whatever order, no evaluation takes an asset
// below its reserve, and none touches a stock that is below its reserve already.
func TestReservesAlwaysWin(t *testing.T) {
	assets := []economy.Asset{economy.Money, "paper", "wool"}
	ran := map[Kind]map[Outcome]int{KindBuy: {}, KindSell: {}, KindBuild: {}, KindRecruit: {}}
	for seed := range uint64(300) {
		rng := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // A repeatable test.
		b, _ := newBook(t)
		f := newFake()
		f.prospects = map[string]economy.Prospect{"road": {Possible: true, Cost: []economy.Amount{
			{Asset: economy.Money, Amount: kernel.Quantity(rng.IntN(60))}, {Asset: "paper", Amount: 5},
		}}}
		f.muster = military.Muster{Room: 8, Hands: rng.IntN(9), Cost: []economy.Amount{
			{Asset: economy.Money, Amount: kernel.Quantity(1 + rng.IntN(40))}, {Asset: "paper", Amount: kernel.Quantity(1 + rng.IntN(9))},
		}}
		f.borders = []world.ProvinceID{3, 5, 8}
		for _, n := range []world.NationID{1, 2} {
			for _, a := range assets {
				most := 200
				if a == "wool" { // It is traded in whole units.
					most = 20_000
				}
				f.stock[n][a] = kernel.Quantity(rng.IntN(most))
				if rng.IntN(3) > 0 {
					b.SetReserve(n, a, kernel.Quantity(rng.IntN(most)))
				}
			}
			for range 1 + rng.IntN(20) {
				var cost []economy.Amount
				for _, a := range assets {
					if rng.IntN(2) == 0 {
						cost = append(cost, economy.Amount{Asset: a, Amount: kernel.Quantity(1 + rng.IntN(60))})
					}
				}
				b.Put(n, 0, rng.IntN(5) > 0, &greedy{f, n, cost})
			}
			for range rng.IntN(6) {
				quantity, price := kernel.Quantity(1+rng.IntN(5))*kernel.One, int64(1+rng.IntN(60))
				b.Put(n, 0, true, &Trade{rng.IntN(2) == 0, "wool", quantity, price, kernel.Quantity(1 + rng.IntN(20_000))})
				b.Put(n, 0, true, &Build{Province: 1, Steps: [MaxSteps]Step{{"road", "", 9}}})
				b.Put(n, 0, true, &Recruit{Province: world.ProvinceID(rng.IntN(2)), Unit: "pikemen", Count: uint8(1 + rng.IntN(9))}) //nolint:gosec // Small.
			}
			for range rng.IntN(10) {
				number := uint32(1 + rng.IntN(len(b.Rules(n)))) //nolint:gosec // Small.
				b.Move(n, number, rng.IntN(20))
			}
		}
		before := map[world.NationID]map[economy.Asset]kernel.Quantity{}
		for n, stock := range f.stock {
			before[n] = map[economy.Asset]kernel.Quantity{}
			for a, q := range stock {
				before[n][a] = q
			}
		}
		for i := range 3 {
			if err := b.Run(f, tick*kernel.Tick(i+1)); err != nil {
				t.Fatal(err)
			}
		}
		for n, stock := range f.stock {
			for a, q := range stock {
				if least := min(before[n][a], b.Reserve(n, a)); q < least {
					t.Fatalf("seed %d: nation %d has %d of %s, below %d", seed, n, q, a, least)
				}
			}
			for _, e := range b.Rules(n) {
				if _, simple := e.Rule.(*greedy); !simple {
					ran[e.Rule.Kind()][e.Outcome]++
					continue
				}
				if e.On && e.Outcome != Done && e.Outcome != Reserved || !e.On && e.Outcome != NotRun {
					t.Fatalf("seed %d: outcome %d", seed, e.Outcome)
				}
			}
		}
	}
	for kind, outcomes := range ran {
		want := []Outcome{OfferOpen, NothingToDo, Reserved}
		if kind == KindBuild || kind == KindRecruit {
			want = []Outcome{Done, Reserved, NoStock}
		}
		for _, o := range want {
			if outcomes[o] == 0 {
				t.Errorf("no rule of kind %d had outcome %d: %v", kind, o, outcomes)
			}
		}
	}
}

// Training is paid later, so what is ordered counts as spent, and rules see what those before them did.
func TestTrainingBudget(t *testing.T) {
	for _, c := range []struct {
		name                      string
		stock, committed, reserve kernel.Quantity
		change                    func(*fake)
		want                      Outcome
		trained                   int
	}{
		{name: "all", stock: 100, want: Done, trained: 5},
		{name: "some", stock: 100, reserve: 75, want: Done, trained: 2},
		{name: "reserve", stock: 100, reserve: 95, want: Reserved},
		{name: "reserve above the stock", stock: 100, reserve: 500, want: Reserved},
		{name: "nothing", stock: 9, want: NoStock},
		{name: "spoken for", stock: 100, committed: 95, want: NoStock},
		{name: "there", change: func(f *fake) { f.staff.Have = 5 * kernel.One }, want: NothingToDo},
		{name: "insolvent", change: func(f *fake) { f.staff.Insolvent = true }, want: Insolvent},
		{name: "hungry", change: func(f *fake) { f.staff.Hungry = true }, want: Hungry},
		{name: "nobody", change: func(f *fake) { f.staff.Source = kernel.One - 1 }, want: NoWorkers},
		{name: "few", stock: 100, change: func(f *fake) { f.staff.Source = 2 * kernel.One }, want: Done, trained: 2},
		{name: "lost", change: func(f *fake) { f.tenure = Lost }, want: ProvinceLost},
		{name: "occupied", change: func(f *fake) { f.tenure = Taken }, want: Occupied},
		{name: "refused", stock: 100, change: func(f *fake) { f.result = kernel.InvalidTarget }, want: NotPossible, trained: 5},
		{name: "waiting", stock: 100, change: func(f *fake) { f.staff.Waiting = 5 }, want: NothingToDo},
		{name: "waiting for stock", stock: 9, change: func(f *fake) { f.staff.Waiting = 5 }, want: NoStock},
		{
			name: "a rule's waiting", stock: 50, reserve: 45, want: Reserved,
			change: func(f *fake) { f.staff.Waiting, f.staff.Ruled = 5, 5 },
		},
		{
			name: "the player's waiting", stock: 50, reserve: 45, want: NothingToDo,
			change: func(f *fake) { f.staff.Waiting, f.staff.Ruled = 5, 4 },
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, _ := newBook(t)
			f := newFake()
			f.stock[1][economy.Money] = c.stock
			f.committed[1] = []economy.Amount{{Asset: economy.Money, Amount: c.committed}}
			f.staff.Cost = append(f.staff.Cost, economy.Amount{Asset: "wool"}) // Costs nothing.
			b.SetReserve(1, economy.Money, c.reserve)
			b.Put(1, 0, true, train(5))
			if c.change != nil {
				c.change(f)
			}
			if err := b.Run(f, tick); err != nil {
				t.Fatal(err)
			}
			e := b.Rules(1)[0]
			if e.Outcome != c.want || f.trained != c.trained || e.Since != tick {
				t.Errorf("outcome %d, trained %d, since %d; want %d, %d", e.Outcome, f.trained, e.Since, c.want, c.trained)
			}
			if e.Outcome.Failed() != (c.want > NothingToDo) {
				t.Error("Failed() is wrong")
			}
		})
	}
}

func TestRunWaitsForItsTick(t *testing.T) {
	b, _ := newBook(t)
	f := newFake()
	f.stock[1][economy.Money] = 1000
	b.Put(1, 0, true, train(1))
	for i := range tick {
		if i > 0 {
			if err := b.Run(f, i); err != nil {
				t.Fatal(err)
			}
		}
	}
	revision := b.Revision()
	if f.trained != 0 {
		t.Fatal("a rule ran early")
	}
	for _, at := range []kernel.Tick{tick, 2 * tick} {
		if err := b.Run(f, at); err != nil {
			t.Fatal(err)
		}
	}
	// The same outcome keeps its tick, and nothing changes.
	if e := b.Rules(1)[0]; e.Since != tick || b.Revision() != revision+1 {
		t.Errorf("since %d, revision %d after %d", e.Since, b.Revision(), revision)
	}
	f.fail = errors.New("broken")
	if err := b.Run(f, 3*tick); !errors.Is(err, f.fail) {
		t.Errorf("Run() = %v", err)
	}
}

func TestList(t *testing.T) {
	b, _ := newBook(t)
	expect := func(got, want kernel.Result) {
		t.Helper()
		if got != want {
			t.Fatalf("result %d, want %d", got, want)
		}
	}
	expect(b.SetReserve(1, "wool", 0), kernel.Accepted)
	expect(b.SetReserve(1, "wool", 3), kernel.Accepted)
	expect(b.SetReserve(1, economy.Money, 4), kernel.Accepted)
	expect(b.SetReserve(1, "wool", 5), kernel.Accepted)
	want := []economy.Amount{{Asset: economy.Money, Amount: 4}, {Asset: "wool", Amount: 5}}
	if got := b.Reserves(1); !slices.Equal(got, want) || b.Spare(1, "wool", 9) != 4 || b.Spare(1, "wool", 1) != 0 {
		t.Errorf("reserves %v", got)
	}
	expect(b.SetReserve(1, economy.Money, 0), kernel.Accepted)
	for _, r := range []kernel.Result{
		b.SetReserve(1, "sand", 1), b.SetReserve(1, "wool", -1), b.SetReserve(1, "wool", MaxReserve+1),
		b.SetReserve(9, "wool", 1), b.Put(9, 0, true, train(1)), b.Put(1, 0, true, nil), b.Put(1, 0, true, train(0)),
		b.Put(1, 0, true, train(1001)), b.Put(1, 0, true, &TrainWorkers{Level: economy.Artisans, Count: 1}),
		b.Put(1, 0, true, &TrainWorkers{Province: 1, Level: 3, Count: 1}),
	} {
		expect(r, kernel.Malformed)
	}
	for _, r := range []kernel.Result{
		b.Put(1, 1, true, train(1)), b.Move(1, 1, 0), b.Remove(1, 1), b.Move(9, 1, 0), b.Remove(9, 1),
	} {
		expect(r, kernel.InvalidTarget)
	}
	for range 50 {
		expect(b.Put(1, 0, true, train(1)), kernel.Accepted)
	}
	expect(b.Put(1, 0, true, train(1)), kernel.NotAble)
	expect(b.Remove(1, 50), kernel.Accepted)
	expect(b.Put(1, 0, true, train(1)), kernel.Accepted)
	expect(b.Move(1, 51, -1), kernel.Accepted)
	expect(b.Move(1, 1, 99), kernel.Accepted)
	rules := b.Rules(1)
	if rules[0].Number != 51 || rules[49].Number != 1 {
		t.Errorf("order %v", rules)
	}
	revision := b.Revision()
	expect(b.Put(1, 51, true, train(1)), kernel.Accepted)
	if b.Revision() != revision {
		t.Error("putting the same rule changed the book")
	}
	expect(b.Put(1, 51, false, train(1)), kernel.Accepted)
	if e, ok := b.Entry(1, 51); !ok || e.On || b.Revision() == revision {
		t.Errorf("entry %v", e)
	}
	if _, ok := b.Entry(9, 1); ok || b.Rules(9) != nil || b.Reserves(9) != nil || b.Reserve(9, "wool") != 0 {
		t.Error("a nation that does not exist has something")
	}
	if Same(&greedy{}, &greedy{}) || Same(train(1), &greedy{}) {
		t.Error("Same() is wrong")
	}
}

// coded is a book as a part of a state.
type coded struct {
	b *Book
	w *world.World
}

func (c coded) State(x *kernel.Coder) {
	c.b.State(x, c.w)
	if x.Err() == nil {
		c.b.StateOffers(x)
	}
}

func encode(t *testing.T, c coded) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), c)
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decode(t *testing.T, data []byte) (*Book, error) {
	t.Helper()
	b, w := newBook(t)
	_, err := kernel.DecodeState(data, coded{b, w})
	return b, err
}

func full(t *testing.T) (*Book, *world.World) {
	t.Helper()
	b, w := newBook(t)
	n, _ := w.Nation(1)
	b.SetReserve(1, economy.Money, 4)
	b.SetReserve(1, "wool", 5)
	for range 2 {
		b.Put(1, 0, true, &TrainWorkers{Province: n.Capital, Level: economy.Masters, Count: 2})
	}
	l := b.of(1)
	l.rules[0].Outcome, l.rules[0].Since = Hungry, 600
	b.Put(1, 0, true, buyRule(5, 3, 100))
	b.Put(1, 0, true, sellRule(5, 3, 0))
	b.Put(1, 0, true, &Build{Province: n.Capital, Steps: [MaxSteps]Step{{"road", "", 1}, {"mine", "gold", 2}}})
	b.Put(1, 0, true, &Recruit{Province: n.Capital, Unit: "pikemen", Count: 3})
	b.Put(1, 0, true, &Stance{Scope{Branch: Navy}, world.HoldStance})
	b.Put(1, 0, true, &FallBack{Scope{Province: n.Capital}, 40})
	b.Put(1, 0, true, onProposals(Leave, 2, -200, Embassy|Peace))
	b.Put(1, 0, true, onCalls(Refuse, 0, 200, true))
	l.rules[1].Offer = 8 // Changed since.
	l.rules[2].Outcome, l.rules[2].Offer = OfferOpen, 9
	return b, w
}

func TestStateRoundTrip(t *testing.T) {
	b, w := full(t)
	data := encode(t, coded{b, w})
	read, err := decode(t, data)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(encode(t, coded{read, w}), data) || read.Reserve(1, "wool") != 5 || len(read.Rules(1)) != 10 ||
		read.Rules(1)[2].Offer != 9 || !Same(read.Rules(1)[4].Rule, b.Rules(1)[4].Rule) || read.Rules(1)[3].Rule.Kind() != KindSell {
		t.Error("the book differs")
	}
	for i := 5; i < 10; i++ {
		if !Same(read.Rules(1)[i].Rule, b.Rules(1)[i].Rule) || Same(read.Rules(1)[i].Rule, b.Rules(1)[4].Rule) {
			t.Errorf("rule %d differs", i)
		}
	}
}

func TestStateRefusesDamage(t *testing.T) {
	sea := world.ProvinceID(0)
	_, w := newBook(t)
	for p := range w.Provinces() {
		if p.Sea {
			sea = p.ID
		}
	}
	rule := func(l *list) *TrainWorkers { return l.rules[0].Rule.(*TrainWorkers) }
	build := func(l *list) *Build { return l.rules[4].Rule.(*Build) }
	recruit := func(l *list) *Recruit { return l.rules[5].Rule.(*Recruit) }
	for name, damage := range map[string]func(*list){
		"unknown asset":      func(l *list) { l.reserves[0].Asset = "sand" },
		"empty reserve":      func(l *list) { l.reserves[0].Amount = 0 },
		"huge reserve":       func(l *list) { l.reserves[0].Amount = MaxReserve + 1 },
		"reserves unordered": func(l *list) { slices.Reverse(l.reserves) },
		"too many rules": func(l *list) {
			for range 50 {
				l.rules = append(l.rules, l.rules[0])
			}
		},
		"no number":           func(l *list) { l.rules[0].Number = 0 },
		"number not given":    func(l *list) { l.rules[0].Number = 9 },
		"number twice":        func(l *list) { l.rules[1].Number = l.rules[0].Number },
		"unknown outcome":     func(l *list) { l.rules[0].Outcome = outcomeCount },
		"since before all":    func(l *list) { l.rules[0].Since = -1 },
		"bad rule":            func(l *list) { rule(l).Count = 0 },
		"at sea":              func(l *list) { rule(l).Province = sea },
		"no province":         func(l *list) { rule(l).Province = 9999 },
		"unknown kind":        func(l *list) { l.rules[0].Rule = &greedy{} },
		"offer twice":         func(l *list) { l.rules[1].Offer = 9 },
		"offer of trainer":    func(l *list) { l.rules[0].Offer = 5 },
		"unknown good":        func(l *list) { l.rules[2].Rule.(*Trade).Good = "sand" },
		"huge offer":          func(l *list) { l.rules[2].Rule.(*Trade).Quantity = 100_001 * kernel.One },
		"part of a unit":      func(l *list) { l.rules[2].Rule.(*Trade).Quantity++ },
		"dear":                func(l *list) { l.rules[2].Rule.(*Trade).Price = 10_000_001 },
		"unknown building":    func(l *list) { build(l).Steps[0].Building = "castle" },
		"no building":         func(l *list) { build(l).Steps[0].Building = "" },
		"no good":             func(l *list) { build(l).Steps[1].Good = "" },
		"wrong good":          func(l *list) { build(l).Steps[1].Good = "wool" },
		"too many":            func(l *list) { build(l).Steps[0].Count = 9 },
		"built at sea":        func(l *list) { build(l).Province = sea },
		"recruits nobody":     func(l *list) { recruit(l).Count = 0 },
		"too many recruits":   func(l *list) { recruit(l).Count = 101 },
		"recruits civilians":  func(l *list) { recruit(l).Unit = "settlers" },
		"recruits at sea":     func(l *list) { recruit(l).Province = sea },
		"no stance":           func(l *list) { l.rules[6].Rule.(*Stance).Stance = 0 },
		"unknown branch":      func(l *list) { l.rules[6].Rule.(*Stance).Scope.Branch = 3 },
		"two scopes":          func(l *list) { l.rules[6].Rule.(*Stance).Scope.Province = 1 },
		"no scope":            func(l *list) { l.rules[7].Rule.(*FallBack).Scope = Scope{} },
		"scope off the map":   func(l *list) { l.rules[7].Rule.(*FallBack).Scope.Province = 9999 },
		"falls back too soon": func(l *list) { l.rules[7].Rule.(*FallBack).Percent = 91 },
		"no reply":            func(l *list) { l.rules[8].Rule.(*AnswerProposals).Reply = 0 },
		"unknown term":        func(l *list) { l.rules[8].Rule.(*AnswerProposals).Terms = 1 << termKinds },
		"unknown nation":      func(l *list) { l.rules[8].Rule.(*AnswerProposals).From = 200 },
		"unknown reply":       func(l *list) { l.rules[9].Rule.(*AnswerCalls).Reply = Leave + 1 },
		"too good a relation": func(l *list) { l.rules[9].Rule.(*AnswerCalls).Relation = 201 },
		"nothing to build":    func(l *list) { build(l).Steps[0].Count = 0 },
	} {
		b, w := full(t)
		damage(b.of(1))
		if _, err := decode(t, encode(t, coded{b, w})); !errors.Is(err, kernel.ErrEncoding) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNewNeedsTheBalance(t *testing.T) {
	const rules, pause = "- key: standing_rules_max\n  value: ", "\n- key: standing_offer_pause_minutes\n  value: "
	for _, text := range []string{
		"", pause + "1\n", rules + "0" + pause + "1\n", rules + "201" + pause + "1\n", rules + "50\n", rules + "50" + pause + "-1\n",
		rules + "50" + pause + "1441\n",
	} {
		list := files(t)
		delete(list, "balance/orders.yaml")
		if text != "" {
			list["balance/orders.yaml"] = &fstest.MapFile{Data: []byte(text)}
		}
		set, err := content.Load(list)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := New(newWorld(t, set)); !errors.Is(err, ErrBalance) {
			t.Errorf("New() with %q = %v", text, err)
		}
	}
}

// RunNow evaluates every rule of one nation that is on, whatever tick it is.
func TestRunNow(t *testing.T) {
	t.Parallel()
	b, _ := newBook(t)
	f := newFake()
	f.stock[1][economy.Money] = 1000
	for _, nation := range []world.NationID{1, 2} {
		if b.Put(nation, 0, true, train(3)) != kernel.Accepted || b.Put(nation, 0, false, train(9)) != kernel.Accepted {
			t.Fatal("not put")
		}
	}
	var ran []Entry
	note := func(e Entry) { ran = append(ran, e) }
	if err := b.RunNow(f, 1, 7, note); err != nil {
		t.Fatal(err)
	}
	if len(ran) != 2 || ran[0].Outcome != Done || ran[0].Since != 7 || ran[1].Outcome != NotRun || f.trained != 3 {
		t.Errorf("%d were trained by %+v", f.trained, ran)
	}
	if e, _ := b.Entry(2, 1); e.Outcome != NotRun {
		t.Error("a rule of another nation ran")
	}
	if err := b.RunNow(f, 99, 7, note); err != nil || len(ran) != 2 {
		t.Errorf("a nation that does not exist has rules: %v", err)
	}
	f.fail = errors.New("broken")
	if err := b.RunNow(f, 1, 8, note); !errors.Is(err, f.fail) {
		t.Errorf("the failure is lost: %v", err)
	}
}

// A nation that is gone has no rules, and none gets the number of an old one.
func TestClear(t *testing.T) {
	b, w := full(t)
	if len(b.Rules(1)) == 0 {
		t.Fatal("no rules")
	}
	last, revision := b.of(1).last, b.Revision()
	b.Clear(1)
	b.Clear(99)
	if len(b.Rules(1)) != 0 || len(b.Reserves(1)) != 0 || b.of(1).last != last || b.Revision() == revision {
		t.Errorf("left: %+v", b.of(1))
	}
	if _, err := decode(t, encode(t, coded{b, w})); err != nil {
		t.Error(err)
	}
}
