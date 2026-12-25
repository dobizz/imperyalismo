package vision

import (
	"math/rand/v2"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// fakeArmies says what a test sets, and counts how often the reach is worked out.
type fakeArmies struct {
	recruits map[world.ProvinceID][]military.RecruitReport
	terms    []military.Terms
	revision uint64
	reach    military.Reach
	asked    int
	allies   uint64
}

func (f *fakeArmies) Recruits(_ world.NationID, at world.Province) []military.RecruitReport {
	return f.recruits[at.ID]
}
func (f *fakeArmies) Harbour(id world.ProvinceID) bool      { return id%2 == 0 }
func (f *fakeArmies) Terms(world.NationID) []military.Terms { return f.terms }
func (f *fakeArmies) Revision() uint64                      { return f.revision }
func (f *fakeArmies) Allies(nation world.NationID) uint64 {
	if nation != 1 {
		return 0
	}
	return f.allies
}

func (f *fakeArmies) Reach(nation world.NationID) military.Reach {
	f.asked++
	if nation != 1 {
		return military.Reach{Land: make([]uint64, 1), Sea: make([]uint64, 1)}
	}
	return f.reach
}

func emptyReach() military.Reach {
	words := world.Width*world.Height/64 + 1
	return military.Reach{Land: make([]uint64, words), Sea: make([]uint64, words)}
}

func (m *market) withArmies() *fakeArmies {
	f := &fakeArmies{recruits: map[world.ProvinceID][]military.RecruitReport{}, reach: emptyReach()}
	m.books.Armies = f
	m.v.Follow(m.books)
	return f
}

// A nation learns what it recruits and what units would take, and others learn nothing.
func TestRecruitsAreForTheOwner(t *testing.T) {
	t.Parallel()
	m := newMarket(t)
	armies := m.withArmies()
	home := m.own(1)[0]
	owner, other := connect(t, m.v, 1), connect(t, m.v, 2)
	owner.receive(t)
	other.receive(t)

	money := []economy.Amount{{Asset: economy.Money, Amount: 5000}}
	armies.recruits[home.ID] = []military.RecruitReport{{
		Recruits: military.Recruits{ID: 3, Unit: "archers", Done: 1, Time: 9}, Paid: true, Wait: economy.WaitForGoods, Missing: money,
	}}
	armies.revision++
	m.step(func() {})
	provinces := owner.receive(t).GetEconomy().GetProvinces()
	want := &pb.Recruitment{
		Id: 3, Unit: "archers", Done: 1, Needed: 9, Paid: true, Wait: pb.WaitReason_WAIT_REASON_RESOURCES,
		Missing: []*pb.Stock{{Good: "", Amount: 5000}},
	}
	if len(provinces) != 1 || provinces[0].GetProvince() != home.Key || len(provinces[0].GetRecruitment()) != 1 ||
		!proto.Equal(provinces[0].GetRecruitment()[0], want) || provinces[0].GetHarbour() != (home.ID%2 == 0) {
		t.Errorf("the owner gets %v", provinces)
	}
	if e := other.receive(t).GetEconomy(); e != nil {
		t.Errorf("another gets %v", e)
	}

	armies.terms = []military.Terms{{Unit: "archers", Cost: money, Time: 9, People: 1000, Strength: 8000, Locked: true}}
	armies.revision++
	m.step(func() {})
	terms := owner.receive(t).GetEconomy().GetUnitTerms()
	if len(terms) != 1 || !proto.Equal(terms[0], &pb.UnitTerms{
		Unit: "archers", Cost: []*pb.Stock{{Good: "", Amount: 5000}}, Minutes: 9, People: 1000, Strength: 8000, Locked: true,
	}) {
		t.Errorf("terms %v", terms)
	}
	m.step(func() {})
	if e := owner.receive(t).GetEconomy(); e != nil {
		t.Errorf("nothing changed, and yet %v", e)
	}
	// A province without an economy has no queue.
	m.v.viewRecruits(&pb.Economy{}, 1)
}

// The reach is worked out only when it may have changed and somebody asks, and sent only when it did.
func TestSupplyReach(t *testing.T) {
	t.Parallel()
	m := newMarket(t)
	armies := m.withArmies()
	c := connect(t, m.v, 1)
	c.receive(t)
	if got := snapshot(t, m.v, 1).GetSupplyReach(); got == nil || len(got.GetLand())+len(got.GetSea()) != 0 {
		t.Errorf("reach %v", got)
	}
	asked := armies.asked
	m.step(func() {})
	if d := c.receive(t); d.GetSupplyReach() != nil || armies.asked != asked {
		t.Errorf("without a change: %v, asked %d times more", d.GetSupplyReach(), armies.asked-asked)
	}

	home := m.own(1)[0]
	armies.reach.Sea[0] = 0b110
	armies.reach.Whole = []world.ProvinceID{home.ID}
	m.step(func() { m.queue(home, "road", "") }) // Something about the economy is new.
	got := c.receive(t).GetSupplyReach()
	if !slices.Equal(got.GetSea(), []uint32{1, 2}) {
		t.Errorf("sea %v", got.GetSea())
	}
	covered, at := map[int]bool{}, 0
	for pair := range slices.Chunk(got.GetLand(), 2) {
		at += int(pair[0])
		for range pair[1] {
			covered[at] = true
			at++
		}
	}
	for row := range world.Height {
		for col := range world.Width {
			h, err := world.HexAt(col, row)
			if err != nil {
				t.Fatal(err)
			}
			if covered[row*world.Width+col] != (m.w.Tile(h).Province == home.ID) {
				t.Fatalf("hex %v: %t", h, covered[row*world.Width+col])
			}
		}
	}
	if armies.reach.Land[0] != 0 {
		t.Error("the lists of the military changed")
	}
	// The economy changes, but the reach stays: nothing is sent.
	m.step(func() { m.queue(home, "road", "") })
	if d := c.receive(t); d.GetSupplyReach() != nil {
		t.Errorf("an equal reach is sent again: %v", d.GetSupplyReach())
	}
}

// With allies, the reach also depends on the towns that the nation knows them to hold.
func TestSupplyReachFollowsAllies(t *testing.T) {
	t.Parallel()
	m := newMarket(t)
	armies := m.withArmies()
	c := connect(t, m.v, 1)
	c.receive(t)
	home := m.own(1)[0]
	steps := func(want int, name string, change func()) {
		t.Helper()
		asked := armies.asked
		m.step(change)
		c.receive(t)
		if got := armies.asked - asked; got != want {
			t.Errorf("%s: worked out %d times, want %d", name, got, want)
		}
	}
	steps(0, "nothing", func() {})
	steps(1, "a new ally", func() { armies.allies = 1 << 2 })
	steps(0, "nothing with an ally", func() {})
	// As if the nation remembered another owner of a province.
	steps(1, "another holder", func() {
		s := m.v.nations[1]
		s.holders[home.ID].owner = 2
		s.outdate(home.ID)
	})
	steps(0, "the same holder", func() { m.v.outdate(home.ID) })
	steps(1, "no ally", func() { armies.allies = 0 })
}

func TestStretchesOf(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		set  []uint64
		want []uint32
	}{
		{nil, nil},
		{[]uint64{0, 0}, nil},
		{[]uint64{1}, []uint32{0, 1}},
		{[]uint64{0b1011}, []uint32{0, 2, 1, 1}},
		{[]uint64{1 << 63, 1}, []uint32{63, 2}},
		{[]uint64{1 << 63, 2}, []uint32{63, 1, 1, 1}},
		{[]uint64{^uint64(0), ^uint64(0), 1}, []uint32{0, 129}},
		{[]uint64{0, 1 << 5}, []uint32{69, 1}},
	} {
		if got := stretchesOf(tt.set); !slices.Equal(got, tt.want) {
			t.Errorf("%b: %v, want %v", tt.set, got, tt.want)
		}
	}
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // Any numbers will do.
	for range 200 {
		set := make([]uint64, 4)
		for i := range set {
			set[i] = random.Uint64() | random.Uint64()
		}
		back, at := make([]uint64, 4), uint32(0)
		for pair := range slices.Chunk(stretchesOf(set), 2) {
			at += pair[0]
			for range pair[1] {
				back[at/64] |= 1 << (at % 64)
				at++
			}
		}
		if !slices.Equal(set, back) {
			t.Fatalf("%b came back as %b", set, back)
		}
	}
}
