package economy

import (
	"errors"
	"math"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// broke returns Venice bankrupt with a debt and without goods and money.
func broke(t *testing.T, debt kernel.Quantity) (*game, world.NationID) {
	t.Helper()
	g := newGame(t, someSeed)
	venice, _ := g.home("venice")
	account := NationAccount(venice)
	for _, asset := range g.l.Assets() {
		if q := g.l.Balance(account, asset); q > 0 {
			reason := Loss
			if asset == Money {
				reason = Upkeep
			}
			if err := g.l.Move(Transfer{account, Outside, asset, q, reason}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// It borrows and spends that.
	for _, move := range []Transfer{{Outside, account, Money, debt, Borrowing}, {account, Outside, Money, debt, Upkeep}} {
		if err := g.l.Move(move); err != nil {
			t.Fatal(err)
		}
	}
	n := g.e.nation(venice)
	n.debt, n.bankrupt, n.insolventSince = debt, true, 1
	g.check()
	return g, venice
}

func flat(price int64) func(Asset) int64 { return func(Asset) int64 { return price } }

func TestLiquidate(t *testing.T) {
	const one = kernel.One
	type stock map[Asset]kernel.Quantity
	for name, tt := range map[string]struct {
		debt  kernel.Quantity
		has   stock
		price func(Asset) int64
		saved bool
		left  stock
	}{
		"exactly enough":            {5000, stock{"iron": 5 * one}, flat(1000), true, stock{}},
		"only as much as needed":    {4001, stock{"iron": 9 * one, "wool": 9 * one}, flat(1000), true, stock{"iron": 4 * one, "wool": 9 * one}},
		"in the order of the keys":  {12_000, stock{"iron": 9 * one, "wool": 9 * one}, flat(1000), true, stock{"wool": 6 * one}},
		"food goes last":            {12_000, stock{"grain": 9 * one, "wool": 9 * one}, flat(1000), true, stock{"grain": 6 * one}},
		"one too few":               {5001, stock{"iron": 5 * one}, flat(1000), false, stock{}},
		"parts of a unit are not":   {500, stock{"iron": one - 1}, flat(1000), false, stock{"iron": one - 1}},
		"money first":               {5000, stock{Money: 3000, "iron": 5 * one}, flat(1000), true, stock{"iron": 3 * one}},
		"money alone":               {5000, stock{Money: 7000, "iron": one}, flat(1000), true, stock{Money: 2000, "iron": one}},
		"nobody gains from a price": {1, stock{"iron": 5 * one}, flat(1000), true, stock{"iron": 4 * one}},
		"without a price":           {5000, stock{"iron": 5 * one}, flat(0), false, stock{"iron": 5 * one}},
		"a price beyond all":        {5000, stock{"iron": 5 * one}, flat(math.MaxInt64), true, stock{"iron": 4 * one}},
		"nothing to sell":           {5000, stock{}, flat(1000), false, stock{}},
	} {
		t.Run(name, func(t *testing.T) {
			g, venice := broke(t, tt.debt)
			for asset, q := range tt.has {
				g.give(venice, asset, q)
			}
			if list := g.e.Bankrupts(); len(list) != 1 || list[0] != venice {
				t.Fatalf("bankrupt: %v", list)
			}
			revision := g.e.Revision()
			saved, err := g.e.Liquidate(g.l, venice, tt.price)
			if err != nil || saved != tt.saved || g.e.Revision() == revision {
				t.Errorf("Liquidate() = %t, %v", saved, err)
			}
			for _, asset := range g.l.Assets() {
				if q := g.has(venice, asset); q != tt.left[asset] {
					t.Errorf("%s: %d is left, want %d", asset, q, tt.left[asset])
				}
			}
			f := g.e.Finances(g.l, venice)
			if saved && (f.Stage != Solvent || f.InsolventSince != 0 || f.Treasury < 0) || !saved && (f.Stage != Bankrupt || f.Treasury >= 0) {
				t.Errorf("finances %+v", f)
			}
			g.check()
		})
	}
}

func TestLiquidateRefuses(t *testing.T) {
	g, _ := broke(t, 5000)
	france, _ := g.home("france")
	for _, id := range []world.NationID{france, 999} {
		if _, err := g.e.Liquidate(g.l, id, flat(1)); !errors.Is(err, ErrState) {
			t.Errorf("nation %d: %v", id, err)
		}
	}
}

// A closed economy owes nothing, does nothing and stays closed.
func TestClose(t *testing.T) {
	g, venice := broke(t, 5000)
	g.give(venice, "iron", 7*kernel.One)
	if err := g.e.Close(venice); err != nil {
		t.Fatal(err)
	}
	g.check()
	if g.e.Has(venice) || g.e.Finances(g.l, venice) != (Finances{}) || len(g.e.Bankrupts()) != 0 || g.e.writtenOff != 5000 {
		t.Errorf("written off %d", g.e.writtenOff)
	}
	g.run()
	g.govern(goodName)
	if g.has(venice, "iron") != 7*kernel.One {
		t.Error("its goods are gone")
	}
	for _, id := range []world.NationID{venice, 999} {
		if err := g.e.Close(id); !errors.Is(err, ErrState) {
			t.Errorf("close nation %d: %v", id, err)
		}
	}
	france, _ := g.home("france")
	g.e.nation(france).debt = math.MaxInt64
	if g.e.Close(france) == nil {
		t.Error("debts beyond all numbers")
	}
}

// A ledger from before there was liquidation has fewer reasons.
func TestReadsLedgerWithFewerReasons(t *testing.T) {
	g := newGame(t, someSeed)
	data, err := g.l.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	const word = 8
	assets := len(g.l.assets)
	start, end := word*(2+oldReasons*assets), word*(2+reasonCount*assets)
	old := append(append([]byte{}, data[:start]...), data[end:]...)
	old[2*word-1] = byte(oldReasons)
	again := NewLedger(g.w.Content())
	if err := again.UnmarshalBinary(old); err != nil {
		t.Fatal(err)
	}
	if now, err := again.MarshalBinary(); err != nil || string(now) != string(data) {
		t.Errorf("the ledger differs, %v", err)
	}
	old[2*word-1] = byte(oldReasons - 1)
	if err := again.UnmarshalBinary(old); !errors.Is(err, ErrEncoding) {
		t.Errorf("read with still fewer reasons: %v", err)
	}
}
