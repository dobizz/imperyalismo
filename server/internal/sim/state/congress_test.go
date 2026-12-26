package state

import (
	"maps"
	"regexp"
	"slices"
	"testing"
	"testing/fstest"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const (
	embargoes = pb.ResolutionKind_RESOLUTION_KIND_EMBARGO
	claims    = pb.ResolutionKind_RESOLUTION_KIND_CLAIM
	condemns  = pb.ResolutionKind_RESOLUTION_KIND_CONDEMNATION

	// In a convention the first vote begins after the first of these ticks, and is decided at the second.
	voteTick   kernel.Tick = 1440
	decideTick kernel.Tick = 2880
)

func resolutionOn(kind pb.ResolutionKind, nation, province string) *pb.Command {
	return &pb.Command{Intention: &pb.Command_ProposeResolution{
		ProposeResolution: &pb.ProposeResolution{Kind: kind, Nation: nation, Province: province},
	}}
}

func withdrawCommand() *pb.Command {
	return &pb.Command{Intention: &pb.Command_WithdrawResolution{WithdrawResolution: &pb.WithdrawResolution{}}}
}

func voteCommand(session uint32, favour bool) *pb.Command {
	return &pb.Command{Intention: &pb.Command_CastVote{CastVote: &pb.CastVote{Session: session, Favour: favour}}}
}

// quickCongress has a Congress every second year, which votes for a year.
func quickCongress(files fstest.MapFS) {
	file := files["balance/diplomacy.yaml"]
	for key, value := range map[string]string{"congress_years": "2", "congress_vote_years": "1"} {
		file.Data = regexp.MustCompile(`(key: `+key+` .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}"+value))
	}
}

// convention is a match of a day in which six nations and the minor ones meet, so that a year has 1,440 ticks.
func convention(t *testing.T) *Match {
	t.Helper()
	config := fullMatch()
	config.Content = eventContent(t, "war_declared", quickCongress, withMinors)
	config.Days = 1
	config.Seats = map[kernel.Seat]string{
		english: "england", french: "france", venetian: "venice", portuguese: "portugal", danish: "denmark", austrian: "austria",
	}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	for seat := english; seat <= austrian; seat++ {
		setMoney(t, m, nationAt(t, m, seat), 100_000_000)
		give(t, m, nationAt(t, m, seat), "wool", 100_000)
	}
	return m
}

func congressOf(t *testing.T, m *Match, seat kernel.Seat) *pb.Congress {
	t.Helper()
	view, ok := m.View(seat)
	if !ok || view.GetCongress() == nil {
		t.Fatalf("seat %d sees no Congress", seat)
	}
	return view.GetCongress()
}

// submit sends a command without running a tick.
func submit(t *testing.T, m *Match, seat kernel.Seat, command *pb.Command) {
	t.Helper()
	if _, err := m.Submit(seat, kernel.CommandID{77, byte(seat)}, mustMarshal(t, command)); err != nil { //nolint:gosec // Few seats.
		t.Fatal(err)
	}
}

// adopt has England bring a resolution to the first vote, in which all others are for it, and runs the match to the
// tick of the decision.
func adopt(t *testing.T, m *Match, command *pb.Command) {
	t.Helper()
	must(t, m, english, command)
	steps(t, m, voteTick)
	for seat := venetian; seat <= austrian; seat++ {
		must(t, m, seat, voteCommand(1, true))
	}
	steps(t, m, decideTick)
	if o, _ := m.State().Congress.Last(); o.Verdict != diplomacy.Adopted || o.Tick != decideTick {
		t.Fatalf("the outcome is %+v", o)
	}
}

// The check of task P6-10: the votes weigh as much as the reputation, a tie is not enough, and the result takes effect
// with the next tick.
func TestCongressVotes(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		past    []diplomacy.Cause // What Venice did.
		venice  int64             // Its reputation after that, which decides.
		verdict pb.ResolutionVerdict
	}{
		"majority": {
			[]diplomacy.Cause{diplomacy.WarWithoutCause, diplomacy.TreatyKept, diplomacy.TreatyKept, diplomacy.TreatyKept},
			61, pb.ResolutionVerdict_RESOLUTION_VERDICT_ADOPTED,
		},
		"tie": {[]diplomacy.Cause{diplomacy.MinorConquered}, 60, pb.ResolutionVerdict_RESOLUTION_VERDICT_REJECTED},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := convention(t)
			must(t, m, english, resolutionOn(condemns, "france", ""))
			steps(t, m, voteTick)
			if c := congressOf(t, m, venetian); c.GetMotion().GetNation() != "france" || !c.GetMayVote() || c.Favour != nil { //nolint:protogetter // Whether it is there matters.
				t.Fatalf("Venice sees %v", c)
			}
			for seat, favour := range map[kernel.Seat]bool{venetian: true, portuguese: true, danish: false} {
				must(t, m, seat, voteCommand(1, favour))
			}
			r := m.State().Relations
			// England 70, Portugal 70 and Venice stand against France 70, Denmark 70 and Austria 60, which is silent.
			for _, cause := range tt.past {
				if err := r.Record(cause, nationAt(t, m, venetian), nationAt(t, m, english)); err != nil {
					t.Fatal(err)
				}
			}
			if got := reputation(t, m, venetian); got != tt.venice {
				t.Fatalf("Venice has %d votes, want %d", got, tt.venice)
			}
			if err := r.Record(diplomacy.MinorConquered, nationAt(t, m, austrian), nationAt(t, m, english)); err != nil {
				t.Fatal(err)
			}
			steps(t, m, decideTick-1)
			if congressOf(t, m, danish).GetLast() != nil {
				t.Fatal("decided too early")
			}
			before := reputation(t, m, french)
			m = reload(t, m)
			steps(t, m, decideTick)
			last := congressOf(t, m, danish).GetLast()
			votes := map[bool]uint32{}
			for _, v := range last.GetVotes() {
				votes[v.GetFavour()] += v.GetVotes()
			}
			if want := map[bool]uint32{true: 140 + uint32(reputation(t, m, venetian)), false: 200}; !maps.Equal(votes, want) { //nolint:gosec // Small.
				t.Errorf("the votes are %v, want %v", votes, want)
			}
			if last.GetVerdict() != tt.verdict || len(last.GetVotes()) != 6 {
				t.Errorf("the result is %v", last)
			}
			if got := reputation(t, m, french); got != before {
				t.Errorf("the reputation of France is %d in the tick of the vote, want %d", got, before)
			}
			m = reload(t, m) // The result is not lost between two ticks.
			steps(t, m, decideTick+1)
			if tt.verdict == pb.ResolutionVerdict_RESOLUTION_VERDICT_ADOPTED {
				before -= 20
			}
			if got := reputation(t, m, french); got != before {
				t.Errorf("the reputation of France is %d after it, want %d", got, before)
			}
			steps(t, m, decideTick+5)
			if got := reputation(t, m, french); got != before {
				t.Errorf("condemned again: %d", got)
			}
		})
	}
}

func TestCongressCommands(t *testing.T) {
	t.Parallel()
	m := convention(t)
	malformed, target, notAble := kernel.Malformed, kernel.InvalidTarget, kernel.NotAble
	home := provinceName(t, m, homeCapital(t, m, nationAt(t, m, english)))
	foreign := provinceName(t, m, homeCapital(t, m, nationAt(t, m, french)))
	for _, tt := range []struct {
		command *pb.Command
		want    kernel.Result
	}{
		{resolutionOn(0, "france", ""), malformed},
		{resolutionOn(99, "france", ""), malformed},
		{resolutionOn(embargoes, "", ""), malformed},
		{resolutionOn(embargoes, "france", foreign), malformed},
		{resolutionOn(claims, "france", ""), malformed},
		{resolutionOn(claims, "france", foreign), malformed},
		// A minor nation, one that the player has not met, one that is not in the match and itself are all the same.
		{resolutionOn(embargoes, "minor_that_nobody_knows", ""), target},
		{resolutionOn(embargoes, "ming_china", ""), target},
		{resolutionOn(condemns, "england", ""), target},
		{resolutionOn(condemns, minorNation(t, m).Key, ""), target},
		// So are its own province, one to which it has no claim, and one that is not there.
		{resolutionOn(claims, "", home), target},
		{resolutionOn(claims, "", foreign), target},
		{resolutionOn(claims, "", "atlantis"), target},
		{withdrawCommand(), notAble},
		{voteCommand(1, true), notAble},
	} {
		refused(t, m, english, tt.command, tt.want)
	}
	must(t, m, english, resolutionOn(embargoes, "france", ""))
	must(t, m, english, resolutionOn(condemns, "france", ""))
	must(t, m, french, resolutionOn(condemns, "england", ""))
	if list := congressOf(t, m, austrian).GetProposals(); len(list) != 2 || list[0].GetProposer() != "england" || list[0].GetKind() != condemns {
		t.Errorf("Austria sees %v", list)
	}
	must(t, m, french, withdrawCommand())
	steps(t, m, voteTick)
	refused(t, m, french, resolutionOn(embargoes, "england", ""), notAble)
	refused(t, m, english, withdrawCommand(), notAble)
	refused(t, m, english, voteCommand(1, false), notAble) // It stands by its proposal.
	refused(t, m, french, voteCommand(1, true), notAble)
	refused(t, m, danish, voteCommand(0, true), notAble)
	refused(t, m, danish, voteCommand(2, true), notAble)
	must(t, m, danish, voteCommand(1, true))
	if c := congressOf(t, m, danish); !c.GetFavour() || c.Favour == nil { //nolint:protogetter // Whether it is there matters.
		t.Error("Denmark does not see its vote")
	}
	if c := congressOf(t, m, austrian); c.Favour != nil { //nolint:protogetter // The same.
		t.Error("Austria sees the vote of another")
	}
	steps(t, m, decideTick)
	refused(t, m, danish, voteCommand(1, false), notAble)
}

func provinceName(t *testing.T, m *Match, id world.ProvinceID) string {
	t.Helper()
	return atID(t, m, id).Key
}

func minorNation(t *testing.T, m *Match) world.Nation {
	t.Helper()
	for n := range m.State().World.Nations() {
		if n.Minor {
			return n
		}
	}
	t.Fatal("no minor nation")
	return world.Nation{}
}

// An embargo closes the trade between France and all with a seat, but not that with minor nations. What is under way
// arrives, no treaty ends, and nobody is blamed for it.
func TestCongressEmbargo(t *testing.T) {
	t.Parallel()
	m := convention(t)
	s := m.State()
	france, denmark := nationAt(t, m, french), nationAt(t, m, danish)
	sign(t, m, danish, french, embassyTerm(48), tradeTerm(24))
	trade := func() (units kernel.Quantity) {
		t.Helper()
		if got := sendAll(t, m, danish, postCommand(sells, "wool", 10, 900, "france")); got[0] != kernel.Accepted {
			t.Fatal(got)
		}
		if got := sendAll(t, m, french, postCommand(buys, "wool", 10, 1500, "denmark")); got[0] != kernel.Accepted {
			t.Fatal(got)
		}
		before := s.Ledger.Balance(economy.NationAccount(denmark), economy.Money)
		runMarket(t, m)
		return s.Ledger.Balance(economy.NationAccount(denmark), economy.Money) - before
	}
	must(t, m, english, resolutionOn(embargoes, "france", ""))
	steps(t, m, voteTick)
	for _, seat := range []kernel.Seat{venetian, portuguese, danish, austrian} {
		must(t, m, seat, voteCommand(1, true))
	}
	relation := func() int64 { r, _ := s.Relations.Relation(denmark, france); return r }
	steps(t, m, decideTick-100)
	if trade() == 0 {
		t.Fatal("no trade before the vote")
	}
	liked, trusted, cargo := relation(), reputation(t, m, danish), len(s.Market.Cargoes(s.World, m.Tick()))
	if cargo == 0 {
		t.Fatal("nothing is under way")
	}
	steps(t, m, decideTick)
	if s.tradeClosed(denmark, france) {
		t.Error("closed in the tick of the vote")
	}
	steps(t, m, decideTick+1)
	if !s.tradeClosed(denmark, france) || s.tradeClosed(france, denmark) || s.tradeClosed(denmark, nationAt(t, m, english)) {
		t.Error("the embargo binds the wrong nations")
	}
	minor := minorNation(t, m).ID
	if s.tradeClosed(minor, france) || s.tradeClosed(france, minor) {
		t.Error("the embargo binds a minor nation")
	}
	if p := partnerOf(t, m, danish, "france"); !p.GetEmbargo() || p.GetEmbargoAbroad() {
		t.Errorf("Denmark sees %v", p)
	}
	if p := partnerOf(t, m, french, "denmark"); p.GetEmbargo() || !p.GetEmbargoAbroad() {
		t.Errorf("France sees %v", p)
	}
	if relation() != liked || reputation(t, m, danish) != trusted {
		t.Error("Denmark is blamed for the embargo")
	}
	if got := len(s.Market.Cargoes(s.World, m.Tick())); got != cargo {
		t.Errorf("%d cargoes are under way, want %d", got, cargo)
	}
	if got := len(s.Treaties.Of(denmark)); got == 0 {
		t.Error("the treaty is gone")
	}
	if got := trade(); got != 0 {
		t.Errorf("trade for %d in spite of the embargo", got)
	}
	// It ends with the tick in which the next result would take effect.
	m = reload(t, m)
	s = m.State()
	steps(t, m, 2*decideTick)
	if !s.tradeClosed(denmark, france) {
		t.Error("the embargo ended too early")
	}
	steps(t, m, 2*decideTick+1)
	if s.tradeClosed(denmark, france) || partnerOf(t, m, danish, "france").GetEmbargo() {
		t.Error("the embargo goes on")
	}
	wantEntry(t, m, french, vision.About{Kind: vision.CongressEmbargoOver})
}

// France has lost a province to England. Once the claim is recognised, it asks for a quarter of the points.
func TestCongressClaim(t *testing.T) {
	t.Parallel()
	m := convention(t)
	s := m.State()
	england, france := nationAt(t, m, english), nationAt(t, m, french)
	var lost world.Province
	capital := homeCapital(t, m, england)
	for p := range s.World.Provinces() {
		if p.Owner == england && p.ID != capital {
			lost = p
		}
	}
	addUnits(t, m, england, "merchant_ships", townAt(t, m, lost.ID), 1) // Its eyes.
	if err := s.Cede(lost.ID, france, m.Tick()); err != nil {
		t.Fatal(err)
	}
	reattach(t, m)
	steps(t, m, 1)
	if got := congressOf(t, m, english).GetClaims(); len(got) != 1 || got[0].GetProvince() != lost.Key || got[0].GetNation() != "france" {
		t.Fatalf("England can claim %v", got)
	}
	if got := congressOf(t, m, venetian).GetClaims(); len(got) != 0 {
		t.Errorf("Venice can claim %v", got)
	}
	refused(t, m, venetian, resolutionOn(claims, "", lost.Key), kernel.InvalidTarget)
	cost := func() int64 { return s.Conferences.Cost(s.World, s.Wars, england, france, lost.ID) }
	half := cost()
	adopt(t, m, resolutionOn(claims, "", lost.Key))
	if cost() != half {
		t.Error("recognised in the tick of the vote")
	}
	steps(t, m, decideTick+1)
	if got := cost(); got != 5 || half != 10 {
		t.Errorf("the province costs %d, and %d before", got, half)
	}
	if got := congressOf(t, m, french).GetInForce(); got.GetProposer() != "england" || got.GetProvince() != lost.Key {
		t.Errorf("in force is %v", got)
	}
	steps(t, m, 2*decideTick+1)
	if cost() != half {
		t.Error("recognised for ever")
	}
}

func TestEliminationDuringAVote(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		falls   []kernel.Seat
		at      kernel.Tick
		verdict diplomacy.Verdict
		votes   int
	}{
		"the proposer":                {[]kernel.Seat{english}, voteTick + 50, diplomacy.Lapsed, 0},
		"the target":                  {[]kernel.Seat{french}, voteTick + 50, diplomacy.Lapsed, 0},
		"the target at the decision":  {[]kernel.Seat{french}, decideTick, diplomacy.Lapsed, 0},
		"a voter at the decision":     {[]kernel.Seat{danish}, decideTick, diplomacy.Adopted, 5},
		"all but two at the decision": {[]kernel.Seat{venetian, portuguese, danish, austrian}, decideTick, diplomacy.Lapsed, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := convention(t)
			must(t, m, english, resolutionOn(embargoes, "france", ""))
			steps(t, m, voteTick)
			for seat := venetian; seat <= austrian; seat++ {
				must(t, m, seat, voteCommand(1, true))
			}
			steps(t, m, tt.at-kernel.MinDelay)
			for _, seat := range tt.falls {
				submit(t, m, seat, resignCommand())
			}
			steps(t, m, tt.at)
			o, ok := m.State().Congress.Last()
			if tt.at == decideTick && o.Tick != decideTick {
				t.Fatalf("no decision: %+v", o)
			}
			if !ok || o.Verdict != tt.verdict || len(o.Votes) != tt.votes {
				t.Errorf("the outcome is %+v", o)
			}
			m = reload(t, m)
			steps(t, m, decideTick+1)
			if _, _, ok := m.State().Congress.InForce(); ok != (tt.verdict == diplomacy.Adopted) {
				t.Errorf("in force: %v", ok)
			}
		})
	}
}

// A nation that falls before the vote takes its proposal and those about it along.
func TestEliminationBeforeAVote(t *testing.T) {
	t.Parallel()
	m := convention(t)
	must(t, m, english, resolutionOn(embargoes, "france", ""))
	must(t, m, french, resolutionOn(embargoes, "venice", ""))
	must(t, m, danish, resolutionOn(embargoes, "venice", ""))
	steps(t, m, voteTick-kernel.MinDelay)
	submit(t, m, french, resignCommand()) // In the tick in which the vote begins.
	steps(t, m, voteTick)
	if r, ok := m.State().Congress.Motion(); !ok || r.Proposer != nationAt(t, m, danish) {
		t.Errorf("the vote is about %+v", r)
	}
	if got := len(congressOf(t, m, austrian).GetDelegates()); got != 5 {
		t.Errorf("%d nations vote", got)
	}
}

// Nothing is decided any more once the match is over.
func TestNoCongressAfterTheMatch(t *testing.T) {
	t.Parallel()
	m := convention(t)
	must(t, m, english, resolutionOn(embargoes, "france", ""))
	steps(t, m, voteTick)
	for seat := venetian; seat <= austrian; seat++ {
		submit(t, m, seat, resignCommand())
	}
	submit(t, m, english, resignCommand())
	steps(t, m, decideTick+1)
	if _, over := m.Over(); !over {
		t.Fatal("the match goes on")
	}
	if _, _, ok := m.State().Congress.InForce(); ok {
		t.Error("something is in force")
	}
	m = reload(t, m)
	if o, _ := m.State().Congress.Last(); o.Verdict == diplomacy.Adopted {
		t.Errorf("the outcome is %+v", o)
	}
}

// What a vote says to each side in its journal, and that the question goes away with the answer.
func TestCongressInTheJournal(t *testing.T) {
	t.Parallel()
	m := convention(t)
	asked := vision.About{Kind: vision.CongressVote, Nation: "france", Enemy: "england", Topic: uint8(diplomacy.EmbargoResolution)}
	must(t, m, english, resolutionOn(embargoes, "france", ""))
	steps(t, m, voteTick)
	wantEntry(t, m, venetian, asked)
	for seat := venetian; seat <= austrian; seat++ {
		must(t, m, seat, voteCommand(1, true))
	}
	for _, seat := range []kernel.Seat{english, french, venetian} { // Those that have no vote, and one that has voted.
		if list := entriesOf(t, m, seat, vision.CongressVote); len(list) != 0 {
			t.Errorf("seat %d is asked: %+v", seat, list)
		}
	}
	steps(t, m, decideTick)
	accused, decided := asked, asked
	accused.Kind, decided.Kind, decided.Reason = vision.CongressAccused, vision.CongressDecided, uint8(diplomacy.Adopted)
	wantEntry(t, m, french, accused)
	wantEntry(t, m, venetian, decided)
	decided.Kind = vision.CongressAgainst
	wantEntry(t, m, french, decided)
}

// A match of version 14 had no Congress. It holds the next one.
func TestReadsVersion14(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	steps(t, m, 300)
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn15(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(14, old, s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) {
		t.Error("the state differs")
	}
	if number, _, _ := s.Congress.Session(301); number != 1 {
		t.Errorf("the next Congress is %d", number)
	}
	if _, err := kernel.DecodeState(old, blank(playersOnly())); err == nil {
		t.Error("read as the newest version")
	}
}

func TestRestoreChecksCongress(t *testing.T) {
	t.Parallel()
	m := convention(t)
	r := diplomacy.Resolution{Kind: diplomacy.EmbargoResolution, Proposer: nationAt(t, m, english), Target: minorNation(t, m).ID}
	if err := m.State().Congress.Propose(1, r); err != nil {
		t.Fatal(err)
	}
	if _, err := restore(snapshot(t, m), m.State().World.Content(), decode); err == nil {
		t.Error("an embargo on a minor nation was read")
	}
	// Condemning a nation that is not there stops the match instead of passing unseen.
	m = convention(t)
	r.Kind, r.Target = diplomacy.CondemnResolution, 999
	if err := m.State().Congress.Propose(1, r); err != nil {
		t.Fatal(err)
	}
	voters := m.State().delegates()
	m.State().Congress.Run(voteTick, m.State().Relations, voters)
	for _, n := range voters[1:] {
		if n != r.Proposer {
			_ = m.State().Congress.Cast(voteTick+1, 1, n, true)
		}
	}
	m.State().Congress.Run(decideTick, m.State().Relations, voters)
	if err := m.State().enforceCongress(decideTick + 1); err == nil {
		t.Error("nobody is condemned")
	}
}
