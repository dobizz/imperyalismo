package orders

import (
	"errors"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// fakeOffer is an open offer, and what it holds.
type fakeOffer struct {
	nation world.NationID
	held   economy.Amount
	units  kernel.Quantity
}

// market is the part of a fake that trades.
type market struct {
	stage    economy.Stage
	cargo    []economy.Amount
	free     int
	open     map[uint64]fakeOffer
	last     uint64
	posted   int
	asked    int // How often the cargo was looked up.
	withdrew int
}

func (f *fake) Stage(world.NationID) economy.Stage { return f.stage }

func (f *fake) Arriving(world.NationID) []economy.Amount {
	f.asked++
	return f.cargo
}

func (f *fake) FreeOffers(world.NationID) int { return f.free - len(f.open) }

func (f *fake) Offered(n world.NationID, offer uint64) (kernel.Quantity, bool) {
	o, ok := f.open[offer]
	return o.units, ok && o.nation == n
}

func (f *fake) Post(
	n world.NationID, buy bool, good economy.Asset, quantity kernel.Quantity, price int64,
) (uint64, kernel.Result, error) {
	if f.result != kernel.Accepted || f.fail != nil {
		return 0, f.result, f.fail
	}
	held := economy.Amount{Asset: good, Amount: quantity}
	if buy {
		held = economy.Amount{Asset: economy.Money, Amount: quantity / kernel.One * kernel.Quantity(price)}
	}
	f.stock[n][held.Asset] -= held.Amount
	f.last++
	f.posted++
	f.open[f.last] = fakeOffer{n, held, quantity}
	return f.last, kernel.Accepted, nil
}

func (f *fake) Withdraw(n world.NationID, offer uint64) error {
	o := f.open[offer]
	f.stock[n][o.held.Asset] += o.held.Amount
	delete(f.open, offer)
	f.withdrew++
	return f.fail
}

func buyRule(units, price int64, under kernel.Quantity) *Trade {
	return &Trade{Buy: true, Good: "wool", Quantity: kernel.Quantity(units) * kernel.One, Price: price, Stock: under * kernel.One}
}

func sellRule(units, price int64, over kernel.Quantity) *Trade {
	r := buyRule(units, price, over)
	r.Buy = false
	return r
}

func TestTradePosts(t *testing.T) {
	const u = kernel.One
	for _, c := range []struct {
		name          string
		rule          *Trade
		money, wool   kernel.Quantity
		reserve, keep kernel.Quantity // Of money and wool.
		change        func(*fake)
		want          Outcome
		units         kernel.Quantity // What is offered.
	}{
		{name: "buys what is missing", rule: buyRule(50, 10, 20), money: 1000, wool: 12 * u, want: Done, units: 8},
		{name: "rounds up", rule: buyRule(50, 10, 20), money: 1000, wool: 12*u + 1, want: Done, units: 8},
		{name: "buys at most", rule: buyRule(5, 10, 20), money: 1000, want: Done, units: 5},
		{name: "buys what it can pay", rule: buyRule(50, 10, 20), money: 100, reserve: 65, want: Done, units: 3},
		{name: "keeps the money", rule: buyRule(50, 10, 20), money: 100, reserve: 95, want: Reserved},
		{name: "no money", rule: buyRule(50, 10, 20), money: 9, want: NoStock},
		{name: "enough", rule: buyRule(50, 10, 20), money: 1000, wool: 20 * u, want: NothingToDo},
		{
			name: "enough on its way", rule: buyRule(50, 10, 20), money: 1000, wool: 12 * u, want: NothingToDo,
			change: func(f *fake) { f.cargo = []economy.Amount{{Asset: "iron", Amount: u}, {Asset: "wool", Amount: 8 * u}} },
		},
		{
			name: "something else on its way", rule: buyRule(50, 10, 20), money: 1000, wool: 12 * u, want: Done, units: 8,
			change: func(f *fake) { f.cargo = []economy.Amount{{Asset: "iron", Amount: 8 * u}} },
		},
		{
			name: "in debt", rule: buyRule(50, 10, 20), money: 1000, want: InDebt,
			change: func(f *fake) { f.stage = economy.InDebt },
		},
		{name: "insolvent", rule: buyRule(50, 10, 20), want: Insolvent, change: func(f *fake) { f.stage = economy.Insolvent }},
		// A loan in default bars from buying with money in the treasury.
		{
			name: "buying refused", rule: buyRule(50, 10, 20), money: 1000, want: InDebt,
			change: func(f *fake) { f.result = kernel.NotAble },
		},
		{name: "no free offer", rule: buyRule(50, 10, 20), money: 1000, want: OfferLimit, change: func(f *fake) { f.free = 0 }},

		{name: "sells what is over", rule: sellRule(50, 10, 20), wool: 28*u + 999, want: Done, units: 8},
		{name: "sells at most", rule: sellRule(5, 10, 20), wool: 28 * u, want: Done, units: 5},
		{name: "keeps the reserve", rule: sellRule(50, 10, 20), wool: 28 * u, keep: 25 * u, want: Done, units: 3},
		{name: "reserve above the stock", rule: sellRule(50, 10, 20), wool: 28 * u, keep: 30 * u, want: Reserved},
		{name: "nothing over", rule: sellRule(50, 10, 20), wool: 20*u + 999, want: NothingToDo},
		{
			name: "sells in debt", rule: sellRule(50, 10, 0), wool: 2 * u, want: Done, units: 2,
			change: func(f *fake) { f.stage = economy.Insolvent },
		},
		{
			name: "selling refused", rule: sellRule(50, 10, 0), wool: 2 * u, want: NotPossible,
			change: func(f *fake) { f.result = kernel.NotAble },
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, _ := newBook(t)
			f := newFake()
			f.stock[1][economy.Money], f.stock[1]["wool"] = c.money, c.wool
			b.SetReserve(1, economy.Money, c.reserve)
			b.SetReserve(1, "wool", c.keep)
			b.Put(1, 0, true, c.rule)
			if c.change != nil {
				c.change(f)
			}
			if err := b.Run(f, tick); err != nil {
				t.Fatal(err)
			}
			e := b.Rules(1)[0]
			if e.Outcome != c.want || f.open[e.Offer].units != c.units*u || (e.Offer != 0) != (c.units > 0) {
				t.Errorf("outcome %d, offers %v", e.Outcome, f.open)
			}
		})
	}
}

// step runs the rules for the next minute and returns the first rule of nation 1.
func (f *fake) step(t *testing.T, b *Book, minute *kernel.Tick) Entry {
	t.Helper()
	*minute++
	if err := b.Run(f, *minute*tick); err != nil {
		t.Fatal(err)
	}
	return b.Rules(1)[0]
}

func TestOneOpenOffer(t *testing.T) {
	b, _ := newBook(t)
	f, minute := newFake(), kernel.Tick(0)
	f.stock[1][economy.Money] = 10_000
	b.Put(1, 0, true, buyRule(5, 10, 20))
	first := f.step(t, b, &minute)
	if first.Outcome != Done || first.Offer != 1 {
		t.Fatal(first)
	}
	// A part of it trades. The rest stays, and nothing is added.
	f.open[1] = fakeOffer{1, economy.Amount{Asset: economy.Money, Amount: 20}, 2 * kernel.One}
	f.cargo = []economy.Amount{{Asset: "wool", Amount: 3 * kernel.One}}
	if e := f.step(t, b, &minute); e.Outcome != OfferOpen || e.Outcome.Failed() || e.Offer != 1 || f.posted != 1 {
		t.Errorf("%v, %d posted", e, f.posted)
	}
	// It is gone: filled, or cancelled by the player. The next one follows at once.
	delete(f.open, 1)
	if e := f.step(t, b, &minute); e.Outcome != Done || e.Offer != 2 {
		t.Error(e)
	}
	// If the next one is not possible, the rule forgets the old one all the same.
	delete(f.open, 2)
	f.stage = economy.InDebt
	if e := f.step(t, b, &minute); e.Outcome != InDebt || e.Offer != 0 {
		t.Error(e)
	}
}

// A rule that is changed or turned off takes its offer back in its next run, also when it becomes another kind.
func TestChangedRuleTakesItsOfferBack(t *testing.T) {
	for name, c := range map[string]struct {
		on    bool
		rule  Rule
		offer uint64
	}{
		"off":          {false, buyRule(5, 10, 20), 0},
		"other price":  {true, buyRule(5, 11, 20), 2},
		"sells now":    {true, sellRule(5, 10, 20), 0},
		"trains now":   {true, train(5), 0},
		"off, changed": {false, sellRule(5, 10, 0), 0},
	} {
		t.Run(name, func(t *testing.T) {
			b, _ := newBook(t)
			f, minute := newFake(), kernel.Tick(0)
			f.stock[1][economy.Money] = 100
			b.Put(1, 0, true, buyRule(5, 10, 20))
			f.step(t, b, &minute)
			b.Put(1, 1, c.on, c.rule)
			if e := b.Rules(1)[0]; e.Offer != 1 || e.Outcome != NotRun {
				t.Fatalf("before the run: %v", e)
			}
			if e := f.step(t, b, &minute); e.Offer != c.offer || f.withdrew != 1 {
				t.Errorf("%v, %d withdrawn", e, f.withdrew)
			}
		})
	}
	// An error stops the match.
	b, _ := newBook(t)
	f, minute := newFake(), kernel.Tick(0)
	f.stock[1][economy.Money] = 100
	b.Put(1, 0, true, buyRule(5, 10, 20))
	f.step(t, b, &minute)
	b.Put(1, 1, false, buyRule(5, 10, 20))
	f.fail = errors.New("broken")
	if err := b.Run(f, 9*tick); !errors.Is(err, f.fail) {
		t.Errorf("Run() = %v", err)
	}
}

// Whatever a stock does around the level, a rule cancels at once and then posts nothing for ten minutes.
func TestStockAroundTheLevel(t *testing.T) {
	for _, r := range []*Trade{buyRule(50, 10, 20), sellRule(50, 10, 20)} {
		b, _ := newBook(t)
		f, minute := newFake(), kernel.Tick(0)
		f.stock[1][economy.Money] = 100_000
		b.Put(1, 0, true, r)
		const minutes = 110
		for i := range minutes {
			// All that the nation has, in the stock or on offer, goes from 18 to 22 units and back.
			all := kernel.Quantity(18+i%2*4) * kernel.One
			if o, ok := f.open[b.Rules(1)[0].Offer]; ok && !r.Buy {
				all -= o.units
			}
			f.stock[1]["wool"] = all
			e := f.step(t, b, &minute)
			under := i%2 == 0
			if e.Offer != 0 && under != r.Buy {
				t.Fatalf("minute %d: the offer stays open", minute)
			}
			if e.Outcome == Withdrawn && (e.Outcome.Failed() || e.Offer != 0) {
				t.Fatalf("minute %d: %v", minute, e)
			}
		}
		if f.withdrew < 5 || f.withdrew > minutes/11+1 || len(f.open) > 1 {
			t.Errorf("%d posted and %d withdrawn in %d minutes", f.posted, f.withdrew, minutes)
		}
	}
}

// A reserve that is raised above the stock and the offer brings the goods back.
func TestReserveRaisedLater(t *testing.T) {
	b, _ := newBook(t)
	f, minute := newFake(), kernel.Tick(0)
	f.stock[1]["wool"] = 30 * kernel.One
	b.Put(1, 0, true, sellRule(5, 10, 20))
	f.step(t, b, &minute)
	b.SetReserve(1, "wool", 40*kernel.One)
	if e := f.step(t, b, &minute); e.Outcome != Withdrawn || f.stock[1]["wool"] != 30*kernel.One {
		t.Errorf("%v, stock %v", e, f.stock[1])
	}
}

// The cargo is looked up once for all rules of a nation.
func TestCargoIsReadOnce(t *testing.T) {
	b, _ := newBook(t)
	f, minute := newFake(), kernel.Tick(0)
	for range 50 {
		b.Put(1, 0, true, buyRule(5, 10, 20))
	}
	f.step(t, b, &minute)
	if f.asked != 1 {
		t.Errorf("asked %d times", f.asked)
	}
}

func TestRulesThatMakeNoSense(t *testing.T) {
	b, w := newBook(t)
	n, _ := w.Nation(1)
	for name, r := range map[string]Rule{
		"no good":         &Trade{Quantity: kernel.One, Price: 1},
		"nothing":         &Trade{Good: "wool", Price: 1},
		"part of a unit":  &Trade{Good: "wool", Quantity: 1, Price: 1},
		"no price":        &Trade{Good: "wool", Quantity: kernel.One},
		"level below 0":   &Trade{Good: "wool", Quantity: kernel.One, Price: 1, Stock: -1},
		"huge level":      &Trade{Good: "wool", Quantity: kernel.One, Price: 1, Stock: MaxReserve + 1},
		"buys under 0":    &Trade{Buy: true, Good: "wool", Quantity: kernel.One, Price: 1},
		"no province":     &Build{Steps: [MaxSteps]Step{{"road", "", 1}}},
		"no steps":        &Build{Province: 1},
		"a hole":          &Build{Province: 1, Steps: [MaxSteps]Step{0: {"road", "", 1}, 2: {"road", "", 1}}},
		"far too many":    &Build{Province: 1, Steps: [MaxSteps]Step{{"road", "", MaxCount + 1}}},
		"without a count": &Build{Province: 1, Steps: [MaxSteps]Step{{"road", "", 1}, {"fort", "", 0}}},
	} {
		if r.Valid() || b.Put(1, 0, true, r) != kernel.Malformed {
			t.Errorf("%s: %v is valid", name, r)
		}
	}
	for _, r := range []Rule{buyRule(5, 1, 1), sellRule(5, 1, 0), &Build{Province: n.Capital, Steps: [MaxSteps]Step{{"mine", "gold", 1}}}} {
		if !r.Valid() || !Fits(r, w) || !r.Allowed(newFake(), 1) || !Same(r, r) || Same(r, train(1)) {
			t.Errorf("%v is refused", r)
		}
	}
	if Same(buyRule(5, 1, 1), sellRule(5, 1, 1)) || !Same(buyRule(5, 1, 1), buyRule(5, 1, 1)) {
		t.Error("Same() is wrong")
	}
}
