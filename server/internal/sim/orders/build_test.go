package orders

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// sites is the part of a fake that builds.
type sites struct {
	backlog   economy.Backlog
	prospects map[string]economy.Prospect
	built     []string
}

func (f *fake) Backlog(world.NationID, world.ProvinceID) economy.Backlog { return f.backlog }

func (f *fake) Prospect(_ world.NationID, _ world.ProvinceID, building string, _ economy.Asset) economy.Prospect {
	return f.prospects[building]
}

// Build pays at once.
func (f *fake) Build(n world.NationID, _ world.ProvinceID, building string, _ economy.Asset) (kernel.Result, error) {
	if f.result == kernel.Accepted {
		for _, c := range f.prospects[building].Cost {
			f.stock[n][c.Asset] -= c.Amount
		}
		f.built = append(f.built, building)
	}
	return f.result, f.fail
}

func TestBuildContinuesTheQueue(t *testing.T) {
	cost := func(money kernel.Quantity) []economy.Amount {
		return []economy.Amount{{Asset: economy.Money, Amount: money}}
	}
	can := func(have int, money kernel.Quantity) economy.Prospect {
		return economy.Prospect{Have: have, Cost: cost(money), Possible: true}
	}
	for _, c := range []struct {
		name           string
		road, fort     economy.Prospect // The rule wants 2 roads, then a fort.
		money, reserve kernel.Quantity
		change         func(*fake)
		want           Outcome
		built          string
	}{
		{name: "first", road: can(1, 10), fort: can(0, 1), money: 10, want: Done, built: "road"},
		{name: "second", road: can(2, 10), fort: can(0, 1), money: 10, want: Done, built: "fort"},
		{name: "all there", road: can(3, 10), fort: can(1, 1), money: 10, want: NothingToDo},
		{name: "waits for money", road: can(1, 10), fort: can(0, 1), money: 9, want: NoStock},
		{name: "waits for the reserve", road: can(1, 10), fort: can(0, 1), money: 10, reserve: 1, want: Reserved},
		{name: "passes over", road: economy.Prospect{}, fort: can(0, 1), money: 10, want: Done, built: "fort"},
		{name: "nothing else", road: economy.Prospect{}, fort: can(1, 1), money: 10, want: NoSite},
		{
			name: "refused", road: can(1, 10), money: 10, want: NotPossible,
			change: func(f *fake) { f.result = kernel.InvalidTarget },
		},
		{name: "insolvent", road: can(1, 10), want: Insolvent, change: func(f *fake) { f.stage = economy.Insolvent }},
		{name: "lost", want: ProvinceLost, change: func(f *fake) { f.tenure = Lost }},
		{name: "occupied", want: Occupied, change: func(f *fake) { f.tenure = Taken }},
		{
			name: "at work", road: can(1, 10), money: 10, want: NothingToDo,
			change: func(f *fake) { f.backlog = economy.Backlog{Length: 1, Paid: true} },
		},
		{
			name: "at rest", road: can(1, 10), money: 10, want: Insolvent,
			change: func(f *fake) { f.backlog, f.stage = economy.Backlog{Length: 1, Paid: true}, economy.Insolvent },
		},
		{
			name: "the queue waits", road: can(1, 10), money: 10, want: NoStock,
			change: func(f *fake) { f.backlog = economy.Backlog{Length: 1, Cost: cost(11)} },
		},
		{
			name: "the queue waits for the reserve", road: can(1, 10), money: 10, reserve: 5, want: Reserved,
			change: func(f *fake) { f.backlog = economy.Backlog{Length: 1, Ruled: true, Cost: cost(10)} },
		},
		{
			name: "the player is not bound", road: can(1, 10), money: 10, reserve: 5, want: NothingToDo,
			change: func(f *fake) { f.backlog = economy.Backlog{Length: 1, Cost: cost(10)} },
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, _ := newBook(t)
			f, minute := newFake(), kernel.Tick(0)
			f.stock[1][economy.Money] = c.money
			f.prospects = map[string]economy.Prospect{"road": c.road, "fort": c.fort}
			b.SetReserve(1, economy.Money, c.reserve)
			b.Put(1, 0, true, &Build{Province: 1, Steps: [MaxSteps]Step{{"road", "", 2}, {"fort", "", 1}}})
			if c.change != nil {
				c.change(f)
			}
			var want []string
			if c.built != "" {
				want = []string{c.built}
			}
			if e := f.step(t, b, &minute); e.Outcome != c.want || !slices.Equal(f.built, want) {
				t.Errorf("outcome %d, built %v", e.Outcome, f.built)
			}
		})
	}
	if r := (&Build{}); len(r.Used()) != 0 {
		t.Error("an empty rule has steps")
	}
	full := &Build{Province: 1}
	for i := range full.Steps {
		full.Steps[i] = Step{"road", "", uint8(i + 1)} //nolint:gosec // Small.
	}
	if len(full.Used()) != MaxSteps || !full.Valid() {
		t.Error("a full rule is refused")
	}
}
