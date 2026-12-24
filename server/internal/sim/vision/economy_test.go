package vision

import (
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/tech"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// realContent returns the content that ships with the game, because the invented world has no economy.
var realContent = sync.OnceValue(func() *content.Set {
	root, err := os.OpenRoot("../../../../content")
	if err != nil {
		panic(err)
	}
	defer func() { _ = root.Close() }()
	set, err := content.Load(root.FS())
	if err != nil {
		panic(err)
	}
	return set
})

// market is a world of 16 nations with an economy.
type market struct {
	testing.TB
	w     *world.World
	books Books
	v     *Vision
	tick  kernel.Tick
	// Both are for the discounts of research.
	treaties  *diplomacy.Treaties
	relations *diplomacy.Relations
}

func newMarket(tb testing.TB) *market {
	tb.Helper()
	m := &market{TB: tb}
	var nations []string
	for key := range realContent().Nations.All() {
		nations = append(nations, key)
	}
	var err error
	if m.w, err = world.New(realContent(), nations[:kernel.MaxSeats]); err != nil {
		tb.Fatal(err)
	}
	random, err := kernel.NewStream([]byte("sixteen byte seed"), world.DepositStream)
	if err != nil {
		tb.Fatal(err)
	}
	if err := m.w.PlaceDeposits(random); err != nil {
		tb.Fatal(err)
	}
	m.books.Ledger = economy.NewLedger(realContent())
	if m.books.Economy, err = economy.New(m.w); err != nil {
		tb.Fatal(err)
	}
	if err := m.books.Economy.Start(m.w, m.books.Ledger, 10_080); err != nil {
		tb.Fatal(err)
	}
	week, err := calendar.New(7)
	if err != nil {
		tb.Fatal(err)
	}
	if m.books.Tech, err = tech.New(m.w, week); err != nil {
		tb.Fatal(err)
	}
	if m.treaties, err = diplomacy.NewTreaties(realContent()); err != nil {
		tb.Fatal(err)
	}
	var ids []world.NationID
	for n := range m.w.Nations() {
		ids = append(ids, n.ID)
	}
	if m.relations, err = diplomacy.NewRelations(realContent(), ids); err != nil {
		tb.Fatal(err)
	}
	m.books.Tech.Meet(m.w, m.books.Economy, m.treaties)
	m.v = start(m.w, ranges(2))
	m.v.Follow(m.books)
	return m
}

// step is one tick of a match, with orders before it.
func (m *market) step(orders func()) {
	m.Helper()
	m.tick++
	orders()
	if m.tick%kernel.Tick(kernel.Economy) == 0 {
		if err := m.books.Economy.Run(m.w, m.books.Ledger, m.tick); err != nil {
			m.Fatal(err)
		}
		if err := m.books.Tech.Run(m.w, m.books.Economy, m.books.Ledger, m.treaties, m.tick); err != nil {
			m.Fatal(err)
		}
	}
	m.v.Update(m.tick)
}

func (m *market) queue(p world.Province, key string, good economy.Asset) kernel.Result {
	m.Helper()
	result, err := m.books.Economy.QueueBuilding(m.w, m.books.Ledger, p.Owner, p.ID, key, good)
	if err != nil {
		m.Fatal(err)
	}
	return result
}

// own returns the provinces of a nation.
func (m *market) own(nation world.NationID) []world.Province {
	var own []world.Province
	for p := range m.w.Provinces() {
		if p.Owner == nation {
			own = append(own, p)
		}
	}
	return own
}

// conquer gives a province to a nation. The world has no way to do that yet, so the test reaches into it.
func (m *market) conquer(id world.ProvinceID, nation world.NationID) {
	field := reflect.ValueOf(m.w).Elem().FieldByName("provinces").FieldByName("rows")
	rows := unsafe.Slice((*world.Province)(field.UnsafePointer()), field.Len()) //nolint:gosec // See above.
	rows[id-1].Owner = nation
}

// The view of the economy is made only when something changed. It must always be what a fresh look gives, and
// deltas must lead to it.
func TestEconomyOfABusyMatch(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(4, 12)) //nolint:gosec // Any numbers will do.
	m := newMarket(t)
	const nations = 4
	var connections []*connection
	for i := range 2 * nations {
		connections = append(connections, connect(t, m.v, world.NationID(i%nations+1))) //nolint:gosec // At most 4.
	}
	withEconomy := 0
	for range 950 { // Three economy ticks.
		quiet := random.IntN(5) != 0
		m.step(func() {
			if quiet {
				return
			}
			own := m.own(1 + world.NationID(random.Uint32N(nations)))
			p := own[random.IntN(len(own))]
			e, l := m.books.Economy, m.books.Ledger
			queue := e.Queue(p.ID)
			switch action := random.IntN(8); {
			case action < 3:
				building := [][2]string{{"grain_farm", "grain"}, {"logging_camp", "timber"}, {"port", ""}, {"sawmill", ""}}[random.IntN(4)]
				m.queue(p, building[0], economy.Asset(building[1]))
			case action == 3 && len(queue) > 0:
				e.MoveInQueue(p.ID, queue[random.IntN(len(queue))].ID, random.IntN(5))
			case action == 4 && len(queue) > 0:
				if err := e.CancelBuilding(l, p.ID, queue[random.IntN(len(queue))].ID); err != nil {
					t.Fatal(err)
				}
			case action == 5:
				if err := e.Train(l, p.Owner, p.ID, 2, 1); err != nil {
					t.Fatal(err)
				}
			case action == 6:
				if err := l.Move(economy.Transfer{
					From: economy.Outside, To: economy.NationAccount(p.Owner), Asset: "paper", Amount: 5000, Reason: economy.Endowment,
				}); err != nil {
					t.Fatal(err)
				}
			case len(own) > 1:
				m.conquer(p.ID, 1+world.NationID(random.Uint32N(nations)))
			}
		})
		for i, c := range connections {
			if random.IntN(3+20*(i/nations)) == 0 {
				if c.receive(t).GetEconomy() != nil {
					withEconomy++
				}
			}
		}
		if quiet && m.tick%25 != 0 || random.IntN(2) == 0 {
			continue
		}
		for n := range m.w.Nations() {
			fresh := m.v.viewEconomy(m.books.Economy.Report(m.w, m.books.Ledger, n.ID))
			if !proto.Equal(m.v.nations[n.ID].economy, fresh) {
				t.Fatalf("tick %d: %s has an old view of its economy", m.tick, n.Key)
			}
		}
	}
	if withEconomy < 100 {
		t.Errorf("only %d deltas had something about the economy", withEconomy)
	}
}

func TestSystemShowsTheEconomy(t *testing.T) {
	m := newMarket(t)
	s := NewSystem(ranges(2))
	if _, err := kernel.NewLoop([]byte("0123456789abcdef"), m.w, s.Kernel()); err != nil {
		t.Fatal(err)
	}
	if err := s.Attach(m.w, m.books); err != nil {
		t.Fatal(err)
	}
	if got := snapshot(t, s.Vision(), 1).GetEconomy(); !proto.Equal(got, m.v.nations[1].economy) || got == nil {
		t.Errorf("economy = %v", got)
	}
}

// An unchanged economy must cost nothing in each of the five messages a second.
func TestUnchangedEconomyIsNotSent(t *testing.T) {
	t.Parallel()
	m := newMarket(t)
	one, two := connect(t, m.v, 1), connect(t, m.v, 2)
	if first := m.v.nations[1].economy; one.receive(t) != nil || first == nil || len(first.GetProvinces()) != len(m.own(1)) {
		t.Fatal("no economy in the first message")
	}
	two.receive(t)
	m.step(func() {})
	if delta := one.receive(t); proto.Size(delta) > 10 {
		t.Errorf("a quiet tick takes %d bytes: %v", proto.Size(delta), delta)
	}
	two.receive(t)
	home := m.own(1)[0]
	before := m.v.nations[1].economy
	m.step(func() {
		if got := m.queue(home, "road", ""); got != kernel.Accepted {
			t.Fatalf("result %d", got)
		}
	})
	delta := one.receive(t).GetEconomy()
	if want := (&pb.EconomyDelta{Provinces: delta.GetProvinces()}); !proto.Equal(delta, want) ||
		len(delta.GetProvinces()) != 1 || delta.GetProvinces()[0].GetProvince() != home.Key {
		t.Errorf("an order in one province sends %v", delta)
	}
	if two.receive(t).GetEconomy() != nil {
		t.Error("another nation gets something")
	}
	now := m.v.nations[1].economy
	for i, p := range now.GetProvinces() {
		if (p == before.GetProvinces()[i]) != (p.GetProvince() != home.Key) {
			t.Errorf("%s is the same object: %v", p.GetProvince(), p == before.GetProvinces()[i])
		}
	}
}

// A nation sees how each of its provinces is connected and what it can carry, and hears of every change.
func TestTransportInTheView(t *testing.T) {
	m := newMarket(t)
	one := connect(t, m.v, 1)
	one.receive(t)
	home := m.own(1)[0]
	nation, _ := m.w.Nation(1)
	capital, _ := m.w.Province(nation.Capital)
	for _, p := range m.v.nations[1].economy.GetProvinces() {
		want := pb.Connection_CONNECTION_LAND
		if p.GetProvince() == capital.Key {
			want = pb.Connection_CONNECTION_CAPITAL
		}
		if p.GetConnection() != want { // The first nation has no coasts apart from its land.
			t.Errorf("%s: %v, want %v", p.GetProvince(), p.GetConnection(), want)
		}
	}
	if got := m.v.nations[1].economy.GetTransport(); got.GetLand() == 0 || got.GetLandUsed() != 0 {
		t.Errorf("before the first economy tick: %v", got)
	}
	var delta *pb.EconomyDelta
	m.step(func() {
		if err := m.books.Economy.Run(m.w, m.books.Ledger, 300); err != nil {
			t.Fatal(err)
		}
	})
	delta = one.receive(t).GetEconomy()
	if got := delta.GetTransport(); got.GetLandUsed() == 0 {
		t.Errorf("after the tick: %v", delta)
	}
	// A blockade is a change too.
	before := m.books.Economy.Revision()
	if !m.books.Economy.SetBlockade(m.w, home.ID, true) || m.books.Economy.Revision() == before {
		t.Fatal("no blockade")
	}
}

func TestLostProvinceLeavesTheEconomy(t *testing.T) {
	m := newMarket(t)
	old, winner := connect(t, m.v, 1), connect(t, m.v, 2)
	old.receive(t)
	winner.receive(t)
	home := m.own(1)[0]
	m.step(func() {
		m.queue(home, "road", "")
	})
	old.receive(t)
	winner.receive(t)
	m.step(func() { m.conquer(home.ID, 2) })
	delta := old.receive(t).GetEconomy()
	if !slices.Equal(delta.GetLostProvinces(), []string{home.Key}) || len(delta.GetProvinces()) == 0 {
		t.Errorf("the loser gets %v", delta)
	}
	for _, p := range delta.GetProvinces() { // The road that led to the capital is gone.
		if p.GetConnection() != pb.Connection_CONNECTION_NO_LINK {
			t.Errorf("the loser still has a link from %s: %v", p.GetProvince(), p.GetConnection())
		}
	}
	// One more province also changes how the winner copes with all the others.
	gained := winner.receive(t).GetEconomy()
	got := gained.GetProvinces()
	at := slices.IndexFunc(got, func(p *pb.ProvinceEconomy) bool { return p.GetProvince() == home.Key })
	if at < 0 || got[at].GetQueue() != nil {
		t.Errorf("the winner gets %v", got)
	}
	if gained.GetGovernance().GetLoad() == 0 {
		t.Errorf("the winner does not learn its load: %v", gained)
	}
}

func TestEconomyDelta(t *testing.T) {
	before := &pb.Economy{
		Finances:  &pb.Finances{Money: 5},
		Stock:     []*pb.Stock{{Good: "coal", Amount: 1}, {Good: "gold", Amount: 2}, {Good: "wool", Amount: 3}},
		Flows:     []*pb.Flow{{Reason: 5, Gained: 1}, {Good: "coal", Reason: 2, Gained: 1}, {Good: "coal", Reason: 7, Lost: 1}},
		Provinces: []*pb.ProvinceEconomy{{Province: "a", Slots: 1}, {Province: "b", Slots: 1}, {Province: "d", Slots: 1}},
	}
	now := &pb.Economy{
		Finances:  &pb.Finances{Money: 6},
		Stock:     []*pb.Stock{{Good: "coal", Amount: 1}, {Good: "tea", Amount: 2}, {Good: "wool", Amount: 4}},
		Flows:     []*pb.Flow{{Good: "coal", Reason: 2, Gained: 2}, {Good: "coal", Reason: 7, Lost: 1}},
		Provinces: []*pb.ProvinceEconomy{{Province: "b", Slots: 2}, {Province: "c", Slots: 1}, {Province: "d", Slots: 1}},
	}
	want := &pb.EconomyDelta{
		Finances:      now.GetFinances(),
		Stock:         []*pb.Stock{{Good: "tea", Amount: 2}, {Good: "wool", Amount: 4}, {Good: "gold"}},
		Flows:         []*pb.Flow{{Good: "coal", Reason: 2, Gained: 2}, {Reason: 5}},
		Provinces:     now.GetProvinces()[:2],
		LostProvinces: []string{"a"},
	}
	got := economyDelta(before, now)
	if !proto.Equal(got, want) {
		t.Errorf("delta = %v\nwant    %v", got, want)
	}
	gone := &pb.EconomyDelta{Stock: want.GetStock()[2:], Flows: want.GetFlows()[1:], LostProvinces: want.GetLostProvinces()}
	if !proto.Equal(onlyGone(got), gone) || onlyGone(nil) != nil {
		t.Errorf("gone = %v, want %v", onlyGone(got), gone)
	}
	same, ok := proto.Clone(now).(*pb.Economy)
	if !ok || economyDelta(now, same) != nil || economyDelta(nil, nil) != nil {
		t.Error("a delta, although nothing changed")
	}
	if reuse(now, same) != now {
		t.Error("an equal economy is not used again")
	}
}

// The numbers of the reasons are sent as they are, and new ones must get a name in the protocol.
func TestReasonNumbersMatch(t *testing.T) {
	names := pb.FlowReason_name
	for reason := economy.Reason(1); !strings.HasPrefix(reason.String(), "Reason("); reason++ {
		want := "FLOW_REASON_" + strings.ToUpper(strings.ReplaceAll(reason.String(), " ", "_"))
		if names[int32(reason)] != want {
			t.Errorf("reason %d is %q in the protocol, want %s", reason, names[int32(reason)], want)
		}
		if int(reason) == len(names)-1 {
			return
		}
	}
	t.Error("the protocol has reasons that the economy does not have")
}

// Every value that a report can hold has another one in the protocol.
func TestEconomyValuesMatch(t *testing.T) {
	for name, tt := range map[string]struct{ mapped, all int }{
		"stages": {len(viewStages), len(pb.SolvencyStage_name) - 1}, // Without UNSPECIFIED.
		"hunger": {len(viewHunger), len(pb.HungerStage_name) - 1},
		"limits": {len(viewLimits), len(pb.BuildingLimit_name) - 1}, // Without NEW.
		"waits":  {len(viewWaits), len(pb.WaitReason_name) - 2},     // Without those of research.
	} {
		if tt.mapped != tt.all {
			t.Errorf("%s: %d values are mapped to %d", name, tt.mapped, tt.all)
		}
	}
}

// BenchmarkEconomy measures what the economy adds to the tick in which everybody's changes.
func BenchmarkEconomy(b *testing.B) {
	m := newMarket(b)
	var feeds []*Feed
	for n := range m.w.Nations() {
		for _, p := range m.own(n.ID) {
			for range 3 {
				m.queue(p, "grain_farm", "grain")
			}
			if err := m.books.Economy.Train(m.books.Ledger, n.ID, p.ID, 5, 5); err != nil {
				b.Fatal(err)
			}
		}
		feed := newFeed(b, m.v, n.ID)
		feed.Next()
		feeds = append(feeds, feed)
	}
	minute := func() {
		m.tick += kernel.Tick(kernel.Economy)
		if err := m.books.Economy.Run(m.w, m.books.Ledger, m.tick); err != nil {
			b.Fatal(err)
		}
	}
	whole := 0
	for _, s := range m.v.nations[1:] {
		whole += proto.Size(s.economy)
	}
	b.Run("update", func(b *testing.B) {
		for b.Loop() {
			b.StopTimer()
			minute()
			b.StartTimer()
			m.v.updateEconomy(false)
		}
	})
	b.Run("deltas", func(b *testing.B) {
		size, count := 0, 0
		for b.Loop() {
			b.StopTimer()
			minute()
			m.v.Update(m.tick)
			b.StartTimer()
			for _, feed := range feeds {
				size += proto.Size(feed.Next())
				count++
			}
		}
		b.ReportMetric(float64(size)/float64(count), "bytes/message")       //nolint:forbidigo // What the function takes.
		b.ReportMetric(float64(whole)/float64(len(feeds)), "bytes/economy") //nolint:forbidigo // As above.
	})
	b.Run("quiet update", func(b *testing.B) {
		for b.Loop() {
			m.v.updateEconomy(false)
		}
	})
}
