package state

import (
	"cmp"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// These are tests of the table under "What an alliance shows" in docs/design/anti-cheat.md. The list of all is in
// sim/vision/sidechannels_test.go.

// entente is a match in which England has a pact and an embassy with France, and France has something of its own in every
// part of its view. England does nothing.
func entente(t *testing.T, level diplomacy.PactLevel) *Match {
	t.Helper()
	m := concert(t, quickSurveys, quickFleets, spyNumbers(map[string]string{
		"spy_scout_minutes": "1", "spy_scout_success_percent": "100", "spy_success_maximum_percent": "100", "spy_scout_capture_percent": "0",
	}), func(files fstest.MapFS) {
		files["events/test.yaml"] = &fstest.MapFile{Data: []byte(`- key: test_event
  name: Test
  sources: ["Test fixture, not a real source"]
  text: Test
  window: {from: 1500, to: 1500}
  actors: [france, denmark]
` + quietQuestion)}
	})
	s := m.State()
	france, venice, denmark := nationAt(t, m, french), nationAt(t, m, venetian), nationAt(t, m, danish)
	home := capitalOf(t, m, france)

	// The wars come first, for a declaration ends treaties. France has a truce with Denmark and a war with Venice, in which
	// each besieges the other, and Venice closes the ports of France.
	declare(t, m, french, danish)
	if err := s.Wars.End(m.Tick(), france, denmark); err != nil {
		t.Fatal(err)
	}
	declare(t, m, venetian, french)
	for _, x := range []struct{ holder, besieger world.NationID }{{france, venice}, {venice, france}} {
		n, _ := s.World.Nation(x.holder)
		for p := range s.World.Provinces() {
			if p.Owner == x.holder && p.ID != n.Capital {
				addUnits(t, m, x.besieger, "pikemen", townAt(t, m, p.ID), 4)
				break
			}
		}
	}
	port, quiet := harboursOf(t, m, france)
	addUnits(t, m, venice, "galleons", port, 4)
	addUnits(t, m, france, "merchant_ships", quiet, 1)
	addUnits(t, m, france, "pikemen", quiet, 1)
	var aboard []world.UnitID
	for u := range s.World.Units() {
		if u.Owner == france && u.Hex == quiet {
			aboard = append(aboard, u.ID)
		}
	}
	if err := s.World.Board(aboard[1], aboard[0]); err != nil {
		t.Fatal(err)
	}
	addUnits(t, m, france, "pikemen", townAt(t, m, home.ID), 2)
	reattach(t, m)

	if !s.Economy.SetUnrest(s.World, home.ID, 10) {
		t.Fatal("no unrest")
	}

	// France votes in a Congress, which is secret until the result.
	_, vote, _ := s.Congress.Session(1)
	if err := s.Congress.Propose(1, diplomacy.Resolution{
		Kind: diplomacy.EmbargoResolution, Proposer: denmark, Target: nationAt(t, m, austrian),
	}); err != nil {
		t.Fatal(err)
	}
	s.Congress.Run(vote, s.Relations, s.delegates())
	if err := s.Congress.Cast(1, 1, france, true); err != nil {
		t.Fatal(err)
	}

	sign(t, m, english, french, pactTerm(level), embassyTerm(100))
	sign(t, m, french, danish, pactTerm(diplomacy.PactDefensive), embassyTerm(100), loanTerm(pb.TreatySide_TREATY_SIDE_SENDER, 1000, 1100, 1, 2))
	sign(t, m, french, portuguese, pactTerm(diplomacy.PactNonAggression))
	govern(t, m) // Takes the figures of the embassies.

	// France has opened a peace conference on Venice, and claims a province of Austria.
	for range 60 {
		s.Wars.Felled(france, venice, 1)
	}
	if err := s.Conferences.Open(s.Conferences.OpenFrom(s.Wars, france, venice), s.Wars, france, venice); err != nil {
		t.Fatal(err)
	}
	austria := nationAt(t, m, austrian)
	s.Wars.Conquered(france, austria, capitalOfID(m, austria))

	// France gives notice to Portugal, and Denmark calls it against Austria.
	giveCause(t, m, french, portuguese)
	must(t, m, french, warCommand("portugal"))
	must(t, m, austrian, warCommand("denmark"))

	for _, good := range []economy.Asset{"arms", "lumber", "paper", "timber"} {
		give(t, m, france, good, 1_000_000)
		give(t, m, denmark, good, 1_000_000)
	}
	if r, err := s.Espionage.Recruit(s.spyMatch(), france); err != nil || r != kernel.Accepted {
		t.Fatal(r, err)
	}
	mustAccept(t, m, french,
		prospectCommand(home.Key), recruitCommand(home.Key, "pikemen"), queueResearchCommand(openTechs(t, m, french)[0]),
		reserveCommand("lumber", 10), ruleCommand(0, &pb.TrainWorkersRule{Province: home.Key, Level: pb.WorkerLevel_WORKER_LEVEL_ARTISAN, Count: 1}),
		postCommand(pb.OfferSide_OFFER_SIDE_SELL, "paper", 5, 9000, "denmark"),
		postCommand(pb.OfferSide_OFFER_SIDE_BUY, "timber", 7, 9000), tariffCommand("denmark", 20),
		spyInCommand(s.Espionage.Report(france).Spies[0].Number, scouts, knownProvince(t, m, france, denmark).Key),
	)
	mustAccept(t, m, danish, postCommand(pb.OfferSide_OFFER_SIDE_SELL, "timber", 7, 1000))

	// One unit of France goes somewhere and one guards the town.
	town := townAt(t, m, home.ID)
	var own []uint64
	view, _ := m.View(french)
	for _, u := range view.GetUnits() {
		if u.GetOwner() == "france" && int(u.GetColumn()) == town.Col() && int(u.GetRow()) == town.Row() {
			own = append(own, u.GetId())
		}
	}
	mustAccept(t, m, french,
		marchCommand(inland(t, m, home), own[0]), guardCommand(town, own[1]), stanceCommand(pb.Stance_STANCE_AGGRESSIVE, own[1]),
	)

	// Far from everybody some units of France fight against too many, and one flees.
	front := wilderness(t, m)
	addUnits(t, m, france, "pikemen", front, 3)
	addUnits(t, m, venice, "pikemen", front.Neighbours()[0], 9)
	coward := world.UnitID(0)
	for u := range s.World.Units() {
		if u.Owner == france && u.Hex == front {
			coward = u.ID
		}
	}
	if err := s.World.SetMorale(coward, 0); err != nil {
		t.Fatal(err)
	}
	s.Military.RoutBroken(s.World)
	return m
}

const quietQuestion = `  effects: [{kind: lose_good, nation: france, good: grain, percent: 1}]
  choices: [{key: pay, name: Pay}, {key: wait, name: Wait}]
  default: wait
  timeout_hours: 1
`

// harboursOf returns the harbour of a province of a nation that has a port, and the one that is the farthest from it.
func harboursOf(t *testing.T, m *Match, nation world.NationID) (port, quiet world.Hex) {
	t.Helper()
	s := m.State()
	var all []world.Hex
	found := false
	for p := range s.World.Provinces() {
		if at, ok := harbourAt(s.World, p.ID); ok && p.Owner == nation {
			all = append(all, at)
			if !found && s.Economy.HasPort(p.ID) {
				port, found = at, true
			}
		}
	}
	if !found {
		t.Fatal("the nation has no port")
	}
	return port, slices.MaxFunc(all, func(a, b world.Hex) int { return cmp.Compare(a.Distance(port), b.Distance(port)) })
}

// knownProvince returns a province on land of a third nation that a nation knows, if possible of the given one.
func knownProvince(t *testing.T, m *Match, nation, owner world.NationID) world.Province {
	t.Helper()
	var found world.Province
	for p := range m.State().World.Provinces() {
		last, known := m.vision.Vision().KnownOwner(nation, p.ID)
		if !p.Sea && known && last != 0 && last != nation && last != nationAt(t, m, english) && (found.ID == 0 || last == owner) {
			found = p
		}
	}
	if found.ID == 0 {
		t.Fatal("the nation knows no foreign province")
	}
	return found
}

// inland returns the land hex of a province that is the farthest from its town.
func inland(t *testing.T, m *Match, p world.Province) world.Hex {
	t.Helper()
	town := townAt(t, m, p.ID)
	best := town
	for _, l := range landOf(t, m.State().World) {
		if l.province == p.ID && town.Distance(l.hex) > town.Distance(best) {
			best = l.hex
		}
	}
	return best
}

// capture lets Venice take the cargo of France once there is some.
func capture(t *testing.T, m *Match) {
	t.Helper()
	s := m.State()
	for _, c := range s.Market.Cargoes(s.World, m.Tick()) {
		if c.Buyer == nationAt(t, m, french) && len(s.Market.Report(s.tradeMatch(), c.Buyer).Raids) == 0 {
			if err := s.Market.Capture(s.Ledger, m.Tick(), c.ID, nationAt(t, m, venetian), true); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// joint are the fields of a view that follow from what the nation and its ally see. All others are in secretParts or are the
// same for everybody.
var (
	joint       = []string{"hexes", "towns", "units", "last_seen_units", "supply_reach"}
	forEveryone = []string{"sequence", "tick", "nation", "vassalages", "eliminated", "scoreboard"}
	// notHere is not in this match: an ally can show a nation a minor one, and so make the two meet. TestMinorNationsInViews in
	// sim/vision has allies of which one courts them.
	notHere = []string{"minor_nations"}
)

// secretParts says for each other field whether the view of France has something in all of it that is for France alone.
var secretParts = map[string]func(*pb.ViewSnapshot) bool{
	"economy": func(v *pb.ViewSnapshot) bool {
		return slices.ContainsFunc(v.GetEconomy().GetProvinces(), func(p *pb.ProvinceEconomy) bool { return p.GetSurvey() != nil }) &&
			slices.ContainsFunc(v.GetEconomy().GetProvinces(), func(p *pb.ProvinceEconomy) bool { return len(p.GetDeposits()) > 0 }) &&
			slices.ContainsFunc(v.GetEconomy().GetProvinces(), func(p *pb.ProvinceEconomy) bool { return len(p.GetRecruitment()) > 0 }) &&
			slices.ContainsFunc(v.GetEconomy().GetProvinces(), func(p *pb.ProvinceEconomy) bool { return p.GetUnrest() > 0 })
	},
	"market": func(v *pb.ViewSnapshot) bool {
		return slices.ContainsFunc(v.GetMarket().GetOwnOffers(), func(o *pb.OwnOffer) bool { return len(o.GetPartners()) > 0 }) &&
			slices.ContainsFunc(v.GetMarket().GetPartners(), func(p *pb.TradePartner) bool { return p.GetTariff() == 20 })
	},
	"technology": func(v *pb.ViewSnapshot) bool { return len(v.GetTechnology().GetQueue()) > 0 },
	"espionage":  func(v *pb.ViewSnapshot) bool { return len(v.GetEspionage().GetReports()) > 0 },
	"embassies":  func(v *pb.ViewSnapshot) bool { return len(v.GetEmbassies()) == 2 },
	"contracts":  func(v *pb.ViewSnapshot) bool { return len(v.GetContracts()) > 0 },
	"sieges": func(v *pb.ViewSnapshot) bool {
		return slices.ContainsFunc(v.GetSieges(), func(s *pb.Siege) bool { return s.GetBesieger() == "france" }) &&
			slices.ContainsFunc(v.GetSieges(), func(s *pb.Siege) bool { return s.GetBesieger() == "venice" })
	},
	"standing_orders": func(v *pb.ViewSnapshot) bool {
		return len(v.GetStandingOrders().GetRules()) > 0 && len(v.GetStandingOrders().GetReserves()) > 0
	},
	"warfare": func(v *pb.ViewSnapshot) bool {
		return len(v.GetWarfare().GetTruces()) > 0 && len(v.GetWarfare().GetCauses()) > 0
	},
	"occupations": func(v *pb.ViewSnapshot) bool { return len(v.GetOccupations()) == 2 },
	"obligations": func(v *pb.ViewSnapshot) bool {
		return len(v.GetObligations().GetPacts()) > 1 && len(v.GetObligations().GetNotices()) > 0 && len(v.GetObligations().GetCalls()) > 0
	},
	"relations": func(v *pb.ViewSnapshot) bool { return len(v.GetRelations()) > 0 },
	"treaties":  func(v *pb.ViewSnapshot) bool { return len(v.GetTreaties().GetTreaties()) > 1 },
	"peace_talks": func(v *pb.ViewSnapshot) bool {
		return len(v.GetPeaceTalks().GetPoints()) > 0 && len(v.GetPeaceTalks().GetConferences()) > 0
	},
	"congress": func(v *pb.ViewSnapshot) bool {
		return v.GetCongress().GetFavour() && len(v.GetCongress().GetClaims()) > 0
	},
	"blockades":         func(v *pb.ViewSnapshot) bool { return len(v.GetBlockades().GetBlockades()) > 0 },
	"historical_events": func(v *pb.ViewSnapshot) bool { return len(v.GetHistoricalEvents().GetQuestions()) > 0 },
}

// The fields that only a delta has. Those in mapChanges follow from the joint sight, like the parts that they change.
var (
	mapChanges = []string{"new_hexes", "new_towns", "changed_hexes", "moved_units", "removed_units"}
	secretNews = map[string]func(*pb.ViewDelta) bool{
		"strikes":    func(d *pb.ViewDelta) bool { return len(d.GetStrikes()) > 0 },
		"lost_units": func(d *pb.ViewDelta) bool { return len(d.GetLostUnits()) > 0 },
	}
)

// unitSecrets says for each thing that is only for the owner of a unit whether a unit of France has it.
var unitSecrets = map[string]func(*pb.Unit) bool{
	"order": func(u *pb.Unit) bool { return u.GetOrder() != nil }, "route": func(u *pb.Unit) bool { return u.GetRoute() != nil },
	"stance": func(u *pb.Unit) bool { return u.GetStance() == pb.Stance_STANCE_AGGRESSIVE },
	"morale": func(u *pb.Unit) bool { return u.Morale != nil }, "supply": func(u *pb.Unit) bool { return u.GetSupply() != 0 },
	"strength": func(u *pb.Unit) bool { return u.GetStrength() > 4 && u.GetFullStrength() > 0 },
	"routed":   func(u *pb.Unit) bool { return u.GetRouted() },
	"aboard":   func(u *pb.Unit) bool { return u.GetAboard() != 0 },
}

// besidesTheMap returns a view without what the joint sight of allies changes, and without the kind of the pact between England
// and France.
func besidesTheMap(view *pb.ViewSnapshot) *pb.ViewSnapshot {
	view = proto.CloneOf(view)
	view.Hexes, view.Towns, view.Units, view.LastSeenUnits, view.SupplyReach = nil, nil, nil, nil, nil
	for _, p := range view.GetObligations().GetPacts() {
		if p.GetNation() == "france" {
			p.Kind = 0
		}
	}
	for _, x := range view.GetTreaties().GetTreaties() {
		x.Clauses = slices.DeleteFunc(x.Clauses, func(c *pb.TreatyClause) bool {
			return x.GetNation() == "france" && (c.GetTerm().GetAlliance() != nil || c.GetTerm().GetDefensivePact() != nil)
		})
	}
	for _, r := range view.GetRelations() {
		if r.GetNation() == "france" {
			r.Relation = 0
			r.Causes = slices.DeleteFunc(r.Causes, func(p *pb.CausePoints) bool {
				return p.GetCause() == pb.DiplomaticCause_DIPLOMATIC_CAUSE_ALLIANCE || p.GetCause() == pb.DiplomaticCause_DIPLOMATIC_CAUSE_DEFENSIVE_PACT
			})
		}
	}
	return view
}

// England is sent the same with an alliance as with a defensive pact, besides what the joint sight shows, whatever its ally
// has and does. The units of the ally are like any foreign ones in sight.
func TestAnAllianceSharesOnlySight(t *testing.T) {
	t.Parallel()
	allied, bound := entente(t, diplomacy.PactAlliance), entente(t, diplomacy.PactDefensive)
	if allied.Tick() != bound.Tick() {
		t.Fatalf("the matches are at ticks %d and %d", allied.Tick(), bound.Tick())
	}
	fields := (&pb.ViewSnapshot{}).ProtoReflect().Descriptor().Fields()
	for i := range fields.Len() {
		name := string(fields.Get(i).Name())
		if secretParts[name] == nil && !slices.Contains(slices.Concat(joint, forEveryone, notHere), name) {
			t.Errorf("nothing says whether allies share %q", name)
		}
	}
	deltas := (&pb.ViewDelta{}).ProtoReflect().Descriptor().Fields()
	for i := range deltas.Len() {
		name := deltas.Get(i).Name()
		if fields.ByName(name) == nil && secretNews[string(name)] == nil && !slices.Contains(mapChanges, string(name)) {
			t.Errorf("nothing says whether allies share %q of a delta", name)
		}
	}
	had, ofUnits := map[string]bool{}, map[string]bool{}
	ours, theirs := watch(t, allied, english), watch(t, allied, french)
	raided, shown := false, false
	for end := allied.Tick() + 3*kernel.Tick(kernel.Economy); allied.Tick() < end; {
		for _, m := range []*Match{allied, bound} {
			capture(t, m)
			steps(t, m, m.Tick()+10)
		}
		told, news := ours.Next().GetViewDelta(), theirs.Next().GetViewDelta()
		for name, has := range secretNews { // England has lost no unit and fights nobody.
			had[name] = had[name] || has(news)
			if has(told) {
				t.Fatalf("tick %d: England is told of %s: %v", allied.Tick(), name, told)
			}
		}
		got, _ := allied.View(english)
		want, _ := bound.View(english)
		if a, b := besidesTheMap(got), besidesTheMap(want); !proto.Equal(a, b) {
			for i := range fields.Len() {
				if f := fields.Get(i); !reflect.DeepEqual(a.ProtoReflect().Get(f).String(), b.ProtoReflect().Get(f).String()) {
					t.Errorf("%s: %v with an alliance, %v without", f.Name(), a.ProtoReflect().Get(f), b.ProtoReflect().Get(f))
				}
			}
			t.Fatalf("tick %d: an alliance changes more than the map", allied.Tick())
		}
		secret, _ := allied.View(french)
		for name, has := range secretParts {
			had[name] = had[name] || has(secret)
		}
		raided = raided || len(secret.GetMarket().GetRaids()) > 0
		for _, u := range secret.GetUnits() {
			for name, has := range unitSecrets {
				ofUnits[name] = ofUnits[name] || u.GetOwner() == "france" && has(u)
			}
		}
		for _, u := range got.GetUnits() {
			if u.GetOwner() == "england" {
				continue
			}
			shown = shown || u.GetOwner() == "france"
			if !proto.Equal(u, &pb.Unit{
				Column: u.GetColumn(), Row: u.GetRow(), Owner: u.GetOwner(), Type: u.GetType(), Id: u.GetId(), Step: u.GetStep(), Strength: u.GetStrength(),
			}) || u.GetStrength() > 4 {
				t.Fatalf("tick %d: England is told %v", allied.Tick(), u)
			}
		}
		if count := len(unitIDs(t, allied, english, "france")); count != unaboard(secret) {
			t.Fatalf("tick %d: England sees %d units of France, want %d, which is all but those aboard", allied.Tick(), count, unaboard(secret))
		}
	}
	for name := range secretParts {
		if !had[name] {
			t.Errorf("France has no secret in %q, so this does not test it", name)
		}
	}
	for name := range secretNews {
		if !had[name] {
			t.Errorf("France was told nothing in %q, so this does not test it", name)
		}
	}
	for name := range unitSecrets {
		if !ofUnits[name] {
			t.Errorf("no unit of France has a secret %q, so this does not test it", name)
		}
	}
	if !raided || !shown {
		t.Errorf("France lost cargo: %t, and England sees a unit of France: %t", raided, shown)
	}

	// The report for a player who was away, and what an agent asks for, come from the journal.
	with, _ := allied.Journal(english)
	without, _ := bound.Journal(english)
	if !reflect.DeepEqual(with, without) {
		t.Errorf("the journal is %+v with an alliance, and %+v without", with, without)
	}
	if a, b := match.Summarize(with, 0, allied.Tick()), match.Summarize(without, 0, bound.Tick()); !proto.Equal(a, b) {
		t.Errorf("the report is %v with an alliance, and %v without", a, b)
	}
	for _, kind := range []vision.EntryKind{
		vision.UnitsLost, vision.UnitsAttacked, vision.GoodsBought, vision.RuleActed, vision.TownBesieged, vision.CargoLost, vision.MissionDone,
		vision.CallWaiting, vision.HistoryQuestion, vision.TownLost, vision.TownTaken, vision.PortBlockaded,
	} {
		if len(entriesOf(t, allied, french, kind)) == 0 {
			t.Errorf("the journal of France has no entry of kind %d, so this does not test it", kind)
		}
	}
}

// unaboard counts the units of the nation of a view that are on the map.
func unaboard(view *pb.ViewSnapshot) (count int) {
	for _, u := range view.GetUnits() {
		if u.GetOwner() == view.GetNation() && u.GetAboard() == 0 {
			count++
		}
	}
	return count
}

// An ally reads rounded figures in its embassy, like anybody else who has one, and none without an embassy.
func TestEmbassyOfAnAllyIsRounded(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	signDuel(t, m, pactTerm(diplomacy.PactAlliance), embassyTerm(24))
	s := m.State()
	england, france := nationAt(t, m, 1), nationAt(t, m, 2)
	if !s.Treaties.Allied(england, france) {
		t.Fatal("the two are no allies")
	}
	addUnits(t, m, france, "pikemen", townOf(t, m, france), 14)
	addUnits(t, m, france, "carracks", townOf(t, m, france), 16)
	setMoney(t, m, france, 1_234_567)
	govern(t, m)
	exact := s.figures(france)
	got := embassiesOf(t, m, 1)
	if len(got) != 1 {
		t.Fatalf("England sees %v", got)
	}
	for name, x := range map[string]struct{ shown, exact int64 }{
		"money":      {got[0].GetMoney(), 1_234_567},
		"population": {got[0].GetPopulation(), exact.Population},
		"income":     {got[0].GetIncome(), exact.Income},
		"soldiers":   {int64(got[0].GetSoldiers()), exact.Soldiers},
		"warships":   {int64(got[0].GetWarships()), exact.Warships},
		"provinces":  {int64(got[0].GetProvinces()), exact.Provinces},
	} {
		if x.shown != diplomacy.Round(x.exact) {
			t.Errorf("%s: England sees %d of %d, want %d", name, x.shown, x.exact, diplomacy.Round(x.exact))
		}
		if (name == "money" || name == "soldiers" || name == "warships") && x.exact == diplomacy.Round(x.exact) {
			t.Errorf("%s: %d is round, so this tests nothing", name, x.exact)
		}
	}
	if third := embassiesOf(t, m, 3); len(third) != 0 {
		t.Errorf("Venice sees %v", third)
	}
}
