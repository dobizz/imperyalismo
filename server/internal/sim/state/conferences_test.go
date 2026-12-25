package state

import (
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

// quickTalks lets a conference open after an hour of war, and makes it and the pause after a refusal last an hour.
func quickTalks(files fstest.MapFS) {
	file := files["balance/diplomacy.yaml"]
	for _, key := range []string{"conference_war_hours", "conference_hours", "conference_refused_hours"} {
		file.Data = regexp.MustCompile(`(key: `+key+` .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}1"))
	}
}

func openOn(nation string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_OpenConference{OpenConference: &pb.OpenConference{Nation: nation}}}
}

func demandOf(nation string, money int64, provinces ...string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_SetDemands{SetDemands: &pb.SetDemands{Nation: nation, Money: money, Provinces: provinces}}}
}

func answerTalks(accept bool, revision uint32) *pb.Command {
	return &pb.Command{Intention: &pb.Command_AnswerConference{
		AnswerConference: &pb.AnswerConference{Accept: accept, Revision: revision},
	}}
}

// summit is a match in which England, Venice and Portugal have been at war with France for long enough, and France has
// lost ground to them: 60 points to England, 40 to Venice and 5 to Portugal. All know all provinces of France.
type summit struct {
	*testing.T
	m                                *Match
	england, france, venice, austria world.NationID
	// french are the provinces of France, the capital first.
	french []world.Province
}

func newSummit(t *testing.T) *summit {
	t.Helper()
	config := fullMatch()
	config.Content = eventContent(t, "war_declared", quickTalks, shortSieges)
	config.Seats = map[kernel.Seat]string{
		english: "england", french: "france", venetian: "venice", portuguese: "portugal", danish: "denmark", austrian: "austria",
	}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	s := &summit{T: t, m: m, england: nationAt(t, m, english), france: nationAt(t, m, french), venice: nationAt(t, m, venetian), austria: nationAt(t, m, austrian)}
	for seat := english; seat <= austrian; seat++ {
		setMoney(t, m, nationAt(t, m, seat), 100_000_000)
	}
	n, _ := m.State().World.Nation(s.france)
	capital, _ := m.State().World.Province(n.Capital)
	s.french = append(s.french, capital)
	for p := range m.State().World.Provinces() {
		if p.Owner == s.france && p.ID != n.Capital {
			s.french = append(s.french, p)
		}
	}
	for _, seat := range []kernel.Seat{english, venetian, portuguese} {
		for _, p := range s.french {
			addUnits(t, m, nationAt(t, m, seat), "merchant_ships", townAt(t, m, p.ID), 1) // Harmless eyes.
		}
		declare(t, m, seat, french)
	}
	reattach(t, m)
	for seat, points := range map[kernel.Seat]int{english: 60, venetian: 40, portuguese: 5} {
		for range points {
			m.State().Wars.Felled(nationAt(t, m, seat), s.france, 1)
		}
	}
	return s
}

func (s *summit) state() *State { return s.m.State() }

func (s *summit) occupy(p world.Province, by world.NationID) {
	s.Helper()
	// Not in this tick, or it would count as a town that has just fallen.
	if err := s.state().World.Occupy(p.ID, by, 0); err != nil {
		s.Fatal(err)
	}
}

func (s *summit) want(seat kernel.Seat, command *pb.Command, want kernel.Result) {
	s.Helper()
	if got := send(s.T, s.m, seat, command); got != want {
		s.Fatalf("seat %d: %v gives %d, want %d", seat, command, got, want)
	}
}

func (s *summit) open() {
	s.Helper()
	steps(s.T, s.m, hour)
	s.want(english, openOn("france"), kernel.Accepted)
}

func talks(t *testing.T, m *Match, seat kernel.Seat) *pb.PeaceTalks {
	t.Helper()
	view, ok := m.View(seat)
	if !ok {
		t.Fatal("no view")
	}
	return view.GetPeaceTalks()
}

// table returns the only conference that a seat knows of.
func (s *summit) table(seat kernel.Seat) *pb.PeaceConference {
	s.Helper()
	list := talks(s.T, s.m, seat).GetConferences()
	if len(list) != 1 {
		s.Fatalf("seat %d knows of %d conferences", seat, len(list))
	}
	return list[0]
}

func (s *summit) owner(p world.Province) world.Province { return atID(s.T, s.m, p.ID) }

func (s *summit) money(n world.NationID) kernel.Quantity {
	return s.state().Ledger.Balance(economy.NationAccount(n), economy.Money)
}

// Points for a town that falls and for a unit that is destroyed show on both sides, and go back when the town is lost.
func TestWarPoints(t *testing.T) {
	t.Parallel()
	m, at := fallen(t)
	england, france := nationAt(t, m, 1), nationAt(t, m, 2)
	want := func(what string, own, other uint32) {
		t.Helper()
		a, b := talks(t, m, 1).GetPoints(), talks(t, m, 2).GetPoints()
		if len(a) != 1 || a[0].GetNation() != "france" || a[0].GetOwn() != own || a[0].GetOther() != other ||
			len(b) != 1 || b[0].GetNation() != "england" || b[0].GetOwn() != other || b[0].GetOther() != own {
			t.Fatalf("%s: England sees %v and France %v", what, a, b)
		}
		if talks(t, m, 3) != nil {
			t.Error("Venice is told")
		}
	}
	want("a town", 10, 0)

	// English units of the last strength stand among fresh French ones.
	town := townAt(t, m, at.ID)
	addUnits(t, m, france, "musketeers", town, 6)
	for u := range m.State().World.Units() {
		if u.Owner == england && u.Hex == town {
			if err := m.State().World.SetStrength(u.ID, 1); err != nil {
				t.Fatal(err)
			}
		}
	}
	reattach(t, m)
	steps(t, m, m.Tick()+20)
	want("four units", 10, 4)
	for atID(t, m, at.ID).Occupier != 0 {
		steps(t, m, m.Tick()+1)
	}
	want("the town is free", 0, 4)
	number := proposePeace(t, m, 1, 2)
	must(t, m, 2, acceptFrom("england", number))
	if talks(t, m, 1) != nil {
		t.Error("the points outlast the war")
	}
}

func TestConferenceCommandsThatAreRefused(t *testing.T) {
	t.Parallel()
	s := newSummit(t)
	s.want(english, openOn("france"), kernel.NotAble) // Too early.
	steps(t, s.m, hour)
	town, capital := s.french[1].Key, s.french[0].Key
	own := s.owner(world.Province{ID: homeCapital(t, s.m, s.england)}).Key
	for _, tt := range []struct {
		name    string
		seat    kernel.Seat
		command *pb.Command
		want    kernel.Result
	}{
		{"no nation", english, openOn(""), kernel.Malformed},
		{"a nation that does not exist", english, openOn("atlantis"), kernel.InvalidTarget},
		{"oneself", english, openOn("england"), kernel.InvalidTarget},
		{"a nation at peace", english, openOn("denmark"), kernel.NotAble},
		{"too few points", portuguese, openOn("france"), kernel.NotAble},
		{"demands without a conference", english, demandOf("france", 0), kernel.InvalidTarget},
		{"an answer without a conference", french, answerTalks(true, 1), kernel.InvalidTarget},
		{"a refusal without a conference", french, answerTalks(false, 0), kernel.InvalidTarget},
		{"it opens", english, openOn("france"), kernel.Accepted},
		{"and again", venetian, openOn("france"), kernel.NotAble},
		{"three provinces for 60 points", english, demandOf("france", 0, town, s.french[2].Key, s.french[3].Key), kernel.Accepted},
		{"beyond the balance", english, demandOf("france", 1, town, s.french[2].Key, s.french[3].Key), kernel.NotAble},
		{"far beyond it", portuguese, demandOf("france", 0, capital), kernel.NotAble},
		{"by a nation at peace", danish, demandOf("france", 0), kernel.InvalidTarget},
		{"of a nation that does not exist", english, demandOf("atlantis", 0), kernel.InvalidTarget},
		{"of nobody", english, demandOf("", 0), kernel.Malformed},
		{"debt", english, demandOf("france", -1), kernel.Malformed},
		{"the same twice", english, demandOf("france", 0, town, town), kernel.Malformed},
		{"far too many", english, demandOf("france", 0, make([]string, maxDemands+1)...), kernel.Malformed},
		{"no such province", english, demandOf("france", 0, "atlantis"), kernel.InvalidTarget},
		{"a province that is its own", english, demandOf("france", 0, own), kernel.InvalidTarget},
		{"accepted by the wrong one", english, answerTalks(true, 1), kernel.InvalidTarget},
	} {
		if got := send(t, s.m, tt.seat, tt.command); got != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, got, tt.want)
		}
	}
	if got := s.table(english).GetParties(); len(got) != 1 || len(got[0].GetProvinces()) != 3 {
		t.Errorf("the demands are %v", got)
	}
	// Austria has no eyes in France, and is told nothing by the refusal.
	if err := s.state().Wars.Declare(0, s.austria, s.france, true); err != nil {
		t.Fatal(err)
	}
	for range 40 {
		s.state().Wars.Felled(s.austria, s.france, 1)
	}
	var unseen world.Province
	for _, p := range s.french {
		if _, known := s.m.vision.Vision().KnownOwner(s.austria, p.ID); !known {
			unseen = p
		}
	}
	if unseen.ID == 0 {
		t.Fatal("Austria knows all of France")
	}
	s.want(austrian, demandOf("france", 0, unseen.Key), kernel.InvalidTarget)
}

func homeCapital(t *testing.T, m *Match, nation world.NationID) world.ProvinceID {
	t.Helper()
	n, _ := m.State().World.Nation(nation)
	return n.Capital
}

// Two winners divide the land by what they achieved, and both want the same province. France accepts what it saw, and
// not what was changed a moment ago. All that the peace ends is over, for those who took part alone.
func TestAcceptedConference(t *testing.T) {
	t.Parallel()
	s := newSummit(t)
	s.open()
	a, b, c, d := s.french[1], s.french[2], s.french[3], s.french[4]
	s.want(english, demandOf("france", 0, a.Key, b.Key), kernel.Accepted)
	old := s.table(french).GetRevision()
	s.want(venetian, demandOf("france", 1_000_000, a.Key), kernel.Accepted)
	s.want(french, answerTalks(true, old), kernel.InvalidTarget)
	seen := s.table(french).GetRevision()
	s.want(venetian, demandOf("france", 1_000_000, a.Key), kernel.Accepted)
	if s.table(french).GetRevision() != seen {
		t.Error("the same demands again make another revision")
	}
	s.want(venetian, demandOf("france", 2_000_001, a.Key), kernel.NotAble)
	s.want(venetian, demandOf("france", 1_000_000, c.Key), kernel.Accepted)
	s.want(venetian, demandOf("france", 0, a.Key, c.Key), kernel.Accepted)

	// The view of each: France alone has the revision, and Denmark knows nothing.
	for _, seat := range []kernel.Seat{english, french, venetian, portuguese} {
		x := s.table(seat)
		if x.GetNation() != "france" || (x.GetRevision() != 0) != (seat == french) || len(x.GetParties()) != 2 {
			t.Fatalf("seat %d sees %v", seat, x)
		}
		one, two := x.GetParties()[0], x.GetParties()[1]
		if one.GetNation() != "england" || !one.GetProvinces()[0].GetGranted() || !one.GetProvinces()[1].GetGranted() ||
			two.GetProvinces()[0].GetGranted() || !two.GetProvinces()[1].GetGranted() || two.GetProvinces()[1].GetCost() != 20 {
			t.Errorf("seat %d sees %v", seat, x)
		}
	}
	if talks(t, s.m, danish) != nil {
		t.Error("Denmark is told")
	}

	s.want(venetian, demandOf("france", 2_000_001, a.Key), kernel.NotAble)
	s.want(venetian, demandOf("france", 0, c.Key, a.Key), kernel.Accepted)
	s.want(english, demandOf("france", 1_500_000, a.Key, b.Key), kernel.Accepted)
	s.occupy(d, s.england) // It asks for nothing here, so peace returns it.
	w := s.state().World
	home := world.Province{ID: homeCapital(t, s.m, s.england)}
	if err := w.Occupy(home.ID, s.france, 0); err != nil {
		t.Fatal(err)
	}
	steps(t, s.m, s.m.Tick()+1)

	setMoney(t, s.m, s.france, 1_499_000)
	s.want(french, answerTalks(true, s.table(french).GetRevision()), kernel.NotAble)
	if s.owner(a).Owner != s.france || !s.state().Wars.AtWar(s.england, s.france) {
		t.Fatal("a refused answer did something")
	}
	setMoney(t, s.m, s.france, 50_000_000)
	before := s.money(s.england)
	s.want(french, answerTalks(true, s.table(french).GetRevision()), kernel.Accepted)
	for name, tt := range map[string]struct {
		p    world.Province
		want world.NationID
	}{"a": {a, s.england}, "b": {b, s.england}, "c": {c, s.venice}, "d": {d, s.france}, "home": {home, s.england}} {
		if now := s.owner(tt.p); now.Owner != tt.want || now.Occupier != 0 {
			t.Errorf("%s: %+v, want owner %d", name, now, tt.want)
		}
	}
	if gain := s.money(s.england) - before; gain < 1_400_000 || gain > 1_600_000 { // Besides taxes and upkeep.
		t.Errorf("England gains %d", gain)
	}
	wars, portugal := s.state().Wars, nationAt(t, s.m, portuguese)
	if wars.AtWar(s.england, s.france) || wars.AtWar(s.venice, s.france) || !wars.AtWar(portugal, s.france) {
		t.Error("not the right wars are over")
	}
	if len(wars.Truces(s.france, s.m.Tick())) != 2 {
		t.Error("no truces")
	}
	causes := s.state().Relations.RelationCauses(s.venice, s.france)
	if !slices.ContainsFunc(causes, func(p diplomacy.Points) bool { return p.Cause == diplomacy.PeaceSigned }) {
		t.Errorf("causes = %v", causes)
	}
	if talks(t, s.m, english) != nil || len(talks(t, s.m, portuguese).GetConferences()) != 0 {
		t.Error("something is left of the conference")
	}
	// What was signed away is not lost to an occupation, but it was French at the start.
	steps(t, s.m, s.m.Tick()+2*kernel.Tick(kernel.Economy))
	if _, err := restore(snapshot(t, s.m), s.state().World.Content(), decode); err != nil {
		t.Fatal(err)
	}
}

// Silence gives the winners what they demand and occupy, and no more, also in a match that was saved in between.
func TestSilenceIsTheDefault(t *testing.T) {
	t.Parallel()
	s := newSummit(t)
	s.open()
	occupied, kept, undemanded := s.french[1], s.french[2], s.french[3]
	s.occupy(occupied, s.england)
	s.occupy(undemanded, s.venice)
	s.want(english, demandOf("france", 1_000_000, kept.Key, occupied.Key), kernel.Accepted)
	s.want(venetian, demandOf("france", 0), kernel.Accepted)
	x := s.table(french)
	england := x.GetParties()[0]
	if p := england.GetProvinces(); p[0].GetGrantedBySilence() || !p[1].GetGrantedBySilence() || p[1].GetCost() != 10 ||
		!england.GetMoneyGranted() || england.GetMoneyCost() != 10 {
		t.Errorf("France sees %v", x)
	}
	restored, err := restore(snapshot(t, s.m), s.state().World.Content(), decode)
	if err != nil {
		t.Fatal(err)
	}
	end := kernel.Tick(x.GetEndTick())
	for _, m := range []*Match{s.m, restored} {
		steps(t, m, end-1)
		if atID(t, m, occupied.ID).Owner != s.france || !m.State().Wars.AtWar(s.england, s.france) {
			t.Fatal("it ended early")
		}
		treasury := m.State().Ledger.Balance(economy.NationAccount(s.france), economy.Money)
		steps(t, m, end)
		if p := atID(t, m, occupied.ID); p.Owner != s.england || p.Occupier != 0 {
			t.Errorf("the occupied province is %+v", p)
		}
		for _, p := range []world.Province{kept, undemanded} {
			if now := atID(t, m, p.ID); now.Owner != s.france || now.Occupier != 0 {
				t.Errorf("a province that goes back is %+v", now)
			}
		}
		if paid := treasury - m.State().Ledger.Balance(economy.NationAccount(s.france), economy.Money); paid > 500_000 {
			t.Errorf("France paid %d", paid)
		}
		if m.State().Wars.AtWar(s.england, s.france) || m.State().Wars.AtWar(s.venice, s.france) {
			t.Error("the war goes on")
		}
	}
	if hash(t, s.m) != hash(t, restored) {
		t.Error("the restored match ran otherwise")
	}
	steps(t, s.m, end+1)
	if !s.state().hasCause(s.m.Tick(), s.france, s.england) {
		t.Error("France has no cause for its lost land")
	}
}

func TestRefusedConference(t *testing.T) {
	t.Parallel()
	s := newSummit(t)
	s.open()
	s.want(english, demandOf("france", 0, s.french[1].Key), kernel.Accepted)
	s.want(french, answerTalks(false, 0), kernel.Accepted)
	refused := s.m.Tick()
	if s.owner(s.french[1]).Owner != s.france || !s.state().Wars.AtWar(s.england, s.france) {
		t.Error("the refusal did something")
	}
	got := talks(t, s.m, venetian)
	if len(got.GetConferences()) != 0 || got.GetPoints()[0].GetOpenTick() != uint32(refused+hour) { //nolint:gosec // Small.
		t.Errorf("Venice sees %v", got)
	}
	s.want(venetian, openOn("france"), kernel.NotAble)
	steps(t, s.m, refused+hour-kernel.MinDelay)
	s.want(venetian, openOn("france"), kernel.Accepted)
}

// Who makes its own peace falls out, and what it wanted goes to the others. When the last war ends, so does the
// conference.
func TestSeparatePeaceDuringAConference(t *testing.T) {
	t.Parallel()
	s := newSummit(t)
	s.open()
	town := s.french[1]
	s.want(english, demandOf("france", 0, town.Key), kernel.Accepted)
	s.want(venetian, demandOf("france", 0, town.Key), kernel.Accepted)
	if s.table(french).GetParties()[1].GetProvinces()[0].GetGranted() {
		t.Error("Venice gets it before England")
	}
	revision := s.table(french).GetRevision()
	must(t, s.m, french, acceptFrom("england", proposePeace(t, s.m, english, french)))
	s.want(french, answerTalks(true, revision), kernel.InvalidTarget)
	x := s.table(french)
	if len(x.GetParties()) != 1 || !x.GetParties()[0].GetProvinces()[0].GetGranted() {
		t.Errorf("France sees %v", x)
	}
	if talks(t, s.m, english) != nil {
		t.Error("England still knows of it")
	}
	must(t, s.m, french, acceptFrom("venice", proposePeace(t, s.m, venetian, french)))
	if len(talks(t, s.m, french).GetConferences()) != 0 || s.owner(town).Owner != s.france {
		t.Error("it goes on, or the town is gone")
	}
	if !s.state().Wars.AtWar(nationAt(t, s.m, portuguese), s.france) {
		t.Error("Portugal has peace")
	}
}

// A bankrupt nation can neither open, demand nor answer. Silence still settles its wars.
func TestBankruptNationsAndConferences(t *testing.T) {
	t.Parallel()
	s := newSummit(t)
	s.open()
	s.occupy(s.french[1], s.england)
	s.want(english, demandOf("france", 1_000_000, s.french[1].Key), kernel.Accepted)
	makeBankrupt(t, s.m, french)
	s.want(french, answerTalks(true, s.table(french).GetRevision()), kernel.NotAble)
	s.want(french, answerTalks(false, 0), kernel.NotAble)
	makeBankrupt(t, s.m, venetian)
	s.want(venetian, openOn("france"), kernel.NotAble)
	s.want(venetian, demandOf("france", 0), kernel.NotAble)
	if err := s.state().runConferences(kernel.Tick(s.table(french).GetEndTick())); err != nil {
		t.Fatal(err)
	}
	if s.owner(s.french[1]).Owner != s.england || s.state().Wars.AtWar(s.england, s.france) {
		t.Error("silence did nothing")
	}
}

// In random wars that end in a conference, nothing is made or lost, each province has the owner that was agreed, and
// everybody who took part has peace.
func TestConferencesConserve(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(8, 6)) //nolint:gosec // A test.
	moved, paid := 0, 0
	for round := range 40 {
		s := newSummit(t)
		state := s.state()
		winners := []world.NationID{s.england, s.venice, nationAt(t, s.m, portuguese), s.austria}
		if err := state.Wars.Declare(0, s.austria, s.france, true); err != nil {
			t.Fatal(err)
		}
		for _, n := range winners {
			for range rng.IntN(60) {
				state.Wars.Felled(n, s.france, 1)
			}
		}
		for _, p := range s.french {
			if i := rng.IntN(8); i < len(winners) {
				s.occupy(p, winners[i])
			}
		}
		if err := state.Conferences.Open(hour, state.Wars, s.england, s.france); err != nil {
			t.Fatal(err)
		}
		for _, n := range winners {
			for range 5 {
				d := diplomacy.Demands{Money: kernel.Quantity(rng.IntN(3) * 900_000)}
				for _, i := range rng.Perm(len(s.french))[:rng.IntN(5)] {
					d.Provinces = append(d.Provinces, s.french[i].ID)
				}
				_ = state.Conferences.Demand(hour, state.World, state.Wars, n, s.france, d)
			}
		}
		setMoney(t, s.m, s.france, kernel.Quantity(rng.IntN(4)*2_000_000))
		state.Conferences.Update(hour, state.World, state.Wars, state.bankrupt)
		sheet := state.Conferences.Sheets(state.World, state.Wars, s.france)[0]
		owners, treasury := map[world.ProvinceID]world.NationID{}, map[world.NationID]kernel.Quantity{}
		for p := range state.World.Provinces() {
			owners[p.ID] = p.Owner
		}
		for n := range state.World.Nations() {
			treasury[n.ID] = s.money(n.ID)
		}
		tick, accepted := hour+1, round%2 == 0
		if accepted {
			result, err := answerConference{true, sheet.Revision}.apply(state, tick, nil, s.france)
			if err != nil {
				t.Fatal(err)
			}
			accepted = result == kernel.Accepted
		}
		if !accepted {
			tick = sheet.End
			if err := state.runConferences(tick); err != nil {
				t.Fatal(err)
			}
		}
		for _, p := range sheet.Parties {
			for _, d := range p.Provinces {
				if accepted && d.Granted || !accepted && d.Silent {
					owners[d.Province] = p.Nation
					moved++
				}
			}
			if accepted && p.Money.Granted {
				treasury[p.Nation] += p.Money.Amount
				treasury[s.france] -= p.Money.Amount
				paid++
			}
			if state.Wars.AtWar(p.Nation, s.france) {
				t.Errorf("round %d: nation %d is still at war", round, p.Nation)
			}
		}
		left := 0
		for p := range state.World.Provinces() {
			if p.Owner != owners[p.ID] {
				t.Errorf("round %d: province %d has owner %d, want %d", round, p.ID, p.Owner, owners[p.ID])
			}
			if p.Owner == s.france {
				left++
			}
		}
		for n := range state.World.Nations() {
			if s.money(n.ID) != treasury[n.ID] {
				t.Errorf("round %d: nation %d has %d, want %d", round, n.ID, s.money(n.ID), treasury[n.ID])
			}
		}
		if left == 0 {
			t.Errorf("round %d: France has nothing left", round)
		}
		if err := state.Ledger.Check(); err != nil {
			t.Fatal(err)
		}
	}
	if moved < 20 || paid < 5 {
		t.Errorf("only %d provinces and %d payments", moved, paid)
	}
}

// Versions before 12 had no points and conferences. The wars of such a match start with none.
func TestReadsVersion11(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	declare(t, m, 1, 2)
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn12(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(11, beforeMinors(m.State(), old), s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) || !s.Wars.Any() {
		t.Error("the state differs")
	}
}

func TestRestoreChecksConferences(t *testing.T) {
	t.Parallel()
	s := newSummit(t)
	s.open()
	if err := s.state().Wars.End(s.m.Tick(), s.england, s.france); err != nil {
		t.Fatal(err)
	}
	if _, err := restore(snapshot(t, s.m), s.state().World.Content(), decode); err == nil {
		t.Error("a conference of friends was read")
	}
}

// What cannot happen stops the match instead of passing unseen.
func TestBrokenStateStopsConferences(t *testing.T) {
	t.Parallel()
	settle := func(broken func(*summit) diplomacy.Settlement) error {
		s := newSummit(t)
		return s.state().settle(5, broken(s), true)
	}
	for name, tt := range map[string]func(*summit) diplomacy.Settlement{
		"a missing province": func(s *summit) diplomacy.Settlement {
			return diplomacy.Settlement{Enemy: s.france, Awards: []diplomacy.Award{
				{Nation: s.england, Demands: diplomacy.Demands{Provinces: []world.ProvinceID{9999}}},
			}}
		},
		"peace without a war": func(s *summit) diplomacy.Settlement {
			return diplomacy.Settlement{Enemy: s.france, Awards: []diplomacy.Award{{Nation: s.austria}}}
		},
	} {
		if err := settle(tt); err == nil {
			t.Errorf("%s passes", name)
		}
	}
}
