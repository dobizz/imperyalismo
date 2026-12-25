package economy

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func (g *game) order(nation world.NationID, id world.ProvinceID, key string, good Asset) kernel.Result {
	g.Helper()
	result, err := g.e.QueueBuilding(g.w, g.l, nation, id, key, good)
	if err != nil {
		g.Fatal(err)
	}
	g.check()
	return result
}

func (g *game) queue(nation world.NationID, id world.ProvinceID, key string, good Asset) {
	g.Helper()
	if result := g.order(nation, id, key, good); result != kernel.Accepted {
		g.Fatalf("%s for %q: result %d", key, good, result)
	}
}

func (g *game) cancel(id world.ProvinceID, entry uint32) {
	g.Helper()
	if err := g.e.CancelBuilding(g.l, id, entry); err != nil {
		g.Fatal(err)
	}
	g.check()
}

func (g *game) ids(id world.ProvinceID) []uint32 {
	var ids []uint32
	for _, w := range g.e.Queue(id) {
		ids = append(ids, w.ID)
	}
	return ids
}

// The first half of the check of task P4-08: a queue waits for resources and then continues.
func TestQueueWaitsForResources(t *testing.T) {
	g := newLab(t)
	g.withoutUpkeep()
	nation, capital := g.home("ming_china")
	g.queue(nation, capital, "logging_camp", "") // 50 ducats, 15 ticks.
	g.queue(nation, capital, "grain_farm", "")   // 80 ducats and 5 timber, 20 ticks.
	for range 5 {
		g.run()
	}
	if q := g.e.Queue(capital); q[0].Paid || q[0].Done != 0 {
		t.Fatalf("work without money: %+v", q[0])
	}
	g.give(nation, Money, 130_000)
	for range 15 {
		if len(g.e.Buildings(capital)) != 0 {
			t.Fatal("finished too early")
		}
		g.run()
	}
	if b := g.e.Buildings(capital); len(b) != 1 || b[0] != (Building{"logging_camp", "timber"}) {
		t.Fatalf("buildings = %v, want a logging camp", b)
	}
	if g.has(nation, Money) != 80_000 {
		t.Errorf("%d money left", g.has(nation, Money))
	}
	for range 5 { // Money alone does not start the farm, and none of it is set aside.
		g.run()
	}
	if q := g.e.Queue(capital); q[0].Paid || g.has(nation, Money) != 80_000 {
		t.Fatalf("the farm started without timber: %+v", q[0])
	}
	g.give(nation, "timber", 5000)
	g.run()
	if q := g.e.Queue(capital); !q[0].Paid || q[0].Done != 1 || q[0].Time != 20 || len(g.l.Accounts()) != 1 {
		t.Fatalf("the farm did not start: %+v", q[0])
	}
	for range 19 {
		g.run()
	}
	if len(g.e.Buildings(capital)) != 2 || len(g.e.Queue(capital)) != 0 || len(g.l.Accounts()) != 0 {
		t.Error("the farm is not finished")
	}
	if g.l.Flow(Construction, Money) != 130_000 || g.l.Flow(Construction, "timber") != 5000 {
		t.Error("the cost was not used up")
	}
}

// The second half: cancelling gives back the part of the cost for the work that is not done.
func TestCancelRefunds(t *testing.T) {
	for _, tt := range []struct {
		ticks         int
		money, timber kernel.Quantity
	}{
		{0, 80_000, 5000}, // Nothing was set aside.
		{1, 76_000, 4750},
		{7, 52_000, 3250},
		{19, 4000, 250},
	} {
		g := newLab(t)
		nation, capital := g.home("ming_china")
		g.give(nation, Money, 80_000)
		g.give(nation, "timber", 5000)
		g.queue(nation, capital, "grain_farm", "grain")
		for range tt.ticks {
			g.run()
		}
		g.cancel(capital, 1)
		if g.has(nation, Money) != tt.money || g.has(nation, "timber") != tt.timber || len(g.e.Queue(capital)) != 0 {
			t.Errorf("after %d ticks: %d money and %d timber back, want %d and %d",
				tt.ticks, g.has(nation, Money), g.has(nation, "timber"), tt.money, tt.timber)
		}
	}
}

func TestRefundIsRoundedDown(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	camp := &g.e.rules.buildings[g.kind("logging_camp")]
	camp.cost, camp.time = []amount{{Money, 100}, {"wool", 1}}, 3
	g.give(nation, Money, 100)
	g.give(nation, "wool", 1)
	g.queue(nation, capital, "logging_camp", "")
	g.run()
	g.cancel(capital, 1)
	if g.has(nation, Money) != 66 || g.has(nation, "wool") != 0 {
		t.Errorf("%d money and %d wool back, want 66 and 0", g.has(nation, Money), g.has(nation, "wool"))
	}
}

func TestReorder(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	g.give(nation, Money, 50_000)
	for range 3 {
		g.queue(nation, capital, "logging_camp", "")
	}
	g.run()
	for _, tt := range []struct {
		entry    uint32
		position int
		want     []uint32
	}{
		{1, 1, []uint32{2, 1, 3}},
		{1, math.MaxUint32, []uint32{2, 3, 1}},
		{3, 0, []uint32{3, 2, 1}},
		{2, 1, []uint32{3, 2, 1}},
	} {
		g.e.MoveInQueue(capital, tt.entry, tt.position)
		g.check()
		if got := g.ids(capital); !slices.Equal(got, tt.want) {
			t.Fatalf("moving %d to %d gives %v, want %v", tt.entry, tt.position, got, tt.want)
		}
	}
	g.run() // The front has no money, and the one with money waits for its turn.
	if q := g.e.Queue(capital); q[0].Done != 0 || !q[2].Paid || q[2].Done != 1 {
		t.Errorf("queue = %+v", q)
	}
	g.cancel(capital, 3)
	g.queue(nation, capital, "logging_camp", "")
	if got := g.ids(capital); !slices.Equal(got, []uint32{2, 1, 4}) {
		t.Errorf("queue = %v: an ID was used again", got)
	}
}

func TestQueueRefuses(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	songhai, desert := g.home("songhai")
	for _, tt := range []struct {
		nation world.NationID
		at     world.ProvinceID
		key    string
		good   Asset
		want   kernel.Result
	}{
		{nation, capital, "castle", "", kernel.Malformed},
		{nation, capital, "sawmill", "lumber", kernel.Malformed},
		{nation, capital, "grain_farm", "tea", kernel.Malformed},
		{nation, capital, "cash_crop_farm", "", kernel.Malformed},
		{songhai, desert, "port", "", kernel.InvalidTarget},
		{songhai, desert, "fishery", "", kernel.InvalidTarget},
	} {
		if got := g.order(tt.nation, tt.at, tt.key, tt.good); got != tt.want {
			t.Errorf("%s for %q: result %d, want %d", tt.key, tt.good, got, tt.want)
		}
	}
	for range g.e.rules.balance.slots {
		g.queue(nation, capital, "sawmill", "")
	}
	if got := g.order(nation, capital, "sawmill", ""); got != kernel.InvalidTarget {
		t.Errorf("a ninth building: result %d", got)
	}
	if g.e.Queue(0) != nil || g.e.Queued(nation, 0, 1) || g.e.Queued(nation, capital, 99) || g.e.Queued(songhai, capital, 1) {
		t.Error("something is queued that is not")
	}
}

// The answer for a hidden deposit must be the one for no deposit, or it would give the deposit away.
func TestHiddenDepositLooksLikeNone(t *testing.T) {
	g := newLab(t)
	results := map[bool]map[kernel.Result]int{true: {}, false: {}}
	hidden := map[world.ProvinceID]map[string]bool{}
	for d := range g.w.Deposits() {
		if d.Hidden {
			id := g.w.Tile(d.Hex).Province
			if hidden[id] == nil {
				hidden[id] = map[string]bool{}
			}
			hidden[id][d.Good] = true
		}
	}
	for p := range g.w.Provinces() {
		if !g.w.IsPlayer(p.Owner) {
			continue
		}
		for _, o := range g.e.rules.buildings[g.kind("mine")].options {
			good := o.outputs[0].asset
			results[hidden[p.ID][string(good)]][g.order(p.Owner, p.ID, "mine", good)]++
		}
	}
	if len(results[true]) != 1 || len(results[false]) != 1 || results[true][kernel.InvalidTarget] == 0 || results[false][kernel.InvalidTarget] == 0 {
		t.Errorf("results with and without a deposit: %v", results)
	}
}

func TestVisibleDepositHasRoomForOne(t *testing.T) {
	g := newLab(t)
	for d := range g.w.Deposits() {
		p, _ := g.w.Province(g.w.Tile(d.Hex).Province)
		if d.Good != "silk" || !g.w.IsPlayer(p.Owner) {
			continue
		}
		g.queue(p.Owner, p.ID, "cash_crop_farm", "silk")
		for more := 0; g.order(p.Owner, p.ID, "cash_crop_farm", "silk") == kernel.Accepted; more++ {
			if more > 5 {
				t.Fatal("no end of silk farms")
			}
		}
		return
	}
	t.Fatal("nobody has silk")
}

// A nation that lost a province gets back what it had set aside there.
func TestLostProvinceDropsTheQueue(t *testing.T) {
	for _, reorder := range []bool{false, true} {
		g := newLab(t)
		nation, capital := g.home("ming_china")
		venice, _ := g.home("venice")
		p := g.e.province(capital)
		g.give(venice, Money, 50_000)
		g.queue(nation, capital, "logging_camp", "")
		// Venice ordered it and lost the province after 3 of 15 ticks.
		p.builder = venice
		if err := g.e.setAside(g.l, venice, &p.queue[0]); err != nil {
			t.Fatal(err)
		}
		p.queue[0].done = 3
		g.check()
		if reorder { // The new owner may be faster than the economy tick.
			g.queue(nation, capital, "sawmill", "")
		} else {
			g.run()
		}
		if g.has(venice, Money) != 40_000 || len(g.e.Queue(capital)) != map[bool]int{false: 0, true: 1}[reorder] {
			t.Errorf("%d money back, queue %+v", g.has(venice, Money), g.e.Queue(capital))
		}
	}
}

func TestConstructionReportsABrokenLedger(t *testing.T) {
	for name, act := range map[string]func(*game, world.NationID, world.ProvinceID) error{
		"finish": func(g *game, _ world.NationID, id world.ProvinceID) error {
			g.e.province(id).queue[0].done = 14
			return g.e.Run(g.w, g.l, 300)
		},
		"cancel": func(g *game, _ world.NationID, id world.ProvinceID) error { return g.e.CancelBuilding(g.l, id, 1) },
		"lose": func(g *game, _ world.NationID, id world.ProvinceID) error {
			g.e.province(id).builder++
			return g.e.Run(g.w, g.l, 300)
		},
		"take": func(g *game, nation world.NationID, id world.ProvinceID) error {
			g.e.province(id).builder++
			_, err := g.e.QueueBuilding(g.w, g.l, nation, id, "sawmill", "")
			return err
		},
	} {
		g := newLab(t)
		nation, capital := g.home("ming_china")
		g.give(nation, Money, 50_000)
		g.queue(nation, capital, "logging_camp", "")
		g.run()
		mustMove(t, g.l, Transfer{ConstructionAccount(1), Outside, Money, 1, Construction})
		if err := g.e.Validate(g.w, g.l); !errors.Is(err, ErrState) {
			t.Errorf("%s: Validate() = %v", name, err)
		}
		if err := act(g, nation, capital); !errors.Is(err, ErrInsufficient) {
			t.Errorf("%s: %v, want ErrInsufficient", name, err)
		}
	}
	g := newLab(t)
	nation, capital := g.home("ming_china")
	g.give(nation, Money, 50_000)
	g.queue(nation, capital, "logging_camp", "")
	g.e.lastEscrow = math.MaxUint32
	if err := g.e.Run(g.w, g.l, 300); !errors.Is(err, ErrAccount) {
		t.Errorf("out of accounts: %v, want ErrAccount", err)
	}
}

func TestValidateConstructionAccounts(t *testing.T) {
	g := newLab(t)
	nation, capital := g.home("ming_china")
	g.give(nation, Money, 500_000)
	g.give(nation, "timber", 5000)
	g.queue(nation, capital, "grain_farm", "")
	g.run()
	p := g.e.province(capital)
	saved := p.queue[0]
	p.queue = append(p.queue, saved)
	p.queue[1].id, p.lastWork = 2, 2
	if err := g.e.Validate(g.w, g.l); !errors.Is(err, ErrState) {
		t.Errorf("one account for two: %v", err)
	}
	p.queue = nil
	if err := g.e.Validate(g.w, g.l); !errors.Is(err, ErrState) {
		t.Errorf("an account for nothing: %v", err)
	}
	p.queue = []work{saved}
	mustMove(t, g.l, Transfer{ConstructionAccount(1), Outside, "timber", 5000, Construction})
	if err := g.e.Validate(g.w, g.l); !errors.Is(err, ErrState) {
		t.Errorf("a part of the cost: %v", err)
	}
}

// TestRandomConstructionConserves gives random orders to all nations.
func TestRandomConstructionConserves(t *testing.T) {
	random := rand.New(rand.NewPCG(4, 8)) //nolint:gosec // A fixed seed repeats the test.
	g := newGame(t, someSeed)
	var owned []world.Province
	for p := range g.w.Provinces() {
		if g.w.IsPlayer(p.Owner) {
			owned = append(owned, p)
		}
	}
	accepted := 0
	for tick := range 600 {
		for range 5 {
			p := owned[random.IntN(len(owned))]
			queue := g.e.Queue(p.ID)
			rule := g.e.rules.buildings[random.IntN(len(g.e.rules.buildings))]
			switch action := random.IntN(4); {
			case action < 2:
				var good Asset
				if rule.extracts {
					good = rule.options[random.IntN(len(rule.options))].outputs[0].asset
				}
				if g.order(p.Owner, p.ID, rule.key, good) == kernel.Accepted {
					accepted++
				}
			case len(queue) == 0:
			case action == 2:
				g.e.MoveInQueue(p.ID, queue[random.IntN(len(queue))].ID, random.IntN(10))
			default:
				g.cancel(p.ID, queue[random.IntN(len(queue))].ID)
			}
		}
		if tick%3 == 0 {
			g.run()
		}
	}
	if accepted < 100 || g.l.Flow(Construction, Money) == 0 {
		t.Errorf("%d orders accepted", accepted)
	}
}
