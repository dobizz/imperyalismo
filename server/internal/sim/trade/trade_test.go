package trade

import (
	"cmp"
	"errors"
	"io/fs"
	"math/rand/v2"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func load(edits ...func(fstest.MapFS)) *content.Set {
	files := fstest.MapFS{}
	root, err := os.OpenRoot("../../../../content")
	if err != nil {
		panic(err)
	}
	defer func() { _ = root.Close() }()
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root.FS(), path)
		files[path] = &fstest.MapFile{Data: data}
		return err
	})
	if err != nil {
		panic(err)
	}
	for _, edit := range edits {
		edit(files)
	}
	set, err := content.Load(files)
	if err != nil {
		panic(err)
	}
	return set
}

// board is the world and the economy of all 24 nations. Trade changes neither, so the tests share it.
var board = sync.OnceValues(func() (*world.World, *economy.Economy) {
	set := load()
	var nations []string
	for key := range set.Playable() {
		nations = append(nations, key)
	}
	w, err := world.New(set, nations)
	if err != nil {
		panic(err)
	}
	e, err := economy.New(w)
	if err != nil {
		panic(err)
	}
	return w, e
})

// game is a match with only a market.
type game struct {
	testing.TB
	Match
	x *Market
}

const (
	minute = kernel.Tick(kernel.Economy)
	hour   = kernel.Tick(kernel.Governance)
	rich   = kernel.Quantity(1e12)
)

// newGame returns a market in which every nation has much money, grain and wool.
func newGame(tb testing.TB) *game {
	tb.Helper()
	w, e := board()
	g := newGameOn(tb, w, e)
	g.x.ways = shared
	return g
}

// newRichGame is newGame with nations that also have an average income, as from the start of a match.
func newRichGame(tb testing.TB) *game {
	tb.Helper()
	g := newGame(tb)
	var err error
	if g.Economy, err = economy.New(g.World); err != nil {
		tb.Fatal(err)
	}
	if err := g.Economy.Start(g.World, economy.NewLedger(g.World.Content()), 1000); err != nil { // Its goods do not matter.
		tb.Fatal(err)
	}
	return g
}

// shared holds the ways on the board that a test has asked for, because finding them takes most of the time.
// They depend only on the terrain. No test here runs in parallel with another.
var shared = ways{&world.Pathfinder{}, map[[2]world.ProvinceID]way{}}

func newGameOn(tb testing.TB, w *world.World, e *economy.Economy) *game {
	tb.Helper()
	g := &game{TB: tb}
	g.World, g.Economy, g.Ledger = w, e, economy.NewLedger(w.Content())
	var ids []world.NationID
	for n := range w.Nations() {
		ids = append(ids, n.ID)
		for _, asset := range []economy.Asset{economy.Money, "grain", "wool"} {
			g.give(n.ID, asset, rich)
		}
	}
	var err error
	if g.Relations, err = diplomacy.NewRelations(w.Content(), ids); err != nil {
		tb.Fatal(err)
	}
	if g.x, err = New(w); err != nil {
		tb.Fatal(err)
	}
	return g
}

func (g *game) give(id world.NationID, asset economy.Asset, q kernel.Quantity) {
	g.Helper()
	if err := g.Ledger.Move(economy.Transfer{
		From: economy.Outside, To: economy.NationAccount(id), Asset: asset, Amount: q, Reason: economy.Endowment,
	}); err != nil {
		g.Fatal(err)
	}
}

func (g *game) has(id world.NationID, asset economy.Asset) kernel.Quantity {
	return g.Ledger.Balance(economy.NationAccount(id), asset)
}

func (g *game) try(tick kernel.Tick, nation world.NationID, side Side, good economy.Asset, units, price int64, partners ...world.NationID) kernel.Result {
	g.Helper()
	result, err := g.x.Post(g.Match, tick, nation, Terms{side, good, quantity(units), price, partners})
	if err != nil {
		g.Fatal(err)
	}
	return result
}

func (g *game) post(tick kernel.Tick, nation world.NationID, side Side, units, price int64, partners ...world.NationID) {
	g.Helper()
	if result := g.try(tick, nation, side, "grain", units, price, partners...); result != kernel.Accepted {
		g.Fatalf("offer refused: %d", result)
	}
}

func (g *game) run(tick kernel.Tick) {
	g.Helper()
	if err := errors.Join(g.x.Run(g.Match, tick), g.Ledger.Check(), g.x.Validate(g.World, g.Ledger)); err != nil {
		g.Fatal(err)
	}
}

// bought returns the units of grain under way to a nation.
func (g *game) bought(id world.NationID) (units int64) {
	for _, s := range g.x.shipments {
		if s.buyer == id {
			units += s.units
		}
	}
	return units
}

func (g *game) sold(id world.NationID) (units int64) {
	for _, s := range g.x.shipments {
		if s.seller == id {
			units += s.units
		}
	}
	return units
}

func (g *game) tariffs(percent uint32) {
	for _, a := range g.x.nations {
		for _, b := range g.x.nations {
			if a != b {
				g.x.SetTariff(a, b, &percent)
			}
		}
	}
}

func percent(n uint32) *uint32 { return &n }

func TestTradePaysEverybody(t *testing.T) {
	g := newGame(t)
	g.post(5, 1, Sell, 10, 900)
	g.post(7, 2, Buy, 6, 1500)
	if g.has(1, "grain") != rich-10_000 || g.has(2, economy.Money) != rich-9000 {
		t.Fatal("nothing is set aside")
	}
	g.run(minute)
	// With the usual tariff of 10% the seller needs 1000, and halfway to 1500 is 1250.
	if got := g.has(1, economy.Money) - rich; got != 6*1250*9/10 {
		t.Errorf("the seller gets %d", got)
	}
	if got := rich - g.has(2, economy.Money); got != 6*1250*9/10 {
		t.Errorf("the buyer pays %d in all, because the tariff is its own", got)
	}
	if len(g.x.offers) != 1 || g.x.offers[0].units != 4 || len(g.x.shipments) != 1 {
		t.Fatalf("offers %+v, shipments %+v", g.x.offers, g.x.shipments)
	}
	due := g.x.shipments[0].due
	g.run(due - minute)
	if g.has(2, "grain") != rich {
		t.Error("the cargo is there too early")
	}
	g.run(due)
	if g.has(2, "grain") != rich+6000 || len(g.x.shipments) != 0 {
		t.Error("the cargo did not arrive")
	}
}

func TestPriorities(t *testing.T) {
	friend := func(a, b world.NationID) func(*game) {
		return func(g *game) {
			if err := g.Relations.Record(diplomacy.Alliance, a, b); err != nil {
				g.Fatal(err)
			}
		}
	}
	for _, tt := range []struct {
		name  string
		setup func(*game)
		// What nations 1, 2 and 3 have sold of the 12 that nation 4 buys.
		want [3]int64
	}{
		{"equal offers share in proportion", func(g *game) {
			g.post(1, 1, Sell, 12, 100)
			g.post(2, 2, Sell, 24, 100)
			g.post(300, 3, Sell, 12, 100)
		}, [3]int64{3, 6, 3}},
		{"the lower price first", func(g *game) {
			g.post(1, 1, Sell, 12, 100)
			g.post(1, 2, Sell, 8, 99)
		}, [3]int64{4, 8, 0}},
		{"the price includes the tariff", func(g *game) {
			g.x.SetTariff(4, 1, percent(0))
			g.x.SetTariff(4, 2, percent(50))
			g.post(1, 1, Sell, 12, 150)
			g.post(1, 2, Sell, 12, 100)
		}, [3]int64{12, 0, 0}},
		{"then the better relation", func(g *game) {
			friend(3, 4)(g)
			g.post(1, 1, Sell, 12, 100)
			g.post(1, 3, Sell, 12, 100)
		}, [3]int64{0, 0, 12}},
		{"then the older offer", func(g *game) {
			g.post(301, 1, Sell, 12, 100)
			g.post(300, 2, Sell, 12, 100)
		}, [3]int64{0, 12, 0}},
		{"the price beats the relation", func(g *game) {
			friend(3, 4)(g)
			g.post(1, 1, Sell, 12, 99)
			g.post(1, 3, Sell, 12, 100)
		}, [3]int64{12, 0, 0}},
		{"partners only", func(g *game) {
			g.post(1, 1, Sell, 12, 1, 2, 3)
			g.post(1, 2, Sell, 5, 100, 4)
		}, [3]int64{0, 5, 0}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := newGame(t)
			tt.setup(g)
			g.post(2, 4, Buy, 12, 1000)
			g.run(2 * minute)
			if got := [3]int64{g.sold(1), g.sold(2), g.sold(3)}; got != tt.want {
				t.Errorf("sold %v, want %v", got, tt.want)
			}
		})
	}
}

func TestHigherBidFirst(t *testing.T) {
	g := newGame(t)
	g.post(1, 1, Buy, 5, 1000)
	g.post(301, 2, Buy, 5, 1001)
	g.post(301, 3, Sell, 6, 10)
	g.post(301, 1, Sell, 5, 10, 4) // Never to itself.
	g.run(2 * minute)
	if g.bought(2) != 5 || g.bought(1) != 1 {
		t.Errorf("bought %d and %d", g.bought(1), g.bought(2))
	}
}

// The unit that cannot be shared goes to another nation in every minute.
func TestTheRestTakesTurns(t *testing.T) {
	winners := map[world.NationID]bool{}
	nations := kernel.Tick(0)
	for range newGame(t).World.Nations() {
		nations++
	}
	for n := range nations {
		g := newGame(t)
		for id := world.NationID(1); id <= 3; id++ {
			g.post(1, id, Sell, 1, 100)
		}
		g.post(1, 4, Buy, 1, 1000)
		g.run((n + 1) * minute)
		winners[g.x.shipments[0].seller] = true
	}
	if len(winners) != 3 {
		t.Errorf("only %v ever sold", winners)
	}
}

func TestTheSmallestTrades(t *testing.T) {
	g := newGame(t)
	g.post(1, 1, Sell, 1, 1)
	g.post(1, 2, Buy, 1, 1) // Not enough for the seller with a tariff.
	g.run(minute)
	if len(g.x.shipments) != 0 {
		t.Fatal("a seller got less than its limit")
	}
	g.x.SetTariff(2, 1, percent(0))
	g.run(2 * minute)
	if len(g.x.offers) != 0 || g.has(1, economy.Money) != rich+1 {
		t.Error("no trade at equal limits")
	}
}

func TestTheOtherRules(t *testing.T) {
	g := newRichGame(t)
	g.Closed = func(a, b world.NationID) bool { return a+b == 3 }
	g.Agreement = func(a, b world.NationID) bool { return a+b == 5 }
	income := int64(120)
	g.TariffIncome = func(world.NationID) int64 { return income }
	g.post(1, 1, Sell, 20, 950)
	g.post(1, 2, Buy, 20, 2000)
	g.run(minute)
	if len(g.x.shipments) != 0 {
		t.Fatal("trade in spite of a war")
	}
	g.post(301, 4, Buy, 20, 1000) // 950 is 1000 less the 5% of an agreement.
	g.run(2 * minute)
	if got := g.has(4, economy.Money) - rich; got != -20_000+1000+200 {
		t.Errorf("the importer has %d more, want its tariff and a fifth", got)
	}
	if g.has(1, economy.Money) != rich+19_000 || g.Ledger.Flow(economy.Taxation, economy.Money) != 200 {
		t.Error("the bonus is not new money")
	}
	income = 3 // Never less than the tariff.
	g.post(601, 1, Sell, 1, 950)
	g.post(601, 4, Buy, 1, 1000)
	g.run(3 * minute)
	if g.Ledger.Flow(economy.Taxation, economy.Money) != 200 {
		t.Error("a bonus for less than the tariff")
	}
	before := g.x.Revision()
	if g.x.Touch(); g.x.Revision() == before {
		t.Error("nobody will look again")
	}
}

// Two nations that work together can agree on any price and any tariff, and sell the same goods to each other
// for ever. That must not make more money than a small part of what the importer earns anyway.
func TestSellingToEachOtherMakesLittleMoney(t *testing.T) {
	g := newRichGame(t)
	g.TariffIncome = func(world.NationID) int64 { return 130 }
	g.x.SetTariff(2, 1, percent(50))
	made := func() kernel.Quantity { return g.Ledger.Flow(economy.Taxation, economy.Money) }
	// A minute of income, times the 30% of the technology, times the limit of 40%.
	most := g.Economy.Finances(g.Ledger, 2).Income * 30 * 40 / (100 * 100 * 60)
	if most <= 0 {
		t.Fatal("the importer earns nothing")
	}
	for i := range kernel.Tick(5) {
		before := made()
		// Several offers do not help either.
		for range 3 {
			g.post(i*minute+1, 1, Sell, 1, 10_000)
			g.post(i*minute+1, 2, Buy, 1, 1_000_000)
		}
		g.run((i + 1) * minute)
		if got := made() - before; got != most {
			t.Errorf("minute %d made %d, want the limit of %d", i+1, got, most)
		}
	}
}

func TestPostRefuses(t *testing.T) {
	g := newGame(t)
	for name, tt := range map[string]struct {
		terms Terms
		want  kernel.Result
	}{
		"no side":            {Terms{0, "grain", 1000, 1, nil}, kernel.Malformed},
		"another side":       {Terms{3, "grain", 1000, 1, nil}, kernel.Malformed},
		"money":              {Terms{Sell, economy.Money, 1000, 1, nil}, kernel.Malformed},
		"part of a unit":     {Terms{Sell, "grain", 1500, 1, nil}, kernel.Malformed},
		"nothing":            {Terms{Sell, "grain", 0, 1, nil}, kernel.Malformed},
		"too much":           {Terms{Sell, "grain", 100_001_000, 1, nil}, kernel.Malformed},
		"for free":           {Terms{Sell, "grain", 1000, 0, nil}, kernel.Malformed},
		"too dear":           {Terms{Sell, "grain", 1000, 10_000_001, nil}, kernel.Malformed},
		"to itself":          {Terms{Sell, "grain", 1000, 1, []world.NationID{2, 1}}, kernel.InvalidTarget},
		"to a missing one":   {Terms{Sell, "grain", 1000, 1, []world.NationID{99}}, kernel.InvalidTarget},
		"goods it has not":   {Terms{Sell, "silk", 1000, 1, nil}, kernel.NotAble},
		"the most of all":    {Terms{Buy, "silk", 100_000_000, 10_000_000, []world.NationID{3, 2, 3}}, kernel.Accepted},
		"money it lacks now": {Terms{Buy, "silk", 100_000_000, 10_000_000, nil}, kernel.NotAble},
	} {
		h := newGame(t)
		if strings.HasSuffix(name, "now") {
			h.try(1, 1, Buy, "silk", 1, 1)
		}
		if got, err := h.x.Post(h.Match, 1, 1, tt.terms); got != tt.want || err != nil {
			t.Errorf("%s: %d, %v, want %d", name, got, err, tt.want)
		}
		if tt.want == kernel.Accepted && !slices.Equal(h.x.offers[0].partners, []world.NationID{2, 3}) {
			t.Errorf("partners %v", h.x.offers[0].partners)
		}
	}
	for range 20 {
		g.post(1, 1, Sell, 1, 1)
	}
	if g.try(1, 1, Sell, "grain", 1, 1) != kernel.NotAble || g.try(1, 2, Sell, "grain", 1, 1) != kernel.Accepted {
		t.Error("the limit is not 20 for each nation")
	}
	g.x.lastOffer = lastEscrow
	if g.try(1, 2, Sell, "grain", 1, 1) != kernel.NotAble {
		t.Error("an offer took the escrow of a treaty")
	}
}

func TestCancel(t *testing.T) {
	g := newGame(t)
	g.post(1, 2, Sell, 3, 100, 3) // Nation 1 does not see it, and counts from 1.
	g.post(1, 1, Buy, 7, 100)
	if !g.x.Owns(1, 1) || g.x.Owns(1, 2) || g.x.Owns(1, 0) || g.x.Owns(2, 3) || g.x.Owns(99, 1) {
		t.Error("Owns is wrong")
	}
	if g.x.offers[1].serials[1] != 2 || g.x.offers[0].serials[0] != 0 {
		t.Errorf("numbers %v and %v", g.x.offers[0].serials, g.x.offers[1].serials)
	}
	for _, want := range []kernel.Result{kernel.Accepted, kernel.InvalidTarget} {
		if got, err := g.x.Cancel(g.Ledger, 1, 1); got != want || err != nil {
			t.Errorf("cancel: %d, %v, want %d", got, err, want)
		}
	}
	if g.has(1, economy.Money) != rich || len(g.x.offers) != 1 {
		t.Error("the money is not back")
	}
	g.run(minute)
}

func TestTariffsAndEmbargoes(t *testing.T) {
	g := newGame(t)
	if g.x.SetTariff(1, 1, nil) != kernel.InvalidTarget || g.x.SetTariff(1, 99, nil) != kernel.InvalidTarget ||
		g.x.SetTariff(1, 2, percent(51)) != kernel.Malformed || g.x.SetTariff(1, 2, percent(50)) != kernel.Accepted {
		t.Error("wrong results for tariffs")
	}
	if g.x.tariff(g.Match, 0, 1) != 50 || g.x.tariff(g.Match, 1, 0) != 10 {
		t.Error("the tariff is not that of the importer")
	}
	g.x.SetTariff(1, 2, nil)
	if g.x.tariff(g.Match, 0, 1) != 10 {
		t.Error("no way back to the usual tariff")
	}
	embargo := func(tick kernel.Tick, a, b world.NationID, closed bool, want kernel.Result) {
		t.Helper()
		if got, err := g.x.SetEmbargo(g.Relations, tick, a, b, closed); got != want || err != nil {
			t.Errorf("%d, %v, want %d", got, err, want)
		}
	}
	g.post(1, 1, Sell, 2, 1)
	g.post(1, 2, Buy, 1, 1000)
	g.run(minute)
	embargo(400, 1, 1, true, kernel.InvalidTarget)
	embargo(400, 1, 2, false, kernel.Accepted) // As it is.
	embargo(400, 1, 2, true, kernel.Accepted)
	if points, _ := g.Relations.Relation(1, 2); points != -25 {
		t.Errorf("relation %d", points)
	}
	embargo(401, 1, 2, true, kernel.Accepted)
	embargo(400+12*hour-1, 1, 2, false, kernel.NotAble)
	g.post(401, 2, Buy, 1, 1000)
	g.post(401, 1, Buy, 1, 1000)
	g.post(401, 2, Sell, 1, 1)
	due := g.x.shipments[0].due
	g.run(due)
	if g.has(2, "grain") != rich-1000+1000 || len(g.x.shipments) != 0 || len(g.x.offers) != 4 {
		t.Error("only cargo under way may arrive")
	}
	if len(g.x.Report(g.Match, 2).Offers) != 2 {
		t.Error("an offer that is closed to the nation is shown")
	}
	embargo(400+12*hour, 1, 2, false, kernel.Accepted)
	if points, _ := g.Relations.Relation(1, 2); points != -25 {
		t.Errorf("opening trade changed the relation to %d", points)
	}
	embargo(400+13*hour, 1, 2, true, kernel.NotAble) // Closing again waits too.
	g.run(due + minute)
	if len(g.x.shipments) != 2 {
		t.Error("trade is not open again")
	}
}

// ruined returns a match of three nations of its own, in which nation 1 has a navy that it cannot pay and an
// insolvent nation is bankrupt after an hour.
func ruined(t *testing.T) *game {
	t.Helper()
	set := load(func(files fstest.MapFS) {
		file := files["balance/economy.yaml"]
		file.Data = regexp.MustCompile(`(key: (bankruptcy_hours).*\n\s*value: )\d+`).
			ReplaceAll(file.Data, []byte("${1}1"))
	})
	w, err := world.New(set, []string{"england", "france", "venice"})
	if err != nil {
		t.Fatal(err)
	}
	for range 2000 {
		if _, err := w.AddUnit(1, "ships_of_the_line", world.Hex{}); err != nil {
			t.Fatal(err)
		}
	}
	e, err := economy.New(w)
	if err != nil {
		t.Fatal(err)
	}
	g := newGameOn(t, w, e)
	if err := e.Start(w, g.Ledger, 10_080); err != nil {
		t.Fatal(err)
	}
	return g
}

func (g *game) ruin(id world.NationID) {
	g.Helper()
	if err := g.Ledger.Move(economy.Transfer{
		From: economy.NationAccount(id), To: economy.Outside, Asset: economy.Money, Amount: g.has(id, economy.Money), Reason: economy.Upkeep,
	}); err != nil {
		g.Fatal(err)
	}
}

func TestNoBuyingInDefault(t *testing.T) {
	g := newRichGame(t)
	g.post(1, 1, Buy, 2, 1000)
	g.post(1, 1, Sell, 2, 1000)
	g.post(1, 2, Buy, 2, 900)
	money := g.has(1, economy.Money)
	failed := true
	g.InDefault = func(id world.NationID) bool { return failed && id == 1 }
	if g.try(2, 1, Buy, "grain", 1, 1) != kernel.NotAble || g.try(2, 1, Sell, "grain", 1, 5000) != kernel.Accepted {
		t.Error("a nation in default may only sell")
	}
	g.run(minute)
	for _, o := range g.x.offers {
		if o.nation == 1 && o.side == Buy {
			t.Error("the offer to buy is still open")
		}
	}
	if got := g.has(1, economy.Money) - money; got != 2000 || len(g.x.offers) != 3 {
		t.Errorf("%d came back, and %d offers are left", got, len(g.x.offers))
	}
	failed = false
	g.post(minute+1, 1, Buy, 1, 1)
}

func TestDebtsComeFirst(t *testing.T) {
	g := ruined(t)
	g.post(1, 1, Buy, 2, 1000)
	g.post(1, 1, Sell, 2, 1000)
	g.ruin(1)
	var tick kernel.Tick
	next := func() economy.Stage {
		t.Helper()
		if tick += minute; tick > 30*hour {
			t.Fatal("this takes too long")
		}
		if err := g.Economy.Run(g.World, g.Ledger, tick); err != nil {
			t.Fatal(err)
		}
		return g.Economy.Finances(g.Ledger, 1).Stage
	}
	for next() != economy.Insolvent {
		g.run(tick)
		if len(g.x.offers) != 2 {
			t.Fatal("a debt alone takes back an offer")
		}
	}
	g.run(tick)
	if len(g.x.offers) != 1 || g.x.offers[0].side != Sell || g.has(1, economy.Money) != 2000 {
		t.Errorf("offers %+v, money %d", g.x.offers, g.has(1, economy.Money))
	}
	if g.try(301, 1, Buy, "grain", 1, 1) != kernel.NotAble || g.try(301, 1, Sell, "grain", 1, 1) != kernel.Accepted {
		t.Error("a nation with a debt may only sell")
	}
	// What it has bought is lost once it is bankrupt.
	homes := g.x.homes(g.Match)
	g.x.shipments = []shipment{{
		id: 1, seller: 2, buyer: 1, good: "wool", units: 3, from: homes[1], to: homes[0],
		departed: tick, due: tick + g.x.travel(g.World, homes[1], homes[0]),
	}}
	g.x.lastShipment = 1
	if err := g.Ledger.Move(economy.Transfer{
		From: economy.NationAccount(2), To: economy.CargoAccount(1), Asset: "wool", Amount: 3000, Reason: economy.Shipment,
	}); err != nil {
		t.Fatal(err)
	}
	for stage := economy.Insolvent; stage != economy.Bankrupt; {
		stage = next()
	}
	wool := g.has(1, "wool")
	g.run(max(tick, g.x.shipments[0].due))
	if len(g.x.offers) != 0 || g.has(1, "wool") != wool || g.Ledger.Flow(economy.Loss, "wool") != 3000 {
		t.Error("a bankrupt nation still trades")
	}
	if g.try(1, 1, Sell, "grain", 1, 1) != kernel.NotAble {
		t.Error("a bankrupt nation posts an offer")
	}
}

func TestCaptureAndLose(t *testing.T) {
	g := newGame(t)
	for _, good := range []economy.Asset{"grain", "wool"} {
		g.try(1, 1, Sell, good, 4, 1)
		g.try(1, 2, Buy, good, 4, 1000)
	}
	g.run(minute)
	list := g.x.Cargoes(g.World, minute)
	if len(list) != 2 || list[0].Good != "grain" || list[1].Good != "wool" {
		t.Fatalf("cargoes %+v", list)
	}
	town := func(id world.NationID) world.Hex {
		n, _ := g.World.Nation(id)
		p, _ := g.World.Province(n.Capital)
		at, _ := g.World.Town(p.Town)
		return at.Hex
	}
	if list[0].Hex != town(1) || g.x.Cargoes(g.World, list[0].Due)[0].Hex != town(2) {
		t.Error("the way does not go from capital to capital")
	}
	last := town(1)
	for tick := minute; tick <= list[0].Due; tick += 25 {
		here := g.x.Cargoes(g.World, tick)[0].Hex
		if here.Distance(last) > 1 {
			t.Fatalf("cargo jumps %d hexes", here.Distance(last))
		}
		last = here
	}
	for _, err := range []error{
		g.x.Capture(g.Ledger, 0, 9, 3, true), g.x.Capture(g.Ledger, 0, 1, 99, true), g.x.Capture(g.Ledger, 0, 1, 2, true), g.x.Lose(g.Ledger, 9),
	} {
		if !errors.Is(err, ErrShipment) {
			t.Errorf("%v, want ErrShipment", err)
		}
	}
	if err := errors.Join(g.x.Capture(g.Ledger, 70, 1, 3, true), g.x.Lose(g.Ledger, 2)); err != nil {
		t.Fatal(err)
	}
	if g.has(3, "grain") != rich+4000 || g.Ledger.Flow(economy.Loss, "wool") != 4000 || len(g.x.shipments) != 0 {
		t.Error("the goods are not where they belong")
	}
	g.run(list[0].Due)
}

func TestWayBackTakesAsLong(t *testing.T) {
	g := newGame(t)
	g.x.ways = ways{} // None is known yet.
	homes := g.x.homes(g.Match)
	shortest, longest := kernel.Tick(1e9), kernel.Tick(0)
	for i, a := range homes {
		for _, b := range homes[:i] {
			there, back := g.x.travel(g.World, a, b), g.x.travel(g.World, b, a)
			if there != back || there%minute != 0 || there <= 0 {
				t.Errorf("%d ticks there and %d back", there, back)
			}
			shortest, longest = min(shortest, there), max(longest, there)
		}
	}
	t.Logf("cargo takes %d to %d minutes", shortest/minute, longest/minute)
	if longest > 6*hour {
		t.Error("cargo takes too long for a match of a week")
	}
	if g.x.travel(g.World, homes[0], homes[0]) != minute {
		t.Error("cargo within a town must take a minute")
	}
	if at := (way{make([]world.Hex, 1), []kernel.Tick{0}}).at(-5); at != (world.Hex{}) {
		t.Error("cargo that has not left is not at the start")
	}
}

// A nation that has lost its capital trades from the first of its provinces, and one without any not at all.
func TestHomes(t *testing.T) {
	g := ruined(t)
	n, _ := g.World.Nation(1)
	var own []world.ProvinceID
	for p := range g.World.Provinces() {
		if p.Owner == 1 && p.ID != n.Capital {
			own = append(own, p.ID)
		}
	}
	if got := g.x.homes(g.Match)[0]; got != n.Capital {
		t.Errorf("home %d, want the capital", got)
	}
	conquer(g.World, 2, n.Capital)
	if got := g.x.homes(g.Match)[0]; got != own[0] {
		t.Errorf("home %d, want %d", got, own[0])
	}
	g.post(1, 1, Sell, 1, 1)
	conquer(g.World, 2, own...)
	if got := g.x.homes(g.Match)[0]; got != 0 {
		t.Errorf("home %d of a nation without land", got)
	}
	g.run(minute)
	if len(g.x.offers) != 0 {
		t.Error("a nation without land still sells")
	}
}

func TestPrices(t *testing.T) {
	g := newGame(t)
	g.tariffs(0)
	sell := func(tick kernel.Tick, units, price int64, partners ...world.NationID) {
		g.post(tick-1, 1, Sell, units, price, partners...)
		g.post(tick-1, 2, Buy, units, price)
		g.run(tick)
	}
	sell(minute, 1, 100)
	sell(2*minute, 3, 201)
	sell(3*minute, 5, 900, 2) // Not open to everyone, so it does not count.
	sell(hour, 1, 100)
	sell(hour+minute, 1, 50)
	want := []Price{{"grain", 0, (100 + 603 + 100) / 5, 5000}, {"grain", hour, 50, 1000}}
	if got := g.x.Report(g.Match, 3).Prices; !slices.Equal(got, want) {
		t.Errorf("prices %+v, want %+v", got, want)
	}
	g.run(48 * hour)
	if got := g.x.Report(g.Match, 3).Prices; len(got) != 2 {
		t.Errorf("prices %+v after 48 hours", got)
	}
	before := g.x.Revision()
	g.run(48*hour + minute)
	if got := g.x.Report(g.Match, 3).Prices; !slices.Equal(got, want[1:]) || g.x.Revision() == before {
		t.Errorf("prices %+v, want only the second", got)
	}
}

// Goods are worth what they last traded for, but not more than a limit, so that friends cannot save each other for nothing.
func TestWorth(t *testing.T) {
	g := newGame(t)
	g.tariffs(0)
	reference := g.x.rules.references[slices.Index(g.x.rules.goods, "grain")]
	if reference <= 0 || g.x.Worth("grain") != reference || g.x.Worth("atlantis") != 0 {
		t.Fatalf("worth %d, reference %d", g.x.Worth("grain"), reference)
	}
	defer func() { // Whatever was paid.
		if g.x.Reference("grain") != reference || g.x.Reference(economy.Money) != 0 {
			t.Errorf("reference prices %d and %d", g.x.Reference("grain"), g.x.Reference(economy.Money))
		}
	}()
	at := kernel.Tick(0)
	trade := func(units, price int64, partners ...world.NationID) {
		g.post(at+minute-1, 1, Sell, units, price, partners...)
		g.post(at+minute-1, 2, Buy, units, price)
		g.run(at + minute)
		at += minute
	}
	trade(5, reference*2)
	trade(5, reference)
	if got, want := g.x.Worth("grain"), (reference*2+reference)/2; got != want {
		t.Errorf("worth %d, want the average %d", got, want)
	}
	at = hour
	trade(1, 1)
	trade(5, reference*2, 2) // Not open to everyone.
	if got := g.x.Worth("grain"); got != 1 {
		t.Errorf("worth %d, want the price of the last hour", got)
	}
	at = 2 * hour
	trade(1, reference*1000)
	if got, want := g.x.Worth("grain"), reference*3; got != want {
		t.Errorf("worth %d, want the limit %d", got, want)
	}
	if g.x.Worth("wool") != g.x.rules.references[slices.Index(g.x.rules.goods, "wool")] {
		t.Error("another good has its price")
	}
	g.run(100 * hour)
	if g.x.Worth("grain") != reference {
		t.Error("an old price is remembered")
	}
}

func TestReport(t *testing.T) {
	g := newGame(t)
	g.post(1, 1, Sell, 2, 700, 2, 3)
	g.post(1, 4, Sell, 3, 700)
	g.x.SetTariff(2, 1, percent(20))
	if _, err := g.x.SetEmbargo(g.Relations, 9, 2, 5, true); err != nil {
		t.Fatal(err)
	}
	if got := g.x.Report(g.Match, 99); got.Partners != nil {
		t.Errorf("a missing nation gets %+v", got)
	}
	own, partner, other := g.x.Report(g.Match, 1), g.x.Report(g.Match, 2), g.x.Report(g.Match, 5)
	if len(own.Offers) != 2 || !slices.Equal(own.Offers[0].Partners, []world.NationID{2, 3}) {
		t.Errorf("the owner sees %+v", own.Offers)
	}
	if len(partner.Offers) != 2 || partner.Offers[0].Partners != nil {
		t.Errorf("a partner sees %+v", partner.Offers)
	}
	if len(other.Offers) != 1 || other.Offers[0].Serial != 1 {
		t.Errorf("the others see %+v", other.Offers)
	}
	if got := (Partner{Nation: 1, Tariff: 20, TariffAbroad: 10}); partner.Partners[0] != got {
		t.Errorf("partner %+v", partner.Partners[0])
	}
	if got := (Partner{Nation: 5, Tariff: 10, TariffAbroad: 10, Embargo: true, Free: 9 + 12*hour}); partner.Partners[3] != got {
		t.Errorf("partner %+v", partner.Partners[3])
	}
	if p := other.Partners[1]; p.Nation != 2 || !p.EmbargoAbroad || p.Embargo || p.Free != 0 {
		t.Errorf("the other side sees %+v", p)
	}
	// Two shipments that arrive together from one nation are one entry.
	g.x.shipments = []shipment{{seller: 1, buyer: 2, good: "wool", units: 1, due: 5}, {seller: 1, buyer: 2, good: "wool", units: 2, due: 5}}
	if got := g.x.Report(g.Match, 2).Arrivals; !slices.Equal(got, []Arrival{{"wool", 3000, 1, 5}}) {
		t.Errorf("arrivals %+v", got)
	}
	if got := g.x.Report(g.Match, 1).Arrivals; got != nil {
		t.Errorf("the seller sees %+v", got)
	}
}

// draft is an offer of a random book.
type draft struct {
	tick     kernel.Tick
	nation   world.NationID
	side     Side
	good     economy.Asset
	units    int64
	price    int64
	partners []world.NationID
}

// outcome is everything about a market but the numbers that offers have.
type outcome struct {
	offers    []offer
	shipments []shipment
	prices    []record
	stocks    [][]kernel.Quantity
}

func (g *game) outcome() outcome {
	o := outcome{offers: slices.Clone(g.x.offers), shipments: slices.Clone(g.x.shipments), prices: slices.Clone(g.x.prices)}
	for i := range o.offers {
		o.offers[i].id, o.offers[i].serials = 0, nil
	}
	slices.SortFunc(o.offers, compareTerms)
	for _, id := range g.x.nations {
		o.stocks = append(o.stocks, []kernel.Quantity{g.has(id, economy.Money), g.has(id, "grain"), g.has(id, "wool")})
	}
	return o
}

func compareTerms(a, b offer) int {
	return cmp.Or(
		cmp.Compare(a.nation, b.nation), cmp.Compare(a.side, b.side), cmp.Compare(a.good, b.good), cmp.Compare(a.price, b.price),
		cmp.Compare(a.units, b.units), cmp.Compare(a.period, b.period), slices.Compare(a.partners, b.partners),
	)
}

func (o outcome) equal(p outcome) bool {
	return slices.EqualFunc(o.offers, p.offers, func(a, b offer) bool { return compareTerms(a, b) == 0 }) &&
		slices.Equal(o.shipments, p.shipments) && slices.Equal(o.prices, p.prices) &&
		slices.EqualFunc(o.stocks, p.stocks, slices.Equal[[]kernel.Quantity])
}

// This is the check of task P4-11: goods and money are conserved, nobody trades on worse terms than its own,
// nothing that could trade is left, and the order of arrival within a minute does not matter.
func TestRandomBooks(t *testing.T) {
	const books, minutes = 300, 4
	trades := 0
	for seed := range uint64(books) {
		random := rand.New(rand.NewPCG(seed, 11)) //nolint:gosec // A repeatable test.
		nations := 2 + random.IntN(23)
		anyNation := func() world.NationID { return world.NationID(1 + random.IntN(nations)) } //nolint:gosec // At most 24.
		size, prices := 1+random.Int64N(40), 1+random.Int64N(6)
		var drafts [minutes][]draft
		open := map[world.NationID]int{}
		for m := range drafts {
			for range random.IntN(3 * nations) {
				d := draft{
					tick: kernel.Tick(m)*minute + 1 + kernel.Tick(random.IntN(300)), nation: anyNation(), side: Side(1 + random.IntN(2)), //nolint:gosec // 1 or 2.
					good: []economy.Asset{"grain", "grain", "wool"}[random.IntN(3)], units: 1 + random.Int64N(size), price: 997 + random.Int64N(prices)*37,
				}
				if random.IntN(20) == 0 {
					d.units, d.price = 1+random.Int64N(100_000), 1+random.Int64N(100_000)
				}
				for random.IntN(3) == 0 {
					if p := anyNation(); p != d.nation {
						d.partners = append(d.partners, p)
					}
				}
				if open[d.nation]++; open[d.nation] <= 20 { // Or it would matter which offer comes first.
					drafts[m] = append(drafts[m], d)
				}
			}
		}
		var policies []func(*game)
		for range random.IntN(2 * nations) {
			a, b, tariff := anyNation(), anyNation(), uint32(random.IntN(51)) //nolint:gosec // Small.
			switch random.IntN(4) {
			case 0:
				policies = append(policies, func(g *game) {
					if _, err := g.x.SetEmbargo(g.Relations, 1, a, b, true); err != nil {
						g.Fatal(err)
					}
				})
			case 1:
				if a != b {
					policies = append(policies, func(g *game) {
						if err := g.Relations.Record(diplomacy.Gift, a, b); err != nil {
							g.Fatal(err)
						}
					})
				}
			default:
				policies = append(policies, func(g *game) { g.x.SetTariff(a, b, &tariff) })
			}
		}
		one, two := newGame(t), newGame(t)
		for _, g := range []*game{one, two} {
			for _, set := range policies {
				set(g)
			}
		}
		for m := range drafts {
			tick := kernel.Tick(m+1) * minute
			for _, g := range []*game{one, two} {
				for _, d := range drafts[m] {
					if got := g.try(d.tick, d.nation, d.side, d.good, d.units, d.price, d.partners...); got != kernel.Accepted {
						t.Fatalf("book %d: result %d", seed, got)
					}
				}
				g.playMinute(tick, seed)
				random.Shuffle(len(drafts[m]), func(i, j int) { drafts[m][i], drafts[m][j] = drafts[m][j], drafts[m][i] })
			}
			if !one.outcome().equal(two.outcome()) {
				t.Fatalf("book %d: the order of arrival matters in minute %d", seed, m)
			}
		}
		trades += len(one.x.shipments)
		one.run(10_000 * minute) // Everything has arrived.
		for _, asset := range []economy.Asset{"grain", "wool"} {
			sum := kernel.Quantity(0)
			for _, a := range one.Ledger.Accounts() {
				sum += one.Ledger.Balance(a, asset)
			}
			if want := rich * kernel.Quantity(len(one.x.nations)); sum != want || len(one.x.shipments) != 0 {
				t.Fatalf("book %d: %d of %s, want %d", seed, sum, asset, want)
			}
		}
	}
	t.Logf("%d shipments", trades)
	if trades < 10*books {
		t.Errorf("only %d shipments", trades)
	}
}

// playMinute runs the market once and checks what everybody got.
func (g *game) playMinute(tick kernel.Tick, seed uint64) {
	g.Helper()
	before, money := map[uint32]offer{}, map[world.NationID]kernel.Quantity{}
	for _, o := range g.x.offers {
		before[o.id] = o
	}
	for _, id := range g.x.nations {
		money[id] = g.has(id, economy.Money)
	}
	shipped := map[economy.Asset]int64{}
	for _, s := range g.x.shipments {
		if s.due > tick {
			shipped[s.good] -= s.units
		}
	}
	g.run(tick)
	left := map[uint32]int64{}
	for _, o := range g.x.offers {
		left[o.id] = o.units
	}
	for _, s := range g.x.shipments {
		shipped[s.good] += s.units
	}
	sold, bought := map[economy.Asset]int64{}, map[economy.Asset]int64{}
	for id, o := range before {
		units := o.units - left[id]
		if units < 0 {
			g.Fatalf("book %d: an offer has grown", seed)
		}
		if o.side == Sell {
			sold[o.good] += units
			money[o.nation] += kernel.Quantity(units * o.price) // The least that the seller may get.
		} else {
			bought[o.good] += units
		}
	}
	for good, units := range shipped {
		if units != sold[good] || units != bought[good] {
			g.Fatalf("book %d: %d of %s sold, %d bought and %d shipped", seed, sold[good], good, bought[good], units)
		}
	}
	for _, id := range g.x.nations {
		if g.has(id, economy.Money) < money[id] {
			g.Fatalf("book %d: nation %d got less than its limits", seed, id)
		}
	}
	for i := range g.x.offers {
		for j := range g.x.offers {
			buy, sell := &g.x.offers[i], &g.x.offers[j]
			a, _ := g.x.position(buy.nation)
			b, _ := g.x.position(sell.nation)
			if buy.side != Buy || sell.side != Sell || buy.good != sell.good || !g.x.open(g.Match, a, b) ||
				!buy.admits(sell.nation) || !sell.admits(buy.nation) {
				continue
			}
			if buy.price*(100-g.x.tariff(g.Match, a, b)) >= sell.price*100 {
				g.Fatalf("book %d: %+v and %+v could trade", seed, *buy, *sell)
			}
		}
	}
}

// All 24 nations have 20 offers for the same good, the worst that can happen.
func TestFullBooks(t *testing.T) {
	g := newGame(t)
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // A repeatable test.
	for i := range 480 {
		g.post(1, world.NationID(i%24+1), Side(i/24%2+1), 1+random.Int64N(1000), 1000*int64(1+i/24%2)) //nolint:gosec // Small.
	}
	g.playMinute(minute, 0)
	if len(g.x.offers) > 240 {
		t.Errorf("%d offers are left", len(g.x.offers))
	}
}

func TestNewChecksTheBalance(t *testing.T) {
	w, _ := board()
	for _, key := range []string{
		"market_offers_maximum", "market_quantity_maximum", "market_price_maximum", "market_history_hours", "tariff_maximum_percent",
		"tariff_default_percent", "tariff_agreement_percent", "embargo_change_hours", "cargo_speed_land", "cargo_speed_sea",
	} {
		set := load(func(files fstest.MapFS) {
			file := files["balance/economy.yaml"]
			file.Data = regexp.MustCompile(`(key: `+key+` .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}999999999999"))
		})
		if _, err := newRules(set); !errors.Is(err, ErrBalance) || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v", key, err)
		}
	}
	bad, err := world.New(load(func(files fstest.MapFS) {
		file := files["balance/economy.yaml"]
		file.Data = regexp.MustCompile(`- key: cargo_speed_sea .*\n\s*value: \d+`).ReplaceAll(file.Data, nil)
	}), []string{"venice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(bad); !errors.Is(err, ErrBalance) {
		t.Errorf("New() = %v", err)
	}
	if _, err := New(w); err != nil {
		t.Error(err)
	}
}

// What binds one nation to close its trade counts like its embargo, in both reports.
func TestBoundToClose(t *testing.T) {
	g := newGame(t)
	g.Closed = func(nation, partner world.NationID) bool { return nation == 1 && partner == 2 }
	g.post(1, 1, Sell, 2, 1)
	g.post(1, 2, Buy, 1, 1000)
	g.run(minute)
	if len(g.x.shipments) != 0 {
		t.Error("the two trade")
	}
	partner := func(nation, other world.NationID) Partner {
		for _, p := range g.x.Report(g.Match, nation).Partners {
			if p.Nation == other {
				return p
			}
		}
		t.Fatal("no such partner")
		return Partner{}
	}
	if p := partner(1, 2); !p.Embargo || p.EmbargoAbroad || p.Free != 0 {
		t.Errorf("the bound nation sees %+v", p)
	}
	if p := partner(2, 1); p.Embargo || !p.EmbargoAbroad {
		t.Errorf("the other sees %+v", p)
	}
}

// Trade leaves from the first province that is not occupied if the capital is, and from the first that the nation
// owns if every one is. A nation never trades from a town that it occupies.
func TestHomesUnderOccupation(t *testing.T) {
	g := ruined(t)
	n, _ := g.World.Nation(1)
	var own []world.ProvinceID
	for p := range g.World.Provinces() {
		if p.Owner == 1 {
			own = append(own, p.ID)
		}
	}
	occupy := func(ids ...world.ProvinceID) {
		t.Helper()
		for _, id := range ids {
			if err := g.World.Occupy(id, 2, 1); err != nil {
				t.Fatal(err)
			}
		}
	}
	others := slices.DeleteFunc(slices.Clone(own), func(id world.ProvinceID) bool { return id == n.Capital })
	occupy(n.Capital, others[0])
	if got := g.x.homes(g.Match)[0]; got != others[1] {
		t.Errorf("home %d, want %d", got, others[1])
	}
	occupy(others...)
	if got := g.x.homes(g.Match)[0]; got != own[0] {
		t.Errorf("home %d, want %d", got, own[0])
	}
}

// Nation 2 ends: what it had bought goes to nation 1, and what it had bought from nation 1 is there at once.
func TestInheritCargo(t *testing.T) {
	g := newGame(t)
	g.try(1, 1, Sell, "grain", 4, 1)
	g.try(1, 2, Buy, "grain", 4, 1000)
	g.try(1, 3, Sell, "wool", 5, 1)
	g.try(1, 2, Buy, "wool", 5, 1000)
	g.run(minute)
	if len(g.x.shipments) != 2 {
		t.Fatalf("shipments %+v", g.x.shipments)
	}
	grain, wool, revision := g.has(1, "grain"), g.has(1, "wool"), g.x.Revision()
	if err := errors.Join(g.x.Inherit(g.Ledger, 2, 1), g.Ledger.Check(), g.x.Validate(g.World, g.Ledger)); err != nil {
		t.Fatal(err)
	}
	if g.has(1, "grain") != grain+4000 || len(g.x.shipments) != 1 || g.x.shipments[0].buyer != 1 || g.x.Revision() == revision {
		t.Errorf("%d of grain, shipments %+v", g.has(1, "grain")-grain, g.x.shipments)
	}
	g.run(g.x.shipments[0].due)
	if g.has(1, "wool") != wool+5000 {
		t.Error("the wool did not arrive")
	}
}

func TestInheritCargoThatIsNotThere(t *testing.T) {
	g := newGame(t)
	g.try(1, 1, Sell, "grain", 4, 1)
	g.try(1, 2, Buy, "grain", 4, 1000)
	g.run(minute)
	spend(g, g.x.shipments[0].account())
	if g.x.Inherit(g.Ledger, 2, 1) == nil {
		t.Error("no error")
	}
}

// What two others set between them changes nothing that a third nation is told, now or in its answers.
func TestPoliciesBetweenOthersAreNotReported(t *testing.T) {
	g := newGame(t)
	g.x.SetTariff(1, 2, percent(20))
	g.x.SetTariff(3, 1, percent(30))
	before := g.x.Report(g.Match, 1)
	for _, pair := range [][2]world.NationID{{2, 3}, {3, 2}} {
		if got := g.x.SetTariff(pair[0], pair[1], percent(50)); got != kernel.Accepted {
			t.Fatal(got)
		}
		if got, err := g.x.SetEmbargo(g.Relations, 1, pair[0], pair[1], true); got != kernel.Accepted || err != nil {
			t.Fatal(got, err)
		}
	}
	if own := g.x.Report(g.Match, 2).Partners[1]; own.Nation != 3 || own.Tariff != 50 || own.TariffAbroad != 50 || !own.Embargo || !own.EmbargoAbroad {
		t.Fatalf("nation 2 reads %+v, so this tests nothing", own)
	}
	if after := g.x.Report(g.Match, 1); len(before.Partners) < 2 || !reflect.DeepEqual(before, after) {
		t.Errorf("nation 1 reads %+v, and %+v before", after.Partners, before.Partners)
	}
}

// Who owns or occupies the land on the way, and which ships are there, does not change how long cargo takes.
func TestTravelTimeIsOnlyTheTerrain(t *testing.T) {
	g := ruined(t)
	var ends []world.ProvinceID
	for n := range g.World.Nations() {
		if n.ID <= 3 {
			ends = append(ends, n.Capital)
		}
	}
	times := func() (list []kernel.Tick, course []world.Hex) {
		g.x.ways = ways{} // Nothing is remembered.
		for _, from := range ends {
			for _, to := range ends {
				list = append(list, g.x.travel(g.World, from, to))
			}
		}
		for _, w := range g.x.ways.known {
			course = append(course, w.hexes...) // In any order.
		}
		return list, course
	}
	before, course := times()
	for _, h := range course {
		kind := "pikemen"
		if g.World.Tile(h).Terrain.IsSea() {
			kind = "ships_of_the_line"
		}
		if _, err := g.World.AddUnit(2, kind, h); err != nil {
			t.Fatal(err)
		}
	}
	if after, _ := times(); !slices.Equal(before, after) {
		t.Errorf("with units on the way: %v ticks, before %v", after, before)
	}
	if err := g.World.Occupy(ends[0], 2, 1); err != nil {
		t.Fatal(err)
	}
	if after, _ := times(); !slices.Equal(before, after) {
		t.Errorf("with an occupied town: %v ticks, before %v", after, before)
	}
	for p := range g.World.Provinces() {
		conquer(g.World, 3, p.ID)
	}
	if after, _ := times(); !slices.Equal(before, after) {
		t.Errorf("with other owners: %v ticks, before %v", after, before)
	}
}

// What operators learn of the trades of a tick: who, what the seller got without the tariff, and what the goods were worth before
// anybody traded them in that tick.
func TestSales(t *testing.T) {
	g := newGame(t)
	reference := g.x.Reference("grain")
	if reference <= 0 {
		t.Fatal("grain has no reference price")
	}
	want := func(list ...Sale) {
		t.Helper()
		if got := g.x.Sales(); !slices.Equal(got, list) {
			t.Errorf("sales = %+v, want %+v", got, list)
		}
	}
	want()
	g.tariffs(10)
	g.post(1, 1, Sell, 5, 900)
	g.post(1, 2, Buy, 5, 1000)
	g.run(minute)
	want(Sale{Buyer: 2, Seller: 1, Paid: 4500, Worth: kernel.Quantity(5 * reference)})
	g.run(2 * minute)
	want()
	g.post(2*minute+1, 1, Sell, 1, 90, 2) // Now it has a market price. This one does not count for it.
	g.post(2*minute+1, 2, Buy, 1, 100)
	g.run(3 * minute)
	want(Sale{Buyer: 2, Seller: 1, Paid: 90, Worth: kernel.Quantity(g.x.Worth("grain"))})
	if g.x.Worth("grain") == reference {
		t.Error("the market has no price of its own")
	}
}
