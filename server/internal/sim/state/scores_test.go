package state

import (
	"math"
	"regexp"
	"slices"
	"testing"
	"testing/fstest"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// measured returns what a seat is scored by now.
func measured(t *testing.T, m *Match, seat kernel.Seat) victory.Measures {
	t.Helper()
	list, err := m.State().measures()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(x victory.Measures) bool { return x.Nation == nationAt(t, m, seat) })
	if i < 0 {
		t.Fatalf("seat %d is not measured", seat)
	}
	return list[i]
}

func scoresOf(t *testing.T, m *Match) []victory.Score {
	t.Helper()
	list, err := m.State().Scores()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// worthOf returns the net worth of some seats.
func worthOf(t *testing.T, m *Match, seats ...kernel.Seat) (list []int64) {
	t.Helper()
	for _, seat := range seats {
		list = append(list, measured(t, m, seat).NetWorth)
	}
	return list
}

// Goods count at the price that the content names, and money and goods wherever they are.
func TestNetWorthOfOneNation(t *testing.T) {
	t.Parallel()
	m := concert(t)
	start := measured(t, m, english).NetWorth
	england := nationAt(t, m, english)
	changed := func(what string, want int64) {
		t.Helper()
		if got := measured(t, m, english).NetWorth - start; got != want {
			t.Errorf("%s: %d more, want %d", what, got, want)
		}
	}
	// 10 units of wool at 0.25 ducats and 2 of clothing at 4 are 2.5 + 8 = 10.5 ducats.
	give(t, m, england, "wool", 10*kernel.One)
	give(t, m, england, "clothing", 2*kernel.One)
	changed("goods", 10_500)
	give(t, m, england, economy.Money, 5000)
	changed("money", 15_500)

	// Whatever is asked for a good, and however much money is offered for one, changes nothing.
	must(t, m, english, postCommand(sells, "wool", 7, 1_000_000))
	must(t, m, english, postCommand(buys, "wool", 100, 100_000))
	changed("open offers", 15_500)
	must(t, m, english, proposeTo("france", pays(sender, 1_000_000, 0), pays(sender, 2_000_000, 12)))
	changed("a proposal that promises money", 15_500)

	// A payment that is due later belongs to the payer until then, and one that is due at once does not.
	number := numberOf(t, m, english, french)
	before := measured(t, m, french).NetWorth
	must(t, m, french, acceptFrom("england", number))
	changed("a signed treaty", 15_500-1_000_000)
	if got := measured(t, m, french).NetWorth - before; got != 1_000_000 {
		t.Errorf("France has %d more", got)
	}
}

// What a nation borrows never makes it richer.
func TestNetWorthOfLoans(t *testing.T) {
	t.Parallel()
	m := concert(t)
	before := worthOf(t, m, english, french)
	money := treasury(m, french)
	// England lends 1,000 ducats for 1,200.
	sign(t, m, english, french, loanTerm(sender, 1_000_000, 1_200_000, 12, 2))
	after := worthOf(t, m, english, french)
	if after[0]-before[0] != -1_000_000 || after[1]-before[1] != -200_000 || treasury(m, french)-money != 1_000_000 {
		t.Errorf("net worth %v, before the loan %v", after, before)
	}
}

// All that is anywhere in the ledger belongs to somebody, once. Buildings come on top, and loans go off.
func TestNetWorthLeavesNothingOut(t *testing.T) {
	t.Parallel()
	m := concert(t)
	s := m.State()
	capital := func(seat kernel.Seat) string { return capitalOf(t, m, nationAt(t, m, seat)).Key }
	for seat := english; seat <= austrian; seat++ {
		for _, good := range []economy.Asset{"grain", "iron", "arms", "tools", "timber", "lumber", "wool"} {
			give(t, m, nationAt(t, m, seat), good, 500*kernel.One)
		}
	}
	must(t, m, english, queueCommand(capital(english), "road", ""))
	must(t, m, english, recruitCommand(capital(english), "pikemen"))
	must(t, m, danish, prospectCommand(capital(danish)))
	must(t, m, french, postCommand(sells, "wool", 7, 1000))
	must(t, m, venetian, postCommand(buys, "wool", 9, 5000))
	must(t, m, portuguese, postCommand(sells, "iron", 3, 9_000_000))
	must(t, m, danish, proposeTo("austria", pays(sender, 700, 0)))
	sign(t, m, austrian, danish, loanTerm(sender, 1000, 1200, 12, 2), pays(other, 300, 24))
	nextEconomyTick(t, m)

	kinds := map[economy.AccountKind]bool{}
	var all, sum int64
	for _, a := range s.Ledger.Accounts() {
		kinds[a.Kind()] = true
		for asset, amount := range s.Ledger.Balances(a) {
			price := int64(1000)
			if asset != economy.Money {
				p, ok := s.World.Content().Balance.Get("liquidation_price_" + string(asset))
				if !ok {
					t.Fatalf("%s has no price", asset)
				}
				price = p.Value
			}
			all += int64(amount) * price // In millionths of a ducat.
		}
	}
	if len(kinds) != 5 {
		t.Errorf("only %d kinds of accounts are in use", len(kinds))
	}
	for p := range s.World.Provinces() {
		for _, b := range s.Economy.Buildings(p.ID) {
			kind, _ := s.World.Content().Buildings.Get(b.Key)
			all += kind.Cost.Money * 1000
			for _, c := range kind.Cost.Goods {
				all += c.Amount * s.Market.Reference(economy.Asset(c.Good))
			}
		}
	}
	all -= 1200 * 1000 // What Denmark owes.
	for seat := english; seat <= austrian; seat++ {
		sum += measured(t, m, seat).NetWorth
	}
	if low := all/1000 - 6; sum < low || sum > all/1000 { // Each nation is rounded once.
		t.Errorf("the nations have %d, and there is %d", sum, all/1000)
	}
}

func TestNetWorthDoesNotOverflow(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england := nationAt(t, m, 1)
	setMoney(t, m, england, math.MaxInt64/2)
	give(t, m, england, "arms", math.MaxInt64/2) // At 7 ducats each.
	if got := measured(t, m, 1).NetWorth; got != math.MaxInt64 {
		t.Errorf("net worth %d", got)
	}
	if got := scoresOf(t, m); got[0].Nation != england || got[0].Economy < 400 {
		t.Errorf("scores %+v", got)
	}
}

// The food counts by how long it lasts for people and units, and no longer than a day.
func TestFoodSecurity(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england, set := nationAt(t, m, 1), m.State().World.Content()
	for key, good := range set.Goods.All() {
		if good.Tier == content.TierFood {
			drain(t, m, england, economy.Asset(key))
		}
	}
	want := func(what string, hours int64) {
		t.Helper()
		if got := measured(t, m, 1).FoodSecurity; got != hours {
			t.Errorf("%s: %d thousandths of an hour, want %d", what, got, hours)
		}
	}
	want("nothing to eat", 0)
	var people kernel.Quantity
	for p := range m.State().World.Provinces() {
		if p.Owner == england {
			people += m.State().Economy.Population(p.ID)
		}
	}
	// Everybody eats 1 unit in each of the 60 economy ticks of an hour.
	give(t, m, england, "grain", 60*people)
	want("an hour", 1000)
	give(t, m, england, "fish", 60*people)
	want("two hours", 2000)
	// Pikemen eat a unit too, so as many units of them as there are people halve that.
	count := int(people / kernel.One)
	addUnits(t, m, england, "pikemen", townOf(t, m, england), count)
	if got := measured(t, m, 1).FoodSecurity; got < 1000 || got > 1005 { // There is a fraction more of people.
		t.Errorf("with an army: %d thousandths of an hour", got)
	}
	give(t, m, england, "grain", 1000*people*60)
	want("far more than a day", 24_000)
}

// Neither a transport nor a civilian is an army. Defended is an own province at a border with an own land unit in it.
func TestStrengthAndBorders(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	s := m.State()
	england, france := nationAt(t, m, 1), nationAt(t, m, 2)
	want := func(what string, strength, borders int64) {
		t.Helper()
		if got := measured(t, m, 1); got.Strength != strength || got.Borders != borders {
			t.Errorf("%s: strength %d and %d borders, want %d and %d", what, got.Strength, got.Borders, strength, borders)
		}
	}
	want("no army", 0, 0)
	set := s.World.Content()
	pikemen, _ := set.Units.Get("pikemen")
	galleys, _ := set.Units.Get("galleys")

	home := capitalOf(t, m, england)
	if !s.borders(home) {
		t.Fatal("the capital of England has no border")
	}
	town := townOf(t, m, england)
	addUnits(t, m, england, "pikemen", town, 2)
	want("two units in one province", 2*pikemen.Strength, 1)
	addUnits(t, m, england, "pikemen", townOf(t, m, france), 1)
	want("one abroad", 3*pikemen.Strength, 1)
	addUnits(t, m, england, "merchant_ships", town, 1)
	want("a transport", 3*pikemen.Strength, 1)
	if err := s.World.SetStrength(firstUnit(m), 1); err != nil {
		t.Fatal(err)
	}
	want("one that is hurt", 2*pikemen.Strength+1, 1)

	if err := s.World.Occupy(home.ID, france, 1); err != nil {
		t.Fatal(err)
	}
	want("occupied", 2*pikemen.Strength+1, 0)
	if err := s.World.Occupy(home.ID, 0, 0); err != nil {
		t.Fatal(err)
	}

	// Ships do not hold land, and neither does who is aboard one.
	port, ok := harbourAt(s.World, home.ID)
	if !ok {
		t.Fatal("no harbour")
	}
	addUnits(t, m, england, "galleys", port, 1)
	want("a fleet", 2*pikemen.Strength+1+galleys.Strength, 1)
	var units []world.UnitID
	for u := range s.World.Units() {
		if u.Hex == town && u.Type == "pikemen" {
			units = append(units, u.ID)
		}
	}
	for _, id := range units {
		if err := s.World.RemoveUnit(id); err != nil {
			t.Fatal(err)
		}
	}
	want("only the fleet and the one abroad", pikemen.Strength+galleys.Strength, 0)
}

// A province between others of the same nation has no border to defend.
func TestInnerProvincesAreNoBorders(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	s := m.State()
	england := nationAt(t, m, 1)
	var inner world.Province
	for p := range s.World.Provinces() {
		if p.Owner == 0 && !p.Sea && !s.Economy.Coastal(p.ID) && len(s.Economy.LandNeighbours(p.ID)) > 0 {
			inner = p
			break
		}
	}
	if inner.ID == 0 {
		t.Fatal("no province without a coast")
	}
	take := func(id world.ProvinceID, owner world.NationID) {
		t.Helper()
		if err := s.World.SetOwner(id, owner); err != nil {
			t.Fatal(err)
		}
	}
	take(inner.ID, england)
	addUnits(t, m, england, "pikemen", townAt(t, m, inner.ID), 1)
	if got := measured(t, m, 1).Borders; got != 1 {
		t.Errorf("next to nobody's land: %d borders", got)
	}
	for _, id := range s.Economy.LandNeighbours(inner.ID) {
		take(id, england)
	}
	if got := measured(t, m, 1).Borders; got != 0 {
		t.Errorf("among its own: %d borders", got)
	}
	take(s.Economy.LandNeighbours(inner.ID)[0], nationAt(t, m, 2))
	if got := measured(t, m, 1).Borders; got != 1 {
		t.Errorf("next to France: %d borders", got)
	}
}

// Each partner counts once, by its people. A vassal is a vassal and no partner.
func TestTreatiesVassalsAndCongress(t *testing.T) {
	t.Parallel()
	m := concert(t)
	s := m.State()
	people := func(seat kernel.Seat) (sum int64) {
		for p := range s.World.Provinces() {
			if p.Owner == nationAt(t, m, seat) {
				sum += int64(s.Economy.Population(p.ID))
			}
		}
		return sum
	}
	want := func(what string, seat kernel.Seat, treaties, vassals int64) {
		t.Helper()
		if got := measured(t, m, seat); got.Treaties != treaties || got.Vassals != vassals {
			t.Errorf("%s: partners of %d and %d vassals, want %d and %d", what, got.Treaties, got.Vassals, treaties, vassals)
		}
	}
	must(t, m, english, proposeTo("france", embassyTerm(24)))
	want("a proposal", english, 0, 0)
	must(t, m, french, acceptFrom("england", numberOf(t, m, english, french)))
	want("an embassy", english, people(french), 0)
	want("the other side", french, people(english), 0)
	sign(t, m, english, french, tradeTerm(24), pactTerm(diplomacy.PactNonAggression))
	want("three agreements with one", english, people(french), 0)
	sign(t, m, venetian, english, embassyTerm(24))
	want("two partners", english, people(french)+people(venetian), 0)
	sign(t, m, english, danish, pays(sender, 500, 24))
	want("no partnership", english, people(french)+people(venetian), 0)

	sign(t, m, english, portuguese, embassyTerm(24))
	want("before the vassalage", english, people(french)+people(venetian)+people(portuguese), 0)
	sign(t, m, english, portuguese, vassalTerm(other, 10))
	want("a vassal", english, people(french)+people(venetian), 1)
	want("the vassal", portuguese, people(english), 0)
	if err := s.Annals.Record(diplomacy.Annexed{Nation: nationAt(t, m, austrian), By: nationAt(t, m, english), Tick: 1}); err != nil {
		t.Fatal(err)
	}
	want("and an annexed nation", english, people(french)+people(venetian), 2)

	if got := measured(t, m, english); got.Reputation != reputation(t, m, english) || got.Congress != 0 {
		t.Errorf("reputation %d and %d votes won", got.Reputation, got.Congress)
	}
}

// The size of the start is that of 1500, whatever became of the land since.
func TestTheStartIsMeasured(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	s := m.State()
	england := nationAt(t, m, 1)
	var held int64
	var last world.Province
	for p := range s.World.Provinces() {
		if p.Owner == england {
			held++
			last = p
		}
	}
	if got := measured(t, m, 1).Start; got != held || held < 2 {
		t.Errorf("%d provinces at the start, want %d", got, held)
	}
	if err := s.World.SetOwner(last.ID, nationAt(t, m, 2)); err != nil {
		t.Fatal(err)
	}
	if got := measured(t, m, 1).Start; got != held {
		t.Errorf("%d provinces at the start after a loss, want %d", got, held)
	}
}

func TestCongressWinsCount(t *testing.T) {
	t.Parallel()
	m := convention(t)
	adopt(t, m, resolutionOn(condemns, "france", ""))
	for seat, want := range map[kernel.Seat]int64{english: 1, french: 0, danish: 0} {
		if got := measured(t, m, seat).Congress; got != want {
			t.Errorf("seat %d has won %d votes, want %d", seat, got, want)
		}
	}
}

// Wars count for good, also when they are over.
func TestWarContribution(t *testing.T) {
	t.Parallel()
	m := concert(t)
	s := m.State()
	england, france := nationAt(t, m, english), nationAt(t, m, french)
	declare(t, m, english, french)
	s.Wars.Felled(england, france, 250_000) // 3 points.
	s.Wars.Felled(france, england, 100_000) // 1 point.
	check := func(what string) {
		t.Helper()
		if a, b := measured(t, m, english).War, measured(t, m, french).War; a != 3 || b != 1 {
			t.Errorf("%s: %d and %d points", what, a, b)
		}
	}
	check("in the war")
	if err := s.Wars.End(m.Tick(), england, france); err != nil {
		t.Fatal(err)
	}
	check("after it")
	m = reload(t, m)
	check("after a restart")
}

// Who has lost and who never had a seat has no score, and nobody is measured by them.
func TestOnlyPlayersInTheGameAreScored(t *testing.T) {
	t.Parallel()
	m := convention(t) // With minor nations.
	setMoney(t, m, nationAt(t, m, austrian), 1_000_000_000_000)
	before := scoresOf(t, m)
	if len(before) != 6 || before[0].Nation != nationAt(t, m, austrian) || before[1].Economy > 600 {
		t.Fatalf("scores %+v", before)
	}
	must(t, m, austrian, resignCommand())
	after := scoresOf(t, m)
	if len(after) != 5 || slices.ContainsFunc(after, func(x victory.Score) bool { return x.Nation == nationAt(t, m, austrian) }) {
		t.Fatalf("scores %+v", after)
	}
	if after[0].Economy < 700 {
		t.Errorf("the others are still measured by who has lost: %+v", after)
	}
}

// quickScores shows the bands after an hour.
func quickScores(files fstest.MapFS) {
	file := files["balance/score.yaml"]
	file.Data = regexp.MustCompile(`(key: score_delay_hours .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}1"))
}

func scoreboardOf(t *testing.T, m *Match, seat kernel.Seat) *pb.Scoreboard {
	t.Helper()
	view, ok := m.View(seat)
	if !ok {
		t.Fatalf("seat %d sees nothing", seat)
	}
	return view.GetScoreboard()
}

// A match takes a sample every hour and shows it when it is old enough, and goes on in the same way when it is saved in
// between. Nobody hears of a nation that has lost.
func TestScoreboardOfAMatch(t *testing.T) {
	t.Parallel()
	config := fullMatch()
	config.Content = eventContent(t, "war_declared", quickScores)
	config.Seats = map[kernel.Seat]string{1: "england", 2: "france", 3: "venice", 4: "denmark"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	restart := func() *Match {
		x, err := Restore(snapshot(t, m), config.Content)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	addUnits(t, m, nationAt(t, m, 2), "pikemen", townOf(t, m, nationAt(t, m, 2)), 3)
	steps(t, m, 2*hour-1)
	if got := scoreboardOf(t, m, 1); got != nil {
		t.Fatalf("before the first sample is old enough: %v", got)
	}
	restored := restart()
	for _, x := range []*Match{m, restored} {
		steps(t, x, 2*hour)
		first := scoreboardOf(t, x, 1)
		if first.GetTick() != uint32(hour) || len(first.GetNations()) != 4 {
			t.Fatalf("after two hours: %v", first)
		}
		for i, b := range first.GetNations() {
			if key := []string{"denmark", "england", "france", "venice"}[i]; b.GetNation() != key {
				t.Errorf("%s in place of %s", b.GetNation(), key)
			}
			// The leader in strength who also holds a border has 500 + 200 points.
			want := pb.ScoreBand_SCORE_BAND_TRAILING
			if b.GetNation() == "france" {
				want = pb.ScoreBand_SCORE_BAND_STRONG
			}
			if b.GetMilitary() != want || b.GetEconomy() == 0 || b.GetDiplomacy() == 0 {
				t.Errorf("the bands of %v", b)
			}
		}
		for seat := kernel.Seat(2); seat <= 4; seat++ {
			if !proto.Equal(scoreboardOf(t, x, seat), first) {
				t.Errorf("seat %d sees something else", seat)
			}
		}
		if again := scoreboardOf(t, mustRestoreWith(t, x, config), 1); !proto.Equal(again, first) {
			t.Errorf("after a restart: %v, want %v", again, first)
		}
		submitResign(t, x, 4)
		steps(t, x, 2*hour+kernel.MinDelay)
		if now := scoreboardOf(t, x, 1); now.GetTick() != uint32(hour) || len(now.GetNations()) != 3 || now.GetNations()[0].GetNation() != "england" {
			t.Errorf("after Denmark has lost: %v", now)
		}
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the restored match went differently")
	}
}

func mustRestoreWith(t *testing.T, m *Match, config Config) *Match {
	t.Helper()
	x, err := Restore(snapshot(t, m), config.Content)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// No sample follows the end of a match.
func TestNoScoresAfterTheEnd(t *testing.T) {
	t.Parallel()
	m := duel(t)
	must(t, m, 1, resignCommand())
	before := encoded(t, m.State())
	if err := runScores(m.State(), hour, nil); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, m.State())) != string(before) {
		t.Error("a sample after the end")
	}
	if got := scoresOf(t, m); len(got) != 1 || got[0].Nation != nationAt(t, m, 2) { // The result still can have scores.
		t.Errorf("scores %+v", got)
	}
}

// A match of version 16 had no scores. It shows some once it has run long enough.
func TestReadsVersion16(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	steps(t, m, 300)
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn17(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(16, old, s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) {
		t.Error("the state differs")
	}
	if _, ok := s.Board.Shown(1000 * hour); ok {
		t.Error("it has a sample")
	}
	if _, err := kernel.DecodeState(old, blank(playersOnly())); err == nil {
		t.Error("read as the newest version")
	}
}

func TestDecodeRefusesWrongSamples(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	m.State().Board.Record(hour+1, scoresOf(t, m)) // Not a full hour.
	if _, err := kernel.DecodeState(encoded(t, m.State()), blank(playersOnly())); err == nil {
		t.Error("read a sample from between two hours")
	}
}
