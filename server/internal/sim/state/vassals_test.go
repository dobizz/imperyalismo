package state

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"regexp"
	"slices"
	"testing"
	"testing/fstest"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func vassalTerm(vassal pb.TreatySide, tribute uint32) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Vassalage{Vassalage: &pb.TreatyVassalage{Vassal: vassal, TributePercent: tribute}}}
}

func annexTerm(vassal pb.TreatySide) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Annexation{Annexation: &pb.TreatyAnnexation{Vassal: vassal}}}
}

func releaseCommand(nation string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_ReleaseVassal{ReleaseVassal: &pb.ReleaseVassal{Nation: nation}}}
}

// refused sends a command and checks its result, and that it changed nothing.
func refused(t *testing.T, m *Match, seat kernel.Seat, command *pb.Command, want kernel.Result) {
	t.Helper()
	before := encoded(t, m.State())
	if got := send(t, m, seat, command); got != want {
		t.Errorf("seat %d: %v gives %d, want %d", seat, command, got, want)
	}
	if want == kernel.Accepted {
		return
	}
	if m.Tick()%kernel.Tick(kernel.Economy) != 0 && string(encoded(t, m.State())) != string(before) {
		t.Errorf("seat %d: %v changed something", seat, command)
	}
}

func overlord(t *testing.T, m *Match, seat kernel.Seat) world.NationID {
	t.Helper()
	return m.State().Treaties.Overlord(nationAt(t, m, seat))
}

func reload(t *testing.T, m *Match) *Match {
	t.Helper()
	restored, err := restore(snapshot(t, m), m.State().World.Content(), decode)
	if err != nil {
		t.Fatal(err)
	}
	return restored
}

// France pays England its share of the taxes of every hour, also when the match is saved within the hour.
func TestTribute(t *testing.T) {
	t.Parallel()
	free, bound := concert(t), concert(t)
	for m, tribute := range map[*Match]uint32{free: 0, bound: 30} { // Two matches that do not touch each other.
		sign(t, m, english, french, vassalTerm(other, tribute), pays(sender, 5_000, 0))
	}
	england, france := nationAt(t, free, english), nationAt(t, free, french)
	const minute = kernel.Tick(kernel.Economy)
	steps(t, bound, hour-minute-1)
	before := bound.State().Economy.Taxed(france)
	steps(t, bound, hour-1)
	last := bound.State().Economy.Taxed(france)
	bound = reload(t, bound)
	steps(t, bound, hour)
	steps(t, free, hour)
	want, err := (last + last - before).Scale(30, 100)
	if err != nil {
		t.Fatal(err)
	}
	if got := treasury(bound, english) - treasury(free, english); got != want || got <= 0 {
		t.Errorf("England got %d, want %d", got, want)
	}
	if got := treasury(free, french) - treasury(bound, french); got != want {
		t.Errorf("France paid %d, want %d", got, want)
	}
	if bound.State().Economy.Taxed(france) != 0 || bound.State().Economy.Taxed(england) != 0 {
		t.Error("the next hour does not start at zero")
	}
}

func TestVassalageCommands(t *testing.T) {
	t.Parallel()
	m := concert(t)
	refused(t, m, english, proposeTo("france", vassalTerm(0, 10)), kernel.Malformed)
	refused(t, m, english, proposeTo("france", vassalTerm(other, 31)), kernel.Malformed)
	refused(t, m, english, proposeTo("france", annexTerm(0)), kernel.Malformed)
	refused(t, m, english, proposeTo("france", vassalTerm(other, 1), annexTerm(other)), kernel.Malformed)
	refused(t, m, english, releaseCommand(""), kernel.Malformed)
	for _, key := range []string{"france", "england", "atlantis"} {
		refused(t, m, english, releaseCommand(key), kernel.InvalidTarget)
	}
	sign(t, m, english, french, vassalTerm(other, 10))
	refused(t, m, venetian, proposeTo("france", vassalTerm(other, 10)), kernel.NotAble)
	refused(t, m, french, proposeTo("venice", pactTerm(diplomacy.PactDefensive)), kernel.NotAble)
	refused(t, m, french, warCommand("venice"), kernel.NotAble)
	refused(t, m, french, releaseCommand("england"), kernel.InvalidTarget)
	refused(t, m, venetian, releaseCommand("france"), kernel.InvalidTarget)
	must(t, m, english, releaseCommand("france"))
	refused(t, m, english, releaseCommand("france"), kernel.InvalidTarget)
	if overlord(t, m, french) != 0 {
		t.Error("France is not free")
	}
	must(t, m, french, warCommand("venice"))
}

// A war can end with one side as the vassal of the other, and a vassal gives up its closer pacts.
func TestVassalageWithPeace(t *testing.T) {
	t.Parallel()
	m := concert(t)
	sign(t, m, french, venetian, pactTerm(diplomacy.PactAlliance))
	must(t, m, english, warCommand("france"))
	refused(t, m, french, proposeTo("england", vassalTerm(sender, 10)), kernel.NotAble)
	wantCalls(t, m, venetian, "france against england!")
	venice := reputation(t, m, venetian)
	sign(t, m, french, english, vassalTerm(sender, 10), peaceTerm())
	if atWar(t, m, english, french) || overlord(t, m, french) != nationAt(t, m, english) {
		t.Error("no peace or no vassal")
	}
	wantCalls(t, m, venetian)
	if pact(t, m, french, venetian) != diplomacy.NoPact || reputation(t, m, venetian) != venice {
		t.Error("the alliance did not end honourably")
	}
	refused(t, m, english, warCommand("france"), kernel.NotAble) // The truce.
	reload(t, m)
}

// The overlord of a nation that is attacked is called, and the call binds even if it has a pact with the attacker.
func TestProtection(t *testing.T) {
	t.Parallel()
	prepare := func(t *testing.T) *Match {
		m := concert(t)
		sign(t, m, english, french, vassalTerm(other, 10))
		sign(t, m, english, danish, pactTerm(diplomacy.PactNonAggression))
		must(t, m, danish, warCommand("france"))
		wantCalls(t, m, english, "france against denmark!")
		return reload(t, m)
	}
	ended := func(t *testing.T, m *Match, before int64) {
		t.Helper()
		if got := reputation(t, m, english); got >= before || overlord(t, m, french) != 0 || atWar(t, m, english, danish) {
			t.Errorf("reputation from %d to %d, overlord %d", before, got, overlord(t, m, french))
		}
		if _, later := m.State().Treaties.NoticeUntil(m.Tick(), nationAt(t, m, english), nationAt(t, m, french)); !later {
			t.Error("England can strike at once")
		}
		reload(t, m)
	}
	t.Run("joined", func(t *testing.T) {
		m := prepare(t)
		must(t, m, english, answer("france", "denmark", true))
		steps(t, m, m.Tick()+noticeHours) // Because of the pact with Denmark.
		if !atWar(t, m, english, danish) || overlord(t, m, french) == 0 {
			t.Error("England does not protect France")
		}
		wantCalls(t, m, french) // The vassal is not called to the wars of its overlord.
	})
	t.Run("refused", func(t *testing.T) {
		m := prepare(t)
		before := reputation(t, m, english)
		must(t, m, english, answer("france", "denmark", false))
		ended(t, m, before)
	})
	t.Run("silent", func(t *testing.T) {
		m := prepare(t)
		before := reputation(t, m, english)
		until := kernel.Tick(obligations(t, m, english).GetCalls()[0].GetUntilTick())
		steps(t, m, until-1)
		if overlord(t, m, french) == 0 {
			t.Error("England lost its time")
		}
		steps(t, m, until)
		ended(t, m, before)
	})
	t.Run("released", func(t *testing.T) {
		m := prepare(t)
		before := reputation(t, m, english)
		must(t, m, english, releaseCommand("france"))
		wantCalls(t, m, english)
		if reputation(t, m, english) != before {
			t.Error("a release costs reputation")
		}
	})
}

// A vassal is not called when its overlord is attacked, and its old wars go on without the overlord.
func TestWarsAroundAVassal(t *testing.T) {
	t.Parallel()
	m := concert(t)
	must(t, m, danish, warCommand("france"))
	sign(t, m, english, french, vassalTerm(other, 10))
	wantCalls(t, m, english)
	if !atWar(t, m, danish, french) {
		t.Error("the old war ended")
	}
	must(t, m, austrian, warCommand("england"))
	wantCalls(t, m, french)
}

func TestBreakingAway(t *testing.T) {
	t.Parallel()
	m := concert(t)
	number := sign(t, m, english, french, vassalTerm(other, 10))
	before := reputation(t, m, french)
	must(t, m, french, breakWith("england", number))
	if overlord(t, m, french) != 0 || reputation(t, m, french) >= before {
		t.Error("France is a vassal, or paid nothing")
	}
	if !slices.Contains(warfare(t, m, english).GetCauses(), "france") {
		t.Error("England has no cause for war")
	}
	must(t, m, french, warCommand("england"))
	if atWar(t, m, english, french) {
		t.Error("the war starts without notice")
	}
	// The overlord may do the same with a notice, which breaks the treaty.
	m = concert(t)
	sign(t, m, english, french, vassalTerm(other, 10))
	must(t, m, french, warCommand("england"))
	if overlord(t, m, french) != 0 || atWar(t, m, english, french) {
		t.Error("a notice of war does not free France, or needs no time")
	}
}

// An overlord that goes bankrupt or loses its last province has no vassals.
func TestVassalOfAFallenOverlord(t *testing.T) {
	t.Parallel()
	for name, fall := range map[string]func(*testing.T, *Match){
		"bankrupt": func(t *testing.T, m *Match) { makeBankrupt(t, m, english) },
		"landless": func(t *testing.T, m *Match) {
			s := m.State()
			for p := range s.World.Provinces() {
				if p.Owner == nationAt(t, m, english) {
					if err := s.Cede(p.ID, 0, m.Tick()); err != nil {
						t.Fatal(err)
					}
				}
			}
		},
	} {
		m := concert(t)
		sign(t, m, english, french, vassalTerm(other, 10))
		sign(t, m, english, venetian, vassalTerm(other, 10))
		fall(t, m)
		steps(t, m, m.Tick()+2*kernel.Tick(kernel.Economy))
		if overlord(t, m, french) != 0 || overlord(t, m, venetian) != 0 {
			t.Errorf("%s: there are still vassals", name)
		}
	}
}

// A match of version 12 had no vassals, and does not know the taxes of the hour.
func TestReadsVersion12(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	steps(t, m, 300)
	forgetTaxes(t, m)
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn13(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(12, beforeFalls(m.State(), old), s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) || len(s.Treaties.Vassals()) != 0 {
		t.Error("the state differs")
	}
	if _, err := kernel.DecodeState(old, blank(playersOnly())); err == nil {
		t.Error("read as the newest version")
	}
}

// A match of version 13 had no losers, and fewer reasons for flows of goods.
func TestReadsVersion13(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	steps(t, m, 300)
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn14(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(13, beforeFalls(m.State(), old), s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) || s.Roll.Len() != 0 {
		t.Error("the state differs")
	}
	if _, err := kernel.DecodeState(old, blank(playersOnly())); err == nil {
		t.Error("read as the newest version")
	}
}

// quickVassals lets an overlord annex a vassal after two hours.
func quickVassals(files fstest.MapFS) {
	file := files["balance/diplomacy.yaml"]
	file.Data = regexp.MustCompile(`(key: vassal_annexation_hours .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}2"))
}

// numberOf returns the number of the newest open proposal of one seat to another.
func numberOf(t *testing.T, m *Match, from, to kernel.Seat) (number uint32) {
	t.Helper()
	for _, x := range m.State().Treaties.Of(nationAt(t, m, from)) {
		if !x.Signed && x.Proposer == nationAt(t, m, from) && x.Recipient == nationAt(t, m, to) {
			number = max(number, x.Number)
		}
	}
	if number == 0 {
		t.Fatalf("seat %d proposes nothing to %d", from, to)
	}
	return number
}

// allAssets returns how much there is of each asset in all accounts together.
func allAssets(m *Match) map[economy.Asset]kernel.Quantity {
	all := map[economy.Asset]kernel.Quantity{}
	l := m.State().Ledger
	for _, a := range l.Accounts() {
		for asset, amount := range l.Balances(a) {
			all[asset] += amount
		}
	}
	return all
}

// usedUp returns how much of an asset has gone into buildings and units so far.
func usedUp(m *Match, asset economy.Asset) kernel.Quantity {
	l := m.State().Ledger
	return l.Flow(economy.Construction, asset) + l.Flow(economy.Recruitment, asset)
}

// wantNothingLeft checks that an annexed nation has no part in the match any more.
func wantNothingLeft(t *testing.T, m *Match, gone world.NationID) {
	t.Helper()
	s := m.State()
	for p := range s.World.Provinces() {
		if p.Owner == gone || p.Occupier == gone {
			t.Fatalf("province %d is left", p.ID)
		}
	}
	for u := range s.World.Units() {
		if u.Owner == gone {
			t.Fatalf("unit %d is left", u.ID)
		}
	}
	for asset, amount := range s.Ledger.Balances(economy.NationAccount(gone)) {
		t.Fatalf("%d of %s are left", amount, asset)
	}
	for _, seat := range []kernel.Seat{english, french, venetian, danish} {
		if _, plays := s.Nation(seat); !plays {
			continue
		}
		for _, o := range marketOf(t, m, seat).GetOffers() {
			if n, _ := s.World.Nation(gone); o.GetNation() == n.Key {
				t.Fatalf("an offer is left: %v", o)
			}
		}
	}
	if len(s.Treaties.Of(gone)) != 0 || len(s.Espionage.Report(gone).Spies) != 0 || len(s.Standing.Rules(gone)) != 0 ||
		len(s.Standing.Reserves(gone)) != 0 || s.Economy.Finances(s.Ledger, gone).Treasury != 0 {
		t.Fatal("treaties, spies, orders or a debt are left")
	}
	for w := range s.Wars.All() {
		if w.Aggressor == gone || w.Defender == gone {
			t.Fatal("a war is left")
		}
	}
}

// This is the check of task P6-06: an annexation needs a vassalage that is old enough, peace and the consent of both.
func TestForcedAnnexationIsRefused(t *testing.T) {
	t.Parallel()
	m := concert(t, quickVassals)
	const no = kernel.NotAble
	refused(t, m, english, proposeTo("france", annexTerm(other)), no) // Not a vassal.
	sign(t, m, english, french, vassalTerm(other, 10))
	refused(t, m, english, proposeTo("france", annexTerm(other)), no) // Too early.
	refused(t, m, french, proposeTo("england", annexTerm(sender)), no)
	steps(t, m, m.State().Treaties.Vassals()[0].Annexable+1)
	refused(t, m, venetian, proposeTo("france", annexTerm(other)), no) // Not its overlord.
	refused(t, m, french, proposeTo("venice", annexTerm(sender)), no)
	refused(t, m, english, proposeTo("france", annexTerm(sender)), no) // The wrong way round.
	refused(t, m, english, proposeTo("france", annexTerm(other), pays(sender, 5, 0)), kernel.Malformed)

	// The proposal alone does nothing, and neither the proposer nor a third nation can accept it.
	must(t, m, english, proposeTo("france", annexTerm(other)))
	number := numberOf(t, m, english, french)
	refused(t, m, english, acceptFrom("france", number), kernel.InvalidTarget)
	refused(t, m, venetian, acceptFrom("england", number), kernel.InvalidTarget)
	must(t, m, french, closeWith("england", number))
	refused(t, m, french, acceptFrom("england", number), kernel.InvalidTarget)

	// The conditions hold at the acceptance too.
	must(t, m, english, proposeTo("france", annexTerm(other)))
	number = numberOf(t, m, english, french)
	must(t, m, danish, warCommand("france"))
	refused(t, m, french, acceptFrom("england", number), no)
	refused(t, m, english, proposeTo("france", annexTerm(other)), no)
	if m.State().Annals.Len() != 0 || overlord(t, m, french) == 0 {
		t.Error("France was annexed, or is free")
	}
	// A vassalage that began again begins to count again.
	must(t, m, english, releaseCommand("france"))
	refused(t, m, french, acceptFrom("england", number), no)
	sign(t, m, english, french, vassalTerm(other, 10))
	refused(t, m, english, proposeTo("france", annexTerm(other)), no)
}

// This is the check of task P6-06: an agreed annexation moves everything, once.
func TestAnnexationMovesEverythingOnce(t *testing.T) {
	t.Parallel()
	for name, proposer := range map[string]kernel.Seat{"asked by the overlord": english, "offered by the vassal": french} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := concert(t, quickVassals)
			s := m.State()
			england, france, venice := nationAt(t, m, english), nationAt(t, m, french), nationAt(t, m, venetian)
			for _, n := range []world.NationID{england, france, venice} {
				for _, good := range []economy.Asset{"grain", "wool", "tools", "timber", "iron", "arms"} {
					give(t, m, n, good, 500*kernel.One)
				}
			}
			sign(t, m, english, french, vassalTerm(other, 10))
			since := s.Treaties.Vassals()[0].Since
			sign(t, m, french, venetian, pactTerm(diplomacy.PactNonAggression), loanTerm(sender, 1000, 1200, 12, 2))
			steps(t, m, s.Treaties.Vassals()[0].Annexable+1)

			// What France has, and what it has begun.
			home := townOf(t, m, france)
			land := homeCapital(t, m, france)
			at, _ := s.World.Province(land)
			addUnits(t, m, france, "pikemen", home, 3)
			var sea world.Hex
			for _, h := range home.Range(20) {
				if s.World.Tile(h).Terrain.IsSea() {
					sea = h
					break
				}
			}
			ship, err := s.World.AddUnit(france, "carracks", sea)
			if err != nil {
				t.Fatal(err)
			}
			man, err := s.World.AddUnit(france, "pikemen", sea)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.World.Board(man, ship); err != nil {
				t.Fatal(err)
			}
			steps(t, m, m.Tick()+1)
			for _, u := range ownUnits(t, m, french, "france") {
				if u.GetType() == "pikemen" && u.GetAboard() == 0 {
					must(t, m, french, marchCommand(landNeighbour(t, m, home), u.GetId()))
				}
			}
			must(t, m, french, recruitSpyCommand())
			must(t, m, french, recruitCommand(at.Key, "pikemen"))
			must(t, m, french, queueCommand(at.Key, "road", ""))
			must(t, m, french, reserveCommand("grain", 5))
			must(t, m, french, putCommand(0, buyKind("wool", 5, 10, 900)))
			must(t, m, english, postCommand(sells, "tools", 5, 10, "france"))
			must(t, m, french, postCommand(pb.OfferSide_OFFER_SIDE_BUY, "tools", 5, 1000, "england"))
			must(t, m, venetian, postCommand(sells, "timber", 5, 10, "france"))
			must(t, m, french, postCommand(pb.OfferSide_OFFER_SIDE_BUY, "timber", 5, 1000, "venice"))
			nextEconomyTick(t, m)
			must(t, m, french, postCommand(sells, "iron", 7, 100_000))
			must(t, m, french, proposeTo("denmark", pays(sender, 500, 0)))
			must(t, m, danish, proposeTo("france", pays(sender, 700, 0)))
			must(t, m, proposer, proposeTo(keyOf(t, m, english+french-proposer), annexTerm(map[kernel.Seat]pb.TreatySide{
				english: other, french: sender,
			}[proposer])))
			number := numberOf(t, m, proposer, english+french-proposer)
			m = reload(t, m)
			s = m.State()

			cargo := s.Market.Cargoes(s.World, m.Tick())
			if len(cargo) < 2 {
				t.Fatalf("cargo %+v", cargo)
			}
			before, used, provinces, units := allAssets(m), map[economy.Asset]kernel.Quantity{}, 0, 0
			for asset := range before {
				used[asset] = usedUp(m, asset)
			}
			for p := range s.World.Provinces() {
				if p.Owner == france {
					provinces++
				}
			}
			for u := range s.World.Units() {
				if u.Owner == france {
					units++
				}
			}
			count := func(n world.NationID) (land, army int) {
				for p := range s.World.Provinces() {
					if p.Owner == n {
						land++
					}
				}
				for u := range s.World.Units() {
					if u.Owner == n {
						army++
					}
				}
				return land, army
			}
			hadLand, hadArmy := count(england)
			money := treasury(m, english) + treasury(m, french)
			must(t, m, english+french-proposer, acceptFrom(keyOf(t, m, proposer), number))
			if m.Tick()%kernel.Tick(kernel.Economy) == 0 {
				t.Fatal("the economy ran in the same tick")
			}
			// What the workers had used up when the orders ended is lost, as with any order that is cancelled.
			after := allAssets(m)
			for asset := range before {
				after[asset] += usedUp(m, asset) - used[asset]
			}
			if !maps.Equal(after, before) {
				t.Errorf("there was %v and is %v", before, after)
			}
			wantNothingLeft(t, m, france)
			if land, army := count(england); land != hadLand+provinces || army != hadArmy+units {
				t.Errorf("England has %d provinces and %d units, want %d and %d", land, army, hadLand+provinces, hadArmy+units)
			}
			if got := treasury(m, english); got <= money {
				t.Errorf("England has %d, less than both had with what was set aside: %d", got, money)
			}
			if carried, _ := s.World.Unit(man); carried.Owner != england || carried.Carrier != ship {
				t.Errorf("the one aboard: %+v", carried)
			}
			for _, c := range s.Market.Cargoes(s.World, m.Tick()) {
				if c.Buyer == france || c.Seller == england && c.Buyer == england {
					t.Errorf("cargo %+v", c)
				}
			}
			if s.Treaties.Pact(france, venice) != diplomacy.NoPact || overlord(t, m, french) != 0 {
				t.Error("a treaty is left")
			}
			want := []diplomacy.Annexed{{Nation: france, By: england, Since: since}}
			got := slices.Collect(s.Annals.All())
			if len(got) == 1 {
				want[0].Tick = got[0].Tick
			}
			if !slices.Equal(got, want) || got[0].Tick <= since || got[0].Tick > m.Tick() {
				t.Errorf("recorded %+v, want %+v", got, want)
			}
			m = reload(t, m)
			s = m.State()

			// Nothing happens a second time.
			refused(t, m, english+french-proposer, acceptFrom(keyOf(t, m, proposer), number), kernel.InvalidTarget)
			refused(t, m, english, proposeTo("france", annexTerm(other)), kernel.InvalidTarget)
			refused(t, m, french, proposeTo("england", annexTerm(sender)), kernel.InvalidTarget)
			refused(t, m, venetian, proposeTo("france", pays(sender, 5, 0)), kernel.InvalidTarget)
			refused(t, m, venetian, warCommand("france"), kernel.NotAble)
			refused(t, m, french, warCommand("venice"), kernel.InvalidTarget)
			refused(t, m, english, releaseCommand("france"), kernel.InvalidTarget)
			steps(t, m, m.Tick()+hour)
			wantNothingLeft(t, m, france)
			if s.Annals.Len() != 1 {
				t.Errorf("%d nations are annexed", s.Annals.Len())
			}
			reload(t, m)
		})
	}
}

// Damage that stops an annexation half way stops the match.
// What only the vassal knows holds up its signature, and the overlord is not told of it.
func TestAnnexationWithHiddenObstacles(t *testing.T) {
	t.Parallel()
	for name, hinder := range map[string]func(*testing.T, *Match) (undo func()){
		"an occupied province": func(t *testing.T, m *Match) func() {
			t.Helper()
			w, land := m.State().World, homeCapital(t, m, nationAt(t, m, french))
			if err := w.Occupy(land, nationAt(t, m, danish), m.Tick()); err != nil {
				t.Fatal(err)
			}
			return func() {
				if err := w.Occupy(land, 0, 0); err != nil {
					t.Fatal(err)
				}
			}
		},
		"a war that the vassal has begun": func(t *testing.T, m *Match) func() {
			t.Helper()
			wars, france, venice := m.State().Wars, nationAt(t, m, french), nationAt(t, m, venetian)
			if err := wars.Declare(m.Tick(), france, venice, true); err != nil {
				t.Fatal(err)
			}
			refused(t, m, english, proposeTo("france", annexTerm(other)), kernel.NotAble) // Everybody sees a war.
			return nil
		},
		"a loan of a third nation": func(t *testing.T, m *Match) func() {
			t.Helper()
			sign(t, m, venetian, french, loanTerm(sender, 1000, 1200, 12, 2))
			number := m.State().Treaties.Of(nationAt(t, m, venetian))[0].Number
			return func() { must(t, m, venetian, breakWith("france", number)) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := concert(t, quickVassals)
			sign(t, m, english, french, vassalTerm(other, 10))
			must(t, m, danish, warCommand("venice")) // The wars of others do not matter.
			steps(t, m, m.State().Treaties.Vassals()[0].Annexable+1)
			undo := hinder(t, m)
			refused(t, m, french, proposeTo("england", annexTerm(sender)), kernel.NotAble)
			if undo == nil {
				return
			}
			must(t, m, english, proposeTo("france", annexTerm(other)))
			number := numberOf(t, m, english, french)
			refused(t, m, french, acceptFrom("england", number), kernel.NotAble)
			if m.State().Annals.Len() != 0 {
				t.Fatal("France was annexed")
			}
			undo()
			must(t, m, french, acceptFrom("england", number))
			if m.State().Annals.Len() != 1 {
				t.Error("France was not annexed")
			}
		})
	}
}

func TestAnnexationOfABrokenState(t *testing.T) {
	t.Parallel()
	m := concert(t, quickVassals)
	if err := m.State().annex(1, nationAt(t, m, french), nationAt(t, m, english)); err == nil {
		t.Error("France is no vassal")
	}
	// What was set aside is missing, so the annexation stops at each step that would give it back.
	for name, begin := range map[string]*pb.Command{
		"an offer":   postCommand(sells, "iron", 7, 100_000),
		"a proposal": proposeTo("denmark", pays(sender, 500, 0)),
		"a building": nil,
		"a recruit":  nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := concert(t, quickVassals)
			s, france := m.State(), nationAt(t, m, french)
			for _, good := range []economy.Asset{"grain", "iron", "arms", "tools", "timber"} {
				give(t, m, france, good, 500*kernel.One)
			}
			sign(t, m, english, french, vassalTerm(other, 10))
			if begin == nil {
				at, _ := s.World.Province(homeCapital(t, m, france))
				begin = queueCommand(at.Key, "road", "")
				if name == "a recruit" {
					begin = recruitCommand(at.Key, "pikemen")
				}
			}
			must(t, m, french, begin)
			nextEconomyTick(t, m) // Work is paid for when it starts.
			lost := 0
			for _, from := range s.Ledger.Accounts() {
				if from.Kind() == economy.KindNation || from == economy.Outside {
					continue
				}
				for asset, amount := range s.Ledger.Balances(from) {
					if err := s.Ledger.Move(economy.Transfer{
						From: from, To: economy.NationAccount(nationAt(t, m, danish)), Asset: asset, Amount: amount,
						Reason: economy.Agreement,
					}); err != nil {
						t.Fatal(err)
					}
					lost++
				}
			}
			if lost == 0 {
				t.Fatal("nothing was set aside")
			}
			if err := s.annex(m.Tick(), france, nationAt(t, m, english)); err == nil {
				t.Error("the annexation went on")
			}
			if s.Annals.Len() != 0 {
				t.Error("France counts as annexed")
			}
		})
	}
}

// Whatever nations do to each other, nothing is made or lost, and an annexed nation keeps nothing.
func TestRandomPlayWithVassals(t *testing.T) {
	t.Parallel()
	for seed := range uint64(4) {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewPCG(seed, 13)) //nolint:gosec // A repeatable test.
			m := concert(t, quickVassals)
			for seat := english; seat <= austrian; seat++ {
				n := nationAt(t, m, seat)
				give(t, m, n, "grain", 5000*kernel.One)
				addUnits(t, m, n, "pikemen", townOf(t, m, n), 4)
			}
			seats := func() (a, b kernel.Seat) {
				a = english + kernel.Seat(random.IntN(6))                 //nolint:gosec // Small.
				b = english + (a-english+1+kernel.Seat(random.IntN(5)))%6 //nolint:gosec // Small.
				return a, b
			}
			vassals := 0
			for range 700 {
				a, b := seats()
				key := keyOf(t, m, b)
				var c *pb.Command
				switch random.IntN(16) {
				case 0, 1:
					c = proposeTo(key, vassalTerm(pb.TreatySide(1+random.IntN(2)), uint32(random.IntN(31)))) //nolint:gosec // Small.
				case 2, 3:
					c = proposeTo(key, annexTerm(other))
					if list := m.State().Treaties.Vassals(); len(list) != 0 { // Rather one that is possible.
						v := list[random.IntN(len(list))]
						n, _ := m.State().World.Nation(v.Nation)
						seat := slices.Index(m.State().seats[:], v.Overlord) + 1
						a, c = kernel.Seat(seat), proposeTo(n.Key, annexTerm(other)) //nolint:gosec // Small.
					}
				case 4:
					c = proposeTo(key, pays(sender, 1+random.Int64N(5000), 0), pactTerm(diplomacy.PactDefensive))
				case 5:
					if random.IntN(4) == 0 {
						c = warCommand(key)
					}
				case 6:
					c = proposeTo(key, peaceTerm())
				case 7:
					c = postCommand(sells, "grain", 1+random.Int64N(50), 100)
				case 8:
					c = postCommand(pb.OfferSide_OFFER_SIDE_BUY, "grain", 1+random.Int64N(50), 200)
				case 9:
					c = recruitSpyCommand()
				case 10:
					c = releaseCommand(key)
					if random.IntN(4) != 0 {
						continue
					}
				case 11:
					at, _ := m.State().World.Province(homeCapital(t, m, nationAt(t, m, a)))
					c = recruitCommand(at.Key, "pikemen")
				default: // Answer what is open.
					for _, x := range m.State().Treaties.Of(nationAt(t, m, a)) {
						if !x.Signed && x.Recipient == nationAt(t, m, a) {
							n, _ := m.State().World.Nation(x.Proposer)
							c = acceptFrom(n.Key, x.Number)
						}
					}
				}
				if c != nil {
					send(t, m, a, c)
				}
				if random.IntN(3) == 0 {
					steps(t, m, m.Tick()+kernel.Tick(random.IntN(600)))
				}
				vassals = max(vassals, len(m.State().Treaties.Vassals()))
				if err := m.State().Ledger.Check(); err != nil {
					t.Fatal(err)
				}
				for x := range m.State().Annals.All() {
					wantNothingLeft(t, m, x.Nation)
				}
			}
			reload(t, m)
			if vassals == 0 || m.State().Annals.Len() == 0 {
				t.Errorf("at most %d vassals, %d annexed at tick %d", vassals, m.State().Annals.Len(), m.Tick())
			}
		})
	}
}
