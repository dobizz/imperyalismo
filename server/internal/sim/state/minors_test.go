package state

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// playersOnly returns the content that ships with the game without its minor nations, for tests in which they would
// only be in the way, and for matches from before there were any.
var playersOnly = sync.OnceValue(func() *content.Set {
	files := fstest.MapFS{}
	root := os.DirFS("../../../../content")
	if err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || name == "nations/minor.yaml" {
			return err
		}
		data, err := fs.ReadFile(root, name)
		files[name] = &fstest.MapFile{Data: data}
		return err
	}); err != nil {
		panic(err)
	}
	set, err := content.Load(files)
	if err != nil {
		panic(err)
	}
	return set
})

// beforeMinors takes out of a state without minor nations what versions 12 and 14 say about each nation: that it is none.
func beforeMinors(s *State, data []byte) []byte { return withoutStatus(s, data, 0) }

// beforeFalls takes out of a state what version 14 says about each nation: that it has not fallen.
func beforeFalls(s *State, data []byte) []byte { return withoutStatus(s, data, 1) }

// withoutStatus takes out the bytes about the status of each nation, except for the first ones.
func withoutStatus(s *State, data []byte, keep int) []byte {
	const status = 2 // Whether it is a minor nation, and whether it has fallen.
	data = slices.Clone(data)
	at := 0
	for n := range s.World.Nations() {
		key := append([]byte{byte(len(n.Key))}, n.Key...) //nolint:gosec // Keys are short.
		at += bytes.Index(data[at:], key) + len(key)
		_, size := binary.Uvarint(data[at:]) // The capital.
		data = slices.Delete(data, at+size+keep, at+size+status)
	}
	return data
}

// withMinors gives eventContent the minor nations back.
func withMinors(files fstest.MapFS) {
	data, err := os.ReadFile("../../../../content/nations/minor.yaml")
	if err != nil {
		panic(err)
	}
	files["nations/minor.yaml"] = &fstest.MapFile{Data: data}
}

// quickCourts lets minor nations join at a favour of 12, which is three hours of the largest subsidy.
func quickCourts(files fstest.MapFS) {
	file := files["balance/diplomacy.yaml"]
	file.Data = regexp.MustCompile(`(key: minor_favour_joins .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}12"))
}

// The seats of a parlour.
const scottish = "scotland"

// parlour is a match of England, France and Venice, with much money, who all have a unit in sight of Edinburgh.
type parlour struct {
	*testing.T
	m                              *Match
	england, france, venice, minor world.NationID
}

func newParlour(t *testing.T) *parlour {
	t.Helper()
	config := fullMatch()
	config.Content = eventContent(t, "war_declared", quickCourts, shortSieges, shortTransfer, withMinors)
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france", 3: "venice"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	p := &parlour{T: t, m: m, england: nationAt(t, m, 1), france: nationAt(t, m, 2), venice: nationAt(t, m, 3)}
	for n := range m.State().World.Minors() {
		if n.Key == scottish {
			p.minor = n.ID
		}
	}
	for _, n := range []world.NationID{p.england, p.france, p.venice} {
		setMoney(t, m, n, 100_000_000)
		addUnits(t, m, n, "pikemen", p.town().Neighbours()[int(n)], 1)
	}
	reattach(t, m)
	steps(t, m, 1) // Now they have met.
	return p
}

func (p *parlour) state() *State { return p.m.State() }

// town returns the hex of the capital of Scotland.
func (p *parlour) town() world.Hex {
	p.Helper()
	n, _ := p.state().World.Nation(p.minor)
	return townAt(p.T, p.m, n.Capital)
}

func (p *parlour) pay(seat kernel.Seat, ducats uint32) {
	p.Helper()
	p.want(seat, subsidyCommand(scottish, ducats), kernel.Accepted)
}

func (p *parlour) want(seat kernel.Seat, command *pb.Command, want kernel.Result) {
	p.Helper()
	if got := send(p.T, p.m, seat, command); got != want {
		p.Errorf("seat %d: %v gives %d, want %d", seat, command, got, want)
	}
}

// hour runs the match to just after the next hour.
func (p *parlour) hour() {
	p.Helper()
	steps(p.T, p.m, (p.m.Tick()/hour+1)*hour+1)
}

func (p *parlour) view(seat kernel.Seat) *pb.MinorNation {
	p.Helper()
	view, _ := p.m.View(seat)
	for _, n := range view.GetMinorNations() {
		if n.GetNation() == scottish {
			return n
		}
	}
	return nil
}

func (p *parlour) land(owner world.NationID) (count int) {
	for at := range p.state().World.Provinces() {
		if at.Owner == owner {
			count++
		}
	}
	return count
}

func (p *parlour) units() (count int) {
	for u := range p.state().World.Units() {
		if u.Owner == p.minor {
			count++
		}
	}
	return count
}

func (p *parlour) estate(nation world.NationID) map[economy.Asset]kernel.Quantity {
	return maps.Collect(p.state().Ledger.Balances(economy.NationAccount(nation)))
}

func (p *parlour) reload() *Match {
	p.Helper()
	m, err := restore(snapshot(p.T, p.m), p.state().World.Content(), decode)
	if err != nil {
		p.Fatal(err)
	}
	return m
}

// vassals checks how many vassals a nation is scored by.
func (p *parlour) vassals(m *Match, seat kernel.Seat, want int64) {
	p.Helper()
	if got := measured(p.T, m, seat).Vassals; got != want {
		p.Errorf("seat %d counts %d vassals, want %d", seat, got, want)
	}
}

func subsidyCommand(nation string, ducats uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_SubsidizeMinorNation{SubsidizeMinorNation: &pb.SubsidizeMinorNation{Nation: nation, Ducats: ducats}}}
}

// The check of task P6-09: a subsidised minor nation joins the best suitor at the threshold, and not before.
func TestMinorNationJoinsTheBestSuitor(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	p.pay(1, 200)
	p.pay(2, 150)
	land := p.land(p.england)
	for hours := 1; hours <= 2; hours++ {
		p.hour()
		if a, b := p.view(1), p.view(2); a.GetFavour() != uint32(4*hours) || a.GetChange() != 4 || a.GetRank() != pb.SuitorRank_SUITOR_RANK_AHEAD || //nolint:gosec // Small.
			b.GetFavour() != uint32(3*hours) || b.GetRank() != pb.SuitorRank_SUITOR_RANK_BEHIND || a.GetSubsidy() != 200 { //nolint:gosec // Small.
			t.Fatalf("after %d hours England sees %v and France %v", hours, a, b)
		}
		if p.state().Courts.Fate(p.minor) != diplomacy.Free {
			t.Fatal("it joined too early")
		}
		p.vassals(p.m, 1, 0)
	}
	saved := p.reload() // In the middle.
	steps(t, p.m, 3*hour-1)
	if p.land(p.england) != land {
		t.Fatal("it joined too early")
	}
	if p.estate(p.minor)[economy.Money] == 0 || len(marketOf(t, p.m, 1).GetOffers()) == 0 {
		t.Fatal("Scotland has no money or no goods")
	}
	steps(t, p.m, 3*hour+1)
	steps(t, saved, 3*hour+1)
	if hash(t, p.m) != hash(t, saved) {
		t.Error("the restored match went differently")
	}
	if p.land(p.england) != land+2 || p.land(p.minor) != 0 || p.units() != 0 || len(p.estate(p.minor)) != 0 {
		t.Errorf("England has %d provinces, Scotland %d with %d units and %v", p.land(p.england), p.land(p.minor), p.units(), p.estate(p.minor))
	}
	for seat, want := range map[kernel.Seat]*pb.MinorNation{
		1: {Fate: pb.MinorFate_MINOR_FATE_JOINED_VIEWER, Courted: true},
		2: {Fate: pb.MinorFate_MINOR_FATE_JOINED_OTHER, Courted: true},
		3: {Fate: pb.MinorFate_MINOR_FATE_GONE},
	} {
		if got := p.view(seat); got.GetFate() != want.GetFate() || got.GetCourted() != want.GetCourted() || got.GetSubsidy() != 0 || got.GetFavour() != 0 {
			t.Errorf("seat %d sees %v, want %v", seat, got, want)
		}
	}
	if got := marketOf(t, p.m, 1).GetOffers(); len(got) != 0 {
		t.Errorf("open offers: %v", got)
	}
	// It counts like a vassal for England only, however the match goes on.
	for _, m := range []*Match{p.m, saved, p.reload()} {
		p.vassals(m, 1, 1)
		p.vassals(m, 2, 0)
	}
	// It costs England nothing in the eyes of others, and the land works from now on.
	if reputation(t, p.m, 1) != reputation(t, p.m, 3) {
		t.Error("the reputation of England changed")
	}
	nextEconomyTick(t, p.m)
	view, _ := p.m.View(1)
	if len(view.GetEconomy().GetProvinces()) != land+2 {
		t.Errorf("England governs %d provinces", len(view.GetEconomy().GetProvinces()))
	}
	// Nothing can be done with it any more.
	p.want(2, subsidyCommand(scottish, 50), kernel.NotAble)
	p.want(2, warCommand(scottish), kernel.NotAble)
	p.want(2, proposeTo(scottish, pays(sender, 5, 0)), kernel.InvalidTarget)
	p.hour()
}

// Two that are equal at the top wait, and so does Scotland, until one of them gets ahead.
func TestEqualSuitorsWait(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	p.pay(1, 200)
	p.pay(2, 200)
	for range 4 {
		p.hour()
	}
	for seat := kernel.Seat(1); seat <= 2; seat++ {
		if got := p.view(seat); got.GetFate() != 0 || got.GetFavour() != 12 || got.GetRank() != pb.SuitorRank_SUITOR_RANK_EQUAL {
			t.Fatalf("seat %d sees %v", seat, got)
		}
	}
	p.pay(1, 0)
	p.hour()
	if p.view(2).GetFate() != pb.MinorFate_MINOR_FATE_JOINED_VIEWER {
		t.Errorf("France sees %v", p.view(2))
	}
}

// A nation that is not fit gets nothing, and does not keep others from it.
func TestUnfitSuitor(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(*parlour){
		"a bad name": func(p *parlour) {
			for {
				if r, _ := p.state().Relations.Reputation(p.england); r < 40 {
					return
				}
				if err := p.state().Relations.Record(diplomacy.TreatyBroken, p.england, p.venice); err != nil {
					p.Fatal(err)
				}
			}
		},
		"a bad relation": func(p *parlour) {
			if err := p.state().Relations.Record(diplomacy.SpyCaught, p.england, p.minor); err != nil {
				p.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newParlour(t)
			p.pay(1, 200)
			p.hour()
			p.hour()
			spoil(p)
			p.hour()
			if got := p.view(1); got.GetFavour() != 12 || got.GetFate() != 0 {
				t.Fatalf("England sees %v", got)
			}
			p.pay(2, 200)
			for range 3 {
				spoil(p) // Time heals.
				p.hour()
			}
			if p.view(2).GetFate() != pb.MinorFate_MINOR_FATE_JOINED_VIEWER {
				t.Errorf("France sees %v", p.view(2))
			}
		})
	}
	t.Run("bankrupt", func(t *testing.T) {
		t.Parallel()
		p := newParlour(t)
		if !p.state().suits(p.england, p.minor) {
			t.Error("England is not fit at the start")
		}
		makeBankrupt(t, p.m, 1)
		if p.state().suits(p.england, p.minor) {
			t.Error("a bankrupt nation is fit")
		}
		p.want(1, subsidyCommand(scottish, 50), kernel.NotAble)
		p.want(1, subsidyCommand(scottish, 0), kernel.Accepted)
	})
}

func TestSubsidyThatRunsDry(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	p.pay(1, 200)
	p.hour()
	setMoney(t, p.m, p.england, 0)
	// The income of an hour is less than the subsidy, and what comes in goes to France.
	steps(t, p.m, (p.m.Tick()/hour+1)*hour-1)
	setMoney(t, p.m, p.england, 1000)
	steps(t, p.m, p.m.Tick()+2)
	if got := p.view(1); got.GetSubsidy() != 0 || !got.GetUnpaid() || got.GetFavour() != 3 || got.GetChange() != -1 {
		t.Errorf("England sees %v", got)
	}
	if got := p.view(2); got.GetUnpaid() {
		t.Errorf("France sees %v", got)
	}
}

func TestSubsidyCommands(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	missing := send(t, p.m, 1, subsidyCommand("atlantis", 50))
	for name, tt := range map[string]struct {
		nation string
		ducats uint32
		want   kernel.Result
	}{
		"no name":            {"", 50, kernel.Malformed},
		"a player":           {"france", 50, missing},
		"oneself":            {"england", 50, missing},
		"one that is hidden": {"brunei", 50, missing},
		"too much":           {scottish, 201, kernel.Malformed},
		"far too much":       {scottish, 1<<32 - 1, kernel.Malformed},
		"nothing":            {scottish, 0, kernel.Accepted},
	} {
		if got := send(t, p.m, 1, subsidyCommand(tt.nation, tt.ducats)); got != tt.want {
			t.Errorf("%s: %d, want %d", name, got, tt.want)
		}
	}
	// Every command that names a nation answers for a hidden one as for a missing one.
	for name, command := range map[string]func(string) *pb.Command{
		"war": warCommand, "tariff": func(n string) *pb.Command { return tariffCommand(n, 5) },
		"embargo": func(n string) *pb.Command { return embargoCommand(n, true) },
		"offer":   func(n string) *pb.Command { return postCommand(sells, "grain", 1, 100, n) },
		"propose": func(n string) *pb.Command { return proposeTo(n, pays(sender, 5, 0)) },
		"accept":  func(n string) *pb.Command { return acceptFrom(n, 1) }, "close": func(n string) *pb.Command { return closeWith(n, 1) },
		"break": func(n string) *pb.Command { return breakWith(n, 1) }, "conference": openOn,
		"demands": func(n string) *pb.Command { return demandOf(n, 5) },
		"call":    func(n string) *pb.Command { return answer("france", n, true) },
		"third":   func(n string) *pb.Command { return proposeTo("france", embargoTerm(true, false, n, 5)) },
	} {
		if hidden, missing := send(t, p.m, 1, command("brunei")), send(t, p.m, 1, command("atlantis")); hidden != missing {
			t.Errorf("%s: %d for a hidden nation and %d for a missing one", name, hidden, missing)
		}
	}
	view, _ := p.m.View(1)
	if len(view.GetMinorNations()) != 1 {
		t.Errorf("England knows %v", view.GetMinorNations())
	}
}

// No spy goes to a minor nation, neither by its name nor by its land.
func TestNoSpiesInMinorNations(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	p.want(1, recruitSpyCommand(), kernel.Accepted)
	for _, mission := range []pb.SpyMission{scouts, sabotages} {
		p.want(1, spyInCommand(1, mission, "edinburgh"), kernel.InvalidTarget)
	}
	p.want(1, stealCommand(1, scottish, "printing"), kernel.InvalidTarget)
}

// The other parts of diplomacy do not work with a minor nation.
func TestWhatMinorNationsDecline(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	for name, term := range map[string]*pb.TreatyTerm{
		"a gift": pays(sender, 5000, 0), "an embassy": embassyTerm(48), "a pact": pactTerm(diplomacy.PactAlliance),
	} {
		before := p.estate(p.england)
		if got := send(t, p.m, 1, proposeTo(scottish, term)); got != kernel.Accepted {
			t.Errorf("%s: %d", name, got)
		}
		if n := len(p.state().Treaties.Of(p.england)); n != 0 || p.estate(p.england)[economy.Money] < before[economy.Money] {
			t.Errorf("%s: %d treaties are left", name, n)
		}
	}
	p.want(1, proposeTo("france", embargoTerm(true, false, scottish, 5)), send(t, p.m, 1, proposeTo("france", embargoTerm(true, false, "atlantis", 5))))
}

func TestWarOnAMinorNation(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	p.pay(1, 200)
	p.hour()
	name := reputation(t, p.m, 1)
	p.want(1, warCommand(scottish), kernel.Accepted)
	if reputation(t, p.m, 1) >= name {
		t.Error("a war without a cause costs nothing")
	}
	if got := p.view(1); got.GetFavour() != 0 || got.GetSubsidy() != 0 {
		t.Errorf("England sees %v", got)
	}
	p.want(1, subsidyCommand(scottish, 50), kernel.NotAble)
	if w := warfare(t, p.m, 2).GetWars(); len(w) != 1 || w[0].GetDefender() != scottish {
		t.Errorf("France sees %v", w)
	}
	// Peace with a condition is declined, and plain peace accepted at once.
	p.want(1, proposeTo(scottish, peaceTerm(), pays(sender, 5000, 0)), kernel.Accepted)
	if !p.state().Wars.AtWar(p.england, p.minor) || len(p.state().Treaties.Of(p.england)) != 0 {
		t.Error("it took peace with a condition")
	}
	p.want(1, proposeTo(scottish, peaceTerm()), kernel.Accepted)
	if p.state().Wars.AtWar(p.england, p.minor) || len(p.state().Treaties.Of(p.england)) != 0 {
		t.Error("it declines peace")
	}
	p.want(1, warCommand(scottish), kernel.NotAble) // There is a truce.
}

// A minor nation in a war joins nobody.
func TestNoJoiningDuringAWar(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	p.pay(1, 200)
	p.want(3, warCommand(scottish), kernel.Accepted)
	for range 4 {
		p.hour()
	}
	if got := p.view(1); got.GetFavour() != 12 || got.GetFate() != 0 {
		t.Fatalf("England sees %v", got)
	}
	p.want(3, proposeTo(scottish, peaceTerm()), kernel.Accepted)
	if err := p.state().World.Occupy(p.first(), p.venice, p.m.Tick()); err != nil {
		t.Fatal(err)
	}
	if !p.state().troubled(p.minor) {
		t.Error("an occupation is no trouble")
	}
	if err := p.state().World.Occupy(p.first(), 0, 0); err != nil {
		t.Fatal(err)
	}
	p.hour()
	if p.view(1).GetFate() != pb.MinorFate_MINOR_FATE_JOINED_VIEWER {
		t.Errorf("after the peace England sees %v", p.view(1))
	}
}

// first returns the first province of Scotland.
func (p *parlour) first() world.ProvinceID {
	for at := range p.state().World.Provinces() {
		if at.Owner == p.minor {
			return at.ID
		}
	}
	return 0
}

func TestConquestOfAMinorNation(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	s := p.state()
	var kilwa world.NationID
	for n := range s.World.Minors() {
		if n.Key == "kilwa" {
			kilwa = n.ID
		}
	}
	addUnits(t, p.m, p.england, "pikemen", townAt(t, p.m, capitalOfID(p.m, kilwa)).Neighbours()[0], 1)
	reattach(t, p.m)
	steps(t, p.m, p.m.Tick()+1)
	p.want(1, subsidyCommand("kilwa", 200), kernel.Accepted)
	p.hour()
	p.want(1, warCommand(scottish), kernel.Accepted)
	name := reputation(t, p.m, 1)
	var land []world.ProvinceID
	for at := range s.World.Provinces() {
		if at.Owner == p.minor {
			land = append(land, at.ID)
		}
	}
	take := func(id world.ProvinceID) {
		t.Helper()
		if err := s.World.Occupy(id, p.england, p.m.Tick()); err != nil {
			t.Fatal(err)
		}
		steps(t, p.m, p.m.Tick()+hour+1)
	}
	for u := range s.World.Units() { // Or they would free the town.
		if u.Owner == p.minor {
			if err := s.World.RemoveUnit(u.ID); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if err := s.Military.Dismiss(s.World, p.minor); err != nil {
		t.Fatal(err)
	}
	take(land[0])
	lost := name - reputation(t, p.m, 1)
	if atID(t, p.m, land[0]).Owner != p.england || lost < 5 {
		t.Fatalf("England has it: %+v, and lost %d points", atID(t, p.m, land[0]), lost)
	}
	kilwan := func() uint32 {
		view, _ := p.m.View(1)
		i := slices.IndexFunc(view.GetMinorNations(), func(n *pb.MinorNation) bool { return n.GetNation() == "kilwa" })
		return view.GetMinorNations()[i].GetFavour()
	}
	if kilwan() > 4 { // It had 8 and lost 20.
		t.Errorf("Kilwa has a favour of %d", kilwan())
	}
	if s.Courts.Fate(p.minor) != diplomacy.Free || !s.Wars.AtWar(p.england, p.minor) {
		t.Error("it ends with land left")
	}
	take(land[1])
	if s.Courts.Fate(p.minor) != diplomacy.Gone || s.Wars.AtWar(p.england, p.minor) || p.units() != 0 {
		t.Errorf("Scotland is still there with %d units", p.units())
	}
	p.vassals(p.m, 1, 0) // Conquest is no vassal.
	if name-reputation(t, p.m, 1) > lost {
		t.Error("the second province costs reputation again")
	}
	for seat := kernel.Seat(1); seat <= 3; seat++ {
		if got := p.view(seat); got.GetFate() != pb.MinorFate_MINOR_FATE_GONE {
			t.Errorf("seat %d sees %v", seat, got)
		}
	}
	if err := s.Ledger.Check(); err != nil {
		t.Error(err)
	}
	p.reload()
	p.hour()
}

func capitalOfID(m *Match, nation world.NationID) world.ProvinceID {
	n, _ := m.State().World.Nation(nation)
	return n.Capital
}

func TestGarrisonIsReplaced(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	s := p.state()
	if p.units() != 4 {
		t.Fatalf("%d units at the start", p.units())
	}
	perTown := map[world.Hex]int{}
	for u := range s.World.Units() {
		if u.Owner == p.minor {
			perTown[u.Hex]++
			if !slices.ContainsFunc(slices.Collect(s.Military.Orders()), func(o world.Order) bool {
				return o.Unit == u.ID && o.Stance == world.HoldStance
			}) {
				t.Errorf("unit %d does not hold its place", u.ID)
			}
		}
	}
	if len(perTown) != 2 || perTown[p.town()] != 2 {
		t.Errorf("units at %v", perTown)
	}
	if err := s.Military.Dismiss(s.World, p.minor); err != nil {
		t.Fatal(err)
	}
	govern := func(hours kernel.Tick) {
		t.Helper()
		if err := s.governMinors(hours * hour); err != nil {
			t.Fatal(err)
		}
	}
	for h, want := range map[kernel.Tick]int{8: 1} {
		govern(h - 1)
		if p.units() != 0 {
			t.Error("too early")
		}
		govern(h)
		if p.units() != want {
			t.Errorf("%d units", p.units())
		}
	}
	// None comes to an occupied town. The other one gets them all.
	n, _ := s.World.Nation(p.minor)
	if err := s.World.Occupy(n.Capital, p.england, 0); err != nil {
		t.Fatal(err)
	}
	for h := kernel.Tick(16); h <= 64; h += 8 {
		govern(h)
	}
	inCapital := 0
	for u := range s.World.Units() {
		if u.Owner == p.minor && u.Hex == p.town() {
			inCapital++
		}
	}
	if p.units() != 4 || inCapital > 1 {
		t.Errorf("%d units, %d of them in the occupied capital", p.units(), inCapital)
	}
	// And with no free town at all, none comes.
	for at := range s.World.Provinces() {
		if at.Owner == p.minor && at.Occupier == 0 {
			if err := s.World.Occupy(at.ID, p.england, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.Military.Dismiss(s.World, p.minor); err != nil {
		t.Fatal(err)
	}
	govern(72)
	if p.units() != 0 {
		t.Error("a unit appears in an occupied town")
	}
}

func TestTradeOfMinorNations(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	s := p.state()
	p.hour()
	offers := func(seat kernel.Seat) (sells, wants []*pb.Offer) {
		for _, o := range marketOf(t, p.m, seat).GetOffers() {
			switch {
			case o.GetNation() != scottish:
				t.Errorf("seat %d sees an offer of %s", seat, o.GetNation())
			case o.GetSide() == pb.OfferSide_OFFER_SIDE_SELL:
				sells = append(sells, o)
			default:
				wants = append(wants, o)
			}
		}
		return sells, wants
	}
	sells, wants := offers(1)
	if len(sells) == 0 || len(wants) != 2 {
		t.Fatalf("it sells %v and wants %v", sells, wants)
	}
	// England buys some of the first good, and Scotland gets no more than its stock can be.
	want := sells[0]
	cheap := postCommand(pb.OfferSide_OFFER_SIDE_BUY, want.GetGood(), 5, 3*want.GetPrice(), scottish)
	before := p.estate(p.minor)[economy.Money]
	p.want(1, cheap, kernel.Accepted)
	nextEconomyTick(t, p.m)
	nextEconomyTick(t, p.m)
	if after := p.estate(p.minor)[economy.Money]; after <= before {
		t.Errorf("it had %d and has %d", before, after)
	}
	for range 8 {
		p.hour()
		for good, amount := range p.estate(p.minor) {
			if good != economy.Money && amount > 60*kernel.One {
				t.Errorf("it has %d of %s", amount, good)
			}
		}
	}
	// What it has bought is used up in the next round.
	give(t, p.m, p.minor, "tools", 7*kernel.One)
	p.hour()
	if got := p.estate(p.minor)["tools"]; got != 0 {
		t.Errorf("%d tools are left", got)
	}
	// Without a free province it takes back its offers.
	for at := range s.World.Provinces() {
		if at.Owner == p.minor {
			if err := s.World.Occupy(at.ID, p.venice, p.m.Tick()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.tradeOfMinor(p.m.Tick(), p.minor, s.Courts.Trade()); err != nil {
		t.Fatal(err)
	}
	if err := s.Ledger.Check(); err != nil {
		t.Fatal(err)
	}
	if s.Ledger.Balance(economy.EscrowAccount(1), economy.Money) < 0 {
		t.Error("escrow is broken")
	}
	for _, o := range marketOf(t, p.m, 1).GetOffers() {
		_ = o // The view is only made again in the next tick.
	}
	steps(t, p.m, p.m.Tick()+1)
	if got := marketOf(t, p.m, 1).GetOffers(); len(got) != 0 {
		t.Errorf("offers of an occupied nation: %v", got)
	}
}

// Trade counts for the favour of whoever trades.
func TestTradeWithAMinorNationEarnsFavour(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	give(t, p.m, p.england, "tools", 100*kernel.One)
	give(t, p.m, p.minor, economy.Money, 10_000*kernel.One)
	p.want(1, postCommand(sells, "tools", 100, 3000), kernel.Accepted)
	for range 40 {
		p.hour()
		if p.view(1).GetFavour() > 0 {
			return
		}
	}
	t.Error("no favour after 40 hours")
}

// An ally that has never seen the land of a minor enemy is not called, because the call would name it.
func TestNoCallAgainstAHiddenNation(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	s := p.state()
	var brunei world.NationID
	for n := range s.World.Minors() {
		if n.Key == "brunei" {
			brunei = n.ID
		}
	}
	sign(t, p.m, 1, 2, pactTerm(diplomacy.PactAlliance))
	if err := s.openWar(p.m.Tick(), p.england, brunei, 0); err != nil {
		t.Fatal(err)
	}
	steps(t, p.m, p.m.Tick()+1)
	if calls := callsTo(t, p.m, 2); len(calls) != 0 {
		t.Errorf("France is called: %v", calls)
	}
	if w := warfare(t, p.m, 2).GetWars(); len(w) != 0 {
		t.Errorf("France sees %v", w)
	}
	if w := warfare(t, p.m, 1).GetWars(); len(w) != 0 {
		t.Errorf("England has met nobody and sees %v", w)
	}
}

// Nothing is created or lost, and every state can be saved, whatever players do to minor nations.
func TestRandomPlayWithMinorNations(t *testing.T) {
	t.Parallel()
	for seed := range uint64(4) {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewPCG(seed, 9)) //nolint:gosec // A repeatable test.
			p := newParlour(t)
			s := p.state()
			var minors []world.NationID
			for n := range s.World.Minors() {
				minors = append(minors, n.ID)
			}
			s.Courts.Introduce(func(_ world.NationID, id world.ProvinceID) (world.NationID, bool) {
				at, _ := s.World.Province(id)
				return at.Owner, true
			})
			tick := p.m.Tick()
			for round := range 3000 {
				tick += kernel.Tick(kernel.Economy)
				nation := world.NationID(1 + random.IntN(3)) //nolint:gosec // Small.
				minor := minors[random.IntN(len(minors))]
				n, _ := s.World.Nation(minor)
				var o order
				switch random.IntN(40) {
				case 0, 1, 2, 3, 4, 5:
					o = subsidize{n.Key, 50 * random.Int64N(5)}
				case 6:
					o = declareWar{n.Key}
				case 7:
					for at := range s.World.Provinces() {
						if at.Owner == minor && at.Occupier == 0 && s.Wars.AtWar(nation, minor) {
							if err := s.World.Occupy(at.ID, nation, tick); err != nil {
								t.Fatal(err)
							}
						}
					}
				case 8:
					setMoney(t, p.m, nation, kernel.Quantity(random.Int64N(1_000_000)))
				case 9:
					number, err := s.Treaties.Propose(tick, s.Ledger, nation, minor, []diplomacy.Term{diplomacy.NewPeace()})
					if err == nil {
						if err := s.replyOf(tick, minor, nation, number, []diplomacy.Term{diplomacy.NewPeace()}); err != nil {
							t.Fatal(err)
						}
					}
				}
				if o != nil && o.owns(s, nation) {
					if _, err := o.apply(s, tick, nil, nation); err != nil {
						t.Fatal(err)
					}
				}
				if err := s.transferOccupied(tick); err != nil {
					t.Fatal(err)
				}
				if err := runEconomy(s, tick, nil); err != nil {
					t.Fatalf("round %d: %v", round, err)
				}
				if tick%hour == 0 || random.IntN(60) == 0 {
					if err := s.governMinors(tick); err != nil {
						t.Fatal(err)
					}
				}
				if err := s.Ledger.Check(); err != nil {
					t.Fatal(err)
				}
				if err := s.Courts.Validate(s.World, s.Wars); err != nil {
					t.Fatal(err)
				}
			}
			reattach(t, p.m)
			p.reload()
			ends := map[diplomacy.Fate]int{}
			for _, minor := range minors {
				ends[s.Courts.Fate(minor)]++
			}
			t.Logf("fates: %v", ends)
		})
	}
}

// Venice sees land of Hungary from its own, so the first view tells of Hungary and nothing of it is news in a tick.
func TestFirstViewTellsOfMinorNeighbours(t *testing.T) {
	t.Parallel()
	m, err := New(Config{Content: eventContent(t, "embargo", withMinors), Seed: bytes.Repeat([]byte{7}, 32), Seats: map[kernel.Seat]string{1: "venice", 2: "ming_china"}})
	if err != nil {
		t.Fatal(err)
	}
	view, _ := m.View(1)
	var known []string
	for _, n := range view.GetMinorNations() {
		known = append(known, n.GetNation())
	}
	if !slices.Contains(known, "hungary") || slices.Contains(known, "kilwa") {
		t.Errorf("Venice knows %v at the start", known)
	}
	if !slices.ContainsFunc(view.GetRelations(), func(r *pb.Relation) bool { return r.GetNation() == "hungary" }) {
		t.Error("the relation with Hungary is missing")
	}
	if !slices.ContainsFunc(view.GetMarket().GetPartners(), func(p *pb.TradePartner) bool { return p.GetNation() == "hungary" }) {
		t.Error("Hungary is no trade partner")
	}
}
