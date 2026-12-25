package state

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
)

const (
	accepts = pb.RuleAnswer_RULE_ANSWER_ACCEPT
	refuses = pb.RuleAnswer_RULE_ANSWER_REFUSE
	leaves  = pb.RuleAnswer_RULE_ANSWER_LEAVE

	embassyKind  = pb.TreatyTermKind_TREATY_TERM_KIND_EMBASSY
	allianceKind = pb.TreatyTermKind_TREATY_TERM_KIND_ALLIANCE

	nothingToDo = pb.RuleOutcome_RULE_OUTCOME_NOTHING_TO_DO
)

func proposalsKind(nation string, how pb.RuleAnswer, relation int32, terms ...pb.TreatyTermKind) *pb.PutRule {
	return &pb.PutRule{Kind: &pb.PutRule_AnswerProposals{AnswerProposals: &pb.AnswerProposalsRule{
		Nation: nation, Answer: how, Relation: relation, Terms: terms,
	}}}
}

func callsKind(nation string, how pb.RuleAnswer, relation int32, attacked bool) *pb.PutRule {
	return &pb.PutRule{Kind: &pb.PutRule_AnswerCalls{AnswerCalls: &pb.AnswerCallsRule{
		Nation: nation, Answer: how, Relation: relation, Attacked: attacked,
	}}}
}

func putRules(t *testing.T, m *Match, seat kernel.Seat, rules ...*pb.PutRule) {
	t.Helper()
	for _, r := range rules {
		mustAccept(t, m, seat, putCommand(0, r))
	}
}

func outcomes(t *testing.T, m *Match, seat kernel.Seat) []pb.RuleOutcome {
	t.Helper()
	var list []pb.RuleOutcome
	for _, r := range standingOf(t, m, seat).GetRules() {
		list = append(list, r.GetOutcome())
	}
	return list
}

// between says how the treaties of two seats stand: open and signed ones.
func between(t *testing.T, m *Match, a, b kernel.Seat) (open, signed int) {
	t.Helper()
	other := nationAt(t, m, b)
	for _, x := range m.State().Treaties.Of(nationAt(t, m, a)) {
		switch {
		case x.Side(other) == 0:
		case x.Signed:
			signed++
		default:
			open++
		}
	}
	return open, signed
}

// answered runs a match in which nobody is connected to the next economy tick, and does the same with a copy that was
// saved now and restored, and with one that a player watches. All must go the same.
func answered(t *testing.T, m *Match) {
	t.Helper()
	data := snapshot(t, m)
	var copies []*Match
	for range 2 {
		c, err := restore(data, m.State().World.Content(), decode)
		if err != nil {
			t.Fatal(err)
		}
		copies = append(copies, c)
	}
	feed, ok := copies[1].Feed(french)
	if !ok {
		t.Fatal("no feed")
	}
	nextEconomyTick(t, m)
	nextEconomyTick(t, copies[0])
	for feed.Next(); copies[1].Tick() < m.Tick(); feed.Next() {
		steps(t, copies[1], copies[1].Tick()+1)
	}
	for i, c := range copies {
		if hash(t, c) != hash(t, m) {
			t.Errorf("copy %d went differently", i)
		}
	}
}

// This is the check of task P7-04 for proposals: accept, decline and leave for the player, with the relation on both
// sides of the limit. The relation of the two is 5.
func TestRulesAnswerProposals(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		rules        []*pb.PutRule
		open, signed int
		want         []pb.RuleOutcome
	}{
		"accept":              {[]*pb.PutRule{proposalsKind("", accepts, 5, embassyKind)}, 0, 1, []pb.RuleOutcome{done}},
		"accept, too distant": {[]*pb.PutRule{proposalsKind("", accepts, 6, embassyKind)}, 1, 0, []pb.RuleOutcome{nothingToDo}},
		"decline":             {[]*pb.PutRule{proposalsKind("", refuses, 5)}, 0, 0, []pb.RuleOutcome{done}},
		"decline, too close":  {[]*pb.PutRule{proposalsKind("", refuses, 4)}, 1, 0, []pb.RuleOutcome{nothingToDo}},
		"leave": {
			[]*pb.PutRule{proposalsKind("", leaves, 5, embassyKind), proposalsKind("", accepts, -200, embassyKind)},
			1, 0,
			[]pb.RuleOutcome{nothingToDo, nothingToDo},
		},
		"leave, too close": {
			[]*pb.PutRule{proposalsKind("", leaves, 4, embassyKind), proposalsKind("", accepts, -200, embassyKind)},
			0, 1,
			[]pb.RuleOutcome{nothingToDo, done},
		},
		"the first one counts": {
			[]*pb.PutRule{proposalsKind("", refuses, 200, embassyKind), proposalsKind("", accepts, -200, embassyKind)},
			0, 0,
			[]pb.RuleOutcome{done, nothingToDo},
		},
		"this nation":    {[]*pb.PutRule{proposalsKind("england", accepts, 5, embassyKind)}, 0, 1, []pb.RuleOutcome{done}},
		"another nation": {[]*pb.PutRule{proposalsKind("venice", accepts, 5, embassyKind)}, 1, 0, []pb.RuleOutcome{nothingToDo}},
		"other terms":    {[]*pb.PutRule{proposalsKind("", accepts, 5, allianceKind)}, 1, 0, []pb.RuleOutcome{nothingToDo}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := concert(t)
			s, england, france := m.State(), nationAt(t, m, english), nationAt(t, m, french)
			for range 5 {
				if r, _ := s.Relations.Relation(england, france); r < 5 {
					if err := s.Relations.Record(diplomacy.EmbassyOpened, england, france); err != nil {
						t.Fatal(err)
					}
				}
			}
			if r, _ := s.Relations.Relation(england, france); r != 5 {
				t.Fatalf("relation %d", r)
			}
			putRules(t, m, french, c.rules...)
			must(t, m, english, proposeTo("france", embassyTerm(24)))
			answered(t, m)
			if open, signed := between(t, m, english, french); open != c.open || signed != c.signed {
				t.Errorf("%d open and %d signed", open, signed)
			}
			if got := outcomes(t, m, french); !slices.Equal(got, c.want) {
				t.Errorf("outcomes %v", got)
			}
			if c.open == 1 { // The player can still answer.
				must(t, m, french, acceptFrom("england", 1))
			}
		})
	}
}

// A rule accepts no proposal that costs its nation anything, however it is wrapped, but takes a gift.
func TestRulesNeverPay(t *testing.T) {
	t.Parallel()
	sender, other := pb.TreatySide_TREATY_SIDE_SENDER, pb.TreatySide_TREATY_SIDE_OTHER
	subsidy := func(payer pb.TreatySide) *pb.TreatyTerm {
		return &pb.TreatyTerm{Term: &pb.TreatyTerm_Subsidy{Subsidy: &pb.TreatySubsidy{
			Payer: payer, Asset: &pb.TreatySubsidy_Money{Money: 5}, EveryHours: 24, Times: 2,
		}}}
	}
	loan := func(lender pb.TreatySide) *pb.TreatyTerm {
		return &pb.TreatyTerm{Term: &pb.TreatyTerm_Loan{Loan: &pb.TreatyLoan{
			Lender: lender, Amount: 5, Repayment: 5, EveryHours: 24, Instalments: 1,
		}}}
	}
	embargo := func(bySender, byOther bool) *pb.TreatyTerm {
		return &pb.TreatyTerm{Term: &pb.TreatyTerm_Embargo{Embargo: &pb.TreatyEmbargo{
			Sender: bySender, Other: byOther, Nation: "venice", Hours: 24,
		}}}
	}
	for name, c := range map[string]struct {
		term *pb.TreatyTerm
		want bool
	}{
		"payment": {pays(other, 5, 0), false}, "later payment": {pays(other, 5, 24), false}, "subsidy": {subsidy(other), false},
		"loan to us": {loan(sender), false}, "loan by us": {loan(other), false},
		"embargo by us": {embargo(false, true), false}, "embargo by them": {embargo(true, false), false},
		"we become a vassal": {vassalTerm(other, 0), false}, "they become a vassal": {vassalTerm(sender, 30), false},
		"payment to us": {pays(sender, 5, 0), true}, "subsidy to us": {subsidy(sender), true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := concert(t)
			putRules(t, m, french, proposalsKind("", accepts, -200, embassyKind, allianceKind))
			before := treasury(m, french)
			must(t, m, english, proposeTo("france", embassyTerm(24), c.term))
			nextEconomyTick(t, m)
			if _, signed := between(t, m, english, french); (signed == 1) != c.want {
				t.Errorf("%d signed", signed)
			}
			if got := treasury(m, french); !c.want && got < before {
				t.Errorf("money from %d to %d", before, got)
			}
			if !c.want { // A rule that declines may, whatever is in it.
				putRules(t, m, french, proposalsKind("", refuses, 200, embassyKind))
				nextEconomyTick(t, m)
				if open, _ := between(t, m, english, french); open != 0 {
					t.Error("it is not declined")
				}
			}
		})
	}
}

func TestTermsOfTechnologies(t *testing.T) {
	t.Parallel()
	for giver, want := range map[diplomacy.Side]bool{diplomacy.Proposer: false, diplomacy.Recipient: true} {
		if terms, asks := termsOf(&diplomacy.Technology{Giver: giver}); terms != 0 || asks != want {
			t.Errorf("given by %d: %d, %v", giver, terms, asks)
		}
	}
	for term, want := range map[diplomacy.Term]orders.Terms{
		diplomacy.NewTrade(24): orders.TradeAgreement, diplomacy.NewPeace(): orders.Peace,
		diplomacy.NewPact(diplomacy.PactNonAggression, 24): orders.NonAggression,
		diplomacy.NewPact(diplomacy.PactDefensive, 24):     orders.Defensive,
	} {
		if terms, asks := termsOf(term); terms != want || asks {
			t.Errorf("%T: %d, %v", term, terms, asks)
		}
	}
	for _, term := range []diplomacy.Term{
		&diplomacy.Pact{}, &diplomacy.Vassalage{Vassal: diplomacy.Proposer}, &diplomacy.Vassalage{Vassal: diplomacy.Recipient},
		&diplomacy.Annexation{Vassal: diplomacy.Proposer}, &diplomacy.Annexation{Vassal: diplomacy.Recipient},
	} {
		if terms, asks := termsOf(term); terms != 0 || !asks {
			t.Errorf("%T can be accepted by a rule", term)
		}
	}
}

// No rule ends its own nation, or takes over another one. A rule that declines may answer.
func TestRulesNeverAnnex(t *testing.T) {
	t.Parallel()
	var all []pb.TreatyTermKind
	for kind := range pb.TreatyTermKind_name {
		if kind != 0 {
			all = append(all, pb.TreatyTermKind(kind))
		}
	}
	slices.Sort(all)
	m := concert(t, quickVassals)
	sign(t, m, english, french, vassalTerm(other, 10))
	for _, seat := range []kernel.Seat{english, french} {
		putRules(t, m, seat, proposalsKind("", accepts, -200), proposalsKind("", accepts, -200, all...))
	}
	steps(t, m, m.State().Treaties.Vassals()[0].Annexable+1)
	must(t, m, english, proposeTo("france", annexTerm(other)))
	must(t, m, french, proposeTo("england", annexTerm(sender)))
	answered(t, m)
	if open, _ := between(t, m, english, french); open != 2 || m.State().Annals.Len() != 0 {
		t.Fatalf("%d proposals are open, %d nations annexed", open, m.State().Annals.Len())
	}
	putRules(t, m, french, proposalsKind("", refuses, 200))
	nextEconomyTick(t, m)
	if open, _ := between(t, m, english, french); open != 1 {
		t.Errorf("%d proposals are open", open)
	}
}

// The first of two embassies makes the second impossible. That one is left open, and a later rule does not touch it.
func TestProposalThatCannotBeSigned(t *testing.T) {
	t.Parallel()
	m := concert(t)
	putRules(t, m, french, proposalsKind("", accepts, -200, embassyKind), proposalsKind("", refuses, 200))
	must(t, m, english, proposeTo("france", embassyTerm(24)))
	must(t, m, english, proposeTo("france", embassyTerm(24)))
	answered(t, m)
	if open, signed := between(t, m, english, french); open != 1 || signed != 1 {
		t.Errorf("%d open and %d signed", open, signed)
	}
	since := uint32(0)
	for i := range 3 {
		nextEconomyTick(t, m)
		rule := standingOf(t, m, french).GetRules()[0]
		if i == 0 {
			since = rule.GetSinceTick()
		}
		if rule.GetOutcome() != pb.RuleOutcome_RULE_OUTCOME_NOT_POSSIBLE || rule.GetSinceTick() != since {
			t.Errorf("rule %v", rule)
		}
	}
	must(t, m, french, closeWith("england", 2))
	nextEconomyTick(t, m)
	if got := outcomes(t, m, french); !slices.Equal(got, []pb.RuleOutcome{nothingToDo, nothingToDo}) {
		t.Errorf("outcomes %v", got)
	}
}

// A rule can make peace, which gives occupied land back like the command does.
func TestRuleMakesPeace(t *testing.T) {
	t.Parallel()
	m, at := fallen(t)
	putRules(t, m, 1, proposalsKind("", accepts, -200, pb.TreatyTermKind_TREATY_TERM_KIND_PEACE))
	proposePeace(t, m, 2, 1)
	nextEconomyTick(t, m)
	if now := atID(t, m, at.ID); atWar(t, m, 1, 2) || now.Occupier != 0 || now.Owner != at.Owner {
		t.Errorf("no peace, or the province is %+v", now)
	}
}

// This is the check of task P7-04 for calls. France is attacked by England, or attacks it with a cause, and calls
// Venice, whose relation with it is that of their alliance.
func TestRulesAnswerCalls(t *testing.T) {
	t.Parallel()
	const waits, joined, refused = 0, 1, 2
	for name, c := range map[string]struct {
		rules   func(relation int32) []*pb.PutRule
		started bool // The caller started the war.
		end     int
	}{
		"join": {func(r int32) []*pb.PutRule { return []*pb.PutRule{callsKind("", accepts, r, false)} }, false, joined},
		"join, too distant": {
			func(r int32) []*pb.PutRule { return []*pb.PutRule{callsKind("", accepts, r+1, false)} }, false, waits,
		},
		"join in defence": {func(r int32) []*pb.PutRule { return []*pb.PutRule{callsKind("france", accepts, r, true)} }, false, joined},
		"join in defence a war of the caller": {
			func(r int32) []*pb.PutRule { return []*pb.PutRule{callsKind("", accepts, r, true)} }, true, waits,
		},
		"join a war of the caller": {
			func(r int32) []*pb.PutRule { return []*pb.PutRule{callsKind("", accepts, r, false)} }, true, joined,
		},
		"join another nation": {
			func(r int32) []*pb.PutRule { return []*pb.PutRule{callsKind("portugal", accepts, r, false)} }, false, waits,
		},
		"refuse":            {func(r int32) []*pb.PutRule { return []*pb.PutRule{callsKind("", refuses, r, false)} }, false, refused},
		"refuse, too close": {func(r int32) []*pb.PutRule { return []*pb.PutRule{callsKind("", refuses, r-1, false)} }, false, waits},
		"leave": {func(r int32) []*pb.PutRule {
			return []*pb.PutRule{callsKind("", leaves, r, false), callsKind("", accepts, -200, false)}
		}, false, waits},
		"leave, too close": {func(r int32) []*pb.PutRule {
			return []*pb.PutRule{callsKind("", leaves, r-1, false), callsKind("", accepts, -200, false)}
		}, false, joined},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := concert(t)
			sign(t, m, french, venetian, pactTerm(diplomacy.PactAlliance))
			relation, _ := m.State().Relations.Relation(nationAt(t, m, french), nationAt(t, m, venetian))
			putRules(t, m, venetian, c.rules(int32(relation))...) //nolint:gosec // At most 200.
			if c.started {
				giveCause(t, m, french, english)
				must(t, m, french, warCommand("england"))
			} else {
				must(t, m, english, warCommand("france"))
			}
			first := m.Tick()
			before := reputation(t, m, venetian)
			if len(callsTo(t, m, venetian)) != 1 {
				t.Fatal("Venice is not called")
			}
			answered(t, m)
			end := waits
			switch {
			case atWar(t, m, venetian, english):
				end = joined
			case callsTo(t, m, venetian) == nil:
				end = refused
			}
			if end != c.end {
				t.Fatalf("it ended with %d", end)
			}
			if (end == refused) != (pact(t, m, french, venetian) == diplomacy.NoPact) ||
				(end == refused) != (reputation(t, m, venetian) < before) || (end == joined) != (reputation(t, m, venetian) > before) {
				t.Errorf("pact %d, reputation from %d to %d", pact(t, m, french, venetian), before, reputation(t, m, venetian))
			}
			if name == "leave" { // Silence is a refusal, as ever.
				steps(t, m, first+answerHours)
				if atWar(t, m, venetian, english) || pact(t, m, french, venetian) != diplomacy.NoPact {
					t.Error("silence is no refusal")
				}
			}
		})
	}
}

// Austria has a pact with both. It joins the first that calls, which gives notice to the other and ends its call.
func TestRuleJoinsAgainstAPartner(t *testing.T) {
	t.Parallel()
	m := concert(t)
	sign(t, m, austrian, english, pactTerm(diplomacy.PactAlliance))
	sign(t, m, austrian, french, pactTerm(diplomacy.PactAlliance))
	putRules(t, m, austrian, callsKind("", accepts, -200, false))
	giveCause(t, m, english, french)
	must(t, m, english, warCommand("france"))
	wantCalls(t, m, austrian, "england against france", "france against england")
	answered(t, m)
	wantCalls(t, m, austrian)
	notices := obligations(t, m, austrian).GetNotices()
	if len(notices) != 1 || notices[0].GetNation() != "france" || !notices[0].GetGiven() || atWar(t, m, austrian, french) {
		t.Errorf("notices %v", notices)
	}
	if got := outcomes(t, m, austrian); !slices.Equal(got, []pb.RuleOutcome{done}) {
		t.Errorf("outcomes %v", got)
	}
}

// Whom the units may flee to and from is worked out again after an answer.
func TestAnswersForgetThePlanner(t *testing.T) {
	t.Parallel()
	m := concert(t)
	must(t, m, english, proposeTo("france", pactTerm(diplomacy.PactAlliance)))
	w := &standingWorld{s: m.State(), tick: m.Tick()}
	france := nationAt(t, m, french)
	w.plan()
	if result, err := w.AnswerProposal(france, w.Proposals(france)[0], true); result != kernel.Accepted || err != nil || w.planner != nil {
		t.Errorf("result %d, %v, planner %v", result, err, w.planner)
	}
	sign(t, m, english, venetian, pactTerm(diplomacy.PactAlliance))
	must(t, m, danish, warCommand("england"))
	w.plan()
	if result, err := w.AnswerCall(france, w.Calls(france)[0], true); result != kernel.Accepted || err != nil || w.planner != nil {
		t.Errorf("result %d, %v, planner %v", result, err, w.planner)
	}
}

func TestRuleCommandsForDiplomacy(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	good := []*pb.PutRule{
		proposalsKind("france", accepts, -200, allianceKind, embassyKind), proposalsKind("", refuses, 200),
		callsKind("venice", leaves, 0, true), callsKind("", accepts, 5, false),
	}
	for want, rules := range map[kernel.Result][]*pb.PutRule{
		kernel.Accepted: good,
		kernel.InvalidTarget: {
			proposalsKind("atlantis", accepts, 0), proposalsKind("england", accepts, 0), callsKind("atlantis", accepts, 0, false),
			callsKind("england", refuses, 0, false),
		},
		kernel.Malformed: {
			proposalsKind("", 0, 0), proposalsKind("", 4, 0), proposalsKind("", -1, 0), proposalsKind("", accepts, 201),
			proposalsKind("", accepts, 0, 0), proposalsKind("", accepts, 0, 7), proposalsKind("", accepts, 0, -1),
			proposalsKind("", accepts, 0, embassyKind, embassyKind), callsKind("", 0, 0, false), callsKind("", accepts, -201, false),
			{Kind: &pb.PutRule_AnswerProposals{}},
			{Kind: &pb.PutRule_AnswerCalls{}},
		},
	} {
		for _, rule := range rules {
			if got := submitAll(t, m, 1, putCommand(0, rule)); got[0] != want {
				t.Errorf("%v: result %v, want %v", rule, got[0], want)
			}
		}
	}
	list := standingOf(t, m, 1).GetRules()
	if len(list) != len(good) {
		t.Fatalf("%d rules", len(list))
	}
	sorted := proposalsKind("france", accepts, -200, embassyKind, allianceKind)
	if !proto.Equal(list[0].GetAnswerProposals(), sorted.GetAnswerProposals()) ||
		!proto.Equal(list[1].GetAnswerProposals(), good[1].GetAnswerProposals()) ||
		!proto.Equal(list[2].GetAnswerCalls(), good[2].GetAnswerCalls()) || !proto.Equal(list[3].GetAnswerCalls(), good[3].GetAnswerCalls()) {
		t.Errorf("rules %v", list)
	}
}
