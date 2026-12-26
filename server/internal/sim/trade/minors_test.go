package trade

import (
	"maps"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// newBazaar returns a market with two minor nations, of which nations 1 and 2 know the first.
func newBazaar(t *testing.T) (g *game, minor, other world.NationID) {
	t.Helper()
	g = newGame(t)
	minors := slices.Collect(g.World.Minors())
	minor, other = minors[0].ID, minors[1].ID
	g.Met = func(nation, m world.NationID) bool { return m == minor && nation <= 2 }
	return g, minor, other
}

func seesOffer(g *game, viewer, owner world.NationID) bool {
	return slices.ContainsFunc(g.x.Report(g.Match, viewer).Offers, func(o Offer) bool { return o.Nation == owner })
}

func TestOffersOfMinorNations(t *testing.T) {
	g, minor, other := newBazaar(t)
	traded := map[[2]world.NationID]kernel.Quantity{}
	g.Traded = func(buyer, seller world.NationID, value kernel.Quantity) {
		traded[[2]world.NationID{buyer, seller}] += value
	}
	g.post(1, minor, Sell, 5, 200)
	if !seesOffer(g, 1, minor) || seesOffer(g, 3, minor) || seesOffer(g, other, minor) || !seesOffer(g, minor, minor) {
		t.Error("the wrong nations see the offer")
	}
	partners := func(viewer world.NationID) bool {
		return slices.ContainsFunc(g.x.Report(g.Match, viewer).Partners, func(p Partner) bool { return p.Nation == minor })
	}
	if !partners(1) || partners(3) {
		t.Error("the wrong nations have it as a partner")
	}
	// The best price is that of a nation that does not know it, and the next that of another minor one.
	g.post(1, 3, Buy, 5, 900)
	g.post(1, other, Buy, 5, 800)
	g.post(1, 2, Buy, 5, 300)
	g.run(minute)
	if g.bought(3) != 0 || g.bought(other) != 0 || g.bought(2) != 5 || g.sold(minor) != 5 {
		t.Errorf("bought %d, %d and %d", g.bought(3), g.bought(other), g.bought(2))
	}
	if len(traded) != 1 || traded[[2]world.NationID{2, minor}] < 5*200 {
		t.Errorf("traded %v", traded)
	}
}

// A nation that meets a minor one sees the offers that come after that.
func TestOffersReachWhoKnewTheNationThen(t *testing.T) {
	g, minor, _ := newBazaar(t)
	g.post(1, minor, Sell, 5, 200)
	g.Met = func(world.NationID, world.NationID) bool { return true }
	if seesOffer(g, 3, minor) {
		t.Error("an old offer appears")
	}
	g.post(2, minor, Sell, 5, 200)
	if !seesOffer(g, 3, minor) {
		t.Error("a new offer does not")
	}
}

// A nation that loses the game trades like a minor nation from then on, and nothing that it decreed stays.
func TestFall(t *testing.T) {
	g, minor, _ := newBazaar(t)
	g.Met = func(world.NationID, world.NationID) bool { return true }
	g.tariffs(20)
	g.post(1, minor, Sell, 5, 200)
	if !seesOffer(g, 3, minor) {
		t.Fatal("nation 3 does not see the offer")
	}
	g.x.Fall(3)
	g.x.Fall(999) // Does no harm.
	if seesOffer(g, 3, minor) {
		t.Error("minor nations trade with each other")
	}
	three, _ := g.x.position(3)
	for i := range g.x.nations {
		if *g.x.policy(three, i) != (policy{}) || *g.x.policy(i, three) != (policy{}) {
			t.Errorf("a policy of or for nation %d is left", g.x.nations[i])
		}
	}
	one, _ := g.x.position(1)
	two, _ := g.x.position(2)
	if *g.x.policy(one, two) == (policy{}) {
		t.Error("the policy of others is gone")
	}
	g.post(1, 3, Sell, 5, 200)
	if !seesOffer(g, 1, 3) {
		t.Error("players do not see its offers")
	}
	g.run(minute)
}

func TestCancelAll(t *testing.T) {
	g, minor, _ := newBazaar(t)
	balances := func(id world.NationID) map[economy.Asset]kernel.Quantity {
		return maps.Collect(g.Ledger.Balances(economy.NationAccount(id)))
	}
	before := balances(minor)
	g.post(1, minor, Sell, 5, 200)
	g.post(1, 1, Sell, 5, 200)
	g.post(1, minor, Buy, 5, 100)
	revision := g.x.Revision()
	if err := g.x.CancelAll(g.Ledger, minor); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(balances(minor), before) || g.x.Revision() == revision {
		t.Error("not everything came back")
	}
	if len(g.x.offers) != 1 || !seesOffer(g, 2, 1) {
		t.Errorf("%d offers are left", len(g.x.offers))
	}
	if err := g.x.Validate(g.World, g.Ledger); err != nil {
		t.Error(err)
	}
}

// Only an offer of a minor nation may be one that some nation does not see.
func TestValidateOffersWithoutNumbers(t *testing.T) {
	g, minor, _ := newBazaar(t)
	g.post(1, minor, Sell, 5, 200)
	if err := g.x.validateOffers(); err != nil {
		t.Error(err)
	}
	at, _ := g.x.position(minor)
	kept := g.x.offers[0].serials[at]
	g.x.offers[0].serials[at] = 0
	if g.x.validateOffers() == nil {
		t.Error("its own nation does not see it")
	}
	g.x.offers[0].serials[at] = kept
	g.post(1, 1, Sell, 5, 200)
	g.x.offers[1].serials[4] = 0
	if g.x.validateOffers() == nil {
		t.Error("a nation does not see an offer of England")
	}
}
