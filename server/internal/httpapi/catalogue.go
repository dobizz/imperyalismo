package httpapi

import (
	"net/http"
	"strconv"

	"github.com/dobizz/imperyalismo/server/internal/chat"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
)

// Catalogue serves the public game data that the screens of a match show: names, costs and recipes. It is
// the same for everybody and has nothing from any match.
type Catalogue struct {
	gate Gate
	body static
}

// All amounts are in thousandths, and the good of money is empty, as in the game protocol.
type (
	catalogueView struct {
		Goods     []goodView     `json:"goods"`
		Buildings []buildingView `json:"buildings"`
		// Provinces are those on land.
		Provinces []provinceView `json:"provinces"`
		// Nations are all nations of the world.
		Nations []cultureView `json:"nations"`
		// Governance are the numbers of the administrative load, see the Governance section of gameplay.md.
		Governance governanceView `json:"governance"`
		// ArtisanCost and MasterCost are what it takes to train one worker.
		ArtisanCost []amountView `json:"artisan_cost"`
		MasterCost  []amountView `json:"master_cost"`
		// SurveyCost is what it takes to survey a province, and SurveyMinutes how long, in economy ticks.
		SurveyCost    []amountView `json:"survey_cost"`
		SurveyMinutes int64        `json:"survey_minutes"`
		// CapitalMoveCost and CapitalMoveMinutes are the same for moving the capital.
		CapitalMoveCost    []amountView `json:"capital_move_cost"`
		CapitalMoveMinutes int64        `json:"capital_move_minutes"`
		// Movement is what the client needs to show a way before it orders it.
		Movement movementView `json:"movement"`
		// Units are the unit types. What a nation pays for one is in its view, as technologies change it.
		Units []unitView `json:"units"`
		// War is what a declaration costs.
		War warView `json:"war"`
		// Diplomacy are the limits of relations and treaties.
		Diplomacy diplomacyView `json:"diplomacy"`
		// Conference is what war points give, and what demands in a peace conference cost.
		Conference conferenceView `json:"conference"`
		// Congress is how the nations vote, and what a resolution does.
		Congress congressView `json:"congress"`
		// Minor is what makes minor nations join a nation.
		Minor minorView `json:"minor"`
		// Carries is how many land units each type of ship takes aboard, for those that take any.
		Carries map[string]int64 `json:"carries"`
		// Techs are all technologies, by key. What a nation knows of them is in its view, not here.
		Techs []techView `json:"techs"`
		// Events are all historical events, by key. Which of them have happened is in the view of a nation, as far as it may
		// know, and not here.
		Events []historyView `json:"events"`
		// Calendar says how fast the years of a match pass.
		Calendar calendarView `json:"calendar"`
	}
	goodView struct {
		namedView
		// ReferencePrice is what a unit counts for in the scores, and what the price in a liquidation starts from. It is a
		// fixed number of the rules, in thousandths of a ducat, and says nothing of what anybody has paid in a match.
		ReferencePrice int64 `json:"reference_price"`
	}
	unitView struct {
		namedView
		// Class is empty for civilians.
		Class string `json:"class"`
		// Upkeep is money per economy tick, and Food any food.
		Upkeep int64 `json:"upkeep"`
		Food   int64 `json:"food"`
		// Supplies are what else it uses per economy tick.
		Supplies []amountView `json:"supplies"`
		// Requires are the keys of the technologies that it needs.
		Requires []string `json:"requires"`
	}
	// warView has the points of relation, reputation and unrest that a declaration of war changes.
	warView struct {
		Relation             int64 `json:"relation"`
		RelationNoCause      int64 `json:"relation_no_cause"`
		ReputationNoCause    int64 `json:"reputation_no_cause"`
		UnrestNoCause        int64 `json:"unrest_no_cause"`
		RelationTreatyBroken int64 `json:"relation_treaty_broken"`
		// ReputationTreatyBroken counts once for all treaties that the declaration breaks.
		ReputationTreatyBroken int64 `json:"reputation_treaty_broken"`
	}
	// diplomacyView has the numbers of content/balance/diplomacy.yaml that a player needs to write a treaty or to
	// answer a call. Hours are those of the governance cadence.
	diplomacyView struct {
		RelationMinimum         int64 `json:"relation_minimum"`
		RelationMaximum         int64 `json:"relation_maximum"`
		ReputationStart         int64 `json:"reputation_start"`
		ReputationMaximum       int64 `json:"reputation_maximum"`
		ProposalHours           int64 `json:"proposal_hours"`
		ProposalsMaximum        int64 `json:"proposals_maximum"`
		PairMaximum             int64 `json:"pair_maximum"`
		TermsMaximum            int64 `json:"terms_maximum"`
		PaymentHoursMaximum     int64 `json:"payment_hours_maximum"`
		AgreementHoursMinimum   int64 `json:"agreement_hours_minimum"`
		AgreementHoursMaximum   int64 `json:"agreement_hours_maximum"`
		IntervalHoursMaximum    int64 `json:"schedule_interval_hours_maximum"`
		InstalmentsMaximum      int64 `json:"schedule_instalments_maximum"`
		ScheduleHoursMaximum    int64 `json:"schedule_hours_maximum"`
		RepaymentPercentMaximum int64 `json:"loan_repayment_percent_maximum"`
		LoansMaximum            int64 `json:"loans_maximum"`
		LateHours               int64 `json:"late_hours"`
		TruceHours              int64 `json:"truce_hours"`
		TributePercentMaximum   int64 `json:"tribute_percent_maximum"`
		AnnexationHours         int64 `json:"annexation_hours"`
		RelationCallRefused     int64 `json:"relation_call_refused"`
		ReputationCallRefused   int64 `json:"reputation_call_refused"`
		RelationCallHonoured    int64 `json:"relation_call_honoured"`
		ReputationCallHonoured  int64 `json:"reputation_call_honoured"`
		// MessageMaximum is the most characters of a chat message.
		MessageMaximum int64 `json:"message_maximum"`
	}
	// conferenceView has the numbers of content/balance/diplomacy.yaml about war points and peace conferences. The view
	// of a match has the cost of the demands that were made, and this is for those that a player thinks about.
	conferenceView struct {
		PointsMaximum    int64 `json:"points_maximum"`
		PointsTown       int64 `json:"points_town"`
		PointsCapital    int64 `json:"points_capital"`
		BalanceMinimum   int64 `json:"balance_minimum"`
		Hours            int64 `json:"hours"`
		RefusedHours     int64 `json:"refused_hours"`
		ProvincesMaximum int64 `json:"provinces_maximum"`
		CostProvince     int64 `json:"cost_province"`
		CostCapital      int64 `json:"cost_capital"`
		// CostHeldPercent is what is left of the cost of a province that the nation holds, or had at the start.
		CostHeldPercent int64 `json:"cost_held_percent"`
		// MoneyPerPoint is in thousandths of a ducat.
		MoneyPerPoint int64 `json:"money_per_point"`
	}
	// congressView has the numbers of content/balance/diplomacy.yaml about the Congress. The view of the match has the ticks
	// of the next one.
	congressView struct {
		Years     int64 `json:"years"`
		VoteYears int64 `json:"vote_years"`
		// NationsMinimum is how many nations have to be left, and VotesMinimum how many votes even a hated nation has.
		NationsMinimum int64 `json:"nations_minimum"`
		VotesMinimum   int64 `json:"votes_minimum"`
		// ClaimPercent is the part of its cost in a peace conference that a recognised claim costs.
		ClaimPercent int64 `json:"claim_percent"`
		// Condemned is what a condemnation changes the reputation by.
		Condemned int64 `json:"reputation_condemned"`
	}

	// minorView has the numbers of content/balance/diplomacy.yaml about the favour of minor nations, in points or
	// ducats. Joins is the favour at which one joins, and the favour rises by a point for each SubsidyPerPoint that a
	// nation pays in an hour, up to SubsidyMaximum.
	minorView struct {
		Joins           int64 `json:"joins"`
		SubsidyPerPoint int64 `json:"subsidy_per_point"`
		SubsidyMaximum  int64 `json:"subsidy_maximum"`
		TradePerPoint   int64 `json:"trade_per_point"`
		Decay           int64 `json:"decay"`
		Conquest        int64 `json:"conquest"`
		Reputation      int64 `json:"reputation"`
	}
	techView struct {
		namedView
		Branch string `json:"branch"`
		// Year is the first year in which anyone can know it.
		Year    int64        `json:"year"`
		Needs   []string     `json:"needs"`
		Effects []effectView `json:"effects"`
		// Points compare technologies. The price of one is in proportion to them.
		Points int64 `json:"points"`
	}
	// effectView is a [content.TechEffect]. The kind decides which of the other fields it has.
	effectView struct {
		Kind     string `json:"kind"`
		Unit     string `json:"unit,omitempty"`
		Building string `json:"building,omitempty"`
		Number   string `json:"number,omitempty"`
		Good     string `json:"good,omitempty"`
		Class    string `json:"class,omitempty"`
		Stat     string `json:"stat,omitempty"`
		Percent  int64  `json:"percent,omitempty"`
	}
	// historyView is a [content.Event], as its actors read it. What makes it happen is left out.
	historyView struct {
		namedView
		Text    string   `json:"text"`
		Sources []string `json:"sources"`
		// Explanation says where the game differs from history, or is empty.
		Explanation string `json:"explanation"`
		// Effects apply at once, whatever is chosen.
		Effects []eventEffectView `json:"effects"`
		Choices []choiceView      `json:"choices"`
	}
	choiceView struct {
		namedView
		Effects []eventEffectView `json:"effects"`
	}
	// eventEffectView is a [content.Effect]. The kind decides which of the other fields it has.
	eventEffectView struct {
		Kind   string `json:"kind"`
		Nation string `json:"nation"`
		Other  string `json:"other,omitempty"`
		// Points are what the relation between the two changes by.
		Points int64 `json:"points,omitempty"`
		// Good is empty for money.
		Good     string `json:"good,omitempty"`
		Percent  int64  `json:"percent,omitempty"`
		Amount   int64  `json:"amount,omitempty"`
		Unit     string `json:"unit,omitempty"`
		Province string `json:"province,omitempty"`
		Count    int64  `json:"count,omitempty"`
	}
	// provinceView is a land province. Its culture is its main one.
	provinceView struct {
		namedView
		Culture string `json:"culture"`
	}
	// cultureView holds the main culture of a nation, the only one that it accepts, its capital, and the provinces that
	// it has when a match starts.
	cultureView struct {
		Key       string   `json:"key"`
		Culture   string   `json:"culture"`
		Capital   string   `json:"capital"`
		Provinces []string `json:"provinces"`
		// Minor marks a nation that no player can have.
		Minor bool `json:"minor"`
	}
	// governanceView has the numbers of content/balance/governance.yaml that the client needs to estimate
	// what another province would add. Population is in thousandths.
	governanceView struct {
		LoadPerProvince            int64 `json:"load_per_province"`
		LoadPerPopulation          int64 `json:"load_per_population"`
		LoadDistanceHexes          int64 `json:"load_distance_hexes"`
		LoadNewProvince            int64 `json:"load_new_province"`
		LoadForeignCulture         int64 `json:"load_foreign_culture"`
		CapacityPerSeat            int64 `json:"capacity_per_governor_seat"`
		TaxEfficiencyMinimum       int64 `json:"tax_efficiency_minimum_percent"`
		OverextensionPerUnrest     int64 `json:"overextension_per_unrest"`
		OverextensionPerUpkeep     int64 `json:"overextension_per_upkeep_percent"`
		UnrestRebellion            int64 `json:"unrest_rebellion"`
		StartPopulationPerProvince int64 `json:"start_population_province"`
	}
	calendarView struct {
		FirstYear int64 `json:"first_year"`
		// YearTicks is the length of a game year in ticks, by the days that a match lasts. 0 is for one
		// without an end.
		YearTicks map[string]int64 `json:"year_ticks"`
	}
	movementView struct {
		// LandCosts and SeaCosts are what land units and ships pay to enter a hex, by the number of its
		// terrain in the game protocol. 0 is for unexplored hexes, and a cost of 0 means that they cannot.
		LandCosts []uint16 `json:"land_costs"`
		SeaCosts  []uint16 `json:"sea_costs"`
		// Ships are the keys of the units that move on water.
		Ships []string `json:"ships"`
		// UnitsPerOrder is the most units that one order may name.
		UnitsPerOrder int `json:"units_per_order"`
		// WaypointsPerOrder is the most waypoints of a patrol.
		WaypointsPerOrder int `json:"waypoints_per_order"`
	}
	namedView struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	}
	buildingView struct {
		namedView
		Cost []amountView `json:"cost"`
		// Minutes is how long it takes to build, in economy ticks.
		Minutes int64 `json:"minutes"`
		// Upkeep is money per economy tick.
		Upkeep int64 `json:"upkeep"`
		// Work lists what the building can do in an economy tick, one of them at a time.
		Work []workView `json:"work"`
	}
	workView struct {
		Inputs  []amountView `json:"inputs"`
		Outputs []amountView `json:"outputs"`
		Labour  int64        `json:"labour"`
	}
	amountView struct {
		Good   string `json:"good"`
		Amount int64  `json:"amount"`
	}
)

// NewCatalogue returns the route of the public game data.
func NewCatalogue(set *content.Set, gate Gate) *Catalogue {
	return &Catalogue{gate: gate, body: newStatic(newCatalogueView(set))}
}

// Register implements Routes.
func (c *Catalogue) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/catalogue", c.gate.RequireUser(c.body.serve))
}

// JSON returns the whole catalogue, for others who show the same data. Nobody may change it.
func (c *Catalogue) JSON() []byte { return c.body.plain }

func newCatalogueView(set *content.Set) catalogueView {
	number := numbersOf(set)
	view := catalogueView{
		Goods: []goodView{}, Buildings: []buildingView{}, Provinces: []provinceView{}, Units: []unitView{},
		Nations: []cultureView{}, Governance: newGovernanceView(set), Carries: map[string]int64{},
	}
	for key, n := range set.Nations.All() {
		nation := cultureView{key, n.Culture, string(n.Capital), []string{}, n.Minor}
		for _, p := range n.Provinces {
			nation.Provinces = append(nation.Provinces, string(p))
		}
		view.Nations = append(view.Nations, nation)
	}
	for key, g := range set.Goods.All() {
		view.Goods = append(view.Goods, goodView{namedView{key, g.Name}, number("liquidation_price_" + key)})
	}
	for key, b := range set.Buildings.All() {
		building := buildingView{
			namedView: namedView{key, b.Name}, Minutes: b.BuildTime, Upkeep: b.Upkeep, Work: []workView{},
			Cost: append([]amountView{{"", b.Cost.Money}}, viewIngredients(b.Cost.Goods)...),
		}
		for _, e := range b.Extracts {
			building.Work = append(building.Work, workView{
				Inputs: []amountView{}, Outputs: viewIngredients([]content.Ingredient{e.Ingredient}), Labour: e.Labour,
			})
		}
		for _, r := range b.Recipes {
			building.Work = append(building.Work, workView{viewIngredients(r.Inputs), viewIngredients(r.Outputs), r.Labour})
		}
		view.Buildings = append(view.Buildings, building)
	}
	for key, p := range set.Map.All() {
		if p.Type == content.ProvinceLand {
			view.Provinces = append(view.Provinces, provinceView{namedView{key, p.Name}, p.Culture})
		}
	}
	view.Movement = newMovementView(set)
	for key, u := range set.Units.All() {
		unit := unitView{
			namedView: namedView{key, u.Name}, Class: u.Class, Upkeep: u.Upkeep, Food: u.Food,
			Supplies: viewIngredients(u.Supplies), Requires: []string{},
		}
		for _, t := range u.Requires {
			unit.Requires = append(unit.Requires, string(t))
		}
		view.Units = append(view.Units, unit)
		if u.Carries > 0 {
			view.Carries[key] = u.Carries
		}
	}
	view.War = newWarView(set)
	view.Diplomacy = newDiplomacyView(set)
	view.Conference = newConferenceView(set)
	view.Congress = newCongressView(set)
	view.Minor = newMinorView(set)
	view.Techs = newTechViews(set)
	view.Events = newEventViews(set)
	view.Calendar = newCalendarView()
	artisan, master := economy.TrainingCosts(set)
	view.ArtisanCost, view.MasterCost = viewCost(artisan), viewCost(master)
	survey, minutes := economy.SurveyCost(set)
	view.SurveyCost, view.SurveyMinutes = viewCost(survey), minutes
	move, minutes := economy.CapitalMoveCost(set)
	view.CapitalMoveCost, view.CapitalMoveMinutes = viewCost(move), minutes
	return view
}

func newTechViews(set *content.Set) []techView {
	views := []techView{}
	for key, t := range set.Techs.All() {
		value, _ := set.Balance.Get(content.TechValuePrefix + key)
		tech := techView{
			namedView: namedView{key, t.Name}, Branch: t.Branch, Year: t.AvailableFrom, Points: value.Value,
			Needs: []string{}, Effects: []effectView{},
		}
		for _, p := range t.Prerequisites {
			tech.Needs = append(tech.Needs, string(p))
		}
		for _, e := range t.Effects {
			tech.Effects = append(tech.Effects, effectView{
				Kind: e.Kind, Unit: string(e.Unit), Building: string(e.Building), Number: string(e.Number),
				Good: string(e.Good), Class: e.Class, Stat: e.Stat, Percent: e.Percent,
			})
		}
		views = append(views, tech)
	}
	return views
}

func newEventViews(set *content.Set) []historyView {
	effects := func(list []content.Effect) []eventEffectView {
		views := make([]eventEffectView, 0, len(list))
		for _, e := range list {
			points, _ := set.Balance.Get("relation_" + e.Cause)
			views = append(views, eventEffectView{
				Kind: e.Kind, Nation: string(e.Nation), Other: string(e.Other), Points: points.Value, Good: string(e.Good),
				Percent: e.Percent, Amount: e.Amount + e.Money, Unit: string(e.Unit), Province: string(e.Province), Count: e.Count,
			})
		}
		return views
	}
	views := []historyView{}
	for key, e := range set.Events.All() {
		event := historyView{
			namedView: namedView{key, e.Name}, Text: e.Text, Sources: e.Sources, Explanation: e.Explanation,
			Effects: effects(e.Effects), Choices: []choiceView{},
		}
		for _, c := range e.Choices {
			event.Choices = append(event.Choices, choiceView{namedView{c.Key, c.Name}, effects(c.Effects)})
		}
		views = append(views, event)
	}
	return views
}

// numbersOf reads balance numbers that a match cannot start without.
func numbersOf(set *content.Set) func(key string) int64 {
	return func(key string) int64 {
		n, _ := set.Balance.Get(key)
		return n.Value
	}
}

func newWarView(set *content.Set) warView {
	number := numbersOf(set)
	return warView{
		Relation:               number("relation_war_declared"),
		RelationNoCause:        number("relation_war_without_cause"),
		ReputationNoCause:      number("reputation_war_without_cause"),
		UnrestNoCause:          number("war_without_cause_unrest"),
		RelationTreatyBroken:   number("relation_treaty_broken"),
		ReputationTreatyBroken: number("reputation_treaty_broken"),
	}
}

func newDiplomacyView(set *content.Set) diplomacyView {
	number := numbersOf(set)
	return diplomacyView{
		RelationMinimum:         number("relation_minimum"),
		RelationMaximum:         number("relation_maximum"),
		ReputationStart:         number("reputation_start"),
		ReputationMaximum:       number("reputation_maximum"),
		ProposalHours:           number("treaty_proposal_hours"),
		ProposalsMaximum:        number("treaty_proposals_maximum"),
		PairMaximum:             number("treaty_pair_maximum"),
		TermsMaximum:            number("treaty_terms_maximum"),
		PaymentHoursMaximum:     number("treaty_payment_hours_maximum"),
		AgreementHoursMinimum:   number("treaty_agreement_hours_minimum"),
		AgreementHoursMaximum:   number("treaty_agreement_hours_maximum"),
		IntervalHoursMaximum:    number("treaty_schedule_interval_hours_maximum"),
		InstalmentsMaximum:      number("treaty_schedule_instalments_maximum"),
		ScheduleHoursMaximum:    number("treaty_schedule_hours_maximum"),
		RepaymentPercentMaximum: number("treaty_loan_repayment_percent_maximum"),
		LoansMaximum:            number("treaty_loans_maximum"),
		LateHours:               number("treaty_late_hours"),
		TruceHours:              number("truce_hours"),
		TributePercentMaximum:   number("vassal_tribute_percent_maximum"),
		AnnexationHours:         number("vassal_annexation_hours"),
		RelationCallRefused:     number("relation_call_refused"),
		ReputationCallRefused:   number("reputation_call_refused"),
		RelationCallHonoured:    number("relation_call_honoured"),
		ReputationCallHonoured:  number("reputation_call_honoured"),
		MessageMaximum:          chat.MaxLength,
	}
}

func newConferenceView(set *content.Set) conferenceView {
	number := numbersOf(set)
	return conferenceView{
		PointsMaximum:    number("war_points_maximum"),
		PointsTown:       number("war_points_town"),
		PointsCapital:    number("war_points_capital"),
		BalanceMinimum:   number("conference_balance_minimum"),
		Hours:            number("conference_hours"),
		RefusedHours:     number("conference_refused_hours"),
		ProvincesMaximum: number("conference_provinces_maximum"),
		CostProvince:     number("conference_cost_province"),
		CostCapital:      number("conference_cost_capital"),
		CostHeldPercent:  number("conference_cost_held_percent"),
		MoneyPerPoint:    number("conference_money_ducats") * 1000,
	}
}

func newCongressView(set *content.Set) congressView {
	number := numbersOf(set)
	return congressView{
		Years:          number("congress_years"),
		VoteYears:      number("congress_vote_years"),
		NationsMinimum: number("congress_nations_minimum"),
		VotesMinimum:   number("congress_weight_minimum"),
		ClaimPercent:   number("congress_claim_percent"),
		Condemned:      number("reputation_condemned"),
	}
}

func newMinorView(set *content.Set) minorView {
	number := numbersOf(set)
	return minorView{
		Joins:           number("minor_favour_joins"),
		SubsidyPerPoint: number("minor_favour_subsidy_ducats"),
		SubsidyMaximum:  number("minor_favour_subsidy_ducats") * number("minor_favour_subsidy_maximum"),
		TradePerPoint:   number("minor_favour_trade_ducats"),
		Decay:           number("minor_favour_decay"),
		Conquest:        number("minor_favour_conquest"),
		Reputation:      number("minor_suitor_reputation"),
	}
}

func newGovernanceView(set *content.Set) governanceView {
	number := numbersOf(set)
	return governanceView{
		LoadPerProvince:            number("load_per_province"),
		LoadPerPopulation:          number("load_per_population"),
		LoadDistanceHexes:          number("load_distance_hexes"),
		LoadNewProvince:            number("load_new_province"),
		LoadForeignCulture:         number("load_foreign_culture"),
		CapacityPerSeat:            number("capacity_per_governor_seat"),
		TaxEfficiencyMinimum:       number("tax_efficiency_minimum_percent"),
		OverextensionPerUnrest:     number("overextension_per_unrest"),
		OverextensionPerUpkeep:     number("overextension_per_upkeep_percent"),
		UnrestRebellion:            number("unrest_rebellion"),
		StartPopulationPerProvince: number("start_population_province"),
	}
}

// newCalendarView covers the lengths that the lobby offers.
func newCalendarView() calendarView {
	view := calendarView{FirstYear: content.FirstYear, YearTicks: map[string]int64{}}
	for _, days := range []int64{0, 7, 14, 30} {
		c, _ := calendar.New(days) // These are all possible.
		view.YearTicks[strconv.FormatInt(days, 10)] = int64(c.YearLength())
	}
	return view
}

func newMovementView(set *content.Set) movementView {
	// A match cannot start with costs that are wrong, so there is nothing to report here.
	land, sea, _ := military.TerrainCosts(set)
	view := movementView{
		LandCosts: land[:], SeaCosts: sea[:], Ships: []string{},
		UnitsPerOrder: military.MaxUnitsPerOrder, WaypointsPerOrder: military.MaxWaypoints,
	}
	for key, u := range set.Units.All() {
		if u.Naval() {
			view.Ships = append(view.Ships, key)
		}
	}
	return view
}

func viewIngredients(list []content.Ingredient) []amountView {
	views := make([]amountView, 0, len(list))
	for _, i := range list {
		views = append(views, amountView{string(i.Good), i.Amount})
	}
	return views
}

func viewCost(list []economy.Amount) []amountView {
	views := make([]amountView, 0, len(list))
	for _, a := range list {
		good := string(a.Asset)
		if a.Asset == economy.Money {
			good = ""
		}
		views = append(views, amountView{good, int64(a.Amount)})
	}
	return views
}
