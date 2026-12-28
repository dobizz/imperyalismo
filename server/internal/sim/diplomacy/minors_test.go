package diplomacy

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// salon is a world with England, France and Venice as nations 1, 2 and 3, and the minor nations from 4 on.
type salon struct {
	*testing.T
	w       *world.World
	wars    *Wars
	ledger  *economy.Ledger
	x       *Courts
	a, b, c world.NationID // The minor nations Brunei, Hungary and Kilwa.
}

func newSalon(t *testing.T) *salon {
	t.Helper()
	w := warWorld(t)
	x, err := NewCourts(w)
	if err != nil {
		t.Fatal(err)
	}
	wars, err := NewWars(w)
	if err != nil {
		t.Fatal(err)
	}
	minors := map[string]world.NationID{}
	for n := range w.Minors() {
		minors[n.Key] = n.ID
	}
	s := &salon{t, w, wars, economy.NewLedger(w.Content()), x, minors["brunei"], minors["hungary"], minors["kilwa"]}
	if s.a == 0 || s.b == 0 || s.c == 0 {
		t.Fatalf("minor nations = %v", minors)
	}
	for n := range w.Players() {
		s.must(s.ledger.Move(economy.Transfer{
			From: economy.Outside, To: economy.NationAccount(n.ID), Asset: economy.Money, Amount: 1_000_000 * ducat, Reason: economy.Endowment,
		}))
	}
	return s
}

func (s *salon) must(err error) {
	s.Helper()
	if err != nil {
		s.Fatal(err)
	}
}

// meet lets every nation know every minor one.
func (s *salon) meet() {
	s.Helper()
	if !s.x.Introduce(func(_ world.NationID, id world.ProvinceID) (world.NationID, bool) {
		p, _ := s.w.Province(id)
		return p.Owner, true
	}) {
		s.Fatal("nobody met anybody")
	}
}

func (s *salon) hours(count int) {
	s.Helper()
	for range count {
		s.must(s.x.Hour(s.ledger, s.wars.AtWar))
		s.must(s.x.Validate(s.w, s.wars))
		s.must(s.ledger.Check())
	}
}

func (s *salon) suit(nation, minor world.NationID) Suit {
	s.Helper()
	for _, y := range s.x.Suits(nation) {
		if y.Minor == minor {
			return y
		}
	}
	s.Fatalf("nation %d does not know %d", nation, minor)
	return Suit{}
}

func (s *salon) wantFavour(nation, minor world.NationID, want int) {
	s.Helper()
	if got := s.suit(nation, minor).Favour; got != want {
		s.Errorf("the favour of %d with %d is %d, want %d", nation, minor, got, want)
	}
}

func anyone(world.NationID) bool { return true }

func TestNewCourtsNeedsBalance(t *testing.T) {
	if _, err := NewCourts(worldtest.New()); !errors.Is(err, ErrBalance) {
		t.Errorf("err = %v", err)
	}
}

// The numbers of the design.
func TestCourtRules(t *testing.T) {
	s := newSalon(t)
	if s.x.MostSubsidy() != 200 || s.x.SuitorReputation() != 40 {
		t.Errorf("most subsidy %d, reputation %d", s.x.MostSubsidy(), s.x.SuitorReputation())
	}
	if units, hours := s.x.Garrison(s.b); units != 8 || hours != 8 {
		t.Errorf("Hungary has %d units and gets one every %d hours", units, hours)
	}
	if units, _ := s.x.Garrison(1); units != 0 {
		t.Errorf("England has a garrison of %d", units)
	}
	rules := s.x.Trade()
	if rules.Money != 500*ducat || rules.Hours != 1 || len(rules.Wants) != 2 || len(rules.Sells) < 10 {
		t.Errorf("trade = %+v", rules)
	}
}

func TestIntroduce(t *testing.T) {
	s := newSalon(t)
	if s.x.Suits(1) != nil || s.x.Met(1, s.b) || s.x.Suits(s.b) != nil {
		t.Error("somebody is known at the start")
	}
	before := s.x.Revision()
	if s.x.Introduce(func(_ world.NationID, _ world.ProvinceID) (world.NationID, bool) { return 0, false }) || s.x.Revision() != before {
		t.Error("met without seeing any land")
	}
	hungary, _ := s.w.Nation(s.b)
	if !s.x.Introduce(func(nation world.NationID, id world.ProvinceID) (world.NationID, bool) {
		return s.b, nation == 2 && id == hungary.Capital
	}) || s.x.Revision() == before {
		t.Error("France does not meet Hungary")
	}
	if !s.x.Met(2, s.b) || s.x.Met(1, s.b) || s.x.Met(2, s.a) || s.x.Met(2, 1) || s.x.Met(2, 99) || s.x.Met(99, s.b) {
		t.Error("wrong nations met")
	}
	if list := s.x.Suits(2); len(list) != 1 || list[0] != (Suit{Minor: s.b, Rank: Equal}) {
		t.Errorf("France knows %+v", list)
	}
	// What a nation once knew it does not forget.
	if s.x.Introduce(func(world.NationID, world.ProvinceID) (world.NationID, bool) { return 1, true }) || !s.x.Met(2, s.b) {
		t.Error("forgotten")
	}
}

func TestSubsidyEarnsFavour(t *testing.T) {
	for ducats, want := range map[int64]int{0: 0, 49: 0, 50: 1, 99: 1, 100: 2, 199: 3, 200: 4} {
		s := newSalon(t)
		s.meet()
		s.must(s.x.SetSubsidy(1, s.a, ducats))
		s.hours(1)
		y := s.suit(1, s.a)
		if y.Favour != want || y.Change != want || y.Subsidy != ducats {
			t.Errorf("%d ducats earn %+v, want %d", ducats, y, want)
		}
		if got := s.ledger.Balance(economy.NationAccount(s.a), economy.Money); got != kernel.Quantity(ducats)*ducat {
			t.Errorf("%d ducats: it got %d", ducats, got)
		}
		s.wantFavour(2, s.a, 0)
	}
}

func TestSetSubsidyRefuses(t *testing.T) {
	s := newSalon(t)
	for _, tt := range []struct {
		nation, minor world.NationID
		ducats        int64
		want          error
	}{{1, s.a, -1, ErrTerms}, {1, s.a, 201, ErrTerms}, {1, 2, 50, ErrNation}, {s.b, s.a, 50, ErrNation}, {1, 0, 50, ErrNation}} {
		if err := s.x.SetSubsidy(tt.nation, tt.minor, tt.ducats); !errors.Is(err, tt.want) {
			t.Errorf("%+v: %v", tt, err)
		}
	}
	s.x.End(s.a, 0)
	if err := s.x.SetSubsidy(1, s.a, 50); !errors.Is(err, ErrNation) {
		t.Errorf("a subsidy for nobody: %v", err)
	}
}

func TestFavourFallsWithoutCare(t *testing.T) {
	s := newSalon(t)
	s.meet()
	s.must(s.x.SetSubsidy(1, s.a, 200))
	s.hours(30)
	s.wantFavour(1, s.a, 100) // And no more than that.
	s.must(s.x.SetSubsidy(1, s.a, 0))
	s.hours(1)
	if y := s.suit(1, s.a); y.Favour != 99 || y.Change != -1 {
		t.Errorf("after an hour without care: %+v", y)
	}
	s.hours(120)
	if y := s.suit(1, s.a); y.Favour != 0 || y.Change != 0 {
		t.Errorf("in the end: %+v", y)
	}
}

func TestTradeEarnsFavour(t *testing.T) {
	s := newSalon(t)
	s.meet()
	s.x.Traded(1, s.a, 60*ducat)
	s.hours(1)
	s.wantFavour(1, s.a, 0)
	s.x.Traded(s.a, 1, 40*ducat) // In either direction, and it adds up.
	s.hours(1)
	s.wantFavour(1, s.a, 1)
	s.x.Traded(1, s.a, 1000*ducat) // One point an hour, and what is far too much is lost.
	s.hours(2)
	s.wantFavour(1, s.a, 3)
	s.hours(1)
	s.wantFavour(1, s.a, 2)
	s.x.Traded(1, 2, 1000*ducat) // No minor nation is in this.
	s.hours(1)
	s.wantFavour(1, s.a, 1)
	s.must(s.x.SetSubsidy(1, s.a, 200))
	s.x.Traded(1, s.a, 100*ducat)
	s.hours(1)
	s.wantFavour(1, s.a, 6) // Both together.
}

func TestSubsidyRunsDry(t *testing.T) {
	s := newSalon(t)
	s.meet()
	account := economy.NationAccount(1)
	s.must(s.ledger.Move(economy.Transfer{
		From: account, To: economy.Outside, Asset: economy.Money,
		Amount: s.ledger.Balance(account, economy.Money) - 250*ducat, Reason: economy.Upkeep,
	}))
	s.must(s.x.SetSubsidy(1, s.a, 100))
	s.hours(2)
	s.wantFavour(1, s.a, 4)
	s.hours(1) // Only 50 are left, and none of them is taken.
	if y := s.suit(1, s.a); y.Subsidy != 0 || !y.Unpaid || y.Favour != 3 || s.ledger.Balance(account, economy.Money) != 50*ducat {
		t.Errorf("unpaid: %+v with %d left", y, s.ledger.Balance(account, economy.Money))
	}
	s.must(s.x.SetSubsidy(1, s.a, 50))
	if s.suit(1, s.a).Unpaid {
		t.Error("a new subsidy does not clear the notice")
	}
}

func TestRankSaysNoMore(t *testing.T) {
	s := newSalon(t)
	s.meet()
	s.must(s.x.SetSubsidy(1, s.a, 100))
	s.must(s.x.SetSubsidy(2, s.a, 50))
	s.hours(1)
	for nation, want := range map[world.NationID]Rank{1: Ahead, 2: Behind, 3: Behind} {
		if got := s.suit(nation, s.a).Rank; got != want {
			t.Errorf("nation %d is %d, want %d", nation, got, want)
		}
	}
	s.must(s.x.SetSubsidy(1, s.a, 0))
	s.hours(1) // 1 and 2.
	s.must(s.x.SetSubsidy(2, s.a, 0))
	s.must(s.x.SetSubsidy(1, s.a, 50))
	s.hours(1) // 2 and 1.
	if s.suit(1, s.a).Rank != Ahead || s.suit(2, s.a).Rank != Behind {
		t.Error("the order did not turn")
	}
	s.must(s.x.SetSubsidy(1, s.a, 0))
	s.must(s.x.SetSubsidy(2, s.a, 50))
	s.hours(1) // 1 and 2.
	s.must(s.x.SetSubsidy(1, s.a, 100))
	s.must(s.x.SetSubsidy(2, s.a, 50))
	s.hours(1)
	if s.suit(1, s.a).Rank != Equal || s.suit(2, s.a).Rank != Equal || s.suit(3, s.a).Rank != Behind {
		t.Error("3 and 3 are not equal")
	}
}

func TestChoice(t *testing.T) {
	s := newSalon(t)
	s.meet()
	s.must(s.x.SetSubsidy(1, s.a, 200))
	s.hours(24)
	if _, ok := s.x.Choice(s.a, anyone); ok {
		t.Error("it joins at 96")
	}
	s.must(s.x.SetSubsidy(2, s.a, 200))
	s.hours(1)
	if best, ok := s.x.Choice(s.a, anyone); !ok || best != 1 {
		t.Errorf("it joins %d, %t", best, ok)
	}
	if _, ok := s.x.Choice(s.a, func(world.NationID) bool { return false }); ok {
		t.Error("it joins a nation that is not fit")
	}
	if _, ok := s.x.Choice(s.b, anyone); ok {
		t.Error("another one joins")
	}
	s.hours(24)
	if _, ok := s.x.Choice(s.a, anyone); ok {
		t.Error("it does not wait while two are equal")
	}
	if best, ok := s.x.Choice(s.a, func(n world.NationID) bool { return n != 1 }); !ok || best != 2 {
		t.Errorf("without England it joins %d, %t", best, ok)
	}
	s.x.End(s.a, 2)
	if _, ok := s.x.Choice(s.a, anyone); ok {
		t.Error("it joins again")
	}
	if _, ok := s.x.Choice(1, anyone); ok {
		t.Error("England joins somebody")
	}
}

func TestEnd(t *testing.T) {
	s := newSalon(t)
	s.meet()
	s.must(s.x.SetSubsidy(1, s.a, 200))
	s.must(s.x.SetSubsidy(2, s.a, 50))
	s.hours(2)
	s.x.End(s.a, 1)
	s.x.End(s.a, 2) // Too late.
	s.x.End(s.b, 0)
	s.x.End(1, 0) // No minor nation.
	for _, tt := range []struct {
		nation, minor world.NationID
		want          Suit
	}{
		{1, s.a, Suit{Minor: s.a, Fate: Joined, Mine: true, Courted: true}},
		{2, s.a, Suit{Minor: s.a, Fate: Joined, Courted: true}},
		{3, s.a, Suit{Minor: s.a, Fate: Joined}},
		{1, s.b, Suit{Minor: s.b, Fate: Gone}},
	} {
		if got := s.suit(tt.nation, tt.minor); got != tt.want {
			t.Errorf("nation %d sees %+v, want %+v", tt.nation, got, tt.want)
		}
	}
	if s.x.Fate(s.a) != Joined || s.x.Fate(s.b) != Gone || s.x.Fate(s.c) != Free || s.x.Fate(1) != Gone {
		t.Error("wrong fates")
	}
	if got := maps.Collect(s.x.Joined()); len(got) != 1 || got[s.a] != 1 {
		t.Errorf("joined: %v", got)
	}
	s.x.End(s.c, 2)
	for minor := range s.x.Joined() {
		if minor != s.a {
			t.Errorf("nation %d comes first", minor)
		}
		break
	}
	before := s.ledger.Balance(economy.NationAccount(s.a), economy.Money)
	s.must(s.x.Hour(s.ledger, s.wars.AtWar))
	if s.ledger.Balance(economy.NationAccount(s.a), economy.Money) != before {
		t.Error("somebody still pays")
	}
}

func TestWarEndsFavour(t *testing.T) {
	s := newSalon(t)
	s.meet()
	s.must(s.x.SetSubsidy(1, s.a, 200))
	s.hours(3)
	s.must(s.wars.Declare(0, 1, s.a, false))
	s.x.Offend(1, s.a)
	if y := s.suit(1, s.a); y.Favour != 0 || y.Subsidy != 0 {
		t.Errorf("at war: %+v", y)
	}
	s.x.Traded(1, s.a, 100*ducat)
	s.hours(1)
	s.wantFavour(1, s.a, 0)
	s.wars.Finish(s.a)
	if s.wars.AtWar(1, s.a) || len(s.wars.Truces(1, 0)) != 0 {
		t.Error("the war is not over")
	}
}

func TestFinishLeavesOtherWars(t *testing.T) {
	s := newSalon(t)
	s.must(s.wars.Declare(0, 1, 2, false))
	s.must(s.wars.Declare(0, 1, s.a, false))
	s.must(s.wars.Declare(0, 3, s.a, false))
	s.must(s.wars.End(5, 3, s.a))
	s.wars.Finish(s.a)
	if !s.wars.AtWar(1, 2) || s.wars.AtWar(1, s.a) || len(s.wars.Truces(3, 5)) != 0 {
		t.Error("wrong wars are left")
	}
}

func TestConquestCostsFavourElsewhere(t *testing.T) {
	s := newSalon(t)
	s.meet()
	for _, minor := range []world.NationID{s.a, s.b, s.c} {
		s.must(s.x.SetSubsidy(1, minor, 200))
	}
	s.must(s.x.SetSubsidy(2, s.b, 200))
	s.hours(6)
	if !s.x.Conquered(s.a, 1) {
		t.Fatal("not counted")
	}
	s.wantFavour(1, s.a, 24) // The war itself has ended that already.
	s.wantFavour(1, s.b, 4)
	s.wantFavour(1, s.c, 4)
	s.wantFavour(2, s.b, 24)
	if s.x.Conquered(s.a, 1) {
		t.Error("counted twice")
	}
	if !s.x.Conquered(s.b, 1) || s.x.Conquered(2, 1) {
		t.Error("wrong victims count")
	}
	s.wantFavour(1, s.c, 0) // It does not fall below.
}

type savedCourts struct{ *Courts }

func (s savedCourts) bytes(t *testing.T) []byte {
	t.Helper()
	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), s.Courts)
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCourtsAreSaved(t *testing.T) {
	s := newSalon(t)
	s.meet()
	s.must(s.x.SetSubsidy(1, s.a, 200))
	s.x.Traded(2, s.b, 130*ducat)
	s.hours(2)
	s.x.Conquered(s.c, 3)
	s.x.End(s.c, 0)
	data := (savedCourts{s.x}).bytes(t)
	back, err := NewCourts(s.w)
	s.must(err)
	if _, err := kernel.DecodeState(data, back); err != nil {
		t.Fatal(err)
	}
	for n := range s.w.Players() {
		if !slices.Equal(back.Suits(n.ID), s.x.Suits(n.ID)) {
			t.Errorf("%s sees %+v, want %+v", n.Key, back.Suits(n.ID), s.x.Suits(n.ID))
		}
	}
	if string((savedCourts{back}).bytes(t)) != string(data) {
		t.Error("the state differs")
	}
}

func TestValidateCourts(t *testing.T) {
	for name, tt := range map[string]struct {
		damage func(*salon, *court)
		want   string
	}{
		"nothing":               {func(*salon, *court) {}, ""},
		"no such fate":          {func(_ *salon, c *court) { c.fate = 9 }, "a fate"},
		"gone with land":        {func(_ *salon, c *court) { c.fate = Gone }, "a fate"},
		"met by nobody":         {func(_ *salon, c *court) { c.met |= 1 << 9 }, "known to nobody"},
		"courted by a stranger": {func(_ *salon, c *court) { c.met, c.suitors = 0, 2 }, "known to nobody"},
		"an heir of a free one": {func(_ *salon, c *court) { c.heir = 1 }, "joined a wrong nation"},
		"suitors of a free one": {func(_ *salon, c *court) { c.suitors = 2 }, "joined a wrong nation"},
		"too much favour":       {func(_ *salon, c *court) { c.suits[0].favour = 101 }, "impossible"},
		"less than none":        {func(_ *salon, c *court) { c.suits[0].favour = -1 }, "impossible"},
		"too much subsidy":      {func(_ *salon, c *court) { c.suits[0].subsidy = 201 }, "impossible"},
		"too much trade":        {func(_ *salon, c *court) { c.suits[0].traded = 201 * ducat }, "impossible"},
		"a strange change":      {func(_ *salon, c *court) { c.suits[0].change = -101 }, "impossible"},
		"paid and unpaid":       {func(_ *salon, c *court) { c.suits[0].unpaid = true }, "impossible"},
		"favour of a stranger":  {func(_ *salon, c *court) { c.met = 0 }, "can have none"},
		"favour in war":         {func(s *salon, _ *court) { s.must(s.wars.Declare(0, 1, s.a, false)) }, "can have none"},
	} {
		s := newSalon(t)
		s.meet()
		s.must(s.x.SetSubsidy(1, s.a, 50))
		s.hours(1)
		tt.damage(s, s.x.find(s.a))
		err := s.x.Validate(s.w, s.wars)
		if (err == nil) != (tt.want == "") || err != nil && (!errors.Is(err, ErrCourts) || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: %v, want %q", name, err, tt.want)
		}
	}
}
