package planner

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const other = pb.TreatySide_TREATY_SIDE_OTHER

// court returns a view of kongo with four provinces beside one of japan, and all of these nations in the match. They have
// an ordinary reputation. Kongo has 900 ducats, of which it can spare some 750, much food and little else.
func courtOf(owners ...string) *pb.ViewSnapshot {
	if len(owners) == 0 {
		owners = []string{"kongo", "kongo", "kongo", "kongo", "japan"}
	}
	v := realm(owners...)
	for _, n := range []string{"france", "japan", "kongo", "songhai"} {
		v.Relations = append(v.Relations, &pb.Relation{Nation: n, Reputation: 70})
	}
	add(v, "kongo", "pikemen", 2, 0, 0)
	stock(v, "grain", 17000)
	return v
}

func relate(v *pb.ViewSnapshot, nation string, relation int32, reputation uint32, causes ...pb.DiplomaticCause) {
	i := slices.IndexFunc(v.Relations, func(r *pb.Relation) bool { return r.Nation == nation })
	v.Relations[i].Relation, v.Relations[i].Reputation = relation, reputation
	for _, c := range causes {
		v.Relations[i].ReputationCauses = append(v.Relations[i].ReputationCauses, &pb.CausePoints{Cause: c, Points: -9})
	}
}

// embassyWith lets kongo see the figures of a nation.
func embassyWith(v *pb.ViewSnapshot, nation string, provinces, soldiers uint32, coins, income int64) {
	v.Embassies = append(v.Embassies, &pb.Embassy{Nation: nation, Provinces: provinces, Soldiers: soldiers, Money: coins * unit, Income: income * unit})
	treaty(v, nation, 90, true, false, embassyTerm())
}

func treaty(v *pb.ViewSnapshot, nation string, number uint32, signed, proposed bool, terms ...*pb.TreatyTerm) *pb.Treaty {
	x := &pb.Treaty{Nation: nation, Number: number, Signed: signed, Proposed: proposed, LapseTick: v.Tick + 24*60*ticksPerMinute}
	for _, term := range terms {
		x.Clauses = append(x.Clauses, &pb.TreatyClause{Term: term})
	}
	if v.Treaties == nil {
		v.Treaties = &pb.Treaties{}
	}
	v.Treaties.Treaties = append(v.Treaties.Treaties, x)
	return x
}

func bound(v *pb.ViewSnapshot, nation string, kind pb.PactKind) {
	if v.Obligations == nil {
		v.Obligations = &pb.Obligations{}
	}
	v.Obligations.Pacts = append(v.Obligations.Pacts, &pb.Pact{Nation: nation, Kind: kind})
}

func warBetween(v *pb.ViewSnapshot, a, b string) {
	if v.Warfare == nil {
		v.Warfare = &pb.Warfare{}
	}
	v.Warfare.Wars = append(v.Warfare.Wars, &pb.War{Aggressor: a, Defender: b})
}

func protects(v *pb.ViewSnapshot, overlord, vassal string, annexable uint32) {
	if v.Vassalages == nil {
		v.Vassalages = &pb.Vassalages{}
	}
	v.Vassalages.Vassals = append(v.Vassalages.Vassals, &pb.Vassal{Nation: vassal, Overlord: overlord, AnnexableTick: annexable})
}

func points(v *pb.ViewSnapshot, nation string, own, others uint32) {
	if v.PeaceTalks == nil {
		v.PeaceTalks = &pb.PeaceTalks{}
	}
	v.PeaceTalks.Points = append(v.PeaceTalks.Points, &pb.WarPoints{Nation: nation, Own: own, Other: others})
}

func indebted(v *pb.ViewSnapshot, debt int64, stage pb.SolvencyStage) {
	f := v.Economy.Finances
	f.Money, f.Debt, f.Stage, f.CreditLimit = 0, debt*unit, stage, 500*unit
}

// The terms, from the side of kongo.
func coins(payer pb.TreatySide, ducats int64) *pb.TreatyTerm {
	return payment(payer, money, ducats*unit, 0)
}

func cargo(payer pb.TreatySide, good string, units int64) *pb.TreatyTerm {
	return payment(payer, good, units*unit, 0)
}

func subsidy(payer pb.TreatySide, good string, units int64, every, times uint32) *pb.TreatyTerm {
	s := &pb.TreatySubsidy{Payer: payer, EveryHours: every, Times: times}
	if good == money {
		s.Asset = &pb.TreatySubsidy_Money{Money: units * unit}
	} else {
		s.Asset = &pb.TreatySubsidy_Good{Good: &pb.GoodAmount{Good: good, Amount: units * unit}}
	}
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Subsidy{Subsidy: s}}
}

func loan(lender pb.TreatySide, amount, repayment int64, every, times uint32) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Loan{Loan: &pb.TreatyLoan{
		Lender: lender, Amount: amount * unit, Repayment: repayment * unit, EveryHours: every, Instalments: times,
	}}}
}

func lesson(giver pb.TreatySide, key string) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Technology{Technology: &pb.TreatyTechnology{Giver: giver, Technology: key}}}
}

func closeTrade(ours, theirs bool, nation string) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Embargo{Embargo: &pb.TreatyEmbargo{Sender: ours, Other: theirs, Nation: nation, Hours: 48}}}
}

func allianceTerm(hours uint32) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Alliance{Alliance: &pb.TreatyAlliance{Hours: hours}}}
}

func vassalTerm(vassal pb.TreatySide, percent uint32) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Vassalage{Vassalage: &pb.TreatyVassalage{Vassal: vassal, TributePercent: percent}}}
}

func annexTerm(vassal pb.TreatySide) *pb.TreatyTerm {
	return &pb.TreatyTerm{Term: &pb.TreatyTerm_Annexation{Annexation: &pb.TreatyAnnexation{Vassal: vassal}}}
}

// reply lets a brain play for some minutes until it answers the proposals of a nation, and says how: accept, decline or
// counter, with the terms of a counter-offer.
func reply(t testing.TB, brain bots.Brain, v *pb.ViewSnapshot, nation string) (string, []*pb.TreatyTerm) {
	t.Helper()
	for range 6 {
		for _, c := range brain.Decide(t.Context(), bots.Turn{View: v}) {
			switch o := c.GetIntention().(type) {
			case *pb.Command_AcceptTreaty:
				if o.AcceptTreaty.GetNation() == nation {
					return "accept", nil
				}
			case *pb.Command_CloseTreatyProposal:
				if o.CloseTreatyProposal.GetNation() == nation {
					return "decline", nil
				}
			case *pb.Command_CounterTreaty:
				if o.CounterTreaty.GetNation() == nation {
					return "counter", o.CounterTreaty.GetTerms()
				}
			}
		}
		v.Tick += ticksPerMinute
	}
	return "silence", nil
}

// This is what the task is verified with. Every deal is a proposal of japan, a neighbour of kongo, unless the change of
// the view says something else, and goes through the whole brain. Goods are worth what they cost to make: a unit of
// timber a quarter of a ducat, one of lumber one and a half.
func TestDeals(t *testing.T) {
	type terms = []*pb.TreatyTerm
	unchanged := func(*pb.ViewSnapshot) {}
	const us, them = sender, other
	insolvent := func(v *pb.ViewSnapshot) { indebted(v, 700, pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT) }
	war := func(v *pb.ViewSnapshot) { atWar(v, "japan") }
	winning := func(v *pb.ViewSnapshot) {
		war(v)
		v.Occupations = []*pb.Occupation{{Province: "p4", Nation: "japan", Occupying: true}}
		points(v, "japan", 40, 0)
		add(v, "kongo", "pikemen", 60, 0, 0)
	}
	losing := func(v *pb.ViewSnapshot) {
		war(v)
		v.Occupations = []*pb.Occupation{{Province: "p3", Nation: "japan"}}
		points(v, "japan", 0, 20)
		add(v, "japan", "pikemen", 20, 4, 0)
	}
	beaten := func(v *pb.ViewSnapshot) {
		atWar(v, "france")
		v.Occupations = []*pb.Occupation{{Province: "p1", Nation: "france"}, {Province: "p2", Nation: "france"}, {Province: "p3", Nation: "france"}}
		embassyWith(v, "japan", 20, 90, 2000, 900)
	}
	known := func(v *pb.ViewSnapshot) { v.Technology.Known = []string{"printing_press", "gunpowder"} }
	useful := func(v *pb.ViewSnapshot) {
		v.Technology.Unknown = []*pb.UnknownTechnology{unknown("highland_plough_farming", 300, 5)}
	}
	embassy := func(v *pb.ViewSnapshot) { embassyWith(v, "japan", 7, 5, 500, 300) }

	for name, c := range map[string]struct {
		change func(v *pb.ViewSnapshot)
		terms  terms
		want   string
	}{
		// Goods and money.
		"a gift":                             {unchanged, terms{coins(them, 100)}, "accept"},
		"a gift with a hook":                 {unchanged, terms{coins(them, 100), subsidy(us, money, 20, 1, 10)}, "decline"},
		"a gift that costs a war":            {func(v *pb.ViewSnapshot) { embassyWith(v, "france", 30, 90, 0, 0); warBetween(v, "france", "japan") }, terms{coins(them, 30), allianceTerm(72)}, "decline"},
		"they want a gift":                   {unchanged, terms{coins(us, 50)}, "decline"},
		"fair lumber":                        {unchanged, terms{cargo(them, "lumber", 40), coins(us, 50)}, "accept"},
		"lumber for twice its worth":         {unchanged, terms{cargo(them, "lumber", 40), coins(us, 120)}, "decline"},
		"lumber that is a little dear":       {unchanged, terms{cargo(them, "lumber", 40), coins(us, 65)}, "counter"},
		"food that it has plenty of":         {unchanged, terms{cargo(them, "grain", 2000), coins(us, 300)}, "decline"},
		"it sells what it has plenty of":     {unchanged, terms{cargo(us, "grain", 1000), coins(them, 250)}, "accept"},
		"its food for a trifle":              {unchanged, terms{cargo(us, "grain", 1000), coins(them, 20)}, "decline"},
		"its last lumber":                    {unchanged, terms{cargo(us, "lumber", 40), coins(them, 500)}, "decline"},
		"more than it can pay":               {unchanged, terms{cargo(them, "gold", 60), coins(us, 850)}, "decline"},
		"many small pieces of the same good": {unchanged, terms{cargo(them, "grain", 500), cargo(them, "grain", 500), cargo(them, "grain", 500), coins(us, 220)}, "decline"},
		"a good price from a cheat":          {func(v *pb.ViewSnapshot) { relate(v, "japan", -60, 20) }, terms{cargo(them, "lumber", 40), coins(us, 50)}, "decline"},
		"a very good price from a cheat":     {func(v *pb.ViewSnapshot) { relate(v, "japan", 0, 20) }, terms{cargo(them, "lumber", 40), coins(us, 20)}, "accept"},
		"goods that nobody knows":            {unchanged, terms{coins(them, 100), cargo(them, "phlogiston", 5)}, "decline"},
		"an amount without limits":           {unchanged, terms{payment(them, "timber", 1<<62, 0), coins(us, 700)}, "decline"},
		"money for the leader":               {func(v *pb.ViewSnapshot) { embassyWith(v, "japan", 60, 90, 0, 0) }, terms{cargo(us, "grain", 1000), coins(them, 190)}, "counter"},

		// Later payments.
		"they pay in a day":                   {unchanged, terms{cargo(us, "grain", 1000), payment(them, money, 270*unit, 24)}, "accept"},
		"they pay in a week":                  {unchanged, terms{cargo(us, "grain", 1000), payment(them, money, 250*unit, 168)}, "decline"},
		"a cheat pays in a day":               {func(v *pb.ViewSnapshot) { relate(v, "japan", 0, 30) }, terms{cargo(us, "grain", 1000), payment(them, money, 270*unit, 24)}, "decline"},
		"a subsidy for what it has plenty of": {unchanged, terms{cargo(us, "grain", 1000), subsidy(them, money, 50, 1, 7)}, "accept"},
		"goods that it would have to make":    {unchanged, terms{coins(them, 400), subsidy(us, "lumber", 20, 1, 10)}, "decline"},
		"more in each hour than it earns":     {unchanged, terms{coins(them, 900), subsidy(us, money, 200, 1, 40)}, "decline"},

		// Loans.
		"it lends at a good interest":      {unchanged, terms{loan(us, 100, 140, 6, 4)}, "accept"},
		"it would lend without interest":   {unchanged, terms{loan(us, 100, 100, 6, 4)}, "counter"},
		"it would lend to a cheat":         {func(v *pb.ViewSnapshot) { relate(v, "japan", 0, 68, pb.DiplomaticCause_DIPLOMATIC_CAUSE_LOAN_DEFAULT) }, terms{loan(us, 100, 200, 6, 4)}, "decline"},
		"it would lend too much at a time": {unchanged, terms{loan(us, 500, 800, 6, 4)}, "decline"},
		"it would lend even more": {func(v *pb.ViewSnapshot) {
			v.Contracts = []*pb.Contract{{Nation: "japan", Number: 3, Loan: true, Left: 250 * unit, Instalments: 2}}
		}, terms{loan(us, 100, 140, 6, 4)}, "decline"},
		"a loan without interest": {unchanged, terms{loan(them, 300, 300, 24, 4)}, "accept"},
		"a loan from a usurer":    {unchanged, terms{loan(them, 300, 600, 24, 4)}, "decline"},
		"a loan that saves it":    {insolvent, terms{loan(them, 700, 770, 24, 5)}, "accept"},
		"a third loan": {func(v *pb.ViewSnapshot) {
			for i := range 2 {
				v.Contracts = append(v.Contracts, &pb.Contract{Nation: "france", Number: uint32(i), Loan: true, Pays: true, Left: unit, Instalments: 1}) //nolint:gosec // Small.
			}
		}, terms{loan(them, 300, 300, 24, 4)}, "decline"},

		// Technology.
		"a useful technology at a fair price": {useful, terms{lesson(them, "highland_plough_farming"), coins(us, 250)}, "accept"},
		"a useful technology, too dear":       {useful, terms{lesson(them, "highland_plough_farming"), coins(us, 600)}, "decline"},
		"a technology that it knows":          {known, terms{lesson(them, "gunpowder"), coins(us, 1)}, "decline"},
		"its technology for a trifle":         {known, terms{lesson(us, "gunpowder"), coins(them, 10)}, "decline"},
		"its technology for much":             {known, terms{lesson(us, "printing_press"), coins(them, 900)}, "accept"},
		"a technology that it does not have":  {unchanged, terms{lesson(us, "printing_press"), coins(them, 900)}, "decline"},
		"a technology of the future":          {known, terms{lesson(us, "rifled_firearms"), coins(them, 900)}, "decline"},

		"a technology that it knows, for nothing": {known, terms{lesson(them, "gunpowder")}, "decline"},
		"a technology whose basis is missing": {func(v *pb.ViewSnapshot) {
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("rotary_printing", 300, 5)}
		}, terms{lesson(them, "rotary_printing")}, "decline"},
		"its technology for the leader": {func(v *pb.ViewSnapshot) { known(v); embassyWith(v, "japan", 60, 90, 0, 0) }, terms{lesson(us, "printing_press"), coins(them, 30)}, "decline"},

		// Embassies, trade and embargoes.
		"an embassy":                      {unchanged, terms{embassyTerm()}, "accept"},
		"a second embassy":                {embassy, terms{embassyTerm()}, "decline"},
		"an embassy that costs much":      {unchanged, terms{embassyTerm(), coins(us, 100)}, "decline"},
		"trade without an embassy":        {unchanged, terms{tradeTerm()}, "decline"},
		"trade with an embassy":           {embassy, terms{tradeTerm()}, "accept"},
		"an embargo for nothing":          {embassy, terms{closeTrade(true, false, "france")}, "decline"},
		"an embargo that is paid":         {embassy, terms{closeTrade(true, false, "france"), coins(them, 80)}, "accept"},
		"an embargo on a friend":          {func(v *pb.ViewSnapshot) { embassy(v); bound(v, "france", pb.PactKind_PACT_KIND_DEFENSIVE) }, terms{closeTrade(true, false, "france"), coins(them, 80)}, "decline"},
		"an embargo on nobody":            {embassy, terms{closeTrade(false, true, "atlantis"), coins(them, 80)}, "decline"},
		"they close trade with its enemy": {func(v *pb.ViewSnapshot) { embassy(v); atWar(v, "france") }, terms{closeTrade(true, true, "france")}, "accept"},

		"an embargo on the leader":    {func(v *pb.ViewSnapshot) { embassy(v); embassyWith(v, "france", 60, 90, 0, 0) }, terms{closeTrade(true, false, "france"), coins(them, 30)}, "accept"},
		"an embargo on somebody else": {embassy, terms{closeTrade(true, false, "france"), coins(them, 30)}, "decline"},

		// Pacts.
		"calm with a victim": {func(v *pb.ViewSnapshot) {
			embassyWith(v, "japan", 1, 1, 0, 0)
			v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
		}, terms{calmTerm()}, "decline"},
		"a pact into a small war": {func(v *pb.ViewSnapshot) {
			embassyWith(v, "france", 3, 2, 0, 0)
			embassyWith(v, "japan", 5, 5, 0, 0)
			warBetween(v, "france", "japan")
		}, terms{defenceTerm()}, "accept"},
		"a strong neighbour wants calm":    {embassy, terms{calmTerm()}, "accept"},
		"calm with somebody far away":      {func(v *pb.ViewSnapshot) { treaty(v, "songhai", 1, false, false, calmTerm()) }, nil, "accept"},
		"calm with a notorious cheat":      {func(v *pb.ViewSnapshot) { relate(v, "japan", 0, 10) }, terms{calmTerm()}, "decline"},
		"a neighbour wants mutual defence": {embassy, terms{defenceTerm()}, "accept"},
		"to defend somebody far away":      {func(v *pb.ViewSnapshot) { treaty(v, "songhai", 1, false, false, defenceTerm()) }, nil, "decline"},
		"a pact into a hopeless war":       {func(v *pb.ViewSnapshot) { embassyWith(v, "france", 30, 90, 0, 0); warBetween(v, "france", "japan") }, terms{defenceTerm()}, "decline"},
		"a pact against a friend": {func(v *pb.ViewSnapshot) {
			bound(v, "songhai", pb.PactKind_PACT_KIND_DEFENSIVE)
			warBetween(v, "songhai", "japan")
		}, terms{defenceTerm()}, "decline"},
		"a pact against the same enemy":     {func(v *pb.ViewSnapshot) { atWar(v, "songhai"); warBetween(v, "songhai", "japan") }, terms{defenceTerm()}, "accept"},
		"an alliance with a stranger":       {func(v *pb.ViewSnapshot) { treaty(v, "songhai", 1, false, false, allianceTerm(72)) }, nil, "decline"},
		"an alliance with a good neighbour": {func(v *pb.ViewSnapshot) { embassy(v); relate(v, "japan", 60, 90) }, terms{allianceTerm(72)}, "accept"},

		// War and peace.
		"peace when it loses":                  {losing, terms{peaceTerm()}, "accept"},
		"peace that it pays for when it loses": {losing, terms{peaceTerm(), coins(us, 200)}, "accept"},
		"peace when it wins":                   {winning, terms{peaceTerm()}, "decline"},
		"peace that is paid for when it wins":  {winning, terms{peaceTerm(), coins(them, 900)}, "accept"},
		"a war that nobody fights":             {war, terms{peaceTerm()}, "accept"},
		"trade in the middle of a war":         {war, terms{cargo(them, "lumber", 40), coins(us, 10)}, "decline"},
		"peace without a war":                  {unchanged, terms{peaceTerm(), coins(them, 100)}, "decline"},
		"too much for peace":                   {losing, terms{peaceTerm(), coins(us, 740)}, "counter"},

		"peace when it cannot pay its army": {func(v *pb.ViewSnapshot) {
			war(v)
			indebted(v, 100, pb.SolvencyStage_SOLVENCY_STAGE_IN_DEBT)
		}, terms{peaceTerm()}, "accept"},

		// Vassals.
		"protection from somebody too weak":   {func(v *pb.ViewSnapshot) { beaten(v); v.Embassies[0].Provinces, v.Embassies[0].Soldiers = 1, 1 }, terms{vassalTerm(us, 20)}, "decline"},
		"a loan as a way out of insolvency":   {insolvent, terms{vassalTerm(us, 10), loan(them, 700, 1200, 24, 5)}, "accept"},
		"a vassal while it is at war":         {func(v *pb.ViewSnapshot) { embassyWith(v, "japan", 7, 5, 100, 50); atWar(v, "france") }, terms{vassalTerm(them, 5)}, "decline"},
		"a vassal of whom it knows little":    {func(v *pb.ViewSnapshot) { protects(v, "kongo", "japan", 1) }, terms{annexTerm(them)}, "decline"},
		"its independence for a present":      {unchanged, terms{vassalTerm(us, 10), coins(them, 900)}, "decline"},
		"a way out of insolvency":             {insolvent, terms{vassalTerm(us, 10), coins(them, 600)}, "accept"},
		"insolvent, and nobody pays":          {insolvent, terms{vassalTerm(us, 10)}, "decline"},
		"protection when all is lost":         {beaten, terms{vassalTerm(us, 20)}, "accept"},
		"a vassal":                            {embassy, terms{vassalTerm(them, 20)}, "accept"},
		"a vassal in a hopeless war":          {func(v *pb.ViewSnapshot) { embassyWith(v, "france", 30, 90, 0, 0); warBetween(v, "france", "japan") }, terms{vassalTerm(them, 20)}, "decline"},
		"a vassal that costs too much":        {embassy, terms{vassalTerm(them, 5), coins(us, 700)}, "decline"},
		"its own annexation":                  {func(v *pb.ViewSnapshot) { protects(v, "japan", "kongo", 1) }, terms{annexTerm(us)}, "decline"},
		"a vassal joins":                      {func(v *pb.ViewSnapshot) { protects(v, "kongo", "japan", 1); embassyWith(v, "japan", 1, 1, 10, 50) }, terms{annexTerm(them)}, "accept"},
		"a vassal that it could not govern":   {func(v *pb.ViewSnapshot) { protects(v, "kongo", "japan", 1); embassyWith(v, "japan", 20, 1, 10, 50) }, terms{annexTerm(them)}, "decline"},
		"an annexation without being vassals": {unchanged, terms{annexTerm(them)}, "decline"},
		"annexed too early":                   {func(v *pb.ViewSnapshot) { protects(v, "kongo", "japan", 1<<31); embassyWith(v, "japan", 1, 1, 10, 50) }, terms{annexTerm(them)}, "decline"},

		// What it cannot read.
		"a term that it does not know": {unchanged, terms{coins(them, 700), {}}, "decline"},
		"no terms at all":              {func(v *pb.ViewSnapshot) { treaty(v, "japan", 5, false, false) }, nil, "decline"},
	} {
		t.Run(name, func(t *testing.T) {
			v := courtOf()
			c.change(v)
			from := "japan"
			if c.terms != nil {
				treaty(v, from, 5, false, false, c.terms...)
			} else {
				from = v.Treaties.Treaties[len(v.Treaties.Treaties)-1].Nation
			}
			brain := brainOf(t)
			got, terms := reply(t, brain, v, from)
			if got != c.want {
				t.Errorf("it says %s and not %s", got, c.want)
			}
			if got == "counter" { // The other side can expect that its answer is taken.
				if back, _ := reply(t, brainOf(t), offered(v, from, terms), from); back != "accept" {
					t.Errorf("it would %s its own terms %v", back, terms)
				}
			}
		})
	}
}

// offered replaces the proposal of a nation in a view.
func offered(v *pb.ViewSnapshot, from string, terms []*pb.TreatyTerm) *pb.ViewSnapshot {
	v.Treaties.Treaties = slices.DeleteFunc(v.Treaties.Treaties, func(x *pb.Treaty) bool { return !x.Signed })
	treaty(v, from, 6, false, false, terms...)
	return v
}

// sayTalk writes a command of diplomacy in a few words.
func sayTalk(c *pb.Command) string {
	list := func(terms []*pb.TreatyTerm) string {
		var words []string
		for _, x := range terms {
			word, _, _ := strings.Cut(strings.TrimPrefix(fmt.Sprintf("%T", x.GetTerm()), "*imperyalismov1.TreatyTerm_"), " ")
			if p := x.GetPayment(); p != nil {
				word = map[bool]string{true: "give", false: "get"}[p.Payer == sender]
				good, amount := asset(p)
				word += fmt.Sprintf(" %d %s", amount/unit, strings.TrimSpace(good+" "))
			}
			words = append(words, strings.TrimSpace(word))
		}
		return strings.Join(words, ", ")
	}
	switch o := c.GetIntention().(type) {
	case *pb.Command_ProposeTreaty:
		return "propose to " + o.ProposeTreaty.Nation + ": " + list(o.ProposeTreaty.Terms)
	case *pb.Command_CounterTreaty:
		return "counter " + o.CounterTreaty.Nation + ": " + list(o.CounterTreaty.Terms)
	case *pb.Command_AcceptTreaty:
		return fmt.Sprintf("accept %s %d", o.AcceptTreaty.Nation, o.AcceptTreaty.Number)
	case *pb.Command_CloseTreatyProposal:
		return fmt.Sprintf("close %s %d", o.CloseTreatyProposal.Nation, o.CloseTreatyProposal.Number)
	case *pb.Command_AnswerCall:
		return fmt.Sprintf("call of %s against %s: %t", o.AnswerCall.Caller, o.AnswerCall.Enemy, o.AnswerCall.Join)
	case *pb.Command_OpenConference:
		return "open conference on " + o.OpenConference.Nation
	case *pb.Command_CastVote:
		return fmt.Sprintf("vote %d: %t", o.CastVote.Session, o.CastVote.Favour)
	case *pb.Command_WithdrawResolution:
		return "withdraw the resolution"
	case *pb.Command_ProposeResolution:
		return fmt.Sprintf("resolve %d on %s%s", o.ProposeResolution.Kind, o.ProposeResolution.Nation, o.ProposeResolution.Province)
	case *pb.Command_SetDemands:
		return fmt.Sprintf("demand of %s: %v and %d", o.SetDemands.Nation, o.SetDemands.Provinces, o.SetDemands.Money/unit)
	case *pb.Command_AnswerConference:
		return fmt.Sprintf("conference %d: %t", o.AnswerConference.Revision, o.AnswerConference.Accept)
	case *pb.Command_SubsidizeMinorNation:
		return fmt.Sprintf("pay %s %d", o.SubsidizeMinorNation.Nation, o.SubsidizeMinorNation.Ducats)
	case *pb.Command_DeclareWar:
		return "declare war on " + o.DeclareWar.Nation
	case *pb.Command_ChooseEvent:
		return "choose " + o.ChooseEvent.Event + ": " + o.ChooseEvent.Choice
	}
	return ""
}

func talk(t testing.TB, brain bots.Brain, v *pb.ViewSnapshot) (list []string) {
	t.Helper()
	for _, c := range brain.Decide(t.Context(), bots.Turn{View: v}) {
		if s := sayTalk(c); s != "" {
			list = append(list, s)
		}
	}
	return list
}
