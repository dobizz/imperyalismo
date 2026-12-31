package state

import (
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

func wantCedes(t *testing.T, m *Match, name string, seat kernel.Seat, c *pb.Command, gives, unsure bool) {
	t.Helper()
	if g, u := m.Cedes(seat, payloadOf(t, c)); g != gives || u != unsure {
		t.Errorf("%s: gives %t, unsure %t, want %t and %t", name, g, u, gives, unsure)
	}
}

// Every kind of command is here with a decision whether it can cost the nation that gives it its land or its freedom. A new
// kind fails this test until somebody has thought about it. The kinds that can are tested one by one below.
func TestEveryCommandIsKnownToCedeOrNot(t *testing.T) {
	t.Parallel()
	const never, may = false, true
	kinds := map[protoreflect.Name]bool{
		"propose_treaty": may, "counter_treaty": may, "accept_treaty": may, "answer_conference": may, "resign": may,

		"close_treaty_proposal": never, "break_treaty": never, "declare_war": never, "open_conference": never,
		"set_demands": never, "subsidize_minor_nation": never, "answer_call": never, "release_vassal": never,
		"propose_resolution": never, "withdraw_resolution": never, "cast_vote": never,
		// The effects of an event are money, goods, modifiers and the like, see content.Effect.
		"choose_event":   never,
		"queue_building": never, "move_construction": never, "cancel_construction": never, "train_workers": never,
		"prospect_province": never, "cancel_prospecting": never, "post_offer": never, "cancel_offer": never,
		"set_tariff": never, "set_embargo": never,
		"recruit_unit": never, "move_recruitment": never, "cancel_recruitment": never, "disband_unit": never,
		"move_units": never, "stop_units": never, "attack_unit": never, "patrol_units": never, "guard_units": never,
		"set_stance": never, "embark_units": never, "disembark_ships": never,
		"queue_research": never, "move_research": never, "cancel_research": never,
		"recruit_spy": never, "send_spy": never, "recall_spy": never, "dismiss_spy": never,
		"move_capital": never, "cancel_capital_move": never,
		// No rule can say yes to a vassalage or an annexation, see TestRulesNeverPay and TestTermsOfTechnologies.
		"set_reserve": never, "put_rule": never, "move_rule": never, "remove_rule": never,
	}
	m := newDuel(t)
	fields := (&pb.Command{}).ProtoReflect().Descriptor().Oneofs().ByName("intention").Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		can, known := kinds[f.Name()]
		if !known {
			t.Errorf("%s: can it cost the nation its land? See Cedes", f.Name())
		}
		delete(kinds, f.Name())
		if can {
			continue
		}
		c := &pb.Command{}
		c.ProtoReflect().Set(f, c.ProtoReflect().NewField(f))
		wantCedes(t, m, string(f.Name()), 1, c, false, false)
	}
	for name := range kinds {
		t.Errorf("there is no command %s", name)
	}
	wantCedes(t, m, "resign", 1, resignCommand(), true, false)
	for name, payload := range map[string][]byte{"no message": {0xff}, "too long": make([]byte, kernel.MaxPayload+1)} {
		if gives, unsure := m.Cedes(1, payload); gives || unsure {
			t.Errorf("%s: %t, %t", name, gives, unsure)
		}
	}
	wantCedes(t, m, "no nation", 9, resignCommand(), false, false)
}

func TestCedingByTreaty(t *testing.T) {
	t.Parallel()
	const self, other = pb.TreatySide_TREATY_SIDE_SENDER, pb.TreatySide_TREATY_SIDE_OTHER
	m := concert(t, quickVassals)
	want := func(name string, seat kernel.Seat, c *pb.Command, gives, unsure bool) {
		t.Helper()
		wantCedes(t, m, name, seat, c, gives, unsure)
	}
	want("offer oneself as a vassal", english, proposeTo("france", vassalTerm(self, 10)), true, false)
	want("among other terms", english, proposeTo("france", embassyTerm(24), vassalTerm(self, 10)), true, false)
	want("offer to be annexed", english, proposeTo("france", annexTerm(self)), true, false)
	want("answer with an offer to be a vassal", english, counterTo("france", 1, vassalTerm(self, 10)), true, false)
	want("ask for a vassal", english, proposeTo("france", vassalTerm(other, 10)), false, false)
	want("ask for all land", english, proposeTo("france", annexTerm(other)), false, false)
	want("an embassy", english, proposeTo("france", embassyTerm(24)), false, false)

	want("accept what does not exist yet", french, acceptFrom("england", 1), false, true)
	must(t, m, english, proposeTo("france", embassyTerm(24)))
	want("accept an embassy", french, acceptFrom("england", 1), false, false)
	must(t, m, english, proposeTo("france", vassalTerm(other, 10)))
	demand := numberOf(t, m, english, french)
	want("become a vassal", french, acceptFrom("england", demand), true, false)
	want("accept as the wrong side", english, acceptFrom("france", demand), false, false)
	want("accept the next one", french, acceptFrom("england", demand+1), false, true)
	want("a nation that does not exist", french, acceptFrom("atlantis", demand), false, false)
	want("a nation that does not play", french, acceptFrom("japan", 1), false, false)
	want("oneself", french, acceptFrom("france", 1), false, false)

	// The answer is certain for as long as the proposal is there, and afterwards it can never be accepted.
	must(t, m, english, closeWith("france", demand))
	want("accept what is gone", french, acceptFrom("england", demand), false, false)
	refused(t, m, french, acceptFrom("england", demand), kernel.InvalidTarget)

	sign(t, m, english, french, vassalTerm(other, 10))
	steps(t, m, m.Tick()+3*hour)
	must(t, m, english, proposeTo("france", annexTerm(other)))
	want("be annexed", french, acceptFrom("england", numberOf(t, m, english, french)), true, false)
}

func TestCedingAtAConference(t *testing.T) {
	t.Parallel()
	s := newSummit(t)
	wantCedes(t, s.m, "no conference", french, answerTalks(true, 0), false, false)
	s.open()
	s.occupy(s.french[1], s.england)
	s.want(english, demandOf("france", 1000, s.french[1].Key), kernel.Accepted)
	revision := s.table(french).GetRevision()
	wantCedes(t, s.m, "accept", french, answerTalks(true, revision), true, false)
	wantCedes(t, s.m, "refuse", french, answerTalks(false, revision), false, false)
	wantCedes(t, s.m, "accept what was", french, answerTalks(true, revision-1), false, false)
	wantCedes(t, s.m, "accept what may come", french, answerTalks(true, uint32(s.m.Tick())+1), false, true) //nolint:gosec // Small.
	wantCedes(t, s.m, "accept as the winner", english, answerTalks(true, revision), false, false)
	// New demands make the old answer impossible, and it was certain before that it would be about land.
	s.want(english, demandOf("france", 2000, s.french[1].Key), kernel.Accepted)
	wantCedes(t, s.m, "accept the old demands", french, answerTalks(true, revision), false, false)
	s.want(french, answerTalks(true, revision), kernel.InvalidTarget)
}

// The orders of war and peace that may be tried give the same result as the command itself, and the same for what is hidden as
// for what does not exist.
func TestTryOrdersOfWarAndPeace(t *testing.T) {
	t.Parallel()
	m := concert(t, quickVassals)
	const yes, no, unable, malformed = kernel.Accepted, kernel.InvalidTarget, kernel.NotAble, kernel.Malformed
	england, france := nationAt(t, m, english), nationAt(t, m, french)
	home := townOf(t, m, england)
	addUnits(t, m, england, "pikemen", home, 2)
	addUnits(t, m, france, "pikemen", home, 1)
	addUnits(t, m, france, "pikemen", townOf(t, m, france), 1)
	steps(t, m, 1)
	own, seen, hidden := unitIDs(t, m, english, "england"), unitIDs(t, m, english, "france"), unitIDs(t, m, french, "france")
	goal := landNeighbour(t, m, home)
	must(t, m, venetian, proposeTo("france", embassyTerm(24))) // England does not see it.
	must(t, m, venetian, proposeTo("england", embassyTerm(24)))
	const other = pb.TreatySide_TREATY_SIDE_OTHER
	nowhere := &pb.PutRule{On: true, Kind: &pb.PutRule_TrainWorkers{TrainWorkers: &pb.TrainWorkersRule{Province: "atlantis", Level: pb.WorkerLevel_WORKER_LEVEL_ARTISAN, Count: 2}}}

	for _, c := range []struct {
		name    string
		command *pb.Command
		want    kernel.Result
	}{
		{"move", marchCommand(goal, own[0]), yes},
		{"move a hidden unit", marchCommand(goal, hidden[0]), no},
		{"move no unit", marchCommand(goal, 12345), no},
		{"move nobody", marchCommand(goal), malformed},
		{"attack in peace", attackCommand(seen[0], own[0]), unable},
		{"attack a hidden unit", attackCommand(hidden[0], own[0]), no},
		{"attack no unit", attackCommand(12345, own[0]), no},
		{"patrol", patrolCommand([]world.Hex{goal}, own[0]), yes},
		{"guard", guardCommand(goal, own[0]), yes},
		{"guard a hidden unit", escortCommand(hidden[0], own[0]), no},
		{"guard no unit", escortCommand(12345, own[0]), no},
		{"hold", stanceCommand(pb.Stance_STANCE_HOLD, own[0]), yes},
		{"stop", stopCommand(own[0]), yes},
		{"board a hidden ship", embarkCommand(hidden[0], own[0]), no},
		{"board no ship", embarkCommand(12345, own[0]), no},
		{"land from no ship", disembarkCommand(goal, 12345), no},

		{"recruit", recruitCommand("york", "archers"), yes},
		{"recruit abroad", recruitCommand("ile_de_france", "archers"), no},
		{"recruit nowhere", recruitCommand("atlantis", "archers"), no},
		{"recruit first", moveRecruitCommand("york", 1, 0), yes},
		{"cancel", cancelRecruitCommand("york", 1), yes},
		{"cancel again", cancelRecruitCommand("york", 1), no},
		{"disband", disbandCommand(own[1]), yes},
		{"disband a hidden unit", disbandCommand(hidden[0]), no},
		{"disband no unit", disbandCommand(12345), no},

		{"propose", proposeTo("portugal", embassyTerm(24)), yes},
		{"propose to a nation that does not play", proposeTo("japan", embassyTerm(24)), no},
		{"propose to nobody", proposeTo("atlantis", embassyTerm(24)), no},
		{"propose nothing", proposeTo("portugal"), malformed},
		{"annex a stranger", proposeTo("portugal", annexTerm(other)), unable},
		{"accept what others were offered", acceptFrom("france", 1), no},
		{"accept what is not there", acceptFrom("denmark", 1), no},
		{"counter", counterTo("venice", 1, embassyTerm(48)), yes},
		{"accept what was answered", acceptFrom("venice", 1), no},
		{"withdraw", closeWith("venice", 2), yes},
		{"withdraw again", closeWith("venice", 2), no},

		{"answer no call", answer("france", "venice", true), no},
		{"open a conference in peace", openOn("france"), unable},
		{"open a conference on nobody", openOn("atlantis"), no},
		{"accept no demands", answerTalks(true, 1), no},
		{"declare war on nobody", warCommand("atlantis"), no},
		{"declare war", warCommand("france"), yes},
		{"declare war again", warCommand("france"), unable},
		{"attack", attackCommand(seen[0], own[0]), yes},
		{"attack a hidden enemy", attackCommand(hidden[0], own[0]), no},

		{"a rule for no province", putCommand(0, nowhere), no},
		{"a rule", ruleCommand(0, &pb.TrainWorkersRule{Province: "york", Level: pb.WorkerLevel_WORKER_LEVEL_ARTISAN, Count: 2}), yes},
		{"move the rule", moveRuleCommand(1, 0), yes},
		{"remove the rule", removeRuleCommand(1), yes},
		{"remove it again", removeRuleCommand(1), no},
	} {
		wantTried(t, m, c.name, c.command, c.want)
	}
	if _, err := m.tryNow(english, payloadOf(t, demandOf("france", 1))); err == nil {
		t.Error("demands can be tried")
	}
}
