package trade

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

func TestWhatStandingOrdersKnow(t *testing.T) {
	g := newGame(t)
	a, b, c := g.x.nations[0], g.x.nations[1], g.x.nations[2]
	g.post(1, a, Sell, 5, 100, c) // B does not see it.
	g.post(2, a, Sell, 7, 100)
	g.post(3, b, Buy, 4, 200)
	if g.x.Issued(a) != 3 || g.x.Issued(b) != 2 || g.x.Issued(0) != 0 {
		t.Errorf("issued %d and %d", g.x.Issued(a), g.x.Issued(b))
	}
	most := g.x.rules.perNation
	if g.x.FreeOffers(a) != most-2 || g.x.FreeOffers(b) != most-1 || g.x.FreeOffers(c) != most {
		t.Error("the free offers are wrong")
	}
	for _, offer := range []struct {
		serial uint64
		left   kernel.Quantity
	}{{1, 5000}, {2, 7000}, {3, 0}, {9, 0}, {0, 0}} { // The third is that of B.
		if left, ok := g.x.Left(a, offer.serial); left != offer.left || ok != (offer.left > 0) {
			t.Errorf("offer %d: %d left", offer.serial, left)
		}
	}
	if g.try(3, a, Sell, "wool", 3, 100) != kernel.Accepted || g.try(3, b, Buy, "wool", 3, 200) != kernel.Accepted {
		t.Fatal("refused")
	}
	g.post(3, c, Sell, 1, 100)
	g.run(minute)
	want := []economy.Amount{{Asset: "grain", Amount: 4000}, {Asset: "wool", Amount: 3000}}
	if got := g.x.Arriving(b); !slices.Equal(got, want) || g.x.Arriving(a) != nil {
		t.Errorf("arriving %v and %v", got, g.x.Arriving(a))
	}
	left := kernel.Quantity(0)
	for serial := range g.x.Issued(a) {
		q, _ := g.x.Left(a, serial+1)
		left += q
	}
	if left >= 12_000 {
		t.Errorf("%d are left after the trade", left)
	}
}
