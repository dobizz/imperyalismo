package state

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/espionage"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel/kerneltest"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/tech"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// A match has what the server needs to run it.
var (
	_ match.Simulation = (*Match)(nil)
	_ match.Commands   = (*Match)(nil)
)

// realContent returns the content that ships with the game. Everyone shares it.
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

// fullMatch is a match of 16 nations on the real map. Seats and nations are in opposite orders, so that
// mixing them up is noticed.
func fullMatch() Config {
	c := Config{Content: realContent(), Seed: []byte("sixteen byte seed"), Seats: map[kernel.Seat]string{}}
	seat := kernel.Seat(kernel.MaxSeats)
	for key := range c.Content.Playable() {
		if seat < 1 {
			break
		}
		c.Seats[seat] = key
		seat--
	}
	return c
}

// march is a kind of command for tests: it moves a unit one hex and leaves a trace in the other parts.
type march struct{ unit world.UnitID }

func (o march) owns(s *State, nation world.NationID) bool {
	u, ok := s.World.Unit(o.unit)
	return ok && u.Owner == nation
}

func (o march) apply(s *State, _ kernel.Tick, random *kernel.Stream, nation world.NationID) (kernel.Result, error) {
	u, _ := s.World.Unit(o.unit)
	next := u.Hex.Neighbours()
	i, err := random.Int64N(int64(len(next)))
	if err != nil {
		return 0, err
	}
	return kernel.Accepted, errors.Join(
		s.World.MoveUnit(o.unit, next[i]),
		s.Ledger.Move(economy.Transfer{
			From: economy.Outside, To: economy.NationAccount(nation), Asset: economy.Money,
			Amount: kernel.Quantity(1 + i), Reason: money,
		}),
		s.Relations.Record(diplomacy.AllCauses()[0], nation, nation%kernel.MaxSeats+1),
	)
}

func decodeMarch(payload []byte) (order, error) {
	if len(payload) != 4 {
		return nil, errors.New("want 4 bytes")
	}
	return march{world.UnitID(binary.BigEndian.Uint32(payload))}, nil
}

// money is a reason that creates ducats.
var money = func() economy.Reason {
	ledger := economy.NewLedger(realContent())
	for reason := range economy.Reason(255) {
		if ledger.Move(economy.Transfer{
			From: economy.Outside, To: economy.NationAccount(1), Asset: economy.Money, Amount: 1, Reason: reason,
		}) == nil {
			return reason
		}
	}
	panic("nothing creates money")
}()

func newTestMatch(t testing.TB) *Match {
	t.Helper()
	m, err := build(fullMatch(), decodeMarch)
	if err != nil {
		t.Fatal(err)
	}
	unitType := ""
	for key := range realContent().Units.All() {
		unitType = key
	}
	for n := range m.State().World.Players() {
		capital, _ := m.State().World.Province(n.Capital)
		town, _ := m.State().World.Town(capital.Town)
		if _, err := m.State().World.AddUnit(n.ID, unitType, town.Hex); err != nil {
			t.Fatal(err)
		}
	}
	// The units came after the first look at the world, so look again, as a restored match does.
	if err := m.vision.Attach(m.State().World, m.State().books()); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestNewMatchCanBeRestoredAtOnce(t *testing.T) {
	t.Parallel()
	m, err := New(fullMatch())
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Restore(snapshot(t, m), realContent())
	if err != nil {
		t.Fatal(err)
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the matches differ")
	}
}

// firstUnit returns the unit that newTestMatch gave to the first nation. Those of the others follow in order. The ones
// before it are garrisons of minor nations.
func firstUnit(m *Match) world.UnitID {
	for u := range m.State().World.Units() {
		if u.Owner == 1 {
			return u.ID
		}
	}
	return 0
}

// play runs ticks up to and including the last one. Every third tick one seat orders its unit about.
func play(t testing.TB, m *Match, last kernel.Tick) {
	t.Helper()
	for m.Tick() < last {
		if tick := m.Tick(); tick%3 == 0 {
			seat := kernel.Seat(tick/3%kernel.MaxSeats + 1) //nolint:gosec // At most 16.
			nation, _ := m.State().Nation(seat)
			id := kernel.CommandID{}
			binary.BigEndian.PutUint64(id[:], uint64(tick)) //nolint:gosec // Not negative.
			r, err := m.Submit(seat, id, binary.BigEndian.AppendUint32(nil, uint32(firstUnit(m)+world.UnitID(nation)-1)))
			if err != nil || r.Result != kernel.Waiting {
				t.Fatalf("Submit() = %+v, %v", r, err)
			}
		}
		if err := m.Step(); err != nil {
			t.Fatal(err)
		}
		for _, o := range m.Outcomes() {
			if o.Result != kernel.Accepted {
				t.Fatalf("tick %d: %+v", m.Tick(), o)
			}
		}
	}
}

func hash(t testing.TB, m *Match) kernel.Hash {
	t.Helper()
	h, err := m.Hash()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func snapshot(t testing.TB, m *Match) []byte {
	t.Helper()
	data, err := m.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// This is the check of task P2-15.
func TestRestoredMatchCarriesOn(t *testing.T) {
	t.Parallel()
	straight := newTestMatch(t)
	play(t, straight, 400) // Commands are waiting now.
	restored, err := restore(snapshot(t, straight), realContent(), decodeMarch)
	if err != nil {
		t.Fatal(err)
	}
	if hash(t, straight) != hash(t, restored) {
		t.Fatal("the hash changed in the snapshot")
	}
	play(t, straight, 1400)
	play(t, restored, 1400)
	if hash(t, straight) != hash(t, restored) {
		t.Error("the matches differ 1,000 ticks after the snapshot")
	}
	if !bytes.Equal(snapshot(t, straight), snapshot(t, restored)) {
		t.Error("the snapshots differ")
	}
	for seat := range kernel.Seat(kernel.MaxSeats) {
		a, _ := straight.View(seat + 1)
		b, _ := restored.View(seat + 1)
		if !proto.Equal(a, b) {
			t.Errorf("seat %d sees something else", seat+1)
		}
	}
	// The match had something in every part, or this would prove little.
	s := straight.State()
	value, _ := s.Relations.Relation(1, 2)
	if len(s.Ledger.Accounts()) < kernel.MaxSeats || value == 0 || len(slices.Collect(s.World.Deposits())) == 0 {
		t.Errorf("%d accounts, relation %d", len(s.Ledger.Accounts()), value)
	}
}

func TestSeedDecidesTheMatch(t *testing.T) {
	t.Parallel()
	config := fullMatch()
	build := func() kernel.Hash {
		m, err := New(config)
		if err != nil {
			t.Fatal(err)
		}
		return hash(t, m)
	}
	first := build()
	if build() != first {
		t.Error("the same config gave two matches")
	}
	config.Seed = []byte("another seed, 16+")
	if build() == first {
		t.Error("two seeds gave the same match")
	}
}

func TestEachSeatSeesItsOwnNation(t *testing.T) {
	t.Parallel()
	config := fullMatch()
	m := newTestMatch(t)
	if err := m.Step(); err != nil {
		t.Fatal(err)
	}
	for seat, key := range config.Seats {
		view, ok := m.View(seat)
		if !ok || view.GetNation() != key || len(view.GetHexes()) == 0 {
			t.Errorf("seat %d gets the view of %q, want %q", seat, view.GetNation(), key)
		}
		own := 0
		for _, u := range view.GetUnits() {
			if u.GetOwner() == key {
				own++
			}
		}
		if own != 1 {
			t.Errorf("%s sees %d units of its own, want 1", key, own)
		}
	}
	for _, seat := range []kernel.Seat{0, kernel.MaxSeats + 1} {
		if _, ok := m.View(seat); ok {
			t.Errorf("seat %d has a view", seat)
		}
	}
}

func TestSeatsWithGaps(t *testing.T) {
	t.Parallel()
	config := fullMatch()
	config.Seats = map[kernel.Seat]string{3: "venice", 9: "ming_china"}
	for _, key := range config.Seats {
		if _, ok := config.Content.Nations.Get(key); !ok {
			t.Fatalf("no nation %s", key)
		}
	}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	for seat := range kernel.Seat(kernel.MaxSeats + 1) {
		view, ok := m.View(seat)
		if want := config.Seats[seat]; ok != (want != "") || view.GetNation() != want {
			t.Errorf("seat %d has the view of %q, want %q", seat, view.GetNation(), want)
		}
	}
	if _, err := Restore(snapshot(t, m), config.Content); err != nil {
		t.Errorf("Restore() = %v", err)
	}
}

func TestForeignAndMissingUnitsLookTheSame(t *testing.T) {
	t.Parallel()
	m := newTestMatch(t)
	own, _ := m.State().Nation(1)
	for i, unit := range []uint32{uint32(own%kernel.MaxSeats + 1), 9999} {
		if _, err := m.Submit(1, kernel.CommandID{byte(i + 1)}, binary.BigEndian.AppendUint32(nil, unit)); err != nil {
			t.Fatal(err)
		}
	}
	for range kernel.MinDelay {
		if err := m.Step(); err != nil {
			t.Fatal(err)
		}
	}
	got := m.Outcomes()
	if len(got) != 2 || got[0].Result != kernel.InvalidTarget || got[1].Result != kernel.InvalidTarget {
		t.Errorf("outcomes = %+v, want the same refusal twice", got)
	}
}

func TestDecodeRefusesNoIntention(t *testing.T) {
	t.Parallel()
	valid, err := proto.Marshal(&pb.Command{ClientCommandId: "0198c6a0-0000-7000-8000-000000000001"})
	if err != nil {
		t.Fatal(err)
	}
	for _, payload := range [][]byte{nil, valid, {0xff}} {
		if o, err := decode(payload); err == nil {
			t.Errorf("decode(%x) = %v, want an error", payload, o)
		}
	}
}

func TestNewRefuses(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		change func(*Config)
		want   error // Nil for an error of the world package, which has no value.
	}{
		"no seats":        {func(c *Config) { c.Seats = nil }, ErrSeats},
		"seat 0":          {func(c *Config) { c.Seats[0] = "ming_china" }, ErrSeats},
		"seat 17":         {func(c *Config) { c.Seats[17] = "ming_china" }, ErrSeats},
		"nation twice":    {func(c *Config) { c.Seats[1] = c.Seats[2] }, nil},
		"negative length": {func(c *Config) { c.Days = -1 }, calendar.ErrDays},
		"unknown nation":  {func(c *Config) { c.Seats[1] = "atlantis" }, nil},
		"short seed":      {func(c *Config) { c.Seed = []byte("short") }, kernel.ErrSeedTooShort},
		"no balance":      {func(c *Config) { c.Content = worldtest.Content(); c.Seats = map[kernel.Seat]string{1: "nation_a"} }, diplomacy.ErrBalance},
	} {
		t.Run(name, func(t *testing.T) {
			config := fullMatch()
			tt.change(&config)
			if _, err := New(config); err == nil || tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("New() = %v, want %v", err, tt.want)
			}
		})
	}
	if _, err := build(fullMatch(), nil); !errors.Is(err, kernel.ErrRules) {
		t.Errorf("without a decoder: %v", err)
	}
}

func TestNewNeedsTheBalance(t *testing.T) {
	t.Parallel()
	// No technology changes these numbers, so the content is still valid without them.
	for number, want := range map[string]error{
		"province_building_slots": economy.ErrBalance,
		"recruitment_queue_limit": military.ErrBalance,
		"market_history_hours":    trade.ErrBalance,
		"research_queue_limit":    tech.ErrBalance,
		"spy_maximum":             espionage.ErrBalance,
		"call_answer_hours":       diplomacy.ErrBalance,
		"congress_years":          diplomacy.ErrBalance,
		"conference_hours":        diplomacy.ErrBalance,
		"war_points_town":         diplomacy.ErrBalance,
		"score_delay_hours":       victory.ErrBalance,
	} {
		files := fstest.MapFS{}
		root := os.DirFS("../../../../content")
		err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := fs.ReadFile(root, name)
			data = bytes.Replace(data, []byte("key: "+number), []byte("key: other"), 1)
			files[name] = &fstest.MapFile{Data: data}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		config := fullMatch()
		if config.Content, err = content.Load(files); err != nil {
			t.Fatal(err)
		}
		if _, err := New(config); !errors.Is(err, want) {
			t.Errorf("without %s: New() = %v, want %v", number, err, want)
		}
	}
}

func TestVisionRanges(t *testing.T) {
	t.Parallel()
	set := realContent()
	params, err := visionParams(set)
	if err != nil {
		t.Fatal(err)
	}
	for key, u := range set.Units.All() {
		want := u.Vision
		if u.Class == "" {
			p, _ := set.Balance.Get("vision_civilian")
			want = p.Value
		}
		if got := params.Unit(world.Unit{Type: key}); int64(got) != want || want == 0 {
			t.Errorf("%s sees %d hexes, want %d", key, got, want)
		}
	}
	if params.Town < 1 || params.Province < 0 {
		t.Errorf("town %d, province %d", params.Town, params.Province)
	}
	_, err = visionParams(worldtest.Content())
	if !errors.Is(err, ErrBalance) || !strings.Contains(fmt.Sprint(err), "vision_town") {
		t.Errorf("without balance numbers: %v", err)
	}
	if _, _, err := assemble(worldtest.Content(), decode); !errors.Is(err, ErrBalance) {
		t.Errorf("assemble: %v", err)
	}
	if _, err := Restore(nil, worldtest.Content()); !errors.Is(err, ErrBalance) {
		t.Errorf("Restore: %v", err)
	}
}

func TestSystemsRunOnTime(t *testing.T) {
	t.Parallel()
	m := newTestMatch(t)
	if err := m.State().Relations.Record(diplomacy.AllCauses()[0], 1, 2); err != nil {
		t.Fatal(err)
	}
	before, _ := m.State().Relations.Relation(1, 2)
	if err := runDiplomacy(m.State(), kernel.Tick(kernel.Governance), nil); err != nil {
		t.Fatal(err)
	}
	if after, _ := m.State().Relations.Relation(1, 2); after == before {
		t.Error("relations do not fade")
	}
	grain := m.State().Ledger.Flow(economy.Extraction, "grain")
	if err := runEconomy(m.State(), 300, nil); err != nil {
		t.Error(err)
	}
	if m.State().Ledger.Flow(economy.Extraction, "grain") == grain {
		t.Error("nobody works")
	}
	if err := runGovernance(m.State(), 18_000, nil); err != nil {
		t.Error(err)
	}
	nation := economy.NationAccount(1)
	if credit := m.State().Economy.Finances(m.State().Ledger, 1).CreditLimit; credit <= 0 {
		t.Errorf("credit limit = %d", credit)
	}
	full := economy.Transfer{From: economy.Outside, To: nation, Asset: "grain", Amount: math.MaxInt64, Reason: economy.Extraction}
	full.Amount -= m.State().Ledger.Flow(economy.Extraction, "grain") + m.State().Ledger.Flow(economy.Endowment, "grain")
	if err := m.State().Ledger.Move(full); err != nil {
		t.Fatal(err)
	}
	if err := runEconomy(m.State(), 600, nil); !errors.Is(err, kernel.ErrOverflow) {
		t.Errorf("a full ledger: %v, want ErrOverflow", err)
	}
	m = newTestMatch(t)
	if err := m.State().Ledger.Move(economy.Transfer{
		From: economy.Outside, To: nation, Asset: economy.Money, Amount: 1, Reason: economy.Borrowing,
	}); err != nil {
		t.Fatal(err)
	}
	if err := runGovernance(m.State(), 18_000, nil); !errors.Is(err, economy.ErrNotConserved) {
		t.Errorf("a loan that nobody owes: %v, want ErrNotConserved", err)
	}
}

// If this fails, somebody added a field. Code it in State.State, and decide in the tests of sim/vision
// who may see it: every part of the state needs its type among the roots there.
func TestEveryFieldIsEncoded(t *testing.T) {
	t.Parallel()
	m := newTestMatch(t)
	play(t, m, 60)
	// The hash of a match also covers its systems. What they remember takes most of the time and is no field of the
	// state, so this loop has none of them.
	bare, err := kernel.NewLoop([]byte("sixteen byte seed"), m.State())
	if err != nil {
		t.Fatal(err)
	}
	encode := func() []byte {
		h, err := kernel.HashState(bare)
		if err != nil {
			t.Fatal(err)
		}
		return h[:]
	}
	// The hash of the match covers the same state.
	before, bareBefore := hash(t, m), encode()
	give(t, m, 1, economy.Money, 1)
	if hash(t, m) == before || bytes.Equal(encode(), bareBefore) {
		t.Error("a change to the state does not change both hashes")
	}
	// The hash of the content covers these.
	skip := []string{
		"World.content", "Ledger.assets", "Economy.rules", "Military.rules",
		"Military.finder", // Only working memory.
		"Market.rules", "Market.nations",
		"Market.ways",     // Also working memory.
		"Market.revision", // Only tells vision to look again.
		"Relations.relation", "Relations.reputation", "Relations.nations",
		"Treaties.rules", "Events.content", "Events.revision", "Tech.rules", "Espionage.rules",
		"Treaties.knowledge", "Treaties.bank", "Treaties.realm", "Treaties.pacts", "Tech.changed", // How the parts are connected.
		"Relations.revision", "Treaties.drafts",
		"Treaties.revision",                             // Only tells vision to look again.
		"nation.rules", "Military.nations", "nation.fx", // Follow from what the nations know.
		"State.vision",  // Its system saves it.
		"State.atWar",   // Only for tests, see its comment.
		"State.endTick", // The server gives it, see its comment.
		"World.occupied", "Treaties.wars",
		"Wars.truceTicks", "Wars.memory", "Wars.transfer", "Wars.unrest", "Wars.homelands", // Follow from the content.
		"Wars.foes", "Wars.revision", "Wars.points", // Follow from the wars and the content.
		"Conferences.war", "Conferences.length", "Conferences.pause", "Conferences.least", "Conferences.provinces",
		"Conferences.province", "Conferences.capital", "Conferences.share", "Conferences.ducats", // From the content.
		"Conferences.revision", "Conferences.recognised", "Conferences.claim", "Military.felled", // Only for vision, and nothing between two ticks.
		"Military.struck", "Military.ended", "Market.deals", "Book.acts", // The same, see journalOf in journal_test.go.
		"Market.sales",                                                                                                 // Only for package anticheat, about the last tick.
		"Congress.every", "Congress.voting", "Congress.end", "Congress.nations", "Congress.least", "Congress.revision", // The same.
		"Board.rules", // Follow from the content.
		"Espionage.revision",
		"Duties.answer", "Duties.revision", // From the content, and only tells vision to look again.
		"Ledger.revision", "Economy.revision", "Tech.revision", "Military.revision", // They only tell vision to look again.
		"Military.areas",                         // Follows from what the nations have and know.
		"Economy.network",                        // Follows from the owners, buildings, blockades and capitals.
		"Clause.Term",                            // An interface. The tests of sim/diplomacy check every kind of term.
		"Entry.Rule",                             // The same. The tests of sim/orders check every kind of rule.
		"Book.assets", "Book.most", "Book.pause", // From the content.
		"Courts.rules", "Courts.players", "Courts.revision", "court.minor", "court.lands", "Market.minor", // The same.
		"list.nation",     // The nations of the world, in order.
		"Book.revision",   // Only tells vision to look again.
		"Economy.reserve", // How the parts are connected.
	}
	for _, path := range kerneltest.Unencoded(m.State(), encode, skip...) {
		t.Errorf("%s is not encoded", path)
	}
}

func TestRestoreRefusesDamage(t *testing.T) {
	t.Parallel()
	restoreDamaged := func(damage func(*Match)) error {
		m := newTestMatch(t)
		play(t, m, 10)
		damage(m)
		_, err := restore(snapshot(t, m), realContent(), decodeMarch)
		return err
	}
	if err := restoreDamaged(func(*Match) {}); err != nil {
		t.Fatal(err)
	}
	for name, damage := range map[string]func(*Match){
		"seat of a missing nation": func(m *Match) { m.State().seats[0] = 99 },
		"two seats for a nation":   func(m *Match) { m.State().seats[0] = m.State().seats[1] },
		"nation without a seat":    func(m *Match) { m.State().seats[0] = 0 },
		"account of a missing nation": func(m *Match) {
			if err := m.State().Ledger.Move(economy.Transfer{
				From: economy.Outside, To: economy.NationAccount(99), Asset: economy.Money, Amount: 1, Reason: money,
			}); err != nil {
				t.Error(err)
			}
		},
		"farms on deposits of another match": func(m *Match) {
			config := fullMatch()
			config.Seed = []byte("another seed, 16+")
			other, err := New(config)
			if err != nil {
				t.Error(err)
			}
			m.State().Economy = other.State().Economy
		},
		"money for a unit that nobody recruits": func(m *Match) {
			if err := m.State().Ledger.Move(economy.Transfer{
				From: economy.Outside, To: economy.RecruitmentAccount(1), Asset: economy.Money, Amount: 1, Reason: money,
			}); err != nil {
				t.Error(err)
			}
		},
		"escrow of no offer or treaty": func(m *Match) {
			if err := m.State().Ledger.Move(economy.Transfer{
				From: economy.Outside, To: economy.EscrowAccount(99), Asset: economy.Money, Amount: 1, Reason: money,
			}); err != nil {
				t.Error(err)
			}
		},
		"spies of other nations": func(m *Match) {
			config := fullMatch()
			config.Seats = map[kernel.Seat]string{1: "venice"}
			other, err := New(config)
			if err != nil {
				t.Error(err)
			}
			m.State().Espionage = other.State().Espionage
		},
		"too many spies": func(m *Match) {
			give(t, m, 1, economy.Money, 1_000_000)
			for range 4 {
				if r, err := m.State().Espionage.Recruit(m.State().spyMatch(), 1); err != nil || r != kernel.Accepted {
					t.Error(r, err)
				}
			}
			spies := reflect.ValueOf(m.State().Espionage).Elem().FieldByName("nations").Index(0).FieldByName("spies")
			list := reflect.NewAt(spies.Type(), spies.Addr().UnsafePointer()).Elem()
			list.Set(reflect.AppendSlice(list, list))
		},
		"ledger of other goods": func(m *Match) { m.State().Ledger = economy.NewLedger(worldtest.Content()) },
		"relations of fewer nations": func(m *Match) {
			r, err := diplomacy.NewRelations(realContent(), []world.NationID{1, 2})
			if err != nil {
				t.Error(err)
			}
			m.State().Relations = r
		},
	} {
		if err := restoreDamaged(damage); !errors.Is(err, kernel.ErrEncoding) {
			t.Errorf("%s: %v, want ErrEncoding", name, err)
		}
	}
}

func TestRestoreChecksWhatNationsRemember(t *testing.T) {
	t.Parallel()
	m := newTestMatch(t)
	_, systems, err := assemble(realContent(), decodeMarch)
	if err != nil {
		t.Fatal(err)
	}
	// Vision writes memory that is not its own.
	systems[len(systems)-1].Memory = wrongMemory{}
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), m.State(), systems...)
	if err != nil {
		t.Fatal(err)
	}
	data, err := world.EncodeSnapshot(loop)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restore(data, realContent(), decodeMarch); !errors.Is(err, vision.ErrMemory) {
		t.Errorf("restore() = %v, want ErrMemory", err)
	}
}

type wrongMemory struct{}

func (wrongMemory) State(c *kernel.Coder) {
	memory := []byte("no memory")
	c.Bytes(&memory)
}

func BenchmarkMatch(b *testing.B) {
	m := newTestMatch(b)
	data := snapshot(b, m)
	b.Logf("a snapshot has %d bytes", len(data))
	b.Run("new", func(b *testing.B) {
		for b.Loop() {
			newTestMatch(b)
		}
	})
	b.Run("step", func(b *testing.B) {
		for b.Loop() {
			if err := m.Step(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("snapshot", func(b *testing.B) {
		for b.Loop() {
			snapshot(b, m)
		}
	})
}
