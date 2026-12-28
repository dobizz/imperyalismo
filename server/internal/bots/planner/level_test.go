package planner

import (
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// orders returns all that a brain of a level says about a view, with one number of the level changed.
func orders(t *testing.T, v *pb.ViewSnapshot, change func(*bots.Level)) []string {
	t.Helper()
	brain := brainOf(t)
	change(&brain.rules.level)
	for range shortThought { // Some things it thinks about first.
		if v.GetCongress() != nil {
			brain.Decide(t.Context(), bots.Turn{View: v})
			v.Tick += ticksPerMinute
		}
	}
	list := []string{}
	for _, c := range brain.Decide(t.Context(), bots.Turn{View: v}) {
		text := sayWar(c)
		if text == "" {
			text = sayTalk(c)
		}
		if s := c.GetSendSpy(); s != nil {
			text = strings.TrimSpace(strings.Join([]string{"spy", strings.TrimPrefix(s.GetMission().String(), "SPY_MISSION_"), s.GetNation(), s.GetTechnology()}, " "))
		} else if c.GetRecruitSpy() != nil {
			text = "recruit a spy"
		}
		if text == "" {
			text = say(c)
		}
		list = append(list, text)
	}
	return list
}

// Each number of a level decides about an order that the same nation gives with one value and not with the other.
func TestWhatTheNumbersOfALevelChange(t *testing.T) {
	grown := func() *pb.ViewSnapshot { // There is no room left for buildings.
		v := calm()
		for _, p := range v.Economy.Provinces {
			p.FreeSlots = 0
		}
		return v
	}
	weakJapan := func(owners ...string) *pb.ViewSnapshot {
		v := courtOf(owners...)
		v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
		v.Embassies = []*pb.Embassy{{Nation: "japan", Soldiers: 2}}
		add(v, "kongo", "pikemen", 9, 0, 0)
		return v
	}
	for name, c := range map[string]struct {
		view     *pb.ViewSnapshot
		order    string
		yes, not func(*bots.Level)
	}{
		"research that pays late": {func() *pb.ViewSnapshot {
			v := calm()
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("highland_plough_farming", 700, 20)}
			return v
		}(), "research highland_plough_farming", func(l *bots.Level) { l.ResearchPayback = 720 }, func(l *bots.Level) { l.ResearchPayback = 1 }},
		"a second survey": {func() *pb.ViewSnapshot {
			v := calm()
			v.Economy.Provinces[2].Survey = nil
			return v
		}(), "survey c", func(l *bots.Level) { l.Surveys = 9 }, func(l *bots.Level) { l.Surveys = 3 }},
		"food for more hours": {func() *pb.ViewSnapshot {
			v := calm()
			stock(v, "grain", 20*60*10)
			v.Market.Partners = []*pb.TradePartner{{Nation: "japan"}}
			return v
		}(), "sell ", func(l *bots.Level) { l.Granary = 8 }, func(l *bots.Level) { l.Granary = 12 }},
		"luxuries for artisans": {func() *pb.ViewSnapshot {
			v := grown()
			v.Market.Partners = []*pb.TradePartner{{Nation: "japan"}}
			for _, p := range v.Economy.Provinces {
				p.Laborers *= 5
			}
			return v
		}(), " tea at ", func(l *bots.Level) { l.Luxuries = 24 }, func(l *bots.Level) { l.Luxuries = 0 }},
		"artisans for luxuries": {func() *pb.ViewSnapshot {
			v := grown()
			stock(v, "tea", 5000)
			return v
		}(), "train ", func(l *bots.Level) { l.Luxuries = 24 }, func(l *bots.Level) { l.Luxuries = 0 }},
		"an army at peace": {realm("kongo", "kongo", "kongo", "kongo"), "recruit ", func(l *bots.Level) { l.ArmyPeace = 4 }, func(l *bots.Level) { l.ArmyPeace = 2 }},
		"an army against a rival": {func() *pb.ViewSnapshot {
			v := realm("kongo", "kongo", "kongo", "kongo", "japan")
			v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
			add(v, "kongo", "pikemen", 1, 0, 0)
			return v
		}(), "recruit ", func(l *bots.Level) { l.ArmyCause = 8 }, func(l *bots.Level) { l.ArmyCause = 5 }},
		"an army once the land is full": {func() *pb.ViewSnapshot {
			v := realm("kongo", "kongo", "kongo", "kongo")
			for _, p := range v.Economy.Provinces {
				p.FreeSlots = 0
			}
			add(v, "kongo", "pikemen", 1, 0, 0)
			return v
		}(), "recruit ", func(l *bots.Level) { l.ArmyFull = 16 }, func(l *bots.Level) { l.ArmyFull = 0 }},
		"a post at the border": {func() *pb.ViewSnapshot {
			v := realm("kongo", "kongo", "kongo", "japan")
			add(v, "kongo", "pikemen", 2, 0, 0)
			return v
		}(), "move [2] to p2", func(l *bots.Level) { l.Garrisons = nearOthers }, func(l *bots.Level) { l.Garrisons = capitalOnly }},
		"a post inland": {func() *pb.ViewSnapshot {
			v := realm("kongo", "kongo")
			add(v, "kongo", "pikemen", 2, 0, 0)
			return v
		}(), "move [2] to p1", func(l *bots.Level) { l.Garrisons = everyTown }, func(l *bots.Level) { l.Garrisons = nearOthers }},
		"a war without a cause": {func() *pb.ViewSnapshot {
			v := weakJapan("kongo", "japan*")
			v.Warfare = nil
			return v
		}(), "declare war on japan", func(l *bots.Level) { l.WarCause, l.WarName = 0, 65 }, func(l *bots.Level) { l.WarCause = 1 }},
		"the odds of a war": {
			weakJapan("kongo", "japan*"), "declare war on japan",
			func(l *bots.Level) { l.WarOdds = 200 }, func(l *bots.Level) { l.WarOdds = 1000 },
		},
		"money for a war": {
			weakJapan("kongo", "japan*"), "declare war on japan",
			func(l *bots.Level) { l.WarChest = 900 }, func(l *bots.Level) { l.WarChest = 901 },
		},
		"a second front": {func() *pb.ViewSnapshot {
			v := realm("kongo", "japan*", "kongo", "japan*")
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 5, 0, 0)
			add(v, "kongo", "pikemen", 5, 2, 0)
			return v
		}(), "to p3", func(l *bots.Level) { l.Fronts = 2 }, func(l *bots.Level) { l.Fronts = 1 }},
		"an embassy far away": {func() *pb.ViewSnapshot {
			v := courtOf("kongo", "", "", "", "", "japan")
			for _, n := range []string{"france", "songhai"} {
				embassyWith(v, n, 3, 3, 100, 50)
			}
			return v
		}(), "propose to japan", func(l *bots.Level) { l.Embassies = bots.Everywhere }, func(l *bots.Level) { l.Embassies = 5 }},
		"many proposals": {func() *pb.ViewSnapshot {
			v := courtOf("kongo", "japan", "france")
			treaty(v, "songhai", 1, false, true, embassyTerm())
			return v
		}(), "propose to ", func(l *bots.Level) { l.Proposals = 2 }, func(l *bots.Level) { l.Proposals = 1 }},
		"a minor nation to court": {func() *pb.ViewSnapshot {
			v := courtOf("kongo", "kongo", "kongo", "brunei")
			setMoney(v, 9000)
			v.Economy.Governance.Capacity = 200
			minorOf(v, 0, 0, pb.SuitorRank_SUITOR_RANK_EQUAL)
			return v
		}(), "pay brunei ", func(l *bots.Level) { l.Courts = 1 }, func(l *bots.Level) { l.Courts = 0 }},
		"a resolution against somebody it does not mind": {func() *pb.ViewSnapshot {
			v := courtOf("kongo", "kongo", "kongo")
			relate(v, "songhai", -10, 70)
			congressOf(v)
			return v
		}(), "resolve 3 on songhai", func(l *bots.Level) { l.CongressLike = 0 }, func(l *bots.Level) { l.CongressLike = -11 }},
		"a small stock for sale": {func() *pb.ViewSnapshot {
			v := calm()
			stock(v, "wool", 45)
			v.Market.Partners = []*pb.TradePartner{{Nation: "japan"}}
			return v
		}(), "sell 25 wool", func(l *bots.Level) { l.Stock = 20 }, func(l *bots.Level) { l.Stock = 40 }},
		"a lower price": {func() *pb.ViewSnapshot {
			v := calm()
			stock(v, "wool", 100)
			v.Market.Partners = []*pb.TradePartner{{Nation: "japan"}}
			v.Market.Prices = []*pb.MarketPrice{{Good: "wool", Quantity: unit, Price: 500}}
			return v
		}(), "wool at 450", func(l *bots.Level) { l.Ask = 90 }, func(l *bots.Level) { l.Ask = 100 }},
		"a technology that earns nothing": {func() *pb.ViewSnapshot {
			v := calm()
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("furusiyya", 100, 10)}
			return v
		}(), "research furusiyya", func(l *bots.Level) { l.Curiosity = 100 }, func(l *bots.Level) { l.Curiosity = 0 }},
		"a pact with a weaker neighbour": {func() *pb.ViewSnapshot {
			v := courtOf("kongo", "kongo", "kongo", "japan")
			embassyWith(v, "japan", 2, 2, 100, 50)
			return v
		}(), "propose to japan", func(l *bots.Level) { l.PactMight = 20 }, func(l *bots.Level) { l.PactMight = 100 }},
		"a spy": {spies(calm(), 0), "recruit a spy", func(l *bots.Level) { l.Spies = 1 }, func(l *bots.Level) { l.Spies = 0 }},
	} {
		t.Run(name, func(t *testing.T) {
			with, without := orders(t, c.view, c.yes), orders(t, c.view, c.not)
			has := func(s string) bool { return strings.Contains(s, c.order) }
			if !slices.ContainsFunc(with, has) || slices.ContainsFunc(without, has) {
				t.Errorf("%q must be only in the first of\n%q\n%q", c.order, with, without)
			}
		})
	}
}

func TestWarsWithoutACauseNeedAGoodName(t *testing.T) {
	declares := func(change func(v *pb.ViewSnapshot)) bool {
		v := courtOf("kongo", "japan*")
		v.Embassies = []*pb.Embassy{{Nation: "japan", Soldiers: 2}}
		add(v, "kongo", "pikemen", 9, 0, 0)
		change(v)
		return slices.Contains(orders(t, v, func(l *bots.Level) { l.WarCause, l.WarName = 0, 65 }), "declare war on japan")
	}
	for name, c := range map[string]struct {
		change func(v *pb.ViewSnapshot)
		want   bool
	}{
		"good":              {func(v *pb.ViewSnapshot) { relate(v, "kongo", 0, 65) }, true},
		"bad":               {func(v *pb.ViewSnapshot) { relate(v, "kongo", 0, 64) }, false},
		"bad, with a cause": {func(v *pb.ViewSnapshot) { relate(v, "kongo", 0, 0); v.Warfare = &pb.Warfare{Causes: []string{"japan"}} }, true},
		"a pact":            {func(v *pb.ViewSnapshot) { bound(v, "japan", pb.PactKind_PACT_KIND_NON_AGGRESSION) }, false},
		"a vassal":          {func(v *pb.ViewSnapshot) { protects(v, "france", "kongo", 0) }, false},
	} {
		if got := declares(c.change); got != c.want {
			t.Errorf("%s: it declares war: %v", name, got)
		}
	}
}

// spies gives a rich nation some spies who do nothing yet.
func spies(v *pb.ViewSnapshot, count uint32) *pb.ViewSnapshot {
	setMoney(v, 90000)
	v.Espionage = &pb.Espionage{MostSpies: 4, RecruitPrice: 200 * unit, Missions: []*pb.SpyMissionTerms{
		{Mission: pb.SpyMission_SPY_MISSION_STEAL_TECHNOLOGY, Price: 150 * unit},
	}}
	for id := range count {
		v.Espionage.Spies = append(v.Espionage.Spies, &pb.Spy{Id: id + 1, Chances: []*pb.SpyChance{
			{Mission: pb.SpyMission_SPY_MISSION_SCOUT, SuccessPercent: 60},
			{Mission: pb.SpyMission_SPY_MISSION_STEAL_TECHNOLOGY, SuccessPercent: 35},
		}})
	}
	return v
}

func TestSpies(t *testing.T) {
	secret := func(key string, discount uint32) *pb.UnknownTechnology {
		return &pb.UnknownTechnology{Technology: key, Money: 90000 * unit, DiscountPercent: discount}
	}
	rich := func(count uint32, unknown ...*pb.UnknownTechnology) *pb.ViewSnapshot {
		v := spies(calm(), count)
		v.Technology.Unknown = unknown
		v.Relations = []*pb.Relation{{Nation: "france", Relation: 5}, {Nation: "japan", Relation: -5}, {Nation: "kongo"}, {Nation: "venice", Relation: 9}}
		return v
	}
	plough := secret("highland_plough_farming", 10)
	found := func(nation string, outcome pb.SpyOutcome) *pb.SpyReport {
		return &pb.SpyReport{Nation: nation, Technology: "highland_plough_farming", Outcome: outcome}
	}
	const nothing = pb.SpyOutcome_SPY_OUTCOME_FOUND_NOTHING
	for name, c := range map[string]struct {
		view   *pb.ViewSnapshot
		change func(v *pb.ViewSnapshot)
		want   []string
	}{
		"what others know":                           {rich(1, plough), func(*pb.ViewSnapshot) {}, []string{"spy STEAL_TECHNOLOGY japan highland_plough_farming"}},
		"nobody near knows it, so it watches others": {rich(1, secret("highland_plough_farming", 0)), func(*pb.ViewSnapshot) {}, []string{"spy COUNTER_SPY"}},
		"each spy for something else": {rich(3, plough, secret("double_entry_banking", 10)), func(*pb.ViewSnapshot) {}, []string{
			"spy STEAL_TECHNOLOGY japan highland_plough_farming", "spy STEAL_TECHNOLOGY venice double_entry_banking", "spy COUNTER_SPY",
		}},
		"it is being stolen already": {rich(2, plough), func(v *pb.ViewSnapshot) {
			v.Espionage.Spies[0].Mission, v.Espionage.Spies[0].Technology = pb.SpyMission_SPY_MISSION_STEAL_TECHNOLOGY, "highland_plough_farming"
			v.Espionage.Spies[1].Mission = pb.SpyMission_SPY_MISSION_COUNTER_SPY
		}, nil},
		"it is being researched": {rich(1, plough), func(v *pb.ViewSnapshot) {
			v.Technology.Queue = []*pb.Research{{Technology: "highland_plough_farming"}}
		}, []string{"spy COUNTER_SPY"}},
		"they had nothing there": {rich(1, plough), func(v *pb.ViewSnapshot) {
			v.Espionage.Reports = []*pb.SpyReport{found("japan", nothing), found("france", pb.SpyOutcome_SPY_OUTCOME_FAILURE)}
		}, []string{"spy STEAL_TECHNOLOGY france highland_plough_farming"}},
		"nobody has it": {rich(1, plough), func(v *pb.ViewSnapshot) {
			v.Espionage.Reports = []*pb.SpyReport{found("japan", nothing), found("france", nothing), found("venice", nothing)}
		}, []string{"spy COUNTER_SPY"}},
		"friends are left alone": {rich(1, plough), func(v *pb.ViewSnapshot) {
			bound(v, "japan", pb.PactKind_PACT_KIND_NON_AGGRESSION)
		}, []string{"spy STEAL_TECHNOLOGY france highland_plough_farming"}},
		"cheaper to find out by itself": {
			rich(1, &pb.UnknownTechnology{Technology: "highland_plough_farming", Money: 100 * unit, DiscountPercent: 10}),
			func(*pb.ViewSnapshot) {},
			[]string{"spy COUNTER_SPY"},
		},
		"not without a lot of money": {rich(1, plough), func(v *pb.ViewSnapshot) { setMoney(v, 1000) }, []string{"spy COUNTER_SPY"}},
		"nothing at all in need": {rich(1, plough), func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[1].Hunger = pb.HungerStage_HUNGER_STAGE_HUNGRY
		}, nil},
		"something else has to come first": {rich(1, secret("scientific_society", 10), secret("printing_press", 0)), func(v *pb.ViewSnapshot) {
			v.Tick = 9000 * ticksPerMinute
		}, []string{"spy COUNTER_SPY"}},
	} {
		c.change(c.view)
		got := slices.DeleteFunc(orders(t, c.view, func(l *bots.Level) { l.Spies = int64(len(c.view.Espionage.Spies)) }), func(s string) bool {
			return !strings.HasPrefix(s, "spy ") && !strings.HasSuffix(s, " spy")
		})
		if !slices.Equal(got, c.want) && len(got)+len(c.want) > 0 {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestASpyLooksBeforeAnAttack(t *testing.T) {
	brain := brainOf(t)
	brain.rules.level.Spies = 1
	v := courtOf("kongo", "japan")
	v.Embassies = []*pb.Embassy{{Nation: "japan", Soldiers: 2}}
	v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
	add(v, "kongo", "pikemen", 9, 0, 0)
	spies(v, 1).Espionage.Spies[0].Mission = pb.SpyMission_SPY_MISSION_COUNTER_SPY
	next := func() (scouts, declares bool) {
		for _, c := range brain.Decide(t.Context(), bots.Turn{View: v}) {
			s := c.GetSendSpy()
			scouts = scouts || s.GetMission() == pb.SpyMission_SPY_MISSION_SCOUT && s.GetProvince() == "p1"
			declares = declares || c.GetDeclareWar() != nil
		}
		v.Tick += ticksPerMinute
		return scouts, declares
	}
	if scouts, declares := next(); !scouts || declares {
		t.Errorf("first: it scouts %v, declares war %v", scouts, declares)
	}
	v.Espionage.Spies[0].Mission, v.Espionage.Spies[0].Province = pb.SpyMission_SPY_MISSION_SCOUT, "p1"
	if scouts, declares := next(); scouts || declares {
		t.Errorf("on the way: it scouts %v, declares war %v", scouts, declares)
	}
	v.Espionage.Spies[0].Mission, v.Espionage.Spies[0].Province = pb.SpyMission_SPY_MISSION_COUNTER_SPY, ""
	if scouts, declares := next(); scouts || !declares { // Also if the spy failed.
		t.Errorf("after that: it scouts %v, declares war %v", scouts, declares)
	}
}

// Each leaning shows in an order that the same nation gives with it and not without it, or the other way round.
func TestEachLeaningShowsInAnOrder(t *testing.T) {
	weakJapan := func(soldiers uint32) *pb.ViewSnapshot {
		v := courtOf("kongo", "japan*")
		v.Embassies = []*pb.Embassy{{Nation: "japan", Soldiers: soldiers}}
		add(v, "kongo", "pikemen", 9, 0, 0)
		return v
	}
	for nation, c := range map[string]struct {
		view    *pb.ViewSnapshot
		order   string
		without bool // The nation gives the order only without its leaning.
	}{
		"venice": {func() *pb.ViewSnapshot {
			v := calm()
			stock(v, "wool", 45)
			v.Market.Partners = []*pb.TradePartner{{Nation: "japan"}}
			return v
		}(), "sell 25 wool", false},
		"france": {weakJapan(2), "declare war on japan", false},
		"england": {func() *pb.ViewSnapshot {
			v := weakJapan(4)
			v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
			return v
		}(), "declare war on japan", true},
		"austria": {func() *pb.ViewSnapshot {
			v := courtOf("kongo", "kongo", "kongo", "japan")
			embassyWith(v, "japan", 2, 2, 100, 50)
			return v
		}(), "propose to japan", false},
		"songhai": {func() *pb.ViewSnapshot {
			v := calm()
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("furusiyya", 100, 10)}
			return v
		}(), "research furusiyya", false},
	} {
		kind, _ := set(t).Nations.Get(nation)
		t.Run(kind.Leaning.Kind, func(t *testing.T) {
			leaning, err := bots.LevelFor(set(t), "medium", nation)
			if err != nil {
				t.Fatal(err)
			}
			with, without := orders(t, c.view, func(l *bots.Level) { *l = leaning }), orders(t, c.view, func(*bots.Level) {})
			if c.without {
				with, without = without, with
			}
			has := func(s string) bool { return strings.Contains(s, c.order) }
			if !slices.ContainsFunc(with, has) || slices.ContainsFunc(without, has) {
				t.Errorf("%q must be only in the first of\n%q\n%q", c.order, with, without)
			}
		})
	}
}

// A new planner has the leaning of its nation, and a neutral one has not.
func TestWhoPlaysWithALeaning(t *testing.T) {
	game := bots.Game{Content: set(t), Nation: "venice", Level: "hard"}
	leaning, err := bots.LevelFor(set(t), "hard", "venice")
	if err != nil {
		t.Fatal(err)
	}
	if got := New(game).(*Planner).rules.level; got != leaning {
		t.Errorf("a planner plays like %+v", got)
	}
	if got := Neutral(game).(*Planner).rules.level; got != levelOf(t, "hard") {
		t.Errorf("a neutral one plays like %+v", got)
	}
}

func levelOf(t *testing.T, name string) bots.Level {
	t.Helper()
	l, err := bots.LevelOf(set(t), name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}
