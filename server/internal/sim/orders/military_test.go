package orders

import (
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// army is the part of a fake about units. Every province has the same muster unless musters says otherwise.
type army struct {
	borders   []world.ProvinceID
	surveys   int // How often the borders were looked up.
	garrison  int
	muster    military.Muster
	musters   map[world.ProvinceID]military.Muster
	recruited []world.ProvinceID

	troops, struck []military.Troop
	stances        map[world.UnitID]world.Stance
	busy           bool
	failed         []bool // What MayPlan was asked.
	sheltered      map[world.UnitID]bool
	refuge         bool
	left           [][]world.UnitID // The armies that Refuge was asked for and that were told to leave.
}

func (f *fake) Borders(world.NationID) []world.ProvinceID {
	f.surveys++
	return f.borders
}

func (f *fake) Garrison(world.NationID, world.ProvinceID, string) int { return f.garrison }

func (f *fake) Muster(_ world.NationID, id world.ProvinceID, _ string) military.Muster {
	if m, ok := f.musters[id]; ok {
		return m
	}
	return f.muster
}

// Recruit pays at once.
func (f *fake) Recruit(n world.NationID, id world.ProvinceID, _ string) (kernel.Result, error) {
	if f.result == kernel.Accepted {
		for _, c := range f.muster.Cost {
			f.stock[n][c.Asset] -= c.Amount
		}
		f.recruited = append(f.recruited, id)
	}
	return f.result, f.fail
}

func (f *fake) Troops(world.NationID) []military.Troop { return f.troops }

func (f *fake) SetStance(units []military.Troop, stance world.Stance) {
	for _, u := range units {
		f.stances[u.Unit.ID] = stance
	}
}

func (f *fake) Struck(world.NationID) []military.Troop { return f.struck }

func (f *fake) MayPlan(_ world.NationID, failed bool) bool {
	f.failed = append(f.failed, failed)
	return !f.busy
}

func (f *fake) Sheltered(u military.Troop) bool { return f.sheltered[u.Unit.ID] }

func (f *fake) Refuge(_ world.NationID, armies [][]military.Troop) (found bool, leave func()) {
	return f.refuge, func() {
		for _, a := range armies {
			var ids []world.UnitID
			for _, u := range a {
				ids = append(ids, u.Unit.ID)
			}
			f.left = append(f.left, ids)
		}
	}
}

func money(q kernel.Quantity) []economy.Amount {
	return []economy.Amount{{Asset: economy.Money, Amount: q}}
}

func TestRecruitOrdersWhatIsMissing(t *testing.T) {
	inland := military.Muster{Room: 8, Hands: 8, Inland: true, Cost: money(10)}
	waiting := func(n int, cost kernel.Quantity, paid, ruled, manned bool) func(*fake) {
		return func(f *fake) {
			f.muster.Waiting, f.muster.Room, f.muster.Hands = n, 8-n, 8-n
			first := &f.muster.First
			first.Paid, first.Ruled, first.Manned, first.Cost = paid, ruled, manned, money(cost)
		}
	}
	for _, c := range []struct {
		name           string
		borders        []world.ProvinceID // The rule is for them if there are any, and else for province 1.
		money, reserve kernel.Quantity
		change         func(*fake)
		want           Outcome
		recruited      []world.ProvinceID
	}{
		{name: "all", money: 100, want: Done, recruited: []world.ProvinceID{1, 1, 1}},
		{name: "some are there", money: 100, change: func(f *fake) { f.garrison = 2 }, want: Done, recruited: []world.ProvinceID{1}},
		{name: "all are there", change: func(f *fake) { f.garrison, f.stage = 4, economy.Insolvent }, want: NothingToDo},
		{name: "some wait", money: 100, change: waiting(2, 10, true, true, true), want: Done, recruited: []world.ProvinceID{1}},
		{name: "above the reserve", money: 100, reserve: 75, want: Done, recruited: []world.ProvinceID{1, 1}},
		{name: "reserve", money: 100, reserve: 95, want: Reserved},
		{name: "no money", money: 9, want: NoStock},
		{name: "few people", money: 100, change: func(f *fake) { f.muster.Hands = 1 }, want: Done, recruited: []world.ProvinceID{1}},
		{name: "nobody", money: 100, change: func(f *fake) { f.muster.Hands = 0 }, want: NoWorkers},
		{name: "queue full of others", money: 100, change: func(f *fake) { f.muster.Room, f.muster.Hands = 0, 0 }, want: NotPossible},
		{name: "technology", money: 100, change: func(f *fake) { f.muster.Locked = true }, want: NoUnit},
		{name: "no coast", money: 100, change: func(f *fake) { f.muster = inland }, want: NoUnit},
		{name: "hungry", money: 100, change: func(f *fake) { f.staff.Hungry = true }, want: Hungry},
		{name: "insolvent", money: 100, change: func(f *fake) { f.stage = economy.Insolvent }, want: Insolvent},
		{name: "lost", money: 100, change: func(f *fake) { f.tenure = Lost }, want: ProvinceLost},
		{name: "occupied", money: 100, change: func(f *fake) { f.tenure = Taken }, want: Occupied},
		{name: "refused", money: 100, change: func(f *fake) { f.result = kernel.NotAble }, want: NotPossible},
		{name: "in training", change: waiting(3, 10, true, true, false), want: NothingToDo},
		{name: "about to start", money: 10, change: waiting(3, 10, false, true, true), want: NothingToDo},
		{name: "waits for stock", money: 9, change: waiting(3, 10, false, false, true), want: NoStock},
		{name: "waits for the reserve", money: 10, reserve: 1, change: waiting(3, 10, false, true, true), want: Reserved},
		{name: "the player is not bound", money: 10, reserve: 1, change: waiting(3, 10, false, false, true), want: NothingToDo},
		{name: "waits for people", money: 10, change: waiting(3, 10, false, true, false), want: NoWorkers},
		{
			name: "queue full of them", money: 10, want: NothingToDo,
			change: func(f *fake) { waiting(1, 10, false, true, true)(f); f.muster.Room, f.muster.Hands = 0, 0 },
		},

		{name: "borders", borders: []world.ProvinceID{4, 7}, money: 50, want: Done, recruited: []world.ProvinceID{4, 4, 4, 7, 7}},
		{name: "no borders", borders: []world.ProvinceID{}, money: 50, want: NothingToDo},
		{
			name: "an action wins over a failure", borders: []world.ProvinceID{4, 7}, money: 100, want: Done,
			recruited: []world.ProvinceID{7, 7, 7},
			change: func(f *fake) {
				f.musters = map[world.ProvinceID]military.Muster{4: {Room: 8, Cost: money(10)}}
			},
		},
		{
			name: "a failure wins over nothing", borders: []world.ProvinceID{4, 7}, want: NoWorkers,
			change: func(f *fake) {
				waiting(3, 0, true, true, true)(f)
				f.musters = map[world.ProvinceID]military.Muster{7: {Room: 8}}
			},
		},
		{
			name: "ships only on the coast", borders: []world.ProvinceID{4, 7}, money: 100, want: Done,
			recruited: []world.ProvinceID{7, 7, 7},
			change:    func(f *fake) { f.musters = map[world.ProvinceID]military.Muster{4: inland} },
		},
		{
			name: "no coast at all", borders: []world.ProvinceID{4, 7}, money: 100, want: NoUnit,
			change: func(f *fake) { f.muster = inland },
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, _ := newBook(t)
			f, minute := newFake(), kernel.Tick(0)
			f.stock[1][economy.Money] = c.money
			f.muster = military.Muster{Room: 8, Hands: 8, Cost: money(10)}
			f.borders = c.borders
			b.SetReserve(1, economy.Money, c.reserve)
			rule := &Recruit{Province: 1, Unit: "pikemen", Count: 3}
			if c.borders != nil {
				rule.Province = 0
			}
			b.Put(1, 0, true, rule)
			if c.change != nil {
				c.change(f)
			}
			if e := f.step(t, b, &minute); e.Outcome != c.want || !slices.Equal(f.recruited, c.recruited) {
				t.Errorf("outcome %d, recruited %v; want %d, %v", e.Outcome, f.recruited, c.want, c.recruited)
			}
		})
	}
}

func TestRecruitRules(t *testing.T) {
	b, _ := newBook(t)
	f := newFake()
	f.muster = military.Muster{Room: 8, Hands: 8, Cost: money(10)}
	f.stock[1][economy.Money] = 1000
	for range 3 {
		b.Put(1, 0, true, &Recruit{Unit: "pikemen", Count: 1})
	}
	if err := b.Run(f, tick); err != nil || f.surveys != 1 {
		t.Errorf("Run() = %v, %d surveys", err, f.surveys)
	}
	f.tenure = Lost
	if (&Recruit{Province: 1}).Allowed(f, 1) || !(&Recruit{}).Allowed(f, 1) {
		t.Error("Allowed() is wrong")
	}
	f.tenure, f.fail = Working, errors.New("broken")
	b.Put(1, 0, true, &Recruit{Province: 1, Unit: "pikemen", Count: 1})
	if err := b.Run(f, 2*tick); !errors.Is(err, f.fail) {
		t.Errorf("Run() = %v", err)
	}
}

// troop returns a unit with 100 of strength when it is new.
func troop(id world.UnitID, province world.ProvinceID, strength kernel.Quantity) military.Troop {
	h, _ := world.HexAt(int(province), 40)
	return military.Troop{
		Unit: world.Unit{ID: id, Hex: h, Strength: strength, FullStrength: 100}, Province: province, Stance: world.DefensiveStance,
	}
}

// The first rule that is on and whose scope has a unit decides about it.
func TestStanceByPriority(t *testing.T) {
	b, _ := newBook(t)
	f, minute := newFake(), kernel.Tick(0)
	f.stances = map[world.UnitID]world.Stance{}
	ship := troop(4, 9, 100)
	ship.Naval = true
	f.troops = []military.Troop{troop(1, 5, 100), troop(2, 6, 100), troop(3, 7, 100), ship}
	b.Put(1, 0, false, &Stance{Scope{Branch: Land}, world.AggressiveStance})
	b.Put(1, 0, true, &Stance{Scope{Province: 5}, world.HoldStance})
	b.Put(1, 0, true, &Stance{Scope{Province: 6}, world.DefensiveStance}) // It has that already.
	b.Put(1, 0, true, &Stance{Scope{Branch: Land}, world.AggressiveStance})
	b.Put(1, 0, true, &Stance{Scope{Branch: Land}, world.HoldStance}) // Nothing is left for it.
	b.Put(1, 0, true, &Stance{Scope{Branch: Navy}, world.HoldStance})
	f.step(t, b, &minute)
	want := map[world.UnitID]world.Stance{1: world.HoldStance, 3: world.AggressiveStance, 4: world.HoldStance}
	if len(f.stances) != len(want) {
		t.Errorf("stances %v", f.stances)
	}
	for id, s := range want {
		if f.stances[id] != s {
			t.Errorf("unit %d has %d, want %d", id, f.stances[id], s)
		}
	}
	for i, o := range []Outcome{NotRun, Done, NothingToDo, Done, NothingToDo, Done} {
		if got := b.Rules(1)[i].Outcome; got != o {
			t.Errorf("rule %d: outcome %d, want %d", i+1, got, o)
		}
	}
	if !(&Stance{}).Allowed(f, 1) || !(&FallBack{}).Allowed(f, 1) {
		t.Error("a nation may not command its units")
	}
}

func TestFallBack(t *testing.T) {
	hit := func(u military.Troop) military.Troop {
		u.Hit = true
		return u
	}
	leaving := func(u military.Troop) military.Troop {
		u.Leaving = true
		return u
	}
	all := func(percent uint8) *FallBack { return &FallBack{Scope{Branch: Land}, percent} }
	for _, c := range []struct {
		name   string
		units  []military.Troop
		rules  []*FallBack // 40% for all if there are none.
		change func(*fake)
		want   Outcome // Of the last rule.
		left   [][]world.UnitID
	}{
		{name: "nobody", want: NothingToDo},
		{name: "at the threshold", units: []military.Troop{hit(troop(1, 5, 40))}, want: Done, left: [][]world.UnitID{{1}}},
		{name: "above it", units: []military.Troop{hit(troop(1, 5, 41))}, want: NothingToDo},
		{name: "not attacked", units: []military.Troop{troop(1, 5, 10)}, want: NothingToDo},
		{
			name: "a stack goes together", want: Done, left: [][]world.UnitID{{1, 3}},
			units: []military.Troop{troop(1, 5, 79), hit(troop(2, 6, 90)), hit(troop(3, 5, 1))},
		},
		{name: "a stack stays together", units: []military.Troop{troop(1, 5, 80), hit(troop(2, 5, 1))}, want: NothingToDo},
		{
			name: "two stacks", want: Done, left: [][]world.UnitID{{1}, {2}},
			units: []military.Troop{hit(troop(1, 6, 40)), hit(troop(2, 5, 40))},
		},
		{
			name: "on its way already", units: []military.Troop{hit(leaving(troop(1, 5, 1))), troop(2, 5, 1)}, want: Done,
			left: [][]world.UnitID{{2}},
		},
		{name: "all on their way", units: []military.Troop{hit(leaving(troop(1, 5, 1)))}, want: NothingToDo},
		{
			name: "in a safe town", units: []military.Troop{hit(troop(1, 5, 1))}, want: NothingToDo,
			change: func(f *fake) { f.sheltered = map[world.UnitID]bool{1: true} },
		},
		{
			name: "no safe town", units: []military.Troop{hit(troop(1, 5, 1))}, want: NoRefuge, left: [][]world.UnitID{{1}},
			change: func(f *fake) { f.refuge = false },
		},
		{
			name: "no time to plan", units: []military.Troop{hit(troop(1, 5, 1))}, want: NotRun,
			change: func(f *fake) { f.busy = true },
		},
		{
			name: "never", units: []military.Troop{hit(troop(1, 5, 1)), hit(troop(2, 6, 1))}, want: Done, left: [][]world.UnitID{{2}},
			rules: []*FallBack{{Scope{Province: 5}, 0}, all(40)},
		},
		{
			name: "never comes too late", units: []military.Troop{hit(troop(1, 5, 1))}, want: NothingToDo, left: [][]world.UnitID{{1}},
			rules: []*FallBack{all(40), {Scope{Province: 5}, 0}},
		},
		{
			name: "only those of the rule count", units: []military.Troop{troop(1, 5, 100), hit(troop(2, 5, 90))}, want: Done,
			left: [][]world.UnitID{{1, 2}}, rules: []*FallBack{{Scope{Branch: Navy}, 90}, {Scope{Province: 6}, 90}, all(95 - 5)},
			change: func(f *fake) { f.struck[0].Unit.Strength = 90 },
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, _ := newBook(t)
			f := newFake()
			f.refuge, f.struck = true, c.units
			if c.change != nil {
				c.change(f)
			}
			if c.rules == nil {
				c.rules = []*FallBack{all(40)}
			}
			for _, r := range c.rules {
				if b.Put(1, 0, true, r) != kernel.Accepted {
					t.Fatal("the rule is refused")
				}
			}
			for i := range kernel.Tick(military.RoundTicks) { // It runs once in a round.
				if err := b.Run(f, i+1); err != nil {
					t.Fatal(err)
				}
			}
			rules := b.Rules(1)
			if got := rules[len(rules)-1].Outcome; got != c.want || !slices.EqualFunc(f.left, c.left, slices.Equal) {
				t.Errorf("outcome %d, left %v; want %d, %v", got, f.left, c.want, c.left)
			}
			if f.committed[1] != nil || c.want.Failed() != (c.want == NoRefuge) {
				t.Error("Failed() is wrong")
			}
		})
	}
	// After it has found no town, it says so when it asks to look again.
	b, _ := newBook(t)
	f := newFake()
	f.struck = []military.Troop{hit(troop(1, 5, 1))}
	b.Put(1, 0, true, all(40))
	for _, at := range []kernel.Tick{5, 10} {
		if err := b.Run(f, at); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(f.failed, []bool{false, true}) || b.Rules(1)[0].Since != 5 {
		t.Errorf("asked with %v, since %d", f.failed, b.Rules(1)[0].Since)
	}
}

// A rule that traded and now makes units fall back takes its offer back before it first runs in a round of combat.
func TestChangedKindTakesItsOfferBack(t *testing.T) {
	b, _ := newBook(t)
	f, minute := newFake(), kernel.Tick(0)
	f.stock[1]["wool"] = 5 * kernel.One
	b.Put(1, 0, true, sellRule(5, 3, 0))
	if e := f.step(t, b, &minute); e.Offer == 0 {
		t.Fatal("no offer")
	}
	b.Put(1, 1, true, &FallBack{Scope{Branch: Land}, 40})
	if err := b.Run(f, tick+military.RoundTicks); err != nil {
		t.Fatal(err)
	}
	if e := b.Rules(1)[0]; e.Offer != 0 || e.Outcome != NothingToDo || f.withdrew != 1 {
		t.Errorf("rule %+v, %d withdrawn", e, f.withdrew)
	}
}
