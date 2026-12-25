package trade

import (
	"errors"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"unsafe"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// conquer gives provinces to a nation. The world has no way to do that yet, so the test reaches into it.
func conquer(w *world.World, owner world.NationID, ids ...world.ProvinceID) {
	field := reflect.ValueOf(w).Elem().FieldByName("provinces").FieldByName("rows")
	rows := unsafe.Slice((*world.Province)(field.UnsafePointer()), field.Len()) //nolint:gosec // See above.
	for _, id := range ids {
		rows[id-1].Owner = owner
	}
}

// busy returns a market with something of everything.
func busy(t *testing.T) *game {
	t.Helper()
	g := newGame(t)
	g.post(1, 1, Sell, 9, 100)
	g.post(1, 2, Buy, 4, 1000)
	g.post(1, 3, Buy, 2, 50, 1, 4)
	g.try(1, 4, Sell, "wool", 2, 50)
	g.try(1, 5, Buy, "wool", 1, 90)
	g.x.SetTariff(1, 2, percent(3))
	if _, err := g.x.SetEmbargo(g.Relations, 1, 6, 7, true); err != nil {
		t.Fatal(err)
	}
	g.run(minute)
	if len(g.x.offers) != 3 || len(g.x.shipments) != 2 || len(g.x.prices) != 2 {
		t.Fatalf("%d offers, %d shipments, %d prices", len(g.x.offers), len(g.x.shipments), len(g.x.prices))
	}
	return g
}

func (g *game) save() []byte {
	g.Helper()
	loop, err := kernel.NewLoop([]byte("a seed of 16 or more bytes"), g.x)
	if err != nil {
		g.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		g.Fatal(err)
	}
	return data
}

func (g *game) restore(data []byte) (*Market, error) {
	g.Helper()
	x, err := New(g.World)
	if err != nil {
		g.Fatal(err)
	}
	if _, err := kernel.DecodeState(data, x); err != nil {
		return nil, err
	}
	return x, x.Validate(g.World, g.Ledger)
}

func TestSavedMarketCarriesOn(t *testing.T) {
	g := busy(t)
	data := g.save()
	x, err := g.restore(data)
	if err != nil {
		t.Fatal(err)
	}
	if string((&game{TB: t, Match: g.Match, x: x}).save()) != string(data) {
		t.Error("the restored market differs")
	}
}

func TestValidateRefuses(t *testing.T) {
	for name, damage := range map[string]func(*game){
		"last offer out of range":    func(g *game) { g.x.lastOffer = lastEscrow + 1 },
		"offer not given out":        func(g *game) { g.x.lastOffer = 1 },
		"offers out of order":        func(g *game) { g.x.offers[1].id = g.x.offers[0].id },
		"offer of nobody":            func(g *game) { g.x.offers[0].nation = 99 },
		"too many offers":            func(g *game) { g.x.rules.perNation = 0 },
		"offer of nothing":           func(g *game) { g.x.offers[0].units = 0 },
		"offer that overflows":       func(g *game) { g.x.offers[0].units = math.MaxInt64 / 1000 },
		"offer without a side":       func(g *game) { g.x.offers[0].side = 0 },
		"offer of an unknown good":   func(g *game) { g.x.offers[0].good = "sand" },
		"offer before the match":     func(g *game) { g.x.offers[0].period = -1 },
		"partner that is missing":    func(g *game) { g.x.offers[1].partners[1] = 99 },
		"partners out of order":      func(g *game) { g.x.offers[1].partners[0] = 5 },
		"partner of itself":          func(g *game) { g.x.offers[1].partners[1] = 3 },
		"no numbers":                 func(g *game) { g.x.offers[0].serials = nil },
		"number for a stranger":      func(g *game) { g.x.offers[1].serials[9] = 1 },
		"no number for a partner":    func(g *game) { g.x.offers[1].serials[0] = 0 },
		"number not given out":       func(g *game) { g.x.issued[0] = 1 },
		"number given twice":         func(g *game) { g.x.offers[1].serials[0] = 1 },
		"embargo on itself":          func(g *game) { g.x.policy(1, 1).changed = 1 },
		"tariff that is too high":    func(g *game) { g.x.policy(0, 1).tariff = 51 },
		"tariff that is not set":     func(g *game) { g.x.policy(0, 1).set = false },
		"embargo before the match":   func(g *game) { g.x.policy(0, 1).changed = -1 },
		"embargo from nowhere":       func(g *game) { g.x.policy(0, 1).closed = true },
		"shipments out of order":     func(g *game) { g.x.shipments[1].id = g.x.shipments[0].id },
		"shipment not given out":     func(g *game) { g.x.lastShipment = 1 },
		"shipment of nobody":         func(g *game) { g.x.shipments[0].buyer = 99 },
		"shipment to itself":         func(g *game) { g.x.shipments[0].buyer = g.x.shipments[0].seller },
		"shipment of nothing":        func(g *game) { g.x.shipments[0].good = economy.Money },
		"shipment too small":         func(g *game) { g.x.shipments[0].units = 0 },
		"shipment too large":         func(g *game) { g.x.shipments[0].units = math.MaxInt64 },
		"shipment from nowhere":      func(g *game) { g.x.shipments[0].from = 0 },
		"shipment to the sea":        func(g *game) { g.x.shipments[0].to = seaZone(g.World) },
		"shipment before the match":  func(g *game) { g.x.shipments[0].departed = -300 },
		"shipment that is late":      func(g *game) { g.x.shipments[0].due++ },
		"price of an unknown good":   func(g *game) { g.x.prices[0].good = "sand" },
		"price before the match":     func(g *game) { g.x.prices[0].hour = -1 },
		"price of nothing":           func(g *game) { g.x.prices[0].units = 0 },
		"price below zero":           func(g *game) { g.x.prices[0].value = -1 },
		"prices out of order":        func(g *game) { g.x.prices[1] = g.x.prices[0] },
		"offer with too little":      func(g *game) { g.x.offers[0].units++ },
		"offer without its escrow":   func(g *game) { g.x.lastOffer++; g.x.offers[2].id++ },
		"escrow without an offer":    func(g *game) { g.x.offers = g.x.offers[:2] },
		"offer that nothing covers":  func(g *game) { spend(g, g.x.offers[2].account()) },
		"shipment with too little":   func(g *game) { g.x.shipments[1].units++ },
		"cargo without a shipment":   func(g *game) { g.x.shipments = g.x.shipments[:1] },
		"shipment without its cargo": func(g *game) { spend(g, g.x.shipments[1].account()) },
		"something else in a cargo": func(g *game) {
			if err := g.Ledger.Move(economy.Transfer{
				From: economy.NationAccount(1), To: economy.CargoAccount(1), Asset: "wool", Amount: 1, Reason: economy.Shipment,
			}); err != nil {
				t.Error(err)
			}
		},
	} {
		g := busy(t)
		damage(g)
		if err := g.x.Validate(g.World, g.Ledger); !errors.Is(err, ErrState) {
			t.Errorf("%s: %v, want ErrState", name, err)
		}
	}
}

func seaZone(w *world.World) world.ProvinceID {
	for p := range w.Provinces() {
		if p.Sea {
			return p.ID
		}
	}
	return 0
}

// spend empties an account.
func spend(g *game, a economy.Account) {
	g.Helper()
	for asset, q := range g.Ledger.Balances(a) {
		if err := g.Ledger.Move(economy.Transfer{From: a, To: economy.NationAccount(1), Asset: asset, Amount: q, Reason: economy.Capture}); err != nil {
			g.Fatal(err)
		}
		return
	}
}

// A state that breaks its rules must stop the match, not go on.
func TestBrokenStateGivesErrors(t *testing.T) {
	steal := func(g *game) {
		for i := range g.x.offers {
			spend(g, g.x.offers[i].account())
		}
	}
	for name, tt := range map[string]struct {
		damage func(*game)
		act    func(*game) error
	}{
		"cancel": {steal, func(g *game) error { _, err := g.x.Cancel(g.Ledger, 1, 1); return err }},
		"match": {func(g *game) {
			g.post(301, 2, Buy, 4, 1000)
			spend(g, g.x.offers[0].account())
		}, func(g *game) error { return g.x.Run(g.Match, 2*minute) }},
		"arrival": {func(g *game) { spend(g, g.x.shipments[0].account()) }, func(g *game) error { return g.x.Run(g.Match, 5000*minute) }},
		"withdraw": {steal, func(g *game) error {
			return g.x.withdraw(g.Match, make([]world.ProvinceID, len(g.x.nations)))
		}},
		"no more shipments": {func(g *game) { g.x.lastShipment = math.MaxUint32; g.post(301, 2, Buy, 4, 1000) }, func(g *game) error {
			return g.x.Run(g.Match, 2*minute)
		}},
		"too much bonus": {func(g *game) {
			g.TariffIncome = func(world.NationID) int64 { return math.MaxInt64 }
			g.post(301, 1, Sell, 1000, 100_000)
			g.post(301, 2, Buy, 1000, 1_000_000)
		}, func(g *game) error { return g.x.Run(g.Match, 2*minute) }},
		"withdraw in a run": {func(g *game) {
			steal(g)
			g.World = emptyWorld(t)
		}, func(g *game) error { return g.x.Run(g.Match, 2*minute) }},
		"relations of other nations": {func(g *game) { g.x.nations[len(g.x.nations)-1] = 99 }, func(g *game) error {
			_, err := g.x.SetEmbargo(g.Relations, 1, 1, 99, true)
			return err
		}},
	} {
		g := busy(t)
		tt.damage(g)
		if err := tt.act(g); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func emptyWorld(t *testing.T) *world.World {
	w, err := world.New(load(), []string{"england", "france", "venice"})
	if err != nil {
		t.Fatal(err)
	}
	for n := range w.Nations() {
		for p := range w.Provinces() {
			if p.Owner == n.ID {
				conquer(w, 0, p.ID)
			}
		}
	}
	return w
}

// Damage must give an error or a market that can run, and never a panic.
func TestDamagedDataDoesNotPanic(t *testing.T) {
	g := busy(t)
	data := g.save()
	random := rand.New(rand.NewPCG(4, 11)) //nolint:gosec // A repeatable test.
	refused := 0
	for range 500 {
		damaged := append([]byte(nil), data...)
		damaged[random.IntN(len(damaged))] = byte(random.IntN(256)) //nolint:gosec // A byte.
		if _, err := g.restore(damaged); err != nil {
			if !errors.Is(err, kernel.ErrEncoding) && !errors.Is(err, ErrState) {
				t.Fatalf("damage gave %v", err)
			}
			refused++
		}
	}
	if refused < 200 {
		t.Errorf("only %d of 500 damaged markets were refused", refused)
	}
}
