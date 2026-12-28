package planner

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

func caretaker(t testing.TB) bots.Brain {
	t.Helper()
	return Caretaker(bots.Game{Content: set(t), Nation: "kongo", Level: bots.CaretakerLevel})
}

// cares returns what a caretaker does with a view, in words.
func cares(t testing.TB, brain bots.Brain, v *pb.ViewSnapshot) []string {
	t.Helper()
	list := []string{}
	for _, c := range brain.Decide(t.Context(), bots.Turn{View: v}) {
		text := say(c)
		if text == "?" {
			text = sayWar(c) + sayTalk(c)
		}
		list = append(list, text)
	}
	return list
}

func reserve(v *pb.ViewSnapshot, good string, units int64) {
	if v.StandingOrders == nil {
		v.StandingOrders = &pb.StandingOrders{}
	}
	v.StandingOrders.Reserves = append(v.StandingOrders.Reserves, stocks(good, units)...)
}

func rule(v *pb.ViewSnapshot, r *pb.StandingRule) {
	if v.StandingOrders == nil {
		v.StandingOrders = &pb.StandingOrders{}
	}
	r.On = true
	v.StandingOrders.Rules = append(v.StandingOrders.Rules, r)
}

func TestWhatACaretakerDoes(t *testing.T) {
	const insolvent, inDebt = pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT, pb.SolvencyStage_SOLVENCY_STAGE_IN_DEBT
	const buy, sell = pb.OfferSide_OFFER_SIDE_BUY, pb.OfferSide_OFFER_SIDE_SELL
	hungry := func(v *pb.ViewSnapshot) { // Two farms are missing, but one is enough for now.
		v.Economy.Provinces[1].Buildings = v.Economy.Provinces[1].Buildings[1:]
		v.Economy.Provinces[2].Buildings = v.Economy.Provinces[2].Buildings[1:]
	}
	losing := func(v *pb.ViewSnapshot) { v.Economy.Flows[1].Lost = 4500 }
	partners := func(v *pb.ViewSnapshot, offers ...*pb.OwnOffer) {
		v.Market = &pb.Market{Partners: []*pb.TradePartner{{Nation: "japan"}}, OwnOffers: offers}
	}
	army := func(v *pb.ViewSnapshot) {
		v.Units = []*pb.Unit{
			{Id: 1, Owner: "kongo", Type: "pikemen", Strength: 9000, FullStrength: 10000},
			{Id: 2, Owner: "kongo", Type: "pikemen", Strength: 4000, FullStrength: 10000},
		}
	}
	for name, c := range map[string]struct {
		change func(v *pb.ViewSnapshot)
		want   []string
	}{
		"nothing while all is well": {func(*pb.ViewSnapshot) {}, nil},
		"no growth with much money": {func(v *pb.ViewSnapshot) { setMoney(v, 9000); v.Economy.Governance.Capacity = 500 }, nil},
		"no soldiers at peace": {func(v *pb.ViewSnapshot) {
			setMoney(v, 9000)
			v.Economy.UnitTerms = realm("kongo").Economy.UnitTerms
		}, nil},
		"no economy without land": {func(v *pb.ViewSnapshot) { v.Economy.Provinces = nil }, nil},
		"farms":                   {hungry, []string{"build b grain_farm grain"}},
		"farms from the reserve of the player": {func(v *pb.ViewSnapshot) {
			hungry(v)
			reserve(v, money, 5000)
			reserve(v, "timber", 5000)
		}, []string{"build b grain_farm grain"}},
		"what waits makes room for a farm": {func(v *pb.ViewSnapshot) {
			hungry(v)
			setMoney(v, 0)
			queue(v, 0, &pb.Construction{Id: 5, Building: "road", Wait: short})
			queue(v, 3, &pb.Construction{Id: 6, Building: "road", Wait: short}, &pb.Construction{Id: 7, Building: "road"})
			rule(v, &pb.StandingRule{Kind: &pb.StandingRule_Build{Build: &pb.BuildRule{Province: "d"}}})
		}, []string{"cancel a 5"}},
		"materials for a farm": {func(v *pb.ViewSnapshot) {
			hungry(v)
			stock(v, "timber", 0)
			stock(v, "lumber", 0)
			partners(v)
		}, []string{"buy 5 timber at 325"}},
		"materials that a rule buys": {func(v *pb.ViewSnapshot) {
			hungry(v)
			stock(v, "timber", 0)
			stock(v, "lumber", 0)
			partners(v)
			rule(v, &pb.StandingRule{Kind: &pb.StandingRule_Buy{Buy: &pb.TradeRule{Good: "timber"}}})
		}, nil},
		"nothing that waits is taken back": {func(v *pb.ViewSnapshot) {
			queue(v, 1, &pb.Construction{Id: 5, Building: "road", Wait: short})
			v.Economy.Provinces[2].Recruitment = []*pb.Recruitment{{Id: 1, Unit: "pikemen", Wait: short}}
		}, nil},
		"a seat when the nation has outgrown its order": {func(v *pb.ViewSnapshot) {
			v.Economy.Governance.Load = 140
		}, []string{"build b governor_seat"}},
		"no seat out of what the player keeps": {func(v *pb.ViewSnapshot) {
			v.Economy.Governance.Load = 140
			reserve(v, "lumber", 40)
		}, nil},
		"no seat where a rule builds": {func(v *pb.ViewSnapshot) {
			v.Economy.Governance.Load = 140
			for _, p := range v.Economy.Provinces {
				rule(v, &pb.StandingRule{Kind: &pb.StandingRule_Build{Build: &pb.BuildRule{Province: p.Province}}})
			}
		}, nil},

		// Money.
		"nothing for a small debt": {func(v *pb.ViewSnapshot) {
			indebted(v, 100, inDebt)
			losing(v)
			army(v)
			partners(v, &pb.OwnOffer{Id: 3, Side: buy, Good: "furs"})
		}, nil},
		"a large debt that grows": {func(v *pb.ViewSnapshot) {
			indebted(v, 300, inDebt)
			losing(v)
			army(v)
			partners(v, &pb.OwnOffer{Id: 3, Side: buy, Good: "furs"}, &pb.OwnOffer{Id: 4, Side: buy, Good: "spices"}, &pb.OwnOffer{Id: 5, Side: sell, Good: "furs"})
			rule(v, &pb.StandingRule{Kind: &pb.StandingRule_Buy{Buy: &pb.TradeRule{Good: "spices"}}, Offer: 4})
			minorOf(v, 10, 50, pb.SuitorRank_SUITOR_RANK_EQUAL)
			queue(v, 1, &pb.Construction{Id: 5, Building: "road", Paid: true})
		}, []string{"withdraw 3", "pay brunei 0", "disband 2"}},
		"a large debt that is soon paid back": {func(v *pb.ViewSnapshot) { indebted(v, 300, inDebt); army(v) }, nil},
		"insolvency": {func(v *pb.ViewSnapshot) {
			indebted(v, 700, insolvent)
			v.Economy.Finances.BankruptTick = v.Tick + 24*60*ticksPerMinute
			army(v)
			queue(v, 1, &pb.Construction{Id: 5, Building: "road", Paid: true}, &pb.Construction{Id: 6, Building: "road"},
				&pb.Construction{Id: 7, Building: "grain_farm", Good: "grain", Paid: true})
			p := v.Economy.Provinces[2]
			p.Survey, p.ArtisanTraining = &pb.Survey{Done: 1}, &pb.Training{Workers: 1}
			p.Recruitment = []*pb.Recruitment{{Id: 1, Unit: "pikemen", Paid: true}}
		}, []string{"cancel b 5", "dismiss c 1", "stop survey c", "train c 0"}},
		"insolvency that would end in bankruptcy": {func(v *pb.ViewSnapshot) {
			indebted(v, 700, insolvent)
			v.Economy.Finances.BankruptTick = v.Tick + 60*ticksPerMinute
			army(v)
		}, []string{"disband 2"}},
		"insolvency with nothing but ships": {func(v *pb.ViewSnapshot) {
			indebted(v, 700, insolvent)
			losing(v)
			v.Units = []*pb.Unit{{Id: 8, Owner: "kongo", Type: "galleys", Strength: 9000, FullStrength: 10000}}
		}, []string{"disband 8"}},
		"insolvency with no units": {func(v *pb.ViewSnapshot) { indebted(v, 700, insolvent); losing(v) }, nil},

		// The market.
		"no sales with money": {func(v *pb.ViewSnapshot) { partners(v); stock(v, "furs", 900) }, nil},
		"sales in debt": {func(v *pb.ViewSnapshot) {
			partners(v)
			indebted(v, 10, inDebt)
			stock(v, "furs", 900)
			stock(v, "spices", 900)
			reserve(v, "furs", 850)
			rule(v, &pb.StandingRule{Kind: &pb.StandingRule_Sell{Sell: &pb.TradeRule{Good: "spices"}}})
			stock(v, "grain", 100)
		}, []string{"sell 50 furs at 500"}},
		"food for the hungry": {func(v *pb.ViewSnapshot) {
			hungry(v)
			forbid(v, "grain_farm")
			forbid(v, "pasture")
			stock(v, "grain", 0)
			partners(v, &pb.OwnOffer{Id: 3, Side: sell, Good: "livestock"}, &pb.OwnOffer{Id: 4, Side: sell, Good: "furs"})
		}, []string{"withdraw 3", "buy 1500 grain at 600"}},
	} {
		v := calm()
		c.change(v)
		if got := cares(t, caretaker(t), v); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// It takes back its own offers once they are not needed, and never those that it has found or that a rule posts.
func TestACaretakerKnowsItsOffers(t *testing.T) {
	v := calm()
	v.Market = &pb.Market{Partners: []*pb.TradePartner{{Nation: "japan"}}, OwnOffers: []*pb.OwnOffer{{Id: 1, Side: pb.OfferSide_OFFER_SIDE_SELL, Good: "furs", Price: 1}}}
	indebted(v, 10, pb.SolvencyStage_SOLVENCY_STAGE_IN_DEBT)
	stock(v, "grain", 100)
	stock(v, "furs", 900)
	brain := caretaker(t)
	if got := cares(t, brain, v); len(got) != 1 || got[0][:4] != "sell" {
		t.Fatalf("in debt: %q", got)
	}
	v.Tick += ticksPerMinute
	v.Market.OwnOffers = append(v.Market.OwnOffers, &pb.OwnOffer{Id: 2, Side: pb.OfferSide_OFFER_SIDE_SELL, Good: "furs", Price: 500, Quantity: 1000},
		&pb.OwnOffer{Id: 3, Side: pb.OfferSide_OFFER_SIDE_SELL, Good: "spices"})
	rule(v, &pb.StandingRule{Kind: &pb.StandingRule_Sell{Sell: &pb.TradeRule{Good: "spices"}}, Offer: 3})
	if got := cares(t, brain, v); len(got) != 0 {
		t.Errorf("while it needs the money: %q", got)
	}
	v.Tick += ticksPerMinute
	f := v.Economy.Finances
	f.Money, f.Debt, f.Stage = 900*unit, 0, pb.SolvencyStage_SOLVENCY_STAGE_SOLVENT
	if got := cares(t, brain, v); !slices.Equal(got, []string{"withdraw 2"}) {
		t.Errorf("without a debt: %q", got)
	}
}

func TestACaretakerWorksOffADebt(t *testing.T) {
	v := calm()
	v.Units = []*pb.Unit{{Id: 1, Owner: "kongo", Type: "pikemen", Strength: 9000}, {Id: 2, Owner: "kongo", Type: "pikemen", Strength: 9000}}
	brain := caretaker(t)
	step := func(debt, upkeep int64) []string {
		indebted(v, debt, pb.SolvencyStage_SOLVENCY_STAGE_IN_DEBT)
		v.Economy.Flows[1].Lost = upkeep
		v.Tick += ticksPerMinute
		return cares(t, brain, v)
	}
	for i, x := range []struct {
		debt, upkeep int64
		want         []string
	}{
		{200, 4000, nil},
		{250, 4000, []string{"disband 1"}},
		{240, 3990, []string{"disband 1"}},
		{230, 3500, nil},
		{100, 4000, []string{"disband 1"}},
		{0, 4000, nil},
		{100, 4000, nil},
	} {
		if got := step(x.debt, x.upkeep); !slices.Equal(got, x.want) {
			t.Errorf("minute %d: %q, want %q", i, got, x.want)
		}
	}
}

func TestDiplomacyOfACaretaker(t *testing.T) {
	losing := func(v *pb.ViewSnapshot) {
		embassyWith(v, "japan", 9, 60, 100, 50)
		atWar(v, "japan")
	}
	leave := func(v *pb.ViewSnapshot, nation string, relation int32, terms ...pb.TreatyTermKind) {
		rule(v, &pb.StandingRule{Kind: &pb.StandingRule_AnswerProposals{AnswerProposals: &pb.AnswerProposalsRule{
			Nation: nation, Answer: pb.RuleAnswer_RULE_ANSWER_LEAVE, Relation: relation, Terms: terms,
		}}})
	}
	const peaceKind, calmKind = pb.TreatyTermKind_TREATY_TERM_KIND_PEACE, pb.TreatyTermKind_TREATY_TERM_KIND_NON_AGGRESSION_PACT
	for name, c := range map[string]struct {
		change func(v *pb.ViewSnapshot)
		want   []string
	}{
		"it offers nothing at peace": {func(v *pb.ViewSnapshot) { setMoney(v, 9000) }, nil},
		"plain peace in a lost war":  {losing, []string{"propose to japan: Peace"}},
		"no peace that gives a conquest back": {func(v *pb.ViewSnapshot) {
			losing(v)
			v.Occupations = []*pb.Occupation{{Province: "p4", Nation: "japan", Occupying: true}}
			treaty(v, "japan", 1, false, false, peaceTerm())
		}, nil},
		"it signs peace": {func(v *pb.ViewSnapshot) {
			losing(v)
			treaty(v, "japan", 1, false, false, peaceTerm(), coins(other, 50))
		}, []string{"accept japan 1"}},
		"peace for money is not for it, but peace is": {func(v *pb.ViewSnapshot) {
			losing(v)
			treaty(v, "japan", 1, false, false, peaceTerm(), coins(sender, 1))
		}, []string{"propose to japan: Peace"}},
		"a pact of non-aggression": {func(v *pb.ViewSnapshot) { treaty(v, "japan", 1, false, false, calmTerm()) }, []string{"accept japan 1"}},
		"a pact that the player wants to see": {func(v *pb.ViewSnapshot) {
			treaty(v, "japan", 1, false, false, calmTerm())
			leave(v, "france", 200)
			leave(v, "japan", -5)
			leave(v, "", 200, calmKind)
		}, nil},
		"a peace about which the rules say nothing": {func(v *pb.ViewSnapshot) {
			losing(v)
			treaty(v, "japan", 1, false, false, peaceTerm())
			leave(v, "", 200, calmKind)
			rule(v, &pb.StandingRule{Kind: &pb.StandingRule_AnswerProposals{AnswerProposals: &pb.AnswerProposalsRule{Answer: pb.RuleAnswer_RULE_ANSWER_ACCEPT}}})
		}, []string{"accept japan 1"}},
		"a peace that the player wants to see": {func(v *pb.ViewSnapshot) {
			losing(v)
			treaty(v, "japan", 1, false, false, peaceTerm())
			leave(v, "", 200, peaceKind)
			v.Obligations = nil
		}, []string{"propose to japan: Peace"}},
		"it leaves all else": {func(v *pb.ViewSnapshot) {
			treaty(v, "japan", 1, false, false, embassyTerm())
			treaty(v, "france", 1, false, false, allianceTerm(48), coins(other, 500))
			treaty(v, "songhai", 1, false, false, vassalTerm(sender, 5), coins(other, 5000))
			calls(v, call("france", "songhai", true))
		}, nil},
	} {
		v := courtOf()
		c.change(v)
		brain := caretaker(t)
		talk(t, brain, v)
		v.Tick += 4 * ticksPerMinute
		v.Economy.UnitTerms = nil
		got := []string{}
		first := caretaker(t) // What needs no thought comes at once, or else later.
		for _, s := range append(talk(t, first, v), talk(t, brain, v)...) {
			if !slices.Contains(got, s) {
				got = append(got, s)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestACaretakerAtWar(t *testing.T) {
	order := func(u *pb.Unit, kind pb.OrderKind, province int) {
		column, row := townOf(province)
		u.Order = &pb.UnitOrder{Kind: kind, Hexes: []uint32{uint32(placeAt(column, row))}} //nolint:gosec // On the map.
	}
	for name, c := range map[string]struct {
		view   *pb.ViewSnapshot
		change func(v *pb.ViewSnapshot)
		want   []string
	}{
		"it attacks no town of an enemy": {realm("kongo", "kongo", "japan*"), func(v *pb.ViewSnapshot) {
			add(v, "kongo", "pikemen", 12, 1, 0)
		}, nil},
		"it takes back an own town": {realm("kongo", "kongo", "kongo/japan*", "japan"), func(v *pb.ViewSnapshot) {
			add(v, "kongo", "pikemen", 2, 1, 0)
		}, []string{"attack [1 2] to p2+0"}},
		"it leaves a march of the player alone": {realm("kongo", "kongo", "kongo/japan*", "japan"), func(v *pb.ViewSnapshot) {
			for _, u := range add(v, "kongo", "pikemen", 6, 1, 0) {
				order(u, pb.OrderKind_ORDER_KIND_MOVE, 0)
			}
		}, nil},
		"it defends with those that would not fall back": {realm("kongo", "kongo", "japan"), func(v *pb.ViewSnapshot) {
			units := add(v, "kongo", "pikemen", 5, 0, 0)
			units[0].Strength = 6000
			rule(v, &pb.StandingRule{Kind: &pb.StandingRule_FallBack{FallBack: &pb.FallBackRule{StrengthPercent: 60}}})
			add(v, "japan", "pikemen", 1, 1, 3)
		}, []string{"attack [2 3] to p2-2"}},
		"units in the field stay": {realm("kongo", "kongo", "japan"), func(v *pb.ViewSnapshot) {
			add(v, "kongo", "pikemen", 2, 1, 2)
		}, nil},
		"unless they starve": {realm("kongo", "kongo", "japan"), func(v *pb.ViewSnapshot) {
			for _, u := range add(v, "kongo", "pikemen", 2, 1, 3) {
				u.Supply = pb.SupplyStage_SUPPLY_STAGE_SHORT
			}
		}, []string{"move [1 2] to p1+0"}},
	} {
		v := c.view
		c.change(v)
		atWar(v, "japan")
		v.Economy.UnitTerms = nil
		got := []string{}
		for _, command := range caretaker(t).Decide(t.Context(), bots.Turn{View: v}) {
			if s := sayWar(command); s != "" {
				got = append(got, s)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// In danger it recruits, but keeps what the player wants to keep.
func TestACaretakerRecruitsInDanger(t *testing.T) {
	recruits := func(change func(v *pb.ViewSnapshot)) int {
		v := realm("kongo", "kongo", "japan")
		stock(v, "grain", 17000)
		add(v, "japan", "pikemen", 3, 1, 3)
		atWar(v, "japan")
		change(v)
		n := 0
		for _, c := range caretaker(t).Decide(t.Context(), bots.Turn{View: v}) {
			if c.GetRecruitUnit() != nil {
				n++
			}
		}
		return n
	}
	if n := recruits(func(*pb.ViewSnapshot) {}); n == 0 {
		t.Error("it recruits nobody")
	}
	if n := recruits(func(v *pb.ViewSnapshot) { reserve(v, money, 900) }); n != 0 {
		t.Errorf("it recruits %d units with money that the player keeps", n)
	}
	if n := recruits(func(v *pb.ViewSnapshot) { v.Warfare = nil }); n != 0 {
		t.Errorf("it recruits %d units at peace", n)
	}
}

// Its own marches are its own also some minutes later.
func TestACaretakerRemembersItsMarches(t *testing.T) {
	v := realm("kongo", "kongo", "kongo", "japan")
	atWar(v, "japan")
	v.Economy.UnitTerms = nil
	units := add(v, "kongo", "pikemen", 4, 1, 0)
	brain := caretaker(t).(*Planner) //nolint:errcheck // It is one.
	column, row := townOf(0)
	goal := placeAt(column, row)
	for _, u := range units {
		u.Order = &pb.UnitOrder{Kind: pb.OrderKind_ORDER_KIND_MOVE, Hexes: []uint32{uint32(goal)}} //nolint:gosec // On the map.
		brain.memory.sent[u.Id] = sent{goal, false, int64(v.Tick)}
	}
	brain.memory.foreign = map[uint64]bool{}
	for range 5 {
		v.Tick += ticksPerMinute
		cares(t, brain, v)
	}
	add(v, "japan", "pikemen", 1, 1, 2)
	fresh := caretaker(t).(*Planner) //nolint:errcheck // The same.
	if got, none := armyOrders(brain, v), armyOrders(fresh, v); len(got) == 0 || len(none) != 0 {
		t.Errorf("its own units turn round for the defence: %q, those of the player: %q", got, none)
	}
}

// Silence in a conference gives away what the enemy occupies, so it refuses at any tick, in every turn, and without an economy.
func TestACaretakerRefusesEveryConference(t *testing.T) {
	v := calm()
	v.PeaceTalks = &pb.PeaceTalks{Conferences: []*pb.PeaceConference{{Nation: "japan", Revision: 5}, {Nation: "kongo", Revision: 7}}}
	brain, want := caretaker(t), []string{"conference 7: false"}
	for range 3 {
		if got := cares(t, brain, v); !slices.Equal(got, want) {
			t.Errorf("tick %d: %q, want %q", v.Tick, got, want)
		}
		v.Tick++
	}
	v.Economy = nil
	if got := cares(t, brain, v); !slices.Equal(got, want) {
		t.Errorf("without an economy: %q, want %q", got, want)
	}
}
