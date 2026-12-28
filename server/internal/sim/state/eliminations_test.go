package state

import (
	"maps"
	"regexp"
	"slices"
	"testing"
	"testing/fstest"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func resignCommand() *pb.Command {
	return &pb.Command{Intention: &pb.Command_Resign{Resign: &pb.Resign{}}}
}

// submitResign sends a resignation without running the tick that it counts in.
func submitResign(t *testing.T, m *Match, seat kernel.Seat) {
	t.Helper()
	payload := mustMarshal(t, resignCommand())
	if _, err := m.Submit(seat, kernel.CommandID{99}, payload); err != nil {
		t.Fatal(err)
	}
}

// quickRuin makes a nation bankrupt after an hour of insolvency, which begins with a small debt.
func quickRuin(files fstest.MapFS) {
	file := files["balance/economy.yaml"]
	for key, hours := range map[string]string{"bankruptcy_hours": "1", "credit_limit_hours": "2"} {
		file.Data = regexp.MustCompile(`(key: `+key+` .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}"+hours))
	}
}

// lostBy returns how a seat lost, or [victory.None].
func lostBy(m *Match, seat kernel.Seat) victory.Route {
	f, _ := m.Fall(seat)
	return f.Route
}

// strip takes all goods and money from a nation, so that nothing can save it.
func strip(t *testing.T, m *Match, nation world.NationID) {
	t.Helper()
	account := economy.NationAccount(nation)
	for asset, amount := range maps.Collect(m.State().Ledger.Balances(account)) {
		reason := economy.Loss
		if asset == economy.Money {
			reason = economy.Upkeep
		}
		if err := m.State().Ledger.Move(economy.Transfer{
			From: account, To: economy.Outside, Asset: asset, Amount: amount, Reason: reason,
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// ruin gives a nation an army that it cannot pay, and runs the match until it is insolvent. Its goods are gone.
func ruin(t *testing.T, m *Match, seat kernel.Seat) (due kernel.Tick) {
	t.Helper()
	s, nation := m.State(), nationAt(t, m, seat)
	n, _ := s.World.Nation(nation)
	addUnits(t, m, nation, "pikemen", townAt(t, m, n.Capital), 300)
	for s.Economy.Finances(s.Ledger, nation).Stage < economy.Insolvent {
		strip(t, m, nation)
		nextEconomyTick(t, m)
		if m.Tick() > 200*hour {
			t.Fatal("it stays solvent")
		}
	}
	return s.Economy.Finances(s.Ledger, nation).InsolventSince + hour
}

// lose takes all land from a nation without a fight.
func lose(t *testing.T, m *Match, seat kernel.Seat, to world.NationID) {
	t.Helper()
	s, nation := m.State(), nationAt(t, m, seat)
	for p := range s.World.Provinces() {
		if p.Owner == nation {
			if err := s.Cede(p.ID, to, m.Tick()); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func provincesOf(m *Match, nation world.NationID) (count int) {
	for p := range m.State().World.Provinces() {
		if p.Owner == nation {
			count++
		}
	}
	return count
}

// wantLost checks that a seat has lost by a route, that its player sees and does nothing any more, and that this
// survives a restart.
func wantLost(t *testing.T, m *Match, seat kernel.Seat, route victory.Route) *Match {
	t.Helper()
	m = reload(t, m)
	if got := lostBy(m, seat); got != route {
		t.Fatalf("seat %d lost by route %d, want %d", seat, got, route)
	}
	if _, ok := m.View(seat); ok {
		t.Errorf("seat %d still has a view", seat)
	}
	if _, plays := m.State().Nation(seat); plays {
		t.Errorf("seat %d still plays", seat)
	}
	for _, c := range []*pb.Command{recruitSpyCommand(), resignCommand(), warCommand("venice")} {
		if _, over := m.Over(); !over {
			refused(t, m, seat, c, kernel.InvalidTarget)
		}
	}
	return m
}

func eliminatedIn(t *testing.T, m *Match, seat kernel.Seat) (keys []string) {
	t.Helper()
	view, ok := m.View(seat)
	if !ok {
		t.Fatalf("seat %d has no view", seat)
	}
	for _, x := range view.GetEliminated() {
		keys = append(keys, x.GetNation())
	}
	return keys
}

func minorIn(t *testing.T, m *Match, seat kernel.Seat, key string) *pb.MinorNation {
	t.Helper()
	view, _ := m.View(seat)
	for _, n := range view.GetMinorNations() {
		if n.GetNation() == key {
			return n
		}
	}
	return nil
}

// Route 1 of task P7-08: the last province is lost.
func TestMilitaryElimination(t *testing.T) {
	t.Parallel()
	m, at := frontier(t)
	s, england, france := m.State(), nationAt(t, m, 1), nationAt(t, m, 2)
	must(t, m, 1, warCommand("france"))
	for p := range s.World.Provinces() { // All that France keeps is the province that England is about to take.
		if p.Owner == france && p.ID != at.ID {
			if err := s.Cede(p.ID, 0, m.Tick()); err != nil {
				t.Fatal(err)
			}
		}
	}
	steps(t, m, m.Tick()+1)
	if lostBy(m, 2) != victory.None {
		t.Fatal("France lost with a province")
	}
	for start := m.Tick(); lostBy(m, 2) == victory.None; {
		if m.Tick() > start+100*hour {
			t.Fatal("France does not lose")
		}
		if provincesOf(m, france) == 0 {
			t.Fatal("France plays on without land")
		}
		steps(t, m, m.Tick()+1)
	}
	if p := atID(t, m, at.ID); p.Owner != england {
		t.Errorf("the province belongs to %d", p.Owner)
	}
	m = wantLost(t, m, 2, victory.Military)
	if m.State().World.IsMinor(france) || m.State().Wars.AtWar(england, france) {
		t.Error("something is left of France")
	}
	for u := range m.State().World.Units() {
		if u.Owner == france {
			t.Errorf("unit %d is left", u.ID)
		}
	}
	if got := eliminatedIn(t, m, 1); !slices.Equal(got, []string{"france"}) {
		t.Errorf("England is told that %v lost", got)
	}
	refused(t, m, 1, warCommand("france"), kernel.NotAble)
	if _, over := m.Over(); over {
		t.Error("the match is over with two nations left")
	}
	steps(t, m, m.Tick()+2*hour)
	reload(t, m)
}

// Route 2: a bankruptcy that the goods of the nation cannot avert.
func TestEconomicElimination(t *testing.T) {
	t.Parallel()
	m := concert(t, quickRuin)
	france := nationAt(t, m, french)
	due := ruin(t, m, french)
	give(t, m, france, "wool", 3*kernel.One)
	steps(t, m, due-1)
	if lostBy(m, french) != victory.None {
		t.Fatal("France lost too early")
	}
	land := provincesOf(m, france)
	steps(t, m, due)
	m = wantLost(t, m, french, victory.Economic)
	s := m.State()
	if provincesOf(m, france) != land || !s.World.IsMinor(france) || s.World.IsPlayer(france) {
		t.Error("France is no minor nation with its land")
	}
	if f := s.Economy.Finances(s.Ledger, france); f != (economy.Finances{}) || s.Ledger.Balance(economy.NationAccount(france), "wool") != 0 {
		t.Errorf("finances %+v", f)
	}
	garrison := 0
	for u := range s.World.Units() {
		if u.Owner == france {
			garrison++
		}
	}
	if want, _ := s.Courts.Garrison(france); garrison != want || want == 0 {
		t.Errorf("%d units, want a garrison of %d", garrison, want)
	}
	// Everybody knows it as a minor nation from now on, and treats with it like with one.
	for _, seat := range []kernel.Seat{english, danish} {
		if minorIn(t, m, seat, "france") == nil || !slices.Equal(eliminatedIn(t, m, seat), []string{"france"}) {
			t.Errorf("seat %d does not learn of the fall", seat)
		}
	}
	must(t, m, english, proposeTo("france", pays(sender, 5, 0)))
	if len(s.Treaties.Of(france)) != 0 {
		t.Error("it did not decline a treaty")
	}
	must(t, m, english, subsidyCommand("france", 100))
	steps(t, m, m.Tick()+3*hour)
	if got := minorIn(t, m, english, "france"); got.GetFavour() == 0 {
		t.Errorf("no favour for a subsidy: %v", got)
	}
	reload(t, m)
}

// The goods of a nation save it if they are worth its debt, and no more of them are sold than that needs.
func TestLiquidationSavesANation(t *testing.T) {
	t.Parallel()
	m := concert(t, quickRuin)
	s, france := m.State(), nationAt(t, m, french)
	due := ruin(t, m, french)
	give(t, m, france, "wool", 100_000*kernel.One)
	// What it offers and what it reserves is for sale too.
	must(t, m, french, reserveCommand("wool", 100_000))
	must(t, m, french, postCommand(sells, "wool", 50_000, 100_000))
	steps(t, m, due)
	f := s.Economy.Finances(s.Ledger, france)
	left := s.Ledger.Balance(economy.NationAccount(france), "wool")
	if lostBy(m, french) != victory.None || f.Stage >= economy.Insolvent || f.Treasury != 0 || f.InsolventSince != 0 {
		t.Fatalf("finances %+v", f)
	}
	if left <= 0 || left >= 100_000*kernel.One {
		t.Errorf("%d wool is left", left)
	}
	view, _ := m.View(french)
	if len(view.GetMarket().GetOwnOffers()) != 0 {
		t.Error("its offer is still open")
	}
	steps(t, m, due+kernel.Tick(kernel.Economy)) // The flows of a minute are told when it is over.
	told := func(seat kernel.Seat) bool { return len(entriesOf(t, m, seat, vision.Liquidated)) == 1 }
	if !told(french) || told(english) {
		t.Error("only France should be told of its liquidation")
	}
	if e := wantEntry(t, m, french, vision.About{Kind: vision.Liquidated}); e.Kind.Importance() != vision.Critical {
		t.Error("the news is not critical")
	}
	reload(t, m)
}

// Route 3: a vassal agrees to be annexed.
func TestDiplomaticElimination(t *testing.T) {
	t.Parallel()
	m := concert(t, quickVassals)
	sign(t, m, english, french, vassalTerm(other, 10))
	steps(t, m, m.State().Treaties.Vassals()[0].Annexable+1)
	must(t, m, english, proposeTo("france", annexTerm(other)))
	must(t, m, french, acceptFrom("england", numberOf(t, m, english, french)))
	m = wantLost(t, m, french, victory.Diplomatic)
	wantNothingLeft(t, m, nationAt(t, m, french))
	if m.State().World.IsMinor(nationAt(t, m, french)) {
		t.Error("an annexed nation is a minor one")
	}
}

// Resigning ends all that needs a player, and leaves a minor nation with the land.
func TestResignation(t *testing.T) {
	t.Parallel()
	m := concert(t)
	s := m.State()
	england, france, venice, denmark := nationAt(t, m, english), nationAt(t, m, french), nationAt(t, m, venetian), nationAt(t, m, danish)
	at, _ := s.World.Province(homeCapital(t, m, france))
	for _, good := range []economy.Asset{"grain", "iron", "arms", "tools", "timber", "wool"} {
		give(t, m, france, good, 500*kernel.One)
	}
	sign(t, m, french, venetian, vassalTerm(other, 10))
	sign(t, m, english, french, pactTerm(diplomacy.PactNonAggression))
	sign(t, m, french, danish, loanTerm(sender, 1000, 1200, 12, 2))
	must(t, m, french, warCommand("portugal"))
	must(t, m, austrian, proposeTo("france", pays(sender, 700, 0)))
	must(t, m, french, proposeTo("austria", pays(sender, 500, 0)))
	must(t, m, french, postCommand(sells, "iron", 7, 100_000))
	must(t, m, french, recruitSpyCommand())
	must(t, m, french, queueCommand(at.Key, "road", ""))
	must(t, m, french, recruitCommand(at.Key, "pikemen"))
	must(t, m, french, putCommand(0, buyKind("wool", 5, 10, 900)))
	nextEconomyTick(t, m)
	reputation, _ := s.Relations.Reputation(france)

	land := provincesOf(m, france)
	before := allAssets(m)
	must(t, m, french, resignCommand())
	after := allAssets(m)
	for asset, amount := range before { // Nothing is made. What work has used up is lost, as whenever it is cancelled.
		if after[asset] > amount {
			t.Errorf("%s: %d after %d", asset, after[asset], amount)
		}
	}
	m = wantLost(t, m, french, victory.Resigned)
	s = m.State()
	if provincesOf(m, france) != land || !s.World.IsMinor(france) {
		t.Error("the land is gone")
	}
	if overlord(t, m, venetian) != 0 || s.Treaties.Pact(england, france) != diplomacy.NoPact ||
		len(s.Treaties.Of(france)) != 0 || len(s.Treaties.Contracts(denmark)) != 0 || len(s.Espionage.Report(france).Spies) != 0 ||
		len(s.Standing.Rules(france)) != 0 {
		t.Error("treaties, spies or rules are left")
	}
	if now, _ := s.Relations.Reputation(france); now != reputation {
		t.Errorf("reputation %d, want %d", now, reputation)
	}
	if !s.Wars.AtWar(france, nationAt(t, m, portuguese)) || s.Wars.AtWar(france, venice) {
		t.Error("the war with Portugal should go on")
	}
	// Whoever was at war with it can make a plain peace, and nobody learns that it resigned.
	must(t, m, portuguese, proposeTo("france", peaceTerm()))
	steps(t, m, m.Tick()+2)
	if s.Wars.AtWar(france, nationAt(t, m, portuguese)) {
		t.Error("the minor nation refuses peace")
	}
	view, _ := m.View(english)
	want := []*pb.EliminatedNation{{Nation: "france", Tick: view.GetEliminated()[0].GetTick()}}
	if len(view.GetEliminated()) != 1 || !proto.Equal(view.GetEliminated()[0], want[0]) {
		t.Errorf("England sees %v", view.GetEliminated())
	}
	steps(t, m, m.Tick()+2*hour)
	wantEntry(t, m, english, vision.About{Kind: vision.NationEliminated, Nation: "france"})
	reload(t, m)
}

// The check of task P7-08: two nations lose in the same tick, in either order of the commands.
func TestTwoEliminationsInOneTick(t *testing.T) {
	t.Parallel()
	var states []string
	for _, order := range [][]kernel.Seat{{english, french}, {french, english}} {
		m := concert(t)
		sign(t, m, english, french, pactTerm(diplomacy.PactAlliance))
		must(t, m, english, warCommand("denmark"))
		for _, seat := range order {
			submitResign(t, m, seat)
		}
		steps(t, m, m.Tick()+kernel.MinDelay)
		falls := m.State().Roll.Falls()
		if len(falls) != 2 || falls[0].Tick != falls[1].Tick || falls[0].Nation >= falls[1].Nation {
			t.Fatalf("falls %+v", falls)
		}
		if _, over := m.Over(); over {
			t.Error("the match is over with four nations left")
		}
		m = wantLost(t, wantLost(t, m, english, victory.Resigned), french, victory.Resigned)
		if m.State().Wars.AtWar(nationAt(t, m, english), nationAt(t, m, french)) {
			t.Error("two minor nations are at war")
		}
		states = append(states, string(encoded(t, m.State().Roll)))
	}
	if states[0] != states[1] {
		t.Error("the order of the commands counts")
	}
}

// If the last nations lose in the same tick, one of them wins instead.
func TestTheLastTwoLoseTogether(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		fall   func(*testing.T, *Match)
		winner kernel.Seat
		loser  victory.Route
	}{
		"both without land": {func(t *testing.T, m *Match) {
			t.Helper()
			lose(t, m, 1, 0)
			lose(t, m, 2, 0)
		}, 1, victory.Military},
		"one without land, one resigns": {func(t *testing.T, m *Match) {
			t.Helper()
			submitResign(t, m, 2)
			steps(t, m, m.Tick()+kernel.MinDelay-1)
			lose(t, m, 1, 0)
		}, 2, victory.Military},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := duel(t)
			steps(t, m, 1)
			x.fall(t, m)
			steps(t, m, m.Tick()+1)
			end, over := m.Over()
			if !over || end.Winner != x.winner || end.Tick == 0 {
				t.Fatalf("end %+v, %t", end, over)
			}
			if lostBy(m, x.winner) != victory.None {
				t.Error("the winner has lost")
			}
			m = wantLost(t, m, 3-x.winner, x.loser)
			if again, _ := m.Over(); again != end {
				t.Errorf("end %+v after a restart, want %+v", again, end)
			}
		})
	}
}

// Whoever is left last wins at once. Minor nations do not count, and nothing more is decided afterwards.
func TestLastNationStanding(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	p.want(2, resignCommand(), kernel.Accepted)
	if _, over := p.m.Over(); over {
		t.Fatal("over with two nations left")
	}
	p.want(3, resignCommand(), kernel.Accepted)
	end, over := p.m.Over()
	if want := (victory.End{Tick: end.Tick, Winner: 1, Nation: "england"}); !over || end != want {
		t.Fatalf("end %+v, want %+v", end, want)
	}
	m := p.reload()
	refused(t, m, 1, resignCommand(), kernel.InvalidTarget)
	refused(t, m, 1, recruitSpyCommand(), kernel.InvalidTarget)
	lose(t, m, 1, 0)
	steps(t, m, m.Tick()+2)
	if again, _ := m.Over(); again != end || lostBy(m, 1) != victory.None {
		t.Errorf("end %+v, want %+v", again, end)
	}
}

// A match with one nation goes on until that one loses. Then nobody has won.
func TestSingleNation(t *testing.T) {
	t.Parallel()
	config := fullMatch()
	config.Content = playersOnly()
	config.Seats = map[kernel.Seat]string{4: "england"}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	steps(t, m, 400)
	if _, over := m.Over(); over {
		t.Fatal("won at once")
	}
	must(t, m, 4, resignCommand())
	if end, over := m.Over(); !over || end.Winner != 0 || end.Nation != "" {
		t.Errorf("end %+v, %t", end, over)
	}
	wantLost(t, m, 4, victory.Resigned)
	if _, lost := m.Fall(5); lost {
		t.Error("an empty seat has lost")
	}
}

// An occupied province stays occupied and goes to whoever took it, as it would have before the fall.
func TestOccupationOutlivesTheFall(t *testing.T) {
	t.Parallel()
	m, at := fallen(t)
	england := nationAt(t, m, 1)
	must(t, m, 2, resignCommand())
	if p := atID(t, m, at.ID); p.Occupier != england {
		t.Fatalf("province %+v", p)
	}
	for start := m.Tick(); atID(t, m, at.ID).Owner != england; {
		if m.Tick() > start+100*hour {
			t.Fatal("the province does not change hands")
		}
		steps(t, m, m.Tick()+60)
	}
	reload(t, m)

	// The occupation of one that falls ends.
	m, at = fallen(t)
	must(t, m, 1, resignCommand())
	if p := atID(t, m, at.ID); p.Occupier != 0 || p.Owner != nationAt(t, m, 2) {
		t.Errorf("province %+v", p)
	}
	reload(t, m)
}

// A peace conference on a nation that falls is settled like one that it does not answer.
func TestConferenceOnAFallenNation(t *testing.T) {
	t.Parallel()
	s := newSummit(t)
	s.open()
	s.want(french, resignCommand(), kernel.Accepted)
	if s.table(english) == nil {
		t.Fatal("the conference is gone")
	}
	steps(t, s.m, s.m.Tick()+2*hour)
	if len(talks(t, s.m, english).GetConferences()) != 0 || s.state().Wars.AtWar(s.england, s.france) {
		t.Error("the conference was not settled")
	}
	reload(t, s.m)
}

// A fallen nation joins the best suitor like any minor nation, and brings what it has. No annexed nation comes back.
func TestFallenNationJoins(t *testing.T) {
	t.Parallel()
	p := newParlour(t)
	give(t, p.m, p.france, "wool", 30*kernel.One)
	p.want(2, resignCommand(), kernel.Accepted)
	wool := p.state().Ledger.Balance(economy.NationAccount(p.france), "wool")
	if wool < 30*kernel.One {
		t.Fatal("France has lost its wool")
	}
	p.want(1, subsidyCommand("france", 200), kernel.Accepted)
	land := p.land(p.england)
	for range 5 {
		p.hour()
	}
	if p.land(p.france) != 0 || p.land(p.england) <= land {
		t.Fatal("France did not join")
	}
	if p.state().Ledger.Balance(economy.NationAccount(p.france), "wool") != 0 {
		t.Error("it kept its goods")
	}
	if lostBy(p.m, 2) != victory.Resigned {
		t.Error("the route changed")
	}
	p.vassals(p.m, 1, 1)
	p.vassals(p.reload(), 1, 1)
}

// Damage to the end of a match is noticed when it is read.
func TestRestoreChecksEliminations(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(*State){
		"a closed economy": func(s *State) {
			if err := s.Economy.Close(s.seats[0]); err != nil {
				t.Error(err)
			}
		},
		"a fallen nation that did not lose": func(s *State) {
			if err := s.World.Fall(s.seats[0]); err != nil {
				t.Error(err)
			}
		},
	} {
		m := newDuel(t)
		spoil(m.State())
		if _, err := restore(snapshot(t, m), playersOnly(), decode); err == nil {
			t.Errorf("%s was read", name)
		}
	}
}
