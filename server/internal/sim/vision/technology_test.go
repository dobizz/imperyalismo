package vision

import (
	"math/rand/v2"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/tech"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func (m *market) give(nation world.NationID, asset economy.Asset, q kernel.Quantity) {
	m.Helper()
	if err := m.books.Ledger.Move(economy.Transfer{
		From: economy.Outside, To: economy.NationAccount(nation), Asset: asset, Amount: q, Reason: economy.Endowment,
	}); err != nil {
		m.Fatal(err)
	}
}

func (m *market) technology(nation world.NationID) *pb.Technology {
	return viewTechnology(m.books.Tech.Report(m.books.Economy, m.books.Ledger, m.tick, nation))
}

// Like the economy, the technology of a view is made only when something changed. It must always be what a
// fresh look gives, and deltas must lead to it.
func TestTechnologyOfABusyMatch(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(6, 12)) //nolint:gosec // Any numbers will do.
	m := newMarket(t)
	const nations = 4
	var connections []*connection
	for i := range 2 * nations {
		connections = append(connections, connect(t, m.v, world.NationID(i%nations+1))) //nolint:gosec // At most 4.
	}
	var keys []content.TechRef
	for key := range realContent().Techs.All() {
		keys = append(keys, content.TechRef(key))
	}
	learned, queues, discounts := 0, 0, 0
	for range 1300 { // Four economy ticks.
		quiet := random.IntN(5) != 0
		m.step(func() {
			if quiet {
				return
			}
			nation, key := 1+world.NationID(random.Uint32N(nations)), keys[random.IntN(len(keys))]
			switch random.IntN(7) {
			case 0, 1, 2:
				m.books.Tech.Queue(nation, key)
			case 3:
				if m.books.Tech.Queued(nation, key) {
					m.books.Tech.Move(nation, key, random.IntN(5))
				}
			case 4:
				if m.books.Tech.Queued(nation, key) {
					m.books.Tech.Cancel(nation, key)
				}
			case 5:
				m.give(nation, "paper", kernel.Quantity(1+random.Int64N(100)))
			case 6:
				if m.books.Tech.Available(m.tick, key) && m.books.Tech.CanLearn(nation, key) {
					if err := m.books.Tech.Learn(m.tick, nation, key); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
		for i, c := range connections {
			if random.IntN(3+20*(i/nations)) != 0 {
				continue
			}
			d := c.receive(t).GetTechnology()
			learned += len(d.GetLearned())
			discounts += len(d.GetUnknown())
			if d.GetQueue() != nil {
				queues++
			}
		}
		if m.tick%25 == 0 {
			for n := range m.w.Nations() {
				if !proto.Equal(m.v.nations[n.ID].technology, m.technology(n.ID)) {
					t.Fatalf("tick %d: %s has an old view of its technology", m.tick, n.Key)
				}
			}
		}
	}
	if learned < 10 || queues < 50 || discounts < 10 {
		t.Errorf("%d technologies learned, %d queues and %d prices, so this proves little", learned, queues, discounts)
	}
}

// A nation hears of its discount, but not of what others know or do.
func TestTechnologyOfOthersIsNotSent(t *testing.T) {
	t.Parallel()
	m := newMarket(t)
	stranger, other := world.NationID(0), world.NationID(1)
	// A technology that nobody knows and a nation can learn, so that only one discount can change.
	key := content.TechRef("volley_fire")
	for n := range m.w.Nations() {
		if n.ID != other && !m.touch(n.ID, other) {
			stranger = n.ID
		}
	}
	if stranger == 0 {
		t.Fatal("everybody is a neighbour")
	}
	one := connect(t, m.v, stranger)
	one.receive(t)
	m.step(func() {
		m.books.Tech.Queue(other, key)
		m.give(other, "paper", 1000)
	})
	if d := one.receive(t); d.GetTechnology() != nil {
		t.Errorf("the queue of another nation sends %v", d.GetTechnology())
	}
}

// discount returns the discount of a nation as its view shows it, or 0 if it knows the technology.
func (m *market) discount(nation world.NationID, key string) uint32 {
	for _, u := range m.technology(nation).GetUnknown() {
		if u.GetTechnology() == key {
			return u.GetDiscountPercent()
		}
	}
	return 0
}

// touch reports whether two nations have provinces next to each other.
func (m *market) touch(a, b world.NationID) bool {
	for _, p := range m.own(a) {
		for _, id := range m.books.Economy.LandNeighbours(p.ID) {
			if next, _ := m.w.Province(id); next.Owner == b {
				return true
			}
		}
	}
	return false
}

func TestTreatyPartnerGivesADiscount(t *testing.T) {
	t.Parallel()
	m := newMarket(t)
	// Two nations that are no neighbours, and a technology that only the first one knows.
	var giver, nation world.NationID
	var key string
	for a := range m.w.Nations() {
		for b := range m.w.Nations() {
			if a.ID == b.ID || m.touch(a.ID, b.ID) || key != "" {
				continue
			}
			for _, known := range m.technology(a.ID).GetKnown() {
				if !m.books.Tech.Knows(b.ID, content.TechRef(known)) && m.discount(b.ID, known) == 0 {
					giver, nation, key = a.ID, b.ID, known
				}
			}
		}
	}
	if key == "" {
		t.Fatal("no such nations")
	}
	c := connect(t, m.v, nation)
	c.receive(t)
	before := c.technology.unknown[key]
	m.step(func() {
		m.give(giver, economy.Money, 1)
		number, err := m.treaties.Propose(1, m.books.Ledger, giver, nation, []diplomacy.Term{
			&diplomacy.Payment{Payer: diplomacy.Proposer, Asset: economy.Money, Amount: 1, Hours: 5},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.treaties.Accept(1, m.books.Ledger, m.relations, nation, giver, number); err != nil {
			t.Fatal(err)
		}
	})
	if d := c.receive(t).GetTechnology(); d != nil {
		t.Errorf("before the next economy tick: %v", d)
	}
	for m.tick < 300 {
		m.step(func() {})
	}
	c.receive(t)
	after := c.technology.unknown[key]
	if after.GetDiscountPercent() != 10 || after.GetMoney() != before.GetMoney()*9/10 {
		t.Errorf("after: %v, before: %v", after, before)
	}
}

func TestTechnologyDelta(t *testing.T) {
	a := &pb.Technology{Known: []string{"weaving"}, Unknown: []*pb.UnknownTechnology{{Technology: "gunpowder", Money: 5}}}
	if d := technologyDelta(a, proto.CloneOf(a)); d != nil {
		t.Errorf("the same technology sends %v", d)
	}
	if onlyWrapped(nil) != nil || onlyWrapped(&pb.TechnologyDelta{}) != nil {
		t.Error("something is around nothing")
	}
	// A queue that is empty now must not look like one that did not change.
	b := proto.CloneOf(a)
	b.Queue = []*pb.Research{{Technology: "gunpowder"}}
	if d := technologyDelta(b, a); d.GetQueue() == nil || len(d.GetQueue().GetEntries()) != 0 {
		t.Errorf("an empty queue sends %v", d)
	}
}

func TestResearchWaitsMatch(t *testing.T) {
	seen := map[pb.WaitReason]bool{}
	for _, wait := range viewResearchWaits {
		seen[wait] = true
	}
	if len(viewResearchWaits) != int(tech.WaitForCredit)+1 || len(seen) != len(viewResearchWaits) {
		t.Errorf("%d reasons become %d", len(viewResearchWaits), len(seen))
	}
}
