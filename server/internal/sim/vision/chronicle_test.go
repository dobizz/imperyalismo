package vision

import (
	"cmp"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

const now = kernel.Tick(1000)

// tell returns what the journal of nation_a says after its view has changed.
func tell(v *Vision, old, after pages, acts ...orders.Act) journal {
	v.tick = now
	c := chronicle{v: v, s: &sight{}, own: "nation_a", old: &old, now: &after, acts: acts}
	c.annexations()
	c.write(nil)
	return c.s.journal
}

func wars(pairs ...string) *pb.Warfare {
	w := &pb.Warfare{}
	for pair := range slices.Chunk(pairs, 2) {
		w.Wars = append(w.Wars, &pb.War{Aggressor: "nation_" + pair[0], Defender: "nation_" + pair[1]})
	}
	return w
}

func provinces(list ...*pb.ProvinceEconomy) *pb.Economy {
	return &pb.Economy{Finances: &pb.Finances{Stage: pb.SolvencyStage_SOLVENCY_STAGE_SOLVENT}, Provinces: list}
}

func proposal(nation string, number uint32, own bool, lapse kernel.Tick, terms ...*pb.TreatyTerm) *pb.Treaty {
	t := &pb.Treaty{Nation: nation, Number: number, Proposed: own, LapseTick: uint32(lapse)} //nolint:gosec // Small.
	for _, term := range terms {
		t.Clauses = append(t.Clauses, &pb.TreatyClause{Term: term})
	}
	return t
}

func signed(nation string, number uint32) *pb.Treaty {
	return &pb.Treaty{Nation: nation, Number: number, Signed: true}
}

func treaties(list ...*pb.Treaty) *pb.Treaties { return &pb.Treaties{Treaties: list} }

func caused(nation string, cause pb.DiplomaticCause, points int32) *pb.Relation {
	return &pb.Relation{Nation: nation, Causes: []*pb.CausePoints{{Cause: cause, Points: points}}}
}

var (
	peaceTerm   = &pb.TreatyTerm{Term: &pb.TreatyTerm_Peace{Peace: &pb.TreatyPeace{}}}
	embassyTerm = &pb.TreatyTerm{Term: &pb.TreatyTerm_Embassy{Embassy: &pb.TreatyEmbassy{Hours: 3}}}
	refused     = pb.DiplomaticCause_DIPLOMATIC_CAUSE_CALL_REFUSED
	broken      = pb.DiplomaticCause_DIPLOMATIC_CAUSE_TREATY_BROKEN
)

func payTerm(hours uint32) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Payment{Payment: &pb.TreatyPayment{AfterHours: hours}}}
}

func techTerm(giver pb.TreatySide) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Technology{Technology: &pb.TreatyTechnology{Giver: giver, Technology: "sail"}}}
}

func vassals(pairs ...string) *pb.Vassalages {
	list := &pb.Vassalages{}
	for pair := range slices.Chunk(pairs, 2) {
		list.Vassals = append(list.Vassals, &pb.Vassal{Nation: "nation_" + pair[0], Overlord: "nation_" + pair[1]})
	}
	return list
}

func annexed(nation, by string) *pb.Vassalages {
	return &pb.Vassalages{Annexed: []*pb.AnnexedNation{{Nation: "nation_" + nation, By: "nation_" + by}}}
}

func rule(number uint32, outcome orders.Outcome) *pb.StandingRule {
	return &pb.StandingRule{
		Rule: number, On: true, Outcome: pb.RuleOutcome(outcome),
		Kind: &pb.StandingRule_Buy{Buy: &pb.TradeRule{Good: "grain"}},
	}
}

func rules(list ...*pb.StandingRule) *pb.StandingOrders { return &pb.StandingOrders{Rules: list} }

func conference(on string, money int64, parties ...string) *pb.PeaceConference {
	c := &pb.PeaceConference{Nation: "nation_" + on}
	for _, p := range parties {
		c.Parties = append(c.Parties, &pb.ConferenceParty{
			Nation: "nation_" + p, Money: money, Provinces: []*pb.ProvinceDemand{{Province: "home_a"}},
		})
	}
	return c
}

func talks(own, other, open uint32, list ...*pb.PeaceConference) *pb.PeaceTalks {
	return &pb.PeaceTalks{Points: []*pb.WarPoints{{Nation: "nation_b", Own: own, Other: other, OpenTick: open}}, Conferences: list}
}

// Every kind of change of a view, and what it says in the journal.
func TestWhatAJournalTells(t *testing.T) { //nolint:maintidx // A table.
	t.Parallel()
	v := start(worldtest.New(), ranges(1))
	home := func(change func(*pb.ProvinceEconomy)) *pb.Economy {
		p := &pb.ProvinceEconomy{Province: "home_a", Hunger: pb.HungerStage_HUNGER_STAGE_FED, Unrest: 10, Connection: pb.Connection_CONNECTION_CAPITAL}
		change(p)
		return provinces(p)
	}
	same := func(*pb.ProvinceEconomy) {}
	moved := func(p *pb.ProvinceEconomy) { p.Connection = pb.Connection_CONNECTION_LAND } // Its capital.
	siegeOfHome := []*pb.Siege{{Province: "home_a", Besieger: "nation_b"}}
	stage := func(s pb.SolvencyStage) *pb.Economy { return &pb.Economy{Finances: &pb.Finances{Stage: s}} }
	call := func(until uint32) *pb.Obligations {
		return &pb.Obligations{Calls: []*pb.CallToWar{
			{Nation: "nation_b", Enemy: "nation_c", Received: true, UntilTick: until},
			{Nation: "nation_d", Enemy: "nation_c", UntilTick: until}, // Our own call to another one.
		}}
	}
	notice := &pb.Obligations{Notices: []*pb.WarNotice{{Nation: "nation_b"}, {Nation: "nation_c", Given: true}}}
	minor := func(change func(*pb.MinorNation)) []*pb.MinorNation {
		m := &pb.MinorNation{Nation: "nation_d"}
		change(m)
		return []*pb.MinorNation{m}
	}
	fate := func(f pb.MinorFate) []*pb.MinorNation { return minor(func(m *pb.MinorNation) { m.Fate = f }) }
	free := minor(func(*pb.MinorNation) {})
	town := func(occupying bool) []*pb.Occupation {
		return []*pb.Occupation{{Province: "home_a", Nation: "nation_b", Occupying: occupying}}
	}
	loan := func(pays, defaulted bool) []*pb.Contract {
		return []*pb.Contract{{Nation: "nation_b", Loan: true, Pays: pays, Defaulted: defaulted}}
	}
	subsidy := func(pays bool, late uint32) []*pb.Contract {
		return []*pb.Contract{{Nation: "nation_b", Pays: pays, LateSinceTick: late}}
	}
	reports := func(list ...*pb.SpyReport) *pb.Espionage { return &pb.Espionage{Reports: list} }
	answered := orders.Act{Kind: orders.KindAnswerProposals, Rule: 4, Reply: orders.Agree, Other: 2, Number: 7}
	joined := orders.Act{Kind: orders.KindAnswerCalls, Rule: 5, Reply: orders.Agree, Other: 2, Enemy: 3}

	for _, tt := range []struct {
		name       string
		old, after pages
		acts       []orders.Act
		want       []About
	}{
		{name: "nothing"},
		{name: "a war on us", old: pages{warfare: wars("b", "c")}, after: pages{warfare: wars("b", "a", "b", "c")}, want: []About{{Kind: WarDeclared, Nation: "nation_b"}}},
		{name: "we are at war", after: pages{warfare: wars("a", "b")}, want: []About{{Kind: WarJoined, Enemy: "nation_b"}}},
		{
			name: "a rule joins a war", old: pages{obligations: call(1000)}, after: pages{warfare: wars("a", "c")}, acts: []orders.Act{joined},
			want: []About{{Kind: WarJoined, Nation: "nation_b", Enemy: "nation_c", Rule: 5}},
		},
		{name: "peace", old: pages{warfare: wars("a", "b")}, want: []About{{Kind: PeaceMade, Nation: "nation_b"}}},
		{name: "the enemy is gone", old: pages{warfare: wars("a", "d"), minors: free}, after: pages{minors: fate(pb.MinorFate_MINOR_FATE_GONE)}},
		{name: "a notice", after: pages{obligations: notice}, want: []About{{Kind: WarNotice, Nation: "nation_b"}}},
		{name: "a call", after: pages{obligations: call(2000)}, want: []About{{Kind: CallWaiting, Nation: "nation_b", Enemy: "nation_c"}}},
		{name: "a missed call", old: pages{obligations: call(1000)}, want: []About{{Kind: CallMissed, Nation: "nation_b", Enemy: "nation_c"}}},
		{name: "a call that ended early", old: pages{obligations: call(1001)}},

		{name: "the town falls", after: pages{occupations: town(false)}, want: []About{{Kind: TownLost, Province: "home_a", Nation: "nation_b"}}},
		{name: "we take a town", after: pages{occupations: town(true)}, want: []About{{Kind: TownTaken, Province: "home_a", Nation: "nation_b"}}},
		{name: "the town is ours again", old: pages{occupations: town(false), economy: home(same)}, after: pages{economy: home(same)}, want: []About{{Kind: TownBack, Province: "home_a", Nation: "nation_b"}}},
		{name: "we leave a town", old: pages{occupations: town(true)}, want: []About{{Kind: TownLeft, Province: "home_a", Nation: "nation_b"}}},
		{
			name: "the province is lost", old: pages{occupations: town(false), economy: home(func(p *pb.ProvinceEconomy) { p.Unrest = 60 })},
			after: pages{economy: provinces()}, want: []About{{Kind: ProvinceLost, Province: "home_a", Nation: "nation_b"}},
		},
		{
			name: "a province is ours", old: pages{occupations: town(true), economy: provinces()},
			after: pages{economy: home(func(p *pb.ProvinceEconomy) { p.Unrest = 60 })},
			want:  []About{{Kind: ProvinceGained, Province: "home_a"}, {Kind: Unrest, Province: "home_a"}},
		},
		{
			name: "hunger and unrest", old: pages{economy: home(same)},
			after: pages{economy: home(func(p *pb.ProvinceEconomy) { p.Hunger, p.Unrest = pb.HungerStage_HUNGER_STAGE_HUNGRY, highUnrest })},
			want:  []About{{Kind: Hunger, Province: "home_a"}, {Kind: Unrest, Province: "home_a"}},
		},
		{name: "insolvent", old: pages{economy: stage(pb.SolvencyStage_SOLVENCY_STAGE_IN_DEBT)}, after: pages{economy: stage(pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT)}, want: []About{{Kind: Insolvency}}},
		{name: "bankrupt", old: pages{economy: stage(pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT)}, after: pages{economy: stage(pb.SolvencyStage_SOLVENCY_STAGE_BANKRUPT)}, want: []About{{Kind: Bankruptcy}}},
		{
			name: "a siege of the capital", old: pages{economy: home(same)},
			after: pages{economy: home(same), sieges: []*pb.Siege{{Province: "home_a", Besieger: "nation_b"}, {Province: "home_b", Besieger: "nation_a"}}},
			want:  []About{{Kind: CapitalBesieged, Province: "home_a", Nation: "nation_b"}},
		},
		{
			name: "a siege goes on after the capital has moved away", old: pages{economy: home(same), sieges: siegeOfHome},
			after: pages{economy: home(moved), sieges: siegeOfHome},
			want:  []About{{Kind: TownBesieged, Province: "home_a", Nation: "nation_b"}},
		},
		{
			name: "a siege goes on after the capital has moved there", old: pages{economy: home(moved), sieges: siegeOfHome},
			after: pages{economy: home(same), sieges: siegeOfHome},
			want:  []About{{Kind: CapitalBesieged, Province: "home_a", Nation: "nation_b"}},
		},
		{name: "a siege goes on in another economy", old: pages{economy: home(same), sieges: siegeOfHome}, after: pages{economy: home(same), sieges: siegeOfHome}},
		{name: "a siege", after: pages{sieges: []*pb.Siege{{Province: "home_a", Besieger: "nation_b"}}}, want: []About{{Kind: TownBesieged, Province: "home_a", Nation: "nation_b"}}},

		{
			name: "work is done", old: pages{economy: home(func(p *pb.ProvinceEconomy) {
				p.Queue = []*pb.Construction{{Id: 1, Building: "farm"}, {Id: 2, Building: "mill"}}
				p.ArtisanTraining, p.MasterTraining, p.Artisans = &pb.Training{Workers: 10}, &pb.Training{Workers: 2}, 5
				p.Deposits = []*pb.ProvinceDeposit{{Good: "coal"}}
			})},
			after: pages{economy: home(func(p *pb.ProvinceEconomy) {
				p.Queue, p.Buildings = []*pb.Construction{{Id: 2, Building: "mill"}}, []*pb.Building{{Building: "farm"}}
				p.Artisans, p.Survey = 15, &pb.Survey{Finished: true}
				p.Deposits = []*pb.ProvinceDeposit{{Good: "coal"}, {Good: "gold", Underground: true}}
			})},
			want: []About{{Kind: BuildingFinished, Thing: "farm"}, {Kind: WorkersTrained, Topic: 1}, {Kind: SurveyFind, Province: "home_a", Thing: "gold"}},
		},
		{
			name: "work is cancelled", old: pages{economy: home(func(p *pb.ProvinceEconomy) {
				p.Queue, p.ArtisanTraining = []*pb.Construction{{Id: 1, Building: "farm"}}, &pb.Training{Workers: 10}
			})},
			after: pages{economy: home(same)},
		},
		{
			name: "a technology", old: pages{technology: &pb.Technology{Known: []string{"iron"}}},
			after: pages{technology: &pb.Technology{Known: []string{"iron", "sail"}}}, want: []About{{Kind: TechnologyLearned, Thing: "sail"}},
		},
		{
			name: "spies", old: pages{espionage: reports(&pb.SpyReport{Number: 3})},
			after: pages{espionage: reports(
				&pb.SpyReport{Number: 3},
				&pb.SpyReport{Number: 4, Outcome: pb.SpyOutcome_SPY_OUTCOME_CAUGHT, Nation: "nation_b", Province: "home_a"},
				&pb.SpyReport{Number: 5, Outcome: pb.SpyOutcome_SPY_OUTCOME_FAILURE, Mission: pb.SpyMission_SPY_MISSION_SCOUT, Nation: "nation_c", Captured: true},
			)},
			want: []About{{Kind: SpyCaught, Nation: "nation_b", Province: "home_a"}, {Kind: MissionDone, Nation: "nation_c", Topic: 1, Reason: 2}, {Kind: SpyLost, Nation: "nation_c"}},
		},
		{name: "we default", old: pages{contracts: loan(true, false)}, after: pages{contracts: loan(true, true)}, want: []About{{Kind: LoanDefault, Nation: "nation_b", Reason: OwnDebt}}},
		{name: "a debtor defaults", old: pages{contracts: loan(false, false)}, after: pages{contracts: loan(false, true)}, want: []About{{Kind: LoanDefault, Nation: "nation_b", Reason: OwedToUs}}},
		{name: "a late subsidy stops", old: pages{contracts: subsidy(false, 9)}, want: []About{{Kind: SubsidyStopped, Nation: "nation_b", Reason: OwedToUs}}},
		{name: "a subsidy is over", old: pages{contracts: subsidy(true, 0)}},

		{name: "a rule fails", old: pages{standing: rules(rule(4, orders.Done))}, after: pages{standing: rules(rule(4, orders.Reserved))}, want: []About{{Kind: RuleFailed, Rule: 4, Topic: 2, Thing: "grain", Reason: 3}}},
		{
			name: "rules act", after: pages{standing: rules(rule(4, orders.Done))},
			acts: []orders.Act{{Rule: 4, Kind: orders.KindBuy}, {Rule: 6, Kind: orders.KindAnswerCalls, Reply: orders.Refuse, Other: 2, Enemy: 3}},
			want: []About{{Kind: RuleActed, Rule: 4, Topic: 2, Thing: "grain"}, {Kind: RuleActed, Rule: 6, Topic: 9, Nation: "nation_b"}},
		},

		{name: "a subsidy for a minor nation stops", old: pages{minors: free}, after: pages{minors: minor(func(m *pb.MinorNation) { m.Unpaid = true })}, want: []About{{Kind: SubsidyStopped, Nation: "nation_d", Reason: OwnDebt}}},
		{name: "a minor nation joins us", old: pages{minors: free}, after: pages{minors: fate(pb.MinorFate_MINOR_FATE_JOINED_VIEWER)}, want: []About{{Kind: MinorJoined, Nation: "nation_d"}}},
		{name: "a minor nation joins another", old: pages{minors: free}, after: pages{minors: fate(pb.MinorFate_MINOR_FATE_JOINED_OTHER)}, want: []About{{Kind: MinorLost, Nation: "nation_d"}}},
		{name: "a minor nation that we hear of", old: pages{minors: []*pb.MinorNation{{Nation: "nation_c"}}}, after: pages{minors: fate(pb.MinorFate_MINOR_FATE_JOINED_OTHER)}},

		{name: "a conference on us", after: pages{peace: talks(1, 2, 0, conference("a", 1, "b"))}, want: []About{{Kind: ConferenceOpened}}},
		{name: "other demands", old: pages{peace: talks(1, 2, 0, conference("a", 1, "b"))}, after: pages{peace: talks(1, 2, 0, conference("a", 2, "b"))}, want: []About{{Kind: DemandsChanged}}},
		{name: "the same demands", old: pages{peace: talks(1, 2, 0, conference("a", 1, "b"))}, after: pages{peace: talks(1, 3, 0, conference("a", 1, "b"))}},
		{name: "it ends with peace", old: pages{peace: talks(1, 2, 0, conference("a", 1, "b"))}, want: []About{{Kind: ConferenceLost}}},
		{name: "we refuse", old: pages{warfare: wars("a", "b"), peace: talks(1, 2, 0, conference("a", 1, "b"))}, after: pages{warfare: wars("a", "b"), peace: talks(1, 2, 0)}},
		{name: "one that we can join", after: pages{peace: talks(2, 1, 0, conference("b", 1, "c"))}, want: []About{{Kind: ConferenceOpen, Nation: "nation_b"}}},
		{name: "one that we cannot join", after: pages{peace: talks(1, 2, 0, conference("b", 1, "c"))}},
		{name: "our conference brings peace", old: pages{peace: talks(2, 1, 0, conference("b", 1, "a"))}, want: []About{{Kind: ConferenceOver, Nation: "nation_b", Reason: OverWithPeace}}},
		{
			name: "peace without us", old: pages{warfare: wars("a", "b", "c", "b"), peace: talks(2, 1, 0, conference("b", 1, "c"))},
			after: pages{warfare: wars("a", "b"), peace: talks(2, 1, 0)}, want: []About{{Kind: ConferenceOver, Nation: "nation_b", Reason: OverWithoutUs}},
		},
		{
			name: "they refuse", old: pages{warfare: wars("a", "b"), peace: talks(2, 1, 5, conference("b", 1, "a"))},
			after: pages{warfare: wars("a", "b"), peace: talks(2, 1, 9)}, want: []About{{Kind: ConferenceOver, Nation: "nation_b", Reason: OverRefused}},
		},
		{
			name: "it lapses", old: pages{warfare: wars("a", "b"), peace: talks(2, 1, 5, conference("b", 1, "a"))},
			after: pages{warfare: wars("a", "b"), peace: talks(2, 1, 5)}, want: []About{{Kind: ConferenceOver, Nation: "nation_b", Reason: OverLapsed}},
		},

		{name: "a proposal", after: pages{treaties: treaties(proposal("nation_b", 1, false, 2000), proposal("nation_b", 2, false, 2000))}, want: []About{{Kind: ProposalWaiting, Nation: "nation_b"}}},
		{
			name: "a counter-proposal", old: pages{treaties: treaties(proposal("nation_b", 1, true, 2000, embassyTerm))},
			after: pages{treaties: treaties(proposal("nation_b", 2, false, 2000))}, want: []About{{Kind: ProposalWaiting, Nation: "nation_b", Reason: Counter}},
		},
		{name: "a missed proposal", old: pages{treaties: treaties(proposal("nation_b", 1, false, 1000))}, want: []About{{Kind: ProposalMissed, Nation: "nation_b"}}},
		{name: "we decline", old: pages{treaties: treaties(proposal("nation_b", 1, false, 1001))}},
		{name: "ours lapses", old: pages{treaties: treaties(proposal("nation_b", 1, true, 1000))}, want: []About{{Kind: ProposalLapsed, Nation: "nation_b"}}},
		{name: "ours is declined", old: pages{treaties: treaties(proposal("nation_b", 1, true, 1001, payTerm(0), embassyTerm))}, want: []About{{Kind: ProposalDeclined, Nation: "nation_b"}}},
		{name: "a later payment is declined", old: pages{treaties: treaties(proposal("nation_b", 1, true, 1001, payTerm(2)))}, want: []About{{Kind: ProposalDeclined, Nation: "nation_b"}}},
		{name: "a payment is closed", old: pages{treaties: treaties(proposal("nation_b", 1, true, 1001, payTerm(0)))}, want: []About{{Kind: ProposalClosed, Nation: "nation_b"}}},
		{
			name: "they make peace", old: pages{warfare: wars("b", "a"), treaties: treaties(proposal("nation_b", 1, true, 1001, peaceTerm))},
			want: []About{{Kind: PeaceMade, Nation: "nation_b"}, {Kind: TreatySigned, Nation: "nation_b"}},
		},
		{
			name: "they want no peace", old: pages{warfare: wars("b", "a"), treaties: treaties(proposal("nation_b", 1, true, 1001, peaceTerm))},
			after: pages{warfare: wars("b", "a")}, want: []About{{Kind: ProposalDeclined, Nation: "nation_b"}},
		},
		{
			name: "they teach us", old: pages{treaties: treaties(proposal("nation_b", 1, true, 1001, techTerm(pb.TreatySide_TREATY_SIDE_OTHER)))},
			after: pages{technology: &pb.Technology{Known: []string{"sail"}}}, want: []About{{Kind: TreatySigned, Nation: "nation_b"}},
		},
		{
			name: "they do not teach us", old: pages{treaties: treaties(proposal("nation_b", 1, true, 1001, techTerm(pb.TreatySide_TREATY_SIDE_OTHER)))},
			want: []About{{Kind: ProposalDeclined, Nation: "nation_b"}},
		},
		{
			name: "we would teach them", old: pages{treaties: treaties(proposal("nation_b", 1, true, 1001, techTerm(pb.TreatySide_TREATY_SIDE_SENDER)))},
			want: []About{{Kind: ProposalClosed, Nation: "nation_b"}},
		},
		{name: "ours is signed", old: pages{treaties: treaties(proposal("nation_b", 1, true, 2000))}, after: pages{treaties: treaties(signed("nation_b", 1))}, want: []About{{Kind: TreatySigned, Nation: "nation_b"}}},
		{
			name: "a rule signs", old: pages{treaties: treaties(proposal("nation_b", 7, false, 2000))}, after: pages{treaties: treaties(signed("nation_b", 7))},
			acts: []orders.Act{answered}, want: []About{{Kind: TreatySigned, Nation: "nation_b", Rule: 4}},
		},
		{name: "a treaty ends", old: pages{treaties: treaties(signed("nation_b", 1))}, want: []About{{Kind: TreatyEnded, Nation: "nation_b"}}},
		{
			name: "a war ends a treaty", old: pages{treaties: treaties(signed("nation_b", 1), proposal("nation_b", 2, true, 9))},
			after: pages{warfare: wars("b", "a")}, want: []About{{Kind: WarDeclared, Nation: "nation_b"}},
		},
		{
			name: "they break a treaty", old: pages{treaties: treaties(signed("nation_b", 1)), relations: []*pb.Relation{caused("nation_b", broken, 0)}},
			after: pages{relations: []*pb.Relation{caused("nation_b", broken, -5)}}, want: []About{{Kind: TreatyBroken, Nation: "nation_b"}},
		},
		{
			name: "we break a treaty", old: pages{treaties: treaties(signed("nation_b", 1)), relations: []*pb.Relation{{Nation: "nation_a"}, caused("nation_b", broken, 0)}},
			after: pages{relations: []*pb.Relation{{Nation: "nation_a", ReputationCauses: []*pb.CausePoints{{Cause: broken, Points: -3}}}, caused("nation_b", broken, -5)}},
			want:  []About{{Kind: TreatyEnded, Nation: "nation_b"}},
		},
		{name: "the relation drifts", old: pages{relations: []*pb.Relation{caused("nation_b", broken, -5)}}, after: pages{relations: []*pb.Relation{caused("nation_b", broken, -4), caused("nation_c", broken, 0)}}},

		{name: "we are a vassal", after: pages{vassalages: vassals("a", "b")}, want: []About{{Kind: BecameVassal, Nation: "nation_b"}}},
		{name: "we have a vassal", after: pages{vassalages: vassals("b", "a", "c", "d")}, want: []About{{Kind: VassalGained, Nation: "nation_b"}}},
		{name: "we are free", old: pages{vassalages: vassals("a", "b")}, want: []About{{Kind: OverlordLost, Nation: "nation_b", Reason: Released}}},
		{
			name: "nobody protects us", old: pages{vassalages: vassals("a", "b"), relations: []*pb.Relation{caused("nation_b", refused, 0)}},
			after: pages{relations: []*pb.Relation{caused("nation_b", refused, -9)}}, want: []About{{Kind: OverlordLost, Nation: "nation_b", Reason: Unprotected}},
		},
		{name: "a vassal is free", old: pages{vassalages: vassals("b", "a", "c", "d")}, after: pages{vassalages: vassals("c", "d")}, want: []About{{Kind: VassalLost, Nation: "nation_b", Reason: Released}}},
		{
			name: "a vassal breaks away", old: pages{vassalages: vassals("b", "a"), relations: []*pb.Relation{caused("nation_b", broken, 0)}},
			after: pages{relations: []*pb.Relation{caused("nation_b", broken, -9)}}, want: []About{{Kind: VassalLost, Nation: "nation_b", Reason: BrokeAway}},
		},
		{
			name: "we did not protect a vassal", old: pages{vassalages: vassals("b", "a"), relations: []*pb.Relation{caused("nation_b", refused, 0)}},
			after: pages{relations: []*pb.Relation{caused("nation_b", refused, -9)}}, want: []About{{Kind: VassalLost, Nation: "nation_b", Reason: Unprotected}},
		},
		{name: "we annex", old: pages{vassalages: vassals("b", "a")}, after: pages{vassalages: annexed("b", "a")}, want: []About{{Kind: NationAnnexed, Nation: "nation_b"}}},
		{name: "a third nation is annexed", after: pages{vassalages: annexed("b", "c")}, want: []About{{Kind: ThirdAnnexed, Nation: "nation_b", Enemy: "nation_c"}}},
		{name: "a vote", old: congress(""), after: congress("on b"), want: []About{{Kind: CongressVote, Nation: "nation_b", Enemy: "nation_c", Topic: 1}}},
		{name: "a vote on us", old: congress(""), after: congress("on a"), want: []About{{Kind: CongressAccused, Nation: "nation_a", Enemy: "nation_c", Topic: 1}}},
		{name: "we voted before", old: congress("voted on b"), after: congress("voted on b")},
		{
			name: "a result", old: congress("on b"), after: congress("b"),
			want: []About{{Kind: CongressDecided, Nation: "nation_b", Enemy: "nation_c", Topic: 1, Reason: uint8(diplomacy.Adopted)}},
		},
		{
			name: "a result against us", old: congress("on a"), after: congress("a"),
			want: []About{{Kind: CongressAgainst, Nation: "nation_a", Enemy: "nation_c", Topic: 1, Reason: uint8(diplomacy.Adopted)}},
		},
		{name: "the end of an embargo on us", old: congress("a"), after: congress("lifted a"), want: []About{{Kind: CongressEmbargoOver}}},
		{name: "a blockade", after: blockaded("home_a", "b"), want: []About{{Kind: PortBlockaded, Nation: "nation_b", Province: "home_a"}}},
		{name: "our own blockade", after: blockaded("home_b", "a")},
		{name: "a second blockader", old: blockaded("home_a", "b"), after: blockaded("home_a", "b", "c"), want: []About{{Kind: PortBlockaded, Nation: "nation_c", Province: "home_a"}}},
		{
			name: "raids", old: raided(&pb.Raid{Number: 1, Good: "grain", Lost: true}),
			after: raided(
				&pb.Raid{Number: 1, Good: "grain", Lost: true}, &pb.Raid{Number: 2, Good: "wool", Lost: true},
				&pb.Raid{Number: 3, Good: "wool", Lost: true, Raider: "nation_c"}, &pb.Raid{Number: 4, Good: "coal"},
			),
			want: []About{{Kind: CargoLost, Thing: "wool"}, {Kind: CargoLost, Thing: "wool", Nation: "nation_c"}, {Kind: CargoCaptured, Thing: "coal"}},
		},
		{name: "the end of an embargo on another", old: congress("b"), after: congress("lifted b")},
		{
			name: "a historical event asks", after: history(5, "", "e"),
			want: []About{{Kind: HistoryQuestion, Thing: "e"}},
		},
		{
			name: "the answer to a historical event", old: history(5, "", "e"), after: history(5, "second"),
			want: []About{{Kind: HistoryDecided, Thing: "e", Topic: 2, Reason: ChosenByUs}},
		},
		{
			name: "no answer to a historical event", old: history(5, "", "e"), after: history(5, "by default"),
			want: []About{{Kind: HistoryDecided, Thing: "e", Topic: 1, Reason: ByDefault}},
		},
		{name: "a historical event that asks no more, because the other nation is gone", old: history(5, "", "e"), after: history(5, "")},
		{name: "a historical event", after: history(5, ""), want: []About{{Kind: HistoryHappened, Thing: "e"}}},
		{name: "the same historical event", old: history(5, ""), after: history(5, "")},
		{name: "a historical event once more", old: history(5, ""), after: history(9, ""), want: []About{{Kind: HistoryHappened, Thing: "e"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v := *v // The tick is its own.
			var got []About
			for _, e := range tell(&v, tt.old, tt.after, tt.acts...) {
				got = append(got, e.About)
				if e.last().To != now || e.Going != e.Kind.Lasts() {
					t.Errorf("the entry is %+v", e)
				}
			}
			order := func(a, b About) int { return cmp.Or(int(a.Kind)-int(b.Kind), cmp.Compare(a.Nation, b.Nation)) }
			slices.SortFunc(got, order)
			slices.SortFunc(tt.want, order)
			if !slices.Equal(got, tt.want) {
				t.Errorf("the journal is\n%+v, want\n%+v", got, tt.want)
			}
		})
	}
}

// history returns a page with event "e", what was chosen in it, and the events that wait for an answer.
func history(tick uint32, choice string, open ...string) pages {
	e := &pb.HistoricalEvent{Event: "e", Tick: tick, Choice: choice}
	if choice == "by default" {
		e.Choice, e.ByDefault = "first", true
	}
	view := &pb.HistoricalEvents{Happened: []*pb.HistoricalEvent{e}}
	for _, key := range open {
		view.Questions = append(view.Questions, &pb.EventQuestion{Event: key, Choices: []string{"first", "second"}, DefaultChoice: "first"})
	}
	return pages{events: view}
}

func blockaded(province string, by ...string) pages {
	list := &pb.Blockades{}
	for _, nation := range by {
		list.Blockades = append(list.Blockades, &pb.Blockade{Province: province, Blockader: "nation_" + nation})
	}
	return pages{blockades: list}
}

func raided(raids ...*pb.Raid) pages { return pages{market: &pb.Market{Raids: raids}} }

// congress returns a page with a resolution of nation C: "on b" is a vote on nation B, in which we have not voted yet unless
// it is "voted on b", "b" is an embargo on it that is in force, and "lifted b" one that no longer is.
func congress(what string) pages {
	c := &pb.Congress{}
	if what == "" {
		return pages{congress: c}
	}
	nation := "nation_" + what[len(what)-1:]
	r := &pb.Resolution{Kind: pb.ResolutionKind_RESOLUTION_KIND_EMBARGO, Proposer: "nation_c", Nation: nation}
	if strings.Contains(what, "on ") {
		c.Motion, c.MayVote = r, nation != "nation_a"
		if strings.HasPrefix(what, "voted") {
			c.Favour = proto.Bool(true)
		}
		return pages{congress: c}
	}
	c.Last = &pb.ResolutionResult{Resolution: r, Verdict: pb.ResolutionVerdict_RESOLUTION_VERDICT_ADOPTED, Tick: 7}
	if !strings.HasPrefix(what, "lifted") {
		c.InForce = r
	}
	return pages{congress: c}
}

// What lasts ends in the journal once the view does not show it any more.
func TestWhatIsOver(t *testing.T) {
	t.Parallel()
	v := start(worldtest.New(), ranges(1))
	bad := pages{
		economy: &pb.Economy{Finances: &pb.Finances{Stage: pb.SolvencyStage_SOLVENCY_STAGE_BANKRUPT}, Provinces: []*pb.ProvinceEconomy{
			{Province: "home_a", Hunger: pb.HungerStage_HUNGER_STAGE_STARVING, Unrest: 90},
		}},
		sieges:      []*pb.Siege{{Province: "home_a", Besieger: "nation_b"}},
		blockades:   blockaded("home_a", "b").blockades,
		standing:    rules(rule(1, orders.Reserved), rule(2, orders.NoStock)),
		treaties:    treaties(proposal("nation_b", 1, false, 9000)),
		obligations: &pb.Obligations{Calls: []*pb.CallToWar{{Nation: "nation_b", Enemy: "nation_c", Received: true, UntilTick: 9000}}},
	}
	calm := pages{economy: provinces(&pb.ProvinceEconomy{Province: "home_a"}), standing: rules(rule(1, orders.Done), rule(2, orders.NoStock))}
	s := &sight{}
	v.tick = now
	step := func(old, after pages) {
		c := chronicle{v: v, s: s, own: "nation_a", old: &old, now: &after}
		c.write(nil)
		v.tick += 50
	}
	step(calm, bad)
	if len(s.journal) != 8 { // Rule 2 failed before, so it began in no update.
		t.Fatalf("the journal is %+v", s.journal)
	}
	step(bad, calm)
	if len(s.journal) != 6 {
		t.Fatalf("the journal is %+v", s.journal)
	}
	for _, e := range s.journal {
		if e.Going || e.last().Amount != 50 {
			t.Errorf("not over: %+v", e)
		}
	}
}

// Rules of all kinds have their number and what they are about.
func TestRulesInAJournal(t *testing.T) {
	t.Parallel()
	place := &pb.UnitScope{Units: &pb.UnitScope_Province{Province: "home_a"}}
	for kind, r := range map[orders.Kind]*pb.StandingRule{
		orders.KindTrainWorkers:    {Kind: &pb.StandingRule_TrainWorkers{TrainWorkers: &pb.TrainWorkersRule{Province: "home_a"}}},
		orders.KindBuy:             {Kind: &pb.StandingRule_Buy{Buy: &pb.TradeRule{Good: "grain"}}},
		orders.KindSell:            {Kind: &pb.StandingRule_Sell{Sell: &pb.TradeRule{Good: "grain"}}},
		orders.KindBuild:           {Kind: &pb.StandingRule_Build{Build: &pb.BuildRule{Province: "home_a"}}},
		orders.KindRecruit:         {Kind: &pb.StandingRule_Recruit{Recruit: &pb.RecruitRule{Unit: "grain", Place: &pb.RecruitRule_Province{Province: "home_a"}}}},
		orders.KindStance:          {Kind: &pb.StandingRule_Stance{Stance: &pb.StanceRule{Scope: place}}},
		orders.KindFallBack:        {Kind: &pb.StandingRule_FallBack{FallBack: &pb.FallBackRule{Scope: place}}},
		orders.KindAnswerProposals: {Kind: &pb.StandingRule_AnswerProposals{}},
		orders.KindAnswerCalls:     {Kind: &pb.StandingRule_AnswerCalls{}},
	} {
		r.Rule = 9
		about := aboutRule(r)
		named := about.Province == "home_a" || about.Thing == "grain"
		if about.Rule != 9 || about.Topic != uint8(kind) || named == (kind >= orders.KindAnswerProposals) {
			t.Errorf("kind %d: %+v", kind, about)
		}
	}
}

// fakeNews hands over what a test sets, once.
type fakeNews struct {
	acts    []orders.Act
	deals   []trade.Deal
	ended   []military.Ended
	strikes []military.Strike
}

func (f *fakeNews) Acts() []orders.Act         { return take(&f.acts) }
func (f *fakeNews) Deals() []trade.Deal        { return take(&f.deals) }
func (f *fakeNews) Ended() []military.Ended    { return take(&f.ended) }
func (f *fakeNews) Strikes() []military.Strike { return take(&f.strikes) }

func take[T any](list *[]T) []T {
	taken := *list
	*list = nil
	return taken
}

// Units, trades and an annexation in the updates of a real world.
func TestJournalsInUpdates(t *testing.T) {
	m := newMarket(t)
	news, book, fights := &fakeNews{}, &fakeVassals{}, &fakeWars{wars: []diplomacy.War{{Aggressor: 1, Defender: 2}}}
	m.v.books.News, m.v.books.Vassals, m.v.books.Wars = news, book, fights
	short := &supplies{}
	m.v.books.Supplies = short
	next := func() {
		t.Helper()
		m.v.Update(m.v.tick + 1)
	}
	kinds := func(nation world.NationID, want ...About) {
		t.Helper()
		var got []About
		for _, e := range m.v.Journal(nation) {
			got = append(got, e.About)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("nation %d has\n%+v, want\n%+v", nation, got, want)
		}
		m.v.nations[nation].journal = nil
	}
	home := m.own(1)[0]
	town, _ := m.w.Town(home.Town)
	near := func(kind EntryKind) About { return About{Kind: kind, Province: home.Key} }
	next()
	kinds(1, About{Kind: WarJoined, Enemy: m.v.nationKey(2)})
	m.v.nations[2].journal = nil

	lancers := func(owner world.NationID) world.UnitID {
		t.Helper()
		id, err := m.w.AddUnit(owner, "lancers", town.Hex)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ids := []world.UnitID{lancers(1), lancers(1), lancers(1), lancers(1)}
	foe := lancers(2)
	next()
	if j := m.v.Journal(1); len(j) != 1 || sum(j[0]) != 4 {
		t.Errorf("new units: %+v", j)
	}
	kinds(1, About{Kind: UnitsRaised, Thing: "lancers"})

	if err := m.w.SetStrength(ids[0], 1); err != nil {
		t.Fatal(err)
	}
	removeUnit(t, m.w, ids[1])
	news.ended = []military.Ended{{Unit: ids[1], Why: military.Disbanded}}
	news.deals = []trade.Deal{{Nation: 1, Bought: true, Good: "grain", Quantity: 5}, {Nation: 2, Good: "grain", Quantity: 5}}
	next()
	kinds(1, About{Kind: GoodsBought, Thing: "grain"}, near(UnitsAttacked))
	kinds(2, About{Kind: UnitsRaised, Thing: "lancers"}, About{Kind: GoodsSold, Thing: "grain"})

	removeUnit(t, m.w, ids[2])
	next()
	if j := m.v.Journal(1); len(j) != 1 || j[0].Place != indexOf(town.Hex)+1 {
		t.Errorf("a lost unit: %+v", j)
	}
	kinds(1, near(UnitsLost))

	// One that starves was hit only if there is an enemy next to it.
	*short = supplies{{Unit: ids[3], Stage: world.StarvingUnit}}
	if err := m.w.SetStrength(ids[3], 500); err != nil {
		t.Fatal(err)
	}
	next()
	kinds(1, near(UnitsAttacked))
	removeUnit(t, m.w, foe)
	if err := m.w.SetStrength(ids[3], 400); err != nil {
		t.Fatal(err)
	}
	next()
	kinds(1)

	// After an annexation there is nothing more to tell.
	if err := m.w.SetUnitOwner(ids[0], 3); err != nil {
		t.Fatal(err)
	}
	book.annexed = []diplomacy.Annexed{{Nation: 1, By: 3}}
	book.revision++
	news.acts = []orders.Act{{Nation: 1, Rule: 2, Kind: orders.KindBuy}}
	next()
	removeUnit(t, m.w, ids[3])
	news.deals = []trade.Deal{{Nation: 1, Good: "grain", Quantity: 5}}
	next()
	kinds(1, About{Kind: WasAnnexed, Nation: m.v.nationKey(3)})
	kinds(3, About{Kind: NationAnnexed, Nation: m.v.nationKey(1)})
}

// A siege that goes on while the capital moves away is no siege of the capital any more, and ends as one of a town.
func TestSiegeWhileTheCapitalMoves(t *testing.T) {
	t.Parallel()
	v := start(worldtest.New(), ranges(1))
	view := func(connection pb.Connection, besiegers ...string) pages {
		p := pages{economy: provinces(&pb.ProvinceEconomy{Province: "home_a", Hunger: pb.HungerStage_HUNGER_STAGE_FED, Connection: connection})}
		for _, nation := range besiegers {
			p.sieges = append(p.sieges, &pb.Siege{Province: "home_a", Besieger: nation})
		}
		return p
	}
	s := &sight{}
	v.tick = now
	step := func(old, after pages) {
		c := chronicle{v: v, s: s, own: "nation_a", old: &old, now: &after}
		c.write(nil)
		v.tick += 50
	}
	const capital, land = pb.Connection_CONNECTION_CAPITAL, pb.Connection_CONNECTION_LAND
	step(view(capital), view(capital, "nation_b"))
	step(view(capital, "nation_b"), view(land, "nation_b"))
	step(view(land, "nation_b"), view(land))
	for _, kind := range []EntryKind{CapitalBesieged, TownBesieged} {
		at := slices.IndexFunc(s.journal, func(e Entry) bool { return e.Kind == kind })
		if at < 0 || s.journal[at].Going || s.journal[at].last().Amount != 50 {
			t.Errorf("kind %d: %+v", kind, s.journal)
		}
	}
	if len(s.journal) != 2 {
		t.Errorf("the journal is %+v", s.journal)
	}
}
