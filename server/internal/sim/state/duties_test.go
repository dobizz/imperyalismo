package state

import (
	"cmp"
	"regexp"
	"slices"
	"testing"
	"testing/fstest"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The seats of concert, and their nations.
const (
	english kernel.Seat = iota + 1
	french
	venetian
	portuguese
	danish
	austrian
)

// In concert a notice lasts an hour and a call two.
const (
	noticeHours = hour
	answerHours = 2 * hour
)

func quickDuties(files fstest.MapFS) {
	file := files["balance/diplomacy.yaml"]
	for key, value := range map[string]string{"war_notice_hours": "1", "call_answer_hours": "2"} {
		file.Data = regexp.MustCompile(`(key: `+key+` .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}"+value))
	}
}

// concert is a match of six nations at peace, none of which is short of money.
func concert(t *testing.T, edits ...func(fstest.MapFS)) *Match {
	t.Helper()
	config := fullMatch()
	config.Content = eventContent(t, "war_declared", append(edits, quickDuties, shortSieges)...)
	config.Seats = map[kernel.Seat]string{
		english: "england", french: "france", venetian: "venice", portuguese: "portugal", danish: "denmark", austrian: "austria",
	}
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	for seat := english; seat <= austrian; seat++ {
		setMoney(t, m, nationAt(t, m, seat), 100_000_000)
	}
	return m
}

func keyOf(t *testing.T, m *Match, seat kernel.Seat) string {
	t.Helper()
	n, _ := m.State().World.Nation(nationAt(t, m, seat))
	return n.Key
}

func pactTerm(level diplomacy.PactLevel) *pb.TreatyTerm {
	switch level {
	case diplomacy.PactNonAggression:
		return &pb.TreatyTerm{Term: &pb.TreatyTerm_NonAggressionPact{NonAggressionPact: &pb.TreatyNonAggressionPact{Hours: 720}}}
	case diplomacy.PactDefensive:
		return &pb.TreatyTerm{Term: &pb.TreatyTerm_DefensivePact{DefensivePact: &pb.TreatyDefensivePact{Hours: 720}}}
	}
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Alliance{Alliance: &pb.TreatyAlliance{Hours: 720}}}
}

func answer(caller, enemy string, join bool) *pb.Command {
	return &pb.Command{Intention: &pb.Command_AnswerCall{AnswerCall: &pb.AnswerCall{Caller: caller, Enemy: enemy, Join: join}}}
}

// must sends a command that has to be accepted.
func must(t *testing.T, m *Match, seat kernel.Seat, command *pb.Command) {
	t.Helper()
	if got := send(t, m, seat, command); got != kernel.Accepted {
		t.Fatalf("seat %d: %v gives %d", seat, command, got)
	}
}

// sign has two seats sign a treaty and returns its number.
func sign(t *testing.T, m *Match, a, b kernel.Seat, terms ...*pb.TreatyTerm) uint32 {
	t.Helper()
	must(t, m, a, proposeTo(keyOf(t, m, b), terms...))
	list := m.State().Treaties.Of(nationAt(t, m, a))
	number := uint32(0)
	for _, x := range list {
		if x.Recipient == nationAt(t, m, b) && !x.Signed {
			number = x.Number
		}
	}
	must(t, m, b, acceptFrom(keyOf(t, m, a), number))
	return number
}

func obligations(t *testing.T, m *Match, seat kernel.Seat) *pb.Obligations {
	t.Helper()
	view, ok := m.View(seat)
	if !ok {
		t.Fatal("no view")
	}
	return view.GetObligations()
}

// callsTo returns the calls that a seat has received, as "caller against enemy".
func callsTo(t *testing.T, m *Match, seat kernel.Seat) []string {
	t.Helper()
	var list []string
	for _, c := range obligations(t, m, seat).GetCalls() {
		if c.GetReceived() {
			text := c.GetNation() + " against " + c.GetEnemy()
			if c.GetBinding() {
				text += "!"
			}
			list = append(list, text)
		}
	}
	return list
}

func wantCalls(t *testing.T, m *Match, seat kernel.Seat, want ...string) {
	t.Helper()
	if got := callsTo(t, m, seat); !slices.Equal(got, want) {
		t.Errorf("%s is called: %q, want %q", keyOf(t, m, seat), got, want)
	}
}

func reputation(t *testing.T, m *Match, seat kernel.Seat) int64 {
	t.Helper()
	r, _ := m.State().Relations.Reputation(nationAt(t, m, seat))
	return r
}

func atWar(t *testing.T, m *Match, a, b kernel.Seat) bool {
	t.Helper()
	return m.State().Wars.AtWar(nationAt(t, m, a), nationAt(t, m, b))
}

func pact(t *testing.T, m *Match, a, b kernel.Seat) diplomacy.PactLevel {
	t.Helper()
	return m.State().Treaties.Pact(nationAt(t, m, a), nationAt(t, m, b))
}

// giveCause gives a seat a cause for war against another.
func giveCause(t *testing.T, m *Match, seat, against kernel.Seat) {
	t.Helper()
	m.State().Wars.Wronged(m.Tick(), nationAt(t, m, against), nationAt(t, m, seat))
}

// The check of task P6-04. England attacks France. Venice has a defensive pact with France and joins. Portugal is
// allied to Venice, is called because of that, and refuses. Denmark is allied to England and says nothing. Austria is
// bound to both sides. The match goes on in the same way when it is saved in between.
func TestChainOfObligations(t *testing.T) {
	t.Parallel()
	m := concert(t)
	sign(t, m, venetian, french, pactTerm(diplomacy.PactDefensive))
	sign(t, m, portuguese, venetian, pactTerm(diplomacy.PactAlliance))
	sign(t, m, danish, english, pactTerm(diplomacy.PactAlliance))
	sign(t, m, austrian, english, pactTerm(diplomacy.PactAlliance))
	sign(t, m, austrian, french, pactTerm(diplomacy.PactDefensive))
	giveCause(t, m, english, french)

	must(t, m, english, warCommand("france"))
	first := m.Tick()
	wantCalls(t, m, venetian, "france against england!")
	wantCalls(t, m, danish, "england against france!")
	wantCalls(t, m, austrian, "england against france", "france against england")
	wantCalls(t, m, portuguese)
	wantCalls(t, m, french)
	sent := obligations(t, m, french).GetCalls()
	if len(sent) != 2 || sent[0].GetNation() != "austria" || sent[0].GetReceived() || sent[0].GetBinding() ||
		sent[1].GetBinding() || sent[1].GetUntilTick() != uint32(first+answerHours) { //nolint:gosec // Small.
		t.Errorf("France has sent %v", sent)
	}

	venice, denmark := reputation(t, m, venetian), reputation(t, m, danish)
	must(t, m, venetian, answer("france", "england", true))
	if !atWar(t, m, venetian, english) || reputation(t, m, venetian) != venice+5 {
		t.Errorf("Venice is not at war, or has reputation %d", reputation(t, m, venetian))
	}
	wars := warfare(t, m, french).GetWars()
	if i := slices.IndexFunc(wars, func(w *pb.War) bool { return w.GetAggressor() == "venice" }); i < 0 || !wars[i].GetWithCause() {
		t.Errorf("wars %v", wars)
	}
	// Venice attacks England now: the ally of Venice is called, and so are those of England.
	wantCalls(t, m, venetian)
	wantCalls(t, m, portuguese, "venice against england!")
	wantCalls(t, m, danish, "england against france!", "england against venice!")
	wantCalls(t, m, austrian, "england against france", "england against venice!", "france against england")

	portugal, austria := reputation(t, m, portuguese), reputation(t, m, austrian)
	must(t, m, portuguese, answer("venice", "england", false))
	if got := reputation(t, m, portuguese); got >= portugal {
		t.Errorf("reputation of Portugal from %d to %d", portugal, got)
	}
	causes := m.State().Relations.RelationCauses(nationAt(t, m, portuguese), nationAt(t, m, venetian))
	has := func(cause diplomacy.Cause) bool {
		return slices.ContainsFunc(causes, func(p diplomacy.Points) bool { return p.Cause == cause })
	}
	if !has(diplomacy.CallRefused) || has(diplomacy.TreatyBroken) || pact(t, m, portuguese, venetian) != diplomacy.NoPact {
		t.Errorf("causes %v", causes)
	}
	// Refusing is no way round the notice.
	if got := obligations(t, m, portuguese).GetPacts(); len(got) != 1 || got[0].GetUntilTick() == 0 {
		t.Errorf("Portugal has pacts %v", got)
	}
	// Austria is bound to both, so one refusal is free. England calls it against Venice with full right.
	must(t, m, austrian, answer("france", "england", false))
	must(t, m, austrian, answer("england", "france", false))
	if reputation(t, m, austrian) != austria || pact(t, m, austrian, english) != diplomacy.PactAlliance ||
		pact(t, m, austrian, french) != diplomacy.PactDefensive {
		t.Error("a nation that is bound to both sides paid for staying out")
	}
	must(t, m, austrian, answer("england", "venice", true))
	if !atWar(t, m, austrian, venetian) {
		t.Error("Austria did not join")
	}
	// France is at war with neither, and has a pact with both: called, but free.
	wantCalls(t, m, french, "venice against austria")

	restored, err := restore(snapshot(t, m), m.State().World.Content(), decode)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []*Match{m, restored} {
		steps(t, x, first+answerHours-1)
		if pact(t, x, danish, english) != diplomacy.PactAlliance || len(callsTo(t, x, danish)) != 2 {
			t.Error("Denmark lost its time")
		}
		steps(t, x, first+answerHours)
		// The first silence ends the alliance, and with it the second call.
		if pact(t, x, danish, english) != diplomacy.NoPact || callsTo(t, x, danish) != nil {
			t.Error("silence is no refusal")
		}
		if got := reputation(t, x, danish); got >= denmark {
			t.Errorf("reputation of Denmark from %d to %d", denmark, got)
		}
		steps(t, x, first+answerHours+600)
		if len(slices.Collect(x.State().Wars.All())) != 3 || pact(t, x, french, venetian) != diplomacy.PactDefensive {
			t.Errorf("wars %v", slices.Collect(x.State().Wars.All()))
		}
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the restored match went differently")
	}
}

// A declaration on a partner gives notice, which both see and nobody else, and the war starts by itself.
func TestNoticeOfWar(t *testing.T) {
	t.Parallel()
	m := concert(t)
	sign(t, m, english, french, pactTerm(diplomacy.PactNonAggression))
	pacts := obligations(t, m, english).GetPacts()
	want := &pb.Pact{Nation: "france", Kind: pb.PactKind_PACT_KIND_NON_AGGRESSION, NoticeTicks: uint32(noticeHours)}
	if len(pacts) != 1 || !proto.Equal(pacts[0], want) {
		t.Errorf("pacts %v", pacts)
	}
	before := reputation(t, m, english)
	must(t, m, english, warCommand("france"))
	start := m.Tick() + noticeHours
	if atWar(t, m, english, french) || reputation(t, m, english) != before || pact(t, m, english, french) != diplomacy.NoPact {
		t.Error("the notice is a war or a breach")
	}
	for seat, given := range map[kernel.Seat]bool{english: true, french: false} {
		got := obligations(t, m, seat).GetNotices()
		if len(got) != 1 || got[0].GetGiven() != given || got[0].GetStartTick() != uint32(start) { //nolint:gosec // Small.
			t.Errorf("seat %d sees %v", seat, got)
		}
	}
	if got := obligations(t, m, venetian); got != nil {
		t.Errorf("Venice sees %v", got)
	}
	if got := send(t, m, english, warCommand("france")); got != kernel.NotAble {
		t.Errorf("a second notice: %d", got)
	}
	restored, err := restore(snapshot(t, m), m.State().World.Content(), decode)
	if err != nil {
		t.Fatal(err)
	}
	giveCause(t, m, english, french) // The cause is judged when the war starts.
	giveCause(t, restored, english, french)
	for _, x := range []*Match{m, restored} {
		steps(t, x, start-1)
		if atWar(t, x, english, french) {
			t.Fatal("the war starts early")
		}
		steps(t, x, start)
		if !atWar(t, x, english, french) || obligations(t, x, french).GetNotices() != nil {
			t.Fatal("the war does not start")
		}
		if wars := warfare(t, x, venetian).GetWars(); len(wars) != 1 || !wars[0].GetWithCause() {
			t.Errorf("wars %v", wars)
		}
	}
	if hash(t, m) != hash(t, restored) {
		t.Error("the restored match went differently")
	}
}

// Whatever the two agree on again ends the notice, and so does a bankruptcy.
func TestNoticeLapses(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(t *testing.T, m *Match){
		"a new pact": func(t *testing.T, m *Match) {
			sign(t, m, french, english, pactTerm(diplomacy.PactNonAggression))
			if obligations(t, m, english).GetNotices() != nil {
				t.Error("the notice stands")
			}
		},
		"bankruptcy": func(t *testing.T, m *Match) { makeBankrupt(t, m, english) },
		"a war of the other and peace": func(t *testing.T, m *Match) {
			must(t, m, french, warCommand("england")) // France broke nothing, so it can strike first.
			if !atWar(t, m, english, french) || obligations(t, m, english).GetNotices() != nil {
				t.Error("no war, or the notice stands")
			}
			must(t, m, french, acceptFrom("england", proposePeace(t, m, english, french)))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := concert(t)
			sign(t, m, english, french, pactTerm(diplomacy.PactNonAggression))
			must(t, m, english, warCommand("france"))
			start := m.Tick() + noticeHours
			change(t, m)
			// Quicker than all the ticks between.
			if err := runDuties(m.State(), start, nil); err != nil {
				t.Fatal(err)
			}
			if atWar(t, m, english, french) || m.State().Duties.Notified(nationAt(t, m, english), nationAt(t, m, french)) {
				t.Error("the war starts all the same")
			}
		})
	}
}

// Breaking first and declaring next wins no time.
func TestBreakFirstDeclareNext(t *testing.T) {
	t.Parallel()
	m := concert(t)
	number := sign(t, m, english, french, pactTerm(diplomacy.PactAlliance))
	before := reputation(t, m, english)
	must(t, m, english, breakWith("france", number))
	end := m.Tick() + noticeHours
	must(t, m, english, warCommand("france"))
	if atWar(t, m, english, french) || reputation(t, m, english) != before-20 {
		t.Errorf("at war at once, or reputation from %d to %d", before, reputation(t, m, english))
	}
	if got := obligations(t, m, french).GetNotices(); len(got) != 1 || got[0].GetStartTick() != uint32(end) { //nolint:gosec // Small.
		t.Errorf("notices %v, want for %d", got, end)
	}
	steps(t, m, end)
	if !atWar(t, m, english, french) {
		t.Error("no war")
	}
}

// Giving notice to an ally breaks the alliance at once.
func TestNoticeToAnAlly(t *testing.T) {
	t.Parallel()
	m := concert(t)
	sign(t, m, english, french, pactTerm(diplomacy.PactAlliance))
	before := reputation(t, m, english)
	must(t, m, english, warCommand("france"))
	if reputation(t, m, english) != before-20 || pact(t, m, english, french) != diplomacy.NoPact {
		t.Errorf("reputation from %d to %d", before, reputation(t, m, english))
	}
	steps(t, m, m.Tick()+1)
	if got := warfare(t, m, french).GetCauses(); !slices.Equal(got, []string{"england"}) {
		t.Errorf("causes of France %v", got)
	}
}

// Nobody is bound to a war without a cause, but whoever is attacked can count on its partners.
func TestWarWithoutCauseBindsNoAlly(t *testing.T) {
	t.Parallel()
	m := concert(t)
	sign(t, m, danish, english, pactTerm(diplomacy.PactAlliance))
	sign(t, m, portuguese, english, pactTerm(diplomacy.PactDefensive)) // Not for a war that England starts.
	before := reputation(t, m, danish)
	must(t, m, english, warCommand("france"))
	wantCalls(t, m, danish, "england against france")
	wantCalls(t, m, portuguese)
	if err := runDuties(m.State(), m.Tick()+answerHours, nil); err != nil {
		t.Fatal(err)
	}
	if callsOpen := m.State().Duties.Calls(nationAt(t, m, danish)); callsOpen != nil ||
		reputation(t, m, danish) != before || pact(t, m, danish, english) != diplomacy.PactAlliance {
		t.Error("silence cost something")
	}
}

// Nobody is called that has a truce with the enemy, is bankrupt or is at war with it already. The enemy itself is no
// partner of the caller any more.
func TestWhoIsNotCalled(t *testing.T) {
	t.Parallel()
	m := concert(t)
	for _, seat := range []kernel.Seat{venetian, portuguese, danish, austrian} {
		sign(t, m, seat, french, pactTerm(diplomacy.PactDefensive))
	}
	s, england := m.State(), nationAt(t, m, english)
	if err := s.Wars.Declare(m.Tick(), england, nationAt(t, m, venetian), true); err != nil {
		t.Fatal(err)
	}
	if err := s.Wars.End(m.Tick(), england, nationAt(t, m, venetian)); err != nil {
		t.Fatal(err)
	}
	declare(t, m, portuguese, english)
	makeBankrupt(t, m, danish)
	must(t, m, english, warCommand("france"))
	if calls := s.Duties.Calls(nationAt(t, m, french)); len(calls) != 1 || calls[0].Called != nationAt(t, m, austrian) {
		t.Errorf("calls %v", calls)
	}
	// One that goes bankrupt afterwards cannot join.
	makeBankrupt(t, m, austrian)
	if got := send(t, m, austrian, answer("france", "england", true)); got != kernel.NotAble {
		t.Errorf("a bankrupt nation joins: %d", got)
	}
}

// Joining against a partner gives it notice, and honours the call at once. The notice lapses when the war of the
// caller is over.
func TestJoiningAgainstAPartner(t *testing.T) {
	t.Parallel()
	for _, peace := range []bool{false, true} {
		m := concert(t)
		sign(t, m, venetian, french, pactTerm(diplomacy.PactDefensive))
		sign(t, m, venetian, english, pactTerm(diplomacy.PactNonAggression))
		must(t, m, english, warCommand("france"))
		wantCalls(t, m, venetian, "france against england")
		before := reputation(t, m, venetian)
		must(t, m, venetian, answer("france", "england", true))
		start := m.Tick() + noticeHours
		if atWar(t, m, venetian, english) || reputation(t, m, venetian) != before+5 || callsTo(t, m, venetian) != nil {
			t.Errorf("reputation from %d to %d", before, reputation(t, m, venetian))
		}
		if got := obligations(t, m, english).GetNotices(); len(got) != 1 || got[0].GetNation() != "venice" {
			t.Errorf("notices of England %v", got)
		}
		if peace {
			must(t, m, french, acceptFrom("england", proposePeace(t, m, english, french)))
			if obligations(t, m, english).GetNotices() != nil {
				t.Error("the notice outlives the war")
			}
		}
		if err := runDuties(m.State(), start, nil); err != nil {
			t.Fatal(err)
		}
		if atWar(t, m, venetian, english) == peace {
			t.Errorf("peace %t, and war %t", peace, !peace)
		}
		if !peace {
			wars := slices.Collect(m.State().Wars.All())
			if !slices.ContainsFunc(wars, func(w diplomacy.War) bool { return w.Aggressor == nationAt(t, m, venetian) && w.Caused }) {
				t.Errorf("wars %v", wars)
			}
		}
	}
}

// The end of a pact ends its calls, and so does a peace.
func TestCallsLapse(t *testing.T) {
	t.Parallel()
	m := concert(t)
	number := sign(t, m, venetian, french, pactTerm(diplomacy.PactDefensive))
	sign(t, m, austrian, french, pactTerm(diplomacy.PactDefensive))
	must(t, m, english, warCommand("france"))
	must(t, m, french, breakWith("venice", number))
	wantCalls(t, m, venetian)
	wantCalls(t, m, austrian, "france against england!")
	must(t, m, french, acceptFrom("england", proposePeace(t, m, english, french)))
	wantCalls(t, m, austrian)
	if pact(t, m, austrian, french) != diplomacy.PactDefensive {
		t.Error("the pact ended with the call")
	}
}

// All ways not to be called look the same.
func TestAnswersWithoutACall(t *testing.T) {
	t.Parallel()
	m := concert(t)
	sign(t, m, venetian, french, pactTerm(diplomacy.PactDefensive))
	must(t, m, english, warCommand("france"))
	for _, tt := range []struct {
		name, caller, enemy string
		want                kernel.Result
	}{
		{"another caller", "portugal", "england", kernel.InvalidTarget},
		{"another enemy", "france", "denmark", kernel.InvalidTarget},
		{"the other way round", "england", "france", kernel.InvalidTarget},
		{"no such nations", "atlantis", "mu", kernel.InvalidTarget},
		{"oneself", "venice", "england", kernel.InvalidTarget},
		{"no caller", "", "england", kernel.Malformed},
		{"no enemy", "france", "", kernel.Malformed},
	} {
		for _, join := range []bool{true, false} {
			if got := send(t, m, venetian, answer(tt.caller, tt.enemy, join)); got != tt.want {
				t.Errorf("%s, %t: %d, want %d", tt.name, join, got, tt.want)
			}
		}
	}
	if got := send(t, m, danish, answer("france", "england", true)); got != kernel.InvalidTarget {
		t.Errorf("the call of another: %d", got)
	}
	must(t, m, venetian, answer("france", "england", false))
	if got := send(t, m, venetian, answer("france", "england", true)); got != kernel.InvalidTarget {
		t.Errorf("a second answer: %d", got)
	}
}

// With sixteen nations that are all allied, one declaration calls everybody. Whoever joins makes more calls, and still
// it ends: nobody is called twice by the same nation against the same enemy.
func TestChainsEnd(t *testing.T) {
	t.Parallel()
	config := fullMatch()
	m, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	s := m.State()
	var nations []world.NationID
	for n := range s.World.Nations() {
		nations = append(nations, n.ID)
	}
	for i, a := range nations {
		for _, b := range nations[i+1:] {
			if a == nations[0] && b == nations[1] {
				continue // They start the war.
			}
			number, err := s.Treaties.Propose(1, s.Ledger, a, b, []diplomacy.Term{diplomacy.NewPact(diplomacy.PactAlliance, 720)})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.accept(1, b, a, number); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.startWar(2, nations[0], nations[1], true); err != nil {
		t.Fatal(err)
	}
	seen := map[diplomacy.Call]bool{}
	pairs := len(nations) * (len(nations) - 1) / 2
	for tick := kernel.Tick(3); ; tick += 12 * hour { // Every notice is over by then.
		if err := runDutiesUntilNotices(s, tick); err != nil {
			t.Fatal(err)
		}
		var open []diplomacy.Call
		for _, n := range nations {
			for _, c := range s.Duties.Calls(n) {
				if c.Called == n {
					open = append(open, c)
				}
			}
		}
		slices.SortFunc(open, func(a, b diplomacy.Call) int { return cmp.Compare(a.Called, b.Called) })
		if len(open) == 0 {
			break
		}
		if tick > 1000*12*hour {
			t.Fatal("the chain does not end")
		}
		for _, c := range open { // Everybody joins, as long as its call stands.
			if _, ok := s.Duties.Take(c.Caller, c.Called, c.Enemy); !ok {
				continue
			}
			key := diplomacy.Call{Caller: c.Caller, Called: c.Called, Enemy: c.Enemy}
			if seen[key] {
				t.Errorf("called twice: %v", key)
			}
			seen[key] = true
			if err := s.openWar(tick, c.Called, c.Enemy, c.Caller); err != nil {
				t.Fatal(err)
			}
		}
		if wars := len(slices.Collect(s.Wars.All())); wars > pairs {
			t.Fatalf("%d wars", wars)
		}
	}
	t.Logf("%d calls, %d wars of %d pairs", len(seen), len(slices.Collect(s.Wars.All())), pairs)
	if err := s.Duties.Validate(s.Wars, s.Treaties); err != nil {
		t.Error(err)
	}
}

// runDutiesUntilNotices starts the wars that are due, and leaves the calls open.
func runDutiesUntilNotices(s *State, tick kernel.Tick) error {
	for {
		notice, ok := s.Duties.DueNotice(tick)
		if !ok {
			return nil
		}
		if err := s.startWar(tick, notice.Nation, notice.Other, notice.Defends()); err != nil {
			return err
		}
	}
}

// reaches reports whether the supply of a seat reaches a hex, as its view says.
func reaches(t *testing.T, m *Match, seat kernel.Seat, h world.Hex) bool {
	t.Helper()
	view, _ := m.View(seat)
	at, index := 0, h.Row()*world.Width+h.Col()
	for pair := range slices.Chunk(view.GetSupplyReach().GetLand(), 2) {
		at += int(pair[0])
		if index >= at && index < at+int(pair[1]) {
			return true
		}
		at += int(pair[1])
	}
	return false
}

// The land of an ally is like one's own: its town supplies and heals, until the alliance ends. Then the units stay, and
// lose that. A town that the ally has lost out of sight still counts until the nation sees it.
func TestTheLandOfAnAlly(t *testing.T) {
	t.Parallel()
	m := concert(t)
	s, england := m.State(), nationAt(t, m, english)
	france, _ := s.World.Nation(nationAt(t, m, french))
	town, vienna := townAt(t, m, france.Capital), townOf(t, m, nationAt(t, m, austrian))
	addUnits(t, m, england, "pikemen", town, 1)
	addUnits(t, m, england, "pikemen", vienna, 1) // It is there for a moment only.
	give(t, m, england, "grain", 100_000_000)
	reattach(t, m)
	var unit, scout world.UnitID
	for u := range s.World.Units() {
		if u.Owner == england && u.Hex == town {
			unit = u.ID
		} else if u.Owner == england && u.Hex == vienna {
			scout = u.ID
		}
	}
	morale := func() kernel.Quantity {
		if err := s.World.SetMorale(unit, 500); err != nil {
			t.Fatal(err)
		}
		nextEconomyTick(t, m)
		u, _ := s.World.Unit(unit)
		if u.Hex != town {
			t.Fatal("the unit has moved")
		}
		return u.Morale - 500
	}
	steps(t, m, 1)
	if reaches(t, m, english, town) {
		t.Fatal("supplied in a foreign town")
	}
	alone := morale()
	if stages := slices.Collect(s.Military.SupplyStages()); len(stages) == 0 {
		t.Error("the unit is supplied without an ally")
	}
	number := sign(t, m, english, french, pactTerm(diplomacy.PactAlliance))
	other := sign(t, m, english, austrian, pactTerm(diplomacy.PactAlliance))
	if !reaches(t, m, english, town) || !reaches(t, m, english, vienna) {
		t.Error("the supply does not reach the towns of allies")
	}
	for range 5 {
		morale() // Until it has recovered from the shortage.
	}
	if with := morale(); with <= alone {
		t.Errorf("morale rises by %d with an ally, and by %d alone", with, alone)
	}

	// Austria loses its capital where England sees it, and then again where only Austria does.
	reach := func() *pb.SupplyReach {
		view, _ := m.View(english)
		return view.GetSupplyReach()
	}
	capital, whole := s.World.Tile(vienna).Province, reach()
	if err := s.World.Occupy(capital, nationAt(t, m, venetian), m.Tick()); err != nil {
		t.Fatal(err)
	}
	steps(t, m, m.Tick()+1)
	if proto.Equal(reach(), whole) { // Other towns of Austria are near, so Vienna itself stays supplied.
		t.Error("the lost town that England sees still supplies")
	}
	if err := s.World.Occupy(capital, 0, 0); err != nil {
		t.Fatal(err)
	}
	steps(t, m, m.Tick()+1)
	if err := s.World.RemoveUnit(scout); err != nil {
		t.Fatal(err)
	}
	steps(t, m, m.Tick()+1)
	if err := s.World.Occupy(capital, nationAt(t, m, venetian), m.Tick()); err != nil {
		t.Fatal(err)
	}
	steps(t, m, m.Tick()+1)
	if proto.Equal(reach(), whole) {
		t.Error("England does not learn of an occupation that Austria sees")
	}
	if err := s.World.Occupy(capital, 0, 0); err != nil {
		t.Fatal(err)
	}
	steps(t, m, m.Tick()+1)

	// France loses all its land but one province at one moment, and with it the sight of it. England remembers what nobody
	// else shows it.
	kept := false
	for p := range s.World.Provinces() {
		if p.Owner == france.ID && !kept {
			kept = true
		} else if p.Owner == france.ID {
			if err := s.Cede(p.ID, nationAt(t, m, venetian), m.Tick()); err != nil {
				t.Fatal(err)
			}
		}
	}
	steps(t, m, m.Tick()+1)
	unseen := 0
	for p := range s.World.Provinces() {
		if p.Owner != nationAt(t, m, venetian) || m.vision.Vision().Level(england, townAt(t, m, p.ID)) != vision.Explored {
			continue
		}
		if owner, _ := m.vision.Vision().KnownOwner(england, p.ID); owner == france.ID {
			unseen++
			if !reaches(t, m, english, townAt(t, m, p.ID)) {
				t.Errorf("England learns of the loss of %s, which nobody has shown it", p.Key)
			}
		}
	}
	if unseen == 0 {
		t.Error("England sees all that France has lost")
	}
	must(t, m, english, breakWith("austria", other))
	must(t, m, english, breakWith("france", number))
	if reaches(t, m, english, town) || reaches(t, m, english, vienna) {
		t.Error("the towns of former allies still supply")
	}
	if err := s.World.SetMorale(unit, 500); err != nil {
		t.Fatal(err)
	}
	if again := morale(); again >= 200 {
		t.Errorf("morale still rises by %d", again)
	}
}

// Versions before 11 had no pacts, notices and calls.
func TestReadsVersion10(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	data := encoded(t, m.State())
	old := slices.Concat(data[:len(data)-chanceSize-addedIn11(t, m.State())], data[len(data)-chanceSize:])
	s := blank(playersOnly())
	if _, err := kernel.DecodeOldState(10, beforeMinors(m.State(), old), s); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, s)) != string(data) {
		t.Error("the state differs")
	}
}

// A notice that has no ground is refused when it is read.
func TestRestoreChecksDuties(t *testing.T) {
	t.Parallel()
	m := concert(t)
	sign(t, m, english, french, pactTerm(diplomacy.PactAlliance))
	m.State().Duties.Notify(nationAt(t, m, english), nationAt(t, m, french), 5, 0)
	if _, err := restore(snapshot(t, m), m.State().World.Content(), decode); err == nil {
		t.Error("a notice between allies was read")
	}
}

// What cannot happen stops the match instead of passing unseen.
func TestBrokenStateStopsDuties(t *testing.T) {
	t.Parallel()
	m := concert(t)
	sign(t, m, english, french, pactTerm(diplomacy.PactAlliance), pays(sender, 5, 48))
	s, england, france := m.State(), nationAt(t, m, english), nationAt(t, m, french)
	empty, err := diplomacy.NewRelations(s.World.Content(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Relations = empty
	if err := s.refuse(1, diplomacy.Call{Caller: england, Called: france, Enemy: 1, Binding: true}); err == nil {
		t.Error("a refusal of strangers")
	}
	s.Duties.Call(1, england, france, nationAt(t, m, danish), true)
	if err := runDuties(s, 1+answerHours, nil); err == nil {
		t.Error("a silence of strangers")
	}
	if err := s.openWar(1, england, france, 0); err == nil {
		t.Error("a notice between strangers")
	}
	s.Duties.Call(1, england, france, nationAt(t, m, danish), true)
	if _, err := (answerCall{"england", "denmark", true}).apply(s, 1, nil, france); err == nil {
		t.Error("a call among strangers")
	}
	s.Duties.Notify(nationAt(t, m, danish), nationAt(t, m, austrian), 1, 0)
	if err := runDuties(s, 1, nil); err == nil {
		t.Error("a war of strangers")
	}
}
