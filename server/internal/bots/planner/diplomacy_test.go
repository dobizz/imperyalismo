package planner

import (
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// begins returns what a brain does in its first round, or in one some minutes later for what needs thought.
func begins(t *testing.T, v *pb.ViewSnapshot, minutes uint32) []string {
	t.Helper()
	brain := brainOf(t)
	list := talk(t, brain, v)
	for range minutes {
		v.Tick += ticksPerMinute
		list = talk(t, brain, v)
	}
	return list
}

func call(caller, enemy string, binding bool) *pb.CallToWar {
	return &pb.CallToWar{Nation: caller, Enemy: enemy, Received: true, Binding: binding}
}

func calls(v *pb.ViewSnapshot, list ...*pb.CallToWar) {
	v.Obligations = &pb.Obligations{Calls: list}
}

func conference(v *pb.ViewSnapshot, nation string, parties ...*pb.ConferenceParty) {
	v.PeaceTalks.Conferences = append(v.PeaceTalks.Conferences, &pb.PeaceConference{Nation: nation, Revision: 7, Parties: parties})
}

func demand(province string, silence bool) *pb.ProvinceDemand {
	return &pb.ProvinceDemand{Province: province, Granted: true, GrantedBySilence: silence}
}

func minorOf(v *pb.ViewSnapshot, favour, subsidy uint32, rank pb.SuitorRank) *pb.MinorNation {
	m := &pb.MinorNation{Nation: "brunei", Favour: favour, Subsidy: subsidy, Rank: rank}
	v.MinorNations = append(v.MinorNations, m)
	return m
}

// falls makes a nation one that has lost the game.
func falls(v *pb.ViewSnapshot, nation string) {
	v.Eliminated = append(v.Eliminated, &pb.EliminatedNation{Nation: nation, Tick: 1})
	v.MinorNations = append(v.MinorNations, &pb.MinorNation{Nation: nation})
}

func TestDiplomacy(t *testing.T) {
	const ahead, behind, equal = pb.SuitorRank_SUITOR_RANK_AHEAD, pb.SuitorRank_SUITOR_RANK_BEHIND, pb.SuitorRank_SUITOR_RANK_EQUAL
	kongo := func(others ...string) []string { return append([]string{"kongo", "kongo", "kongo"}, others...) }
	weakJapan := func(v *pb.ViewSnapshot) { embassyWith(v, "japan", 1, 1, 100, 50) }
	rich := func(v *pb.ViewSnapshot) { setMoney(v, 9000); v.Economy.Governance.Capacity = 200 }
	atPeace := func(v *pb.ViewSnapshot) { bound(v, "japan", pb.PactKind_PACT_KIND_ALLIANCE); weakJapan(v) }
	won := func(v *pb.ViewSnapshot) {
		weakJapan(v)
		v.Relations = append(v.Relations, &pb.Relation{Nation: "atlantis", Reputation: 70})
		atWar(v, "japan")
		points(v, "japan", 45, 5)
		add(v, "kongo", "pikemen", 30, 0, 0)
		v.Economy.Governance.Capacity = 200
	}
	lost := func(v *pb.ViewSnapshot) {
		embassyWith(v, "japan", 9, 60, 100, 50)
		atWar(v, "japan")
		points(v, "japan", 0, 45)
		v.Occupations = []*pb.Occupation{{Province: "p2", Nation: "japan"}}
		treaty(v, "japan", 3, false, true, peaceTerm()) // So that it does not propose it.
	}
	for name, c := range map[string]struct {
		owners []string
		change func(v *pb.ViewSnapshot)
		after  uint32 // Minutes.
		want   []string
	}{
		// Proposals.
		"nobody is near":  {kongo(), func(*pb.ViewSnapshot) {}, 0, nil},
		"a new neighbour": {kongo("japan"), func(*pb.ViewSnapshot) {}, 0, []string{"propose to japan: Embassy"}},
		"a strong neighbour with an embassy": {kongo("japan"), func(v *pb.ViewSnapshot) {
			embassyWith(v, "japan", 9, 20, 100, 50)
			embassyWith(v, "france", 9, 20, 100, 50)
		}, 0, []string{"propose to japan: DefensivePact"}},
		"a neighbour of the same strength": {kongo("japan"), func(v *pb.ViewSnapshot) {
			embassyWith(v, "japan", 3, 3, 100, 50)
		}, 0, []string{"propose to japan: NonAggressionPact"}},
		"a weak neighbour":             {kongo("japan"), weakJapan, 0, nil},
		"a strong one with a bad name": {kongo("japan"), func(v *pb.ViewSnapshot) { embassyWith(v, "japan", 9, 20, 0, 0); relate(v, "japan", 0, 20) }, 0, nil},
		"a common enemy": {kongo("songhai"), func(v *pb.ViewSnapshot) {
			atWar(v, "songhai")
			v.Warfare.Wars[0].SinceTick = v.Tick
			warBetween(v, "songhai", "japan")
		}, 0, []string{"propose to japan: DefensivePact"}},
		"much trade": {kongo(), func(v *pb.ViewSnapshot) {
			v.Relations[1].Causes = []*pb.CausePoints{{Cause: pb.DiplomaticCause_DIPLOMATIC_CAUSE_TRADE_COMPLETED, Points: 8}}
		}, 0, []string{"propose to japan: Embassy, TradeAgreement"}},
		"much trade and an embassy": {kongo(), func(v *pb.ViewSnapshot) {
			embassyWith(v, "japan", 7, 5, 0, 0)
			v.Relations[1].Causes = []*pb.CausePoints{{Cause: pb.DiplomaticCause_DIPLOMATIC_CAUSE_TRADE_COMPLETED, Points: 8}}
		}, 0, []string{"propose to japan: TradeAgreement"}},
		"two proposals are open": {kongo("japan"), func(v *pb.ViewSnapshot) {
			treaty(v, "france", 1, false, true, embassyTerm())
			treaty(v, "songhai", 1, false, true, embassyTerm())
		}, 0, nil},
		"nobody has answered for long": {kongo(), func(v *pb.ViewSnapshot) {
			treaty(v, "france", 1, false, true, embassyTerm()).LapseTick = v.Tick + 18*60*ticksPerMinute
		}, 0, []string{"close france 1"}},
		"it lacks lumber, and a friend may have some": {kongo("japan"), func(v *pb.ViewSnapshot) {
			atPeace(v)
			relate(v, "france", 30, 70)
			embassyWith(v, "france", 3, 3, 0, 0) // Not far ahead of the others.
			relate(v, "songhai", 12, 70)
			v.Economy.Governance.Load, v.Market.Partners = 95, []*pb.TradePartner{{Nation: "japan"}}
			stock(v, "lumber", 5)
			forbid(v, "sawmill")
			forbid(v, "logging_camp")
		}, 60, []string{"propose to france: get 140 lumber, give 252", "propose to songhai: get 70 timber, give 21"}},

		// Peace.
		"a war without a fight": {kongo("japan"), func(v *pb.ViewSnapshot) {
			weakJapan(v)
			atWar(v, "japan")
			v.Tick = stalemate * ticksPerMinute
		}, 0, []string{"propose to japan: Peace"}},
		"a war that has just begun": {kongo("japan"), func(v *pb.ViewSnapshot) {
			weakJapan(v)
			atWar(v, "japan")
			v.Warfare.Wars[0].SinceTick = v.Tick - ticksPerMinute
		}, 0, nil},
		"two wars are one too many": {kongo("japan"), func(v *pb.ViewSnapshot) {
			atWar(v, "japan", "france")
			v.Warfare.Wars[0].SinceTick, v.Warfare.Wars[1].SinceTick = v.Tick, v.Tick
		}, 0, []string{"propose to japan: Peace", "propose to france: Peace"}},
		"it pays to end a war that it loses": {kongo("japan"), func(v *pb.ViewSnapshot) {
			lost(v)
			v.Treaties = nil
		}, 0, []string{"propose to japan: Peace, give 379"}},

		// The way out.
		"insolvent": {kongo("japan"), func(v *pb.ViewSnapshot) {
			indebted(v, 700, pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT)
		}, 0, []string{"propose to japan: Vassalage, get 700"}},
		"insolvent, and everybody hates it": {kongo("japan"), func(v *pb.ViewSnapshot) {
			indebted(v, 700, pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT)
			for _, n := range []string{"japan", "france", "songhai"} {
				relate(v, n, -10, 70)
			}
		}, 0, nil},

		// Calls to arms.
		"a partner calls": {kongo("japan"), func(v *pb.ViewSnapshot) {
			atPeace(v)
			warBetween(v, "songhai", "japan")
			calls(v, call("japan", "songhai", true))
		}, 1, []string{"call of japan against songhai: true"}},
		"a partner calls into ruin": {kongo("japan"), func(v *pb.ViewSnapshot) {
			atPeace(v)
			embassyWith(v, "songhai", 30, 90, 0, 0)
			calls(v, call("japan", "songhai", true))
		}, 1, []string{"call of japan against songhai: false"}},
		"a partner calls, and it cannot pay": {kongo("japan"), func(v *pb.ViewSnapshot) {
			atPeace(v)
			indebted(v, 100, pb.SolvencyStage_SOLVENCY_STAGE_IN_DEBT)
			calls(v, call("japan", "songhai", true))
		}, 1, []string{"call of japan against songhai: false"}},
		"a call that binds nobody": {kongo("japan"), func(v *pb.ViewSnapshot) {
			atPeace(v)
			calls(v, call("japan", "songhai", false))
		}, 1, []string{"call of japan against songhai: false"}},
		"a call that binds nobody, against somebody weak whom it dislikes": {kongo("japan"), func(v *pb.ViewSnapshot) {
			atPeace(v)
			embassyWith(v, "songhai", 1, 1, 0, 0)
			relate(v, "songhai", -40, 70)
			calls(v, call("japan", "songhai", false))
		}, 1, []string{"call of japan against songhai: true"}},
		"calls of its own need no answer": {kongo("japan"), func(v *pb.ViewSnapshot) {
			atPeace(v)
			calls(v, &pb.CallToWar{Nation: "japan", Enemy: "songhai"})
		}, 1, nil},

		// Peace conferences.
		"it has won": {kongo("japan/kongo", "japan"), won, 0, []string{"open conference on japan"}},
		"it is too early for a conference": {kongo("japan/kongo", "japan"), func(v *pb.ViewSnapshot) {
			won(v)
			v.PeaceTalks.Points[0].OpenTick = v.Tick + 1
		}, 0, nil},
		"it says what it wants: what it holds, and what is near": {kongo("japan", "japan/kongo", "japan"), func(v *pb.ViewSnapshot) {
			won(v)
			conference(v, "japan", &pb.ConferenceParty{Nation: "kongo"})
		}, 0, []string{"demand of japan: [p4 p3] and 0"}},
		"no more than it can govern": {kongo("japan", "japan/kongo", "japan"), func(v *pb.ViewSnapshot) {
			won(v)
			v.Economy.Governance.Capacity = 90
			conference(v, "japan", &pb.ConferenceParty{Nation: "kongo"})
		}, 0, []string{"demand of japan: [p4] and 0"}},
		"money for the rest": {kongo("japan/kongo"), func(v *pb.ViewSnapshot) {
			won(v)
			v.Embassies[0].Money = 1000 * unit
			conference(v, "japan", &pb.ConferenceParty{Nation: "kongo"})
		}, 0, []string{"demand of japan: [p3] and 500"}},
		"it has said what it wants": {kongo("japan/kongo"), func(v *pb.ViewSnapshot) {
			won(v)
			conference(v, "japan", &pb.ConferenceParty{Nation: "kongo", Provinces: []*pb.ProvinceDemand{demand("p3", true)}})
		}, 0, nil},
		"it joins the conference of another": {kongo("japan/kongo"), func(v *pb.ViewSnapshot) {
			won(v)
			conference(v, "japan", &pb.ConferenceParty{Nation: "france"})
		}, 0, []string{"demand of japan: [p3] and 0"}},
		"it has no say in a conference": {kongo("japan/kongo"), func(v *pb.ViewSnapshot) {
			won(v)
			v.PeaceTalks.Points[0].Own = 0
			conference(v, "japan", &pb.ConferenceParty{Nation: "france"})
			treaty(v, "japan", 3, false, true, peaceTerm())
		}, 0, nil},
		"it accepts what it has lost anyway": {kongo("japan"), func(v *pb.ViewSnapshot) {
			lost(v)
			conference(v, "kongo", &pb.ConferenceParty{Nation: "japan", Provinces: []*pb.ProvinceDemand{demand("p2", true)}})
		}, 15, []string{"conference 7: true"}},
		"it says nothing to more than that": {kongo("japan"), func(v *pb.ViewSnapshot) {
			lost(v)
			conference(v, "kongo", &pb.ConferenceParty{
				Nation: "japan", MoneyGranted: true, Money: 200 * unit,
				Provinces: []*pb.ProvinceDemand{demand("p2", true), demand("p1", false)},
			})
		}, 15, nil},
		"it refuses while the war goes well": {kongo("japan"), func(v *pb.ViewSnapshot) {
			weakJapan(v)
			atWar(v, "japan")
			v.Warfare.Wars[0].SinceTick = v.Tick
			points(v, "japan", 5, 5)
			add(v, "kongo", "pikemen", 30, 0, 0)
			conference(v, "kongo", &pb.ConferenceParty{Nation: "japan", Provinces: []*pb.ProvinceDemand{demand("p2", false)}})
		}, 15, []string{"conference 7: false"}},

		// Minor nations.
		"a minor nation near its land": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			minorOf(v, 0, 0, equal)
		}, 0, []string{"pay brunei 200"}},
		"one that is not near": {kongo("", "", "", "brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			minorOf(v, 0, 0, equal)
		}, 0, nil},
		"one of which it knows only the land": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			minorOf(v, 0, 0, equal)
			v.Towns = v.Towns[:3]
		}, 0, []string{"pay brunei 200"}},
		"one of which it knows only land that is not near": {kongo("", "", "", "brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			minorOf(v, 0, 0, equal)
			v.Towns = v.Towns[:6]
		}, 0, nil},
		"it could not pay the whole way": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			v.Economy.Governance.Capacity = 200
			v.Economy.Flows[1].Lost = 4000
			minorOf(v, 0, 0, equal)
		}, 0, nil},
		"it could not govern more": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			v.Economy.Governance.Capacity = 80
			for _, p := range v.Economy.Provinces {
				p.FreeSlots = 0
			}
			minorOf(v, 0, 0, equal)
		}, 0, nil},
		"somebody else is ahead": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			minorOf(v, 0, 0, behind)
		}, 0, nil},
		"nobody joins a nation with such a name": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			relate(v, "kongo", 0, 30)
			minorOf(v, 0, 0, equal)
		}, 0, nil},
		"a minor nation that hates it": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			minorOf(v, 0, 0, equal)
			v.Relations = append(v.Relations, &pb.Relation{Nation: "brunei", Relation: -5})
		}, 0, nil},
		"one that is no more": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			minorOf(v, 0, 0, equal).Fate = pb.MinorFate_MINOR_FATE_JOINED_OTHER
		}, 0, nil},
		"it goes on": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			minorOf(v, 40, 200, ahead)
		}, 0, nil},
		"it can pay more by now": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			minorOf(v, 40, 50, ahead)
		}, 60, []string{"pay brunei 200"}},
		"it is hopelessly behind": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			minorOf(v, 40, 200, behind)
		}, hopelessMinutes, []string{"pay brunei 0"}},
		"two block each other": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			rich(v)
			minorOf(v, 100, 200, equal)
		}, hopelessMinutes, []string{"pay brunei 0"}},
		"short of money": {kongo("brunei"), func(v *pb.ViewSnapshot) {
			setMoney(v, 40)
			minorOf(v, 40, 200, ahead)
		}, 0, []string{"pay brunei 0"}},

		// A neighbour that has lost the game is a minor nation.
		"a fallen neighbour": {kongo("japan"), func(v *pb.ViewSnapshot) { falls(v, "japan") }, 0, nil},
		"at war with a fallen neighbour": {kongo("japan"), func(v *pb.ViewSnapshot) {
			falls(v, "japan")
			atWar(v, "japan")
		}, 0, []string{"propose to japan: Peace"}},
		"about to take a town of a fallen neighbour": {kongo("japan"), func(v *pb.ViewSnapshot) {
			falls(v, "japan")
			atWar(v, "japan")
			v.Occupations = []*pb.Occupation{{Province: "p3", Nation: "japan", Occupying: true}}
		}, 0, nil},

		// Who has no say any more.
		"annexed": {kongo("japan"), func(v *pb.ViewSnapshot) {
			v.Vassalages = &pb.Vassalages{Annexed: []*pb.AnnexedNation{{Nation: "kongo", By: "japan"}}}
		}, 0, nil},
		"without land": {[]string{"japan"}, func(*pb.ViewSnapshot) {}, 0, nil},
		"bankrupt": {kongo("japan"), func(v *pb.ViewSnapshot) {
			v.Economy.Finances.Stage = pb.SolvencyStage_SOLVENCY_STAGE_BANKRUPT
		}, 0, nil},
		"nobody has any relations": {kongo("japan"), func(v *pb.ViewSnapshot) { v.Relations = nil }, 0, nil},
		"everything is occupied": {[]string{"kongo/japan", "japan"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			v.Occupations = []*pb.Occupation{{Province: "p0", Nation: "japan"}}
		}, 0, []string{"propose to japan: Peace, give 175", "propose to france: Vassalage"}},
	} {
		t.Run(name, func(t *testing.T) {
			v := courtOf(c.owners...)
			c.change(v)
			if got := begins(t, v, c.after); !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

// Songhai has far more than anybody else. That changes with whom kongo wants a pact, and what favours cost.
func TestCoalition(t *testing.T) {
	scene := func(provinces uint32) *pb.ViewSnapshot {
		v := courtOf("kongo", "kongo", "kongo", "songhai", "france")
		embassyWith(v, "france", 5, 3, 100, 100)
		embassyWith(v, "japan", 5, 3, 100, 100)
		embassyWith(v, "songhai", provinces, 3, 100, 100)
		return v
	}
	balanced, led := scene(5), scene(30)
	if got := begins(t, balanced, 0); !slices.Equal(got, []string{"propose to songhai: DefensivePact", "propose to france: DefensivePact"}) {
		t.Errorf("without a leader: %q", got)
	}
	if got := begins(t, led, 0); !slices.Equal(got, []string{"propose to france: DefensivePact", "propose to songhai: NonAggressionPact"}) {
		t.Errorf("with a leader: %q", got)
	}
	for name, c := range map[string]struct {
		from             string
		terms            []*pb.TreatyTerm
		balanced, united string
	}{
		"defence with the leader":  {"songhai", []*pb.TreatyTerm{defenceTerm()}, "accept", "decline"},
		"goods for the leader":     {"songhai", []*pb.TreatyTerm{cargo(sender, "grain", 1000), coins(other, 190)}, "accept", "counter"},
		"many partners already":    {"france", []*pb.TreatyTerm{defenceTerm()}, "decline", "accept"},
		"defence far away from it": {"japan", []*pb.TreatyTerm{defenceTerm()}, "decline", "decline"},
	} {
		for want, provinces := range map[string]uint32{"balanced " + c.balanced: 5, "led " + c.united: 30} {
			v := scene(provinces)
			if name == "many partners already" {
				for _, n := range []string{"ming_china", "venice", "austria", "castile", "england"} {
					v.Relations = append(v.Relations, &pb.Relation{Nation: n, Reputation: 70})
					bound(v, n, pb.PactKind_PACT_KIND_DEFENSIVE)
					embassyWith(v, n, 4, 2, 0, 0)
				}
			}
			treaty(v, c.from, 5, false, false, c.terms...)
			got, _ := reply(t, brainOf(t), v, c.from)
			if _, word, _ := cutWord(want); got != word {
				t.Errorf("%s, %s: it says %s", name, want, got)
			}
		}
	}
}

func cutWord(s string) (string, string, bool) {
	i := slices.Index([]byte(s), ' ')
	return s[:i], s[i+1:], true
}

// Someone who does not answer, or declines, is left alone for hours, and nobody gets two proposals in half an hour.
func TestThePaceOfProposals(t *testing.T) {
	brain, v := brainOf(t), courtOf("kongo", "kongo", "kongo", "japan")
	at := func(minute int64) []string {
		v.Tick = uint32(minute * ticksPerMinute) //nolint:gosec // Small.
		return talk(t, brain, v)
	}
	want := func(minute int64, some bool) {
		t.Helper()
		if got := at(minute); len(got) > 0 != some {
			t.Errorf("minute %d: %q", minute, got)
		}
	}
	want(100, true) // The view does not show it yet.
	want(101, false)
	proposal := treaty(v, "japan", 1, false, true, embassyTerm())
	want(102, false)
	v.Treaties = nil // Declined.
	want(103, false)
	want(103+afterRefusal-1, false)
	want(103+afterRefusal, true)
	proposal.Number, proposal.LapseTick = 2, 1<<31
	v.Treaties = &pb.Treaties{Treaties: []*pb.Treaty{proposal}}
	want(110+afterRefusal, false)
	proposal.Signed = true
	embassyWith(v, "japan", 9, 9, 100, 100)
	want(111+afterRefusal, false) // It has just made one.
	want(103+afterRefusal+sameNation, true)
}

// An answer takes a few minutes, and a refused one is not repeated.
func TestAnswersTakeTime(t *testing.T) {
	brain, v := brainOf(t), courtOf("kongo", "kongo", "kongo")
	treaty(v, "france", 4, false, false, embassyTerm())
	turn := bots.Turn{View: v}
	var signed *pb.Command
	for minute := range 4 {
		for _, c := range brain.Decide(t.Context(), turn) {
			if c.GetAcceptTreaty() != nil {
				signed = c
				if minute == 0 {
					t.Error("it answers at once")
				}
			}
		}
		if signed != nil {
			break
		}
		v.Tick += ticksPerMinute
	}
	if signed == nil {
		t.Fatal("it does not answer")
	}
	v.Tick += ticksPerMinute
	turn.Results = []bots.Result{{Command: signed, Result: &pb.CommandResult{Code: pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE}}}
	if got := brain.Decide(t.Context(), turn); len(got) == 0 || sayTalk(got[0]) != "close france 4" {
		t.Errorf("after a refusal: %v", got)
	}
}

// Many proposals at once get their answers one after the other.
func TestAFloodOfProposals(t *testing.T) {
	brain, v := brainOf(t), courtOf("kongo", "kongo", "kongo")
	for _, n := range []string{"france", "japan", "songhai"} {
		for i := range uint32(3) {
			treaty(v, n, i+1, false, false, coins(sender, 50))
		}
	}
	total := 0
	for range 8 {
		got := talk(t, brain, v)
		if len(got) > mostTalks {
			t.Errorf("%d commands: %q", len(got), got)
		}
		total += len(got)
		v.Treaties.Treaties = slices.DeleteFunc(v.Treaties.Treaties, func(x *pb.Treaty) bool {
			return slices.ContainsFunc(got, func(s string) bool {
				return s == sayTalk(&pb.Command{Intention: &pb.Command_CloseTreatyProposal{CloseTreatyProposal: &pb.CloseTreatyProposal{Nation: x.Nation, Number: x.Number}}})
			})
		})
		v.Tick += ticksPerMinute
	}
	if total != 9 {
		t.Errorf("%d answers", total)
	}
}

// Once it has asked for other terms, or has proposed something itself, it does not haggle on.
func TestOneCounterOffer(t *testing.T) {
	brain, v := brainOf(t), courtOf("kongo", "kongo", "kongo")
	dear := func(number uint32) {
		v.Treaties = nil
		treaty(v, "france", number, false, false, cargo(other, "lumber", 40), coins(sender, 65))
	}
	dear(1)
	if got, _ := reply(t, brain, v, "france"); got != "counter" {
		t.Errorf("first it says %s", got)
	}
	v.Tick += ticksPerMinute
	dear(3)
	if got, _ := reply(t, brain, v, "france"); got != "decline" {
		t.Errorf("then it says %s", got)
	}
}

// Who did not pay back a loan gets no other one, also when the world has forgotten it.
func TestItRemembersACheat(t *testing.T) {
	brain, v := brainOf(t), courtOf("kongo", "kongo", "kongo")
	v.Contracts = []*pb.Contract{{Nation: "france", Number: 1, Loan: true, Left: 10 * unit, Defaulted: true}}
	talk(t, brain, v)
	v.Contracts = nil
	v.Tick += 100 * 60 * ticksPerMinute
	treaty(v, "france", 5, false, false, loan(sender, 100, 180, 6, 4))
	if got, _ := reply(t, brain, v, "france"); got != "decline" {
		t.Errorf("it says %s", got)
	}
}

// A nation that sells its embassy gets paid for it once a day.
func TestFavoursAreSoldOnce(t *testing.T) {
	brain, v := brainOf(t), courtOf("kongo", "kongo", "kongo")
	sell := func(number uint32) string {
		v.Treaties = nil
		treaty(v, "france", number, false, false, embassyTerm(), coins(sender, 8))
		answer, _ := reply(t, brain, v, "france")
		v.Tick += ticksPerMinute
		return answer
	}
	first, second := sell(1), sell(2)
	v.Tick += favourPause * ticksPerMinute
	if third := sell(3); first != "accept" || second == "accept" || third != "accept" {
		t.Errorf("it says %s, %s and %s", first, second, third)
	}
}

// A caretaker may neither go to war nor give up land. One value decides about all of that.
func TestTheMandateOfACaretaker(t *testing.T) {
	say := func(change func(v *pb.ViewSnapshot), m mandate) (list []string) {
		v := courtOf("kongo", "kongo", "kongo", "japan")
		change(v)
		brain := brainOf(t)
		brain.mandate = m
		for range 16 {
			list = append(list, talk(t, brain, v)...)
			v.Tick += ticksPerMinute
		}
		return list
	}
	for name, c := range map[string]struct {
		change func(v *pb.ViewSnapshot)
		what   string
	}{
		"a call": {func(v *pb.ViewSnapshot) {
			bound(v, "japan", pb.PactKind_PACT_KIND_ALLIANCE)
			calls(v, call("japan", "songhai", true))
		}, "call of japan against songhai: true"},
		"a war of its own": {func(v *pb.ViewSnapshot) {
			embassyWith(v, "japan", 1, 1, 0, 0)
			add(v, "kongo", "pikemen", 40, 0, 0)
			v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
		}, "declare war on japan"},
		"a conference": {func(v *pb.ViewSnapshot) {
			embassyWith(v, "japan", 9, 60, 100, 50)
			atWar(v, "japan")
			points(v, "japan", 0, 45)
			v.Occupations = []*pb.Occupation{{Province: "p2", Nation: "japan"}}
			conference(v, "kongo", &pb.ConferenceParty{Nation: "japan", Provinces: []*pb.ProvinceDemand{demand("p2", true)}})
		}, "conference 7: true"},
		"independence": {func(v *pb.ViewSnapshot) {
			indebted(v, 700, pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT)
		}, "propose to japan: Vassalage, get 700"},
	} {
		if got := say(c.change, fullMandate); !slices.Contains(got, c.what) {
			t.Errorf("%s: %q", name, got)
		}
		got := say(c.change, caretakerMandate)
		if slices.Contains(got, c.what) || slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "call") }) {
			t.Errorf("%s: a caretaker says %q", name, got)
		}
		if name == "a conference" && strings.Count(strings.Join(got, "\n"), "conference 7: false") != 16 {
			t.Errorf("a caretaker says %q, but silence gives the province away", got)
		}
	}
}

// It counts the overlord of a target among its enemies, and does nothing against its own vassal or as a vassal.
func TestVassalsAndWarsOfChoice(t *testing.T) {
	for name, c := range map[string]struct {
		change func(v *pb.ViewSnapshot)
		want   bool
	}{
		"alone":                      {func(*pb.ViewSnapshot) {}, true},
		"with a strong overlord":     {func(v *pb.ViewSnapshot) { protects(v, "france", "japan", 1); embassyWith(v, "france", 9, 60, 0, 0) }, false},
		"its own vassal":             {func(v *pb.ViewSnapshot) { protects(v, "kongo", "japan", 1) }, false},
		"when it is a vassal itself": {func(v *pb.ViewSnapshot) { protects(v, "france", "kongo", 1) }, false},
	} {
		v := courtOf("kongo", "kongo", "kongo", "japan")
		embassyWith(v, "japan", 1, 1, 0, 0)
		add(v, "kongo", "pikemen", 40, 0, 0)
		v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
		c.change(v)
		if got := slices.Contains(talk(t, brainOf(t), v), "declare war on japan"); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}

// Bots that decide often have their rounds at different moments of a minute.
func TestRoundsAreSpread(t *testing.T) {
	at := func(seed uint64) (list []int64) {
		d := newDealings(seed)
		for tick := int64(1); tick < 3*ticksPerMinute; tick++ {
			if d.due(tick) {
				list = append(list, tick)
			}
		}
		return list
	}
	if a, b := at(0), at(100); !slices.Equal(a, []int64{1, 300, 600}) || !slices.Equal(b, []int64{1, 200, 500, 800}) {
		t.Errorf("%v and %v", a, b)
	}
}

// A minor nation that is about to join needs seats before it comes.
func TestSeatsForAMinorNation(t *testing.T) {
	v := calm()
	v.Economy.Governance.Load = 85
	if got := decide(t, v); len(got) > 0 {
		t.Fatalf("Decide() = %q", got)
	}
	minorOf(v, 80, 50, pb.SuitorRank_SUITOR_RANK_AHEAD)
	if got := decide(t, v); !slices.Contains(got, "build b governor_seat") {
		t.Errorf("Decide() = %q", got)
	}
}

// What the nation owes in the next hours is not spent on anything else.
func TestInstalmentsAreKept(t *testing.T) {
	v := calm()
	v.Contracts = []*pb.Contract{
		{Nation: "japan", Number: 1, Pays: true, Left: 400 * unit, Instalments: 4},
		{Nation: "japan", Number: 1, Term: 1, Pays: true, Left: 600 * unit, Instalments: 3},
		{Nation: "japan", Number: 2, Pays: true, Good: "grain", Left: 600 * unit, Instalments: 3},
	}
	treaty(v, "japan", 1, true, false, subsidy(sender, money, 100, 1, 4), loan(other, 600, 600, 10, 3))
	minorOf(v, 0, 50, pb.SuitorRank_SUITOR_RANK_AHEAD)
	hourly, all := newRules(set(t), levelOf(t, "medium")).summarise(v).commitments()
	if hourly != 170*unit || all != 1000*unit {
		t.Errorf("commitments() = %d, %d", hourly, all)
	}
}

// What nobody has set aside is credit, whatever it is called and into how many terms it is split. Goods that are
// promised twice cannot be delivered twice.
func TestNoWayAroundTheLimits(t *testing.T) {
	const us, them = sender, other
	owed := func(good string, left int64) func(v *pb.ViewSnapshot) {
		return func(v *pb.ViewSnapshot) {
			v.Contracts = []*pb.Contract{{Nation: "japan", Number: 3, Good: good, Left: left * unit, Instalments: 2, Pays: good == "grain"}}
		}
	}
	for name, c := range map[string]struct {
		change func(v *pb.ViewSnapshot)
		terms  []*pb.TreatyTerm
		want   string
	}{
		"one loan":                       {func(*pb.ViewSnapshot) {}, []*pb.TreatyTerm{loan(us, 160, 230, 6, 4)}, "accept"},
		"two loans in a treaty":          {func(*pb.ViewSnapshot) {}, []*pb.TreatyTerm{loan(us, 160, 230, 6, 4), loan(us, 160, 230, 6, 4)}, "decline"},
		"money for a subsidy":            {func(*pb.ViewSnapshot) {}, []*pb.TreatyTerm{coins(us, 160), subsidy(them, money, 60, 6, 4)}, "accept"},
		"much money for a subsidy":       {func(*pb.ViewSnapshot) {}, []*pb.TreatyTerm{coins(us, 400), subsidy(them, money, 160, 6, 4)}, "decline"},
		"a loan and a subsidy":           {func(*pb.ViewSnapshot) {}, []*pb.TreatyTerm{loan(us, 160, 230, 6, 4), coins(us, 160), subsidy(them, money, 60, 6, 4)}, "decline"},
		"money for a second subsidy":     {owed(money, 200), []*pb.TreatyTerm{coins(us, 160), subsidy(them, money, 60, 6, 4)}, "decline"},
		"lumber is still to come":        {owed("lumber", 160), []*pb.TreatyTerm{coins(us, 160), subsidy(them, money, 60, 6, 4)}, "decline"},
		"a gift in instalments":          {owed(money, 290), []*pb.TreatyTerm{subsidy(them, money, 160, 6, 4)}, "accept"},
		"grain in instalments":           {func(*pb.ViewSnapshot) {}, []*pb.TreatyTerm{coins(them, 400), subsidy(us, "grain", 300, 1, 4)}, "accept"},
		"grain that is promised already": {owed("grain", 16000), []*pb.TreatyTerm{coins(them, 400), subsidy(us, "grain", 300, 1, 4)}, "decline"},
	} {
		v := courtOf()
		c.change(v)
		treaty(v, "japan", 5, false, false, c.terms...)
		if got, _ := reply(t, brainOf(t), v, "japan"); got != c.want {
			t.Errorf("%s: it says %s and not %s", name, got, c.want)
		}
	}
}

// Who left a subsidy unpaid gets nothing in advance any more.
func TestItRemembersALateSubsidy(t *testing.T) {
	for late, want := range map[uint32]string{lateMinutes - 10: "accept", lateMinutes: "decline"} {
		brain, v := brainOf(t), courtOf("kongo", "kongo", "kongo")
		v.Tick = 2000 * ticksPerMinute
		v.Contracts = []*pb.Contract{{Nation: "france", Number: 1, Left: 10 * unit, LateSinceTick: v.Tick - late*ticksPerMinute}}
		talk(t, brain, v)
		v.Contracts = nil
		treaty(v, "france", 5, false, false, coins(sender, 160), subsidy(other, money, 60, 6, 4))
		if got, _ := reply(t, brain, v, "france"); got != want {
			t.Errorf("%d minutes late: it says %s", late, got)
		}
	}
}

// An embargo to which somebody is bound cannot be sold once more, and a favour bought with a proposal of its own counts
// like any other.
func TestNothingIsBoughtTwice(t *testing.T) {
	brain, v := brainOf(t), courtOf("kongo", "kongo", "kongo")
	embassyWith(v, "japan", 5, 3, 100, 100)
	atWar(v, "songhai")
	treaty(v, "japan", 5, false, false, closeTrade(false, true, "songhai"), coins(sender, 15))
	if got, _ := reply(t, brain, v, "japan"); got != "accept" {
		t.Errorf("an embargo on an enemy: %s", got)
	}
	v.Treaties.Treaties = v.Treaties.Treaties[:1]
	treaty(v, "japan", 6, true, false, closeTrade(false, true, "songhai"))
	treaty(v, "japan", 7, false, false, closeTrade(false, true, "songhai"), coins(sender, 5))
	if got, _ := reply(t, brainOf(t), v, "japan"); got == "accept" {
		t.Error("it pays for the same embargo again")
	}

	brain, v = brainOf(t), courtOf("kongo", "kongo", "kongo")
	treaty(v, "france", 1, false, false, embassyTerm(), coins(sender, 20))
	if got, _ := reply(t, brain, v, "france"); got != "counter" {
		t.Fatalf("a dear embassy: %s", got)
	}
	if _, ok := brain.memory.favours["france"]; !ok {
		t.Error("it does not count what it offers to pay")
	}
}

// Nobody can say more than there is room for: what does not fit is said in the next round.
func TestTheRoomForCommands(t *testing.T) {
	brain, v := brainOf(t), courtOf("kongo", "kongo", "kongo", "japan")
	for i, n := range []string{"france", "japan", "songhai"} {
		for j := range uint32(2) {
			treaty(v, n, 10*uint32(i)+j, false, false, coins(sender, 50)) //nolint:gosec // Small.
		}
	}
	treaty(v, "atlantis", 1, false, false, coins(other, 50)) // It has no seat.
	treaty(v, "japan", 70, false, false, coins(other, 50))
	treaty(v, "japan", 71, false, false, cargo(other, "lumber", 40), coins(sender, 65))
	v.Warfare = &pb.Warfare{Wars: []*pb.War{{Aggressor: "atlantis", Defender: "france"}}}
	v.Vassalages = &pb.Vassalages{Vassals: []*pb.Vassal{{Nation: "songhai", Overlord: "france"}}}
	total := 0
	for range 7 {
		got := talk(t, brain, v)
		if len(got) > mostTalks {
			t.Errorf("%q", got)
		}
		total += len(got)
		v.Tick += ticksPerMinute
	}
	if total < 9 {
		t.Errorf("it said %d things", total)
	}
}
