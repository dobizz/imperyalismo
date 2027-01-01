package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// gateFor lets everybody or nobody in.
type gateFor bool

func (open gateFor) RequireUser(next auth.UserHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !open {
			sendError(w, http.StatusUnauthorized, "not_signed_in")
			return
		}
		next(w, r, store.User{})
	}
}

func getCatalogue(t *testing.T, set *content.Set, open gateFor) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/catalogue", nil)
	NewHandler(nil, testOrigin, NewCatalogue(set, open)).ServeHTTP(rec, r)
	return rec
}

// contentOfTheGame loads content/.
func contentOfTheGame(t *testing.T) *content.Set {
	t.Helper()
	root, err := os.OpenRoot("../../../content")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	set, err := content.Load(root.FS())
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestCatalogue(t *testing.T) {
	t.Parallel()
	set := contentOfTheGame(t)
	if rec := getCatalogue(t, set, false); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a session: %d", rec.Code)
	}
	rec := getCatalogue(t, set, true)
	var got catalogueView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d, %v", rec.Code, err)
	}
	t.Logf("%d bytes", rec.Body.Len())
	building := func(key string) buildingView {
		i := slices.IndexFunc(got.Buildings, func(b buildingView) bool { return b.Key == key })
		if i < 0 {
			t.Fatalf("no building %s", key)
		}
		return got.Buildings[i]
	}
	farm, _ := set.Buildings.Get("grain_farm")
	if want := (buildingView{
		namedView: namedView{"grain_farm", farm.Name}, Minutes: farm.BuildTime, Upkeep: farm.Upkeep,
		Cost: []amountView{{"", farm.Cost.Money}, {"timber", farm.Cost.Goods[0].Amount}},
		Work: []workView{{[]amountView{}, []amountView{{"grain", farm.Extracts[0].Amount}}, farm.Extracts[0].Labour}},
	}); !reflect.DeepEqual(building("grain_farm"), want) {
		t.Errorf("farm = %+v\nwant   %+v", building("grain_farm"), want)
	}
	mill, _ := set.Buildings.Get("sawmill")
	if work := building("sawmill").Work; len(work) != 1 || work[0].Inputs[0] != (amountView{"timber", mill.Recipes[0].Inputs[0].Amount}) {
		t.Errorf("sawmill works %+v", work)
	}
	paper, _ := set.Balance.Get("training_master_paper")
	if len(got.MasterCost) != 2 || got.MasterCost[0].Good != "" || got.MasterCost[1] != (amountView{"paper", paper.Value}) || len(got.ArtisanCost) != 2 {
		t.Errorf("training costs %+v and %+v", got.ArtisanCost, got.MasterCost)
	}
	money, _ := set.Balance.Get("survey_money")
	ticks, _ := set.Balance.Get("survey_ticks")
	if !slices.Equal(got.SurveyCost, []amountView{{"", money.Value}}) || got.SurveyMinutes != ticks.Value {
		t.Errorf("a survey costs %+v and takes %d minutes", got.SurveyCost, got.SurveyMinutes)
	}
	money, _ = set.Balance.Get("capital_move_money")
	ticks, _ = set.Balance.Get("capital_move_ticks")
	if !slices.Equal(got.CapitalMoveCost, []amountView{{"", money.Value}}) || got.CapitalMoveMinutes != ticks.Value {
		t.Errorf("moving a capital costs %+v and takes %d minutes", got.CapitalMoveCost, got.CapitalMoveMinutes)
	}
	land := 0
	for _, p := range set.Map.All() {
		if p.Type == content.ProvinceLand {
			land++
		}
	}
	if len(got.Provinces) != land {
		t.Errorf("%d provinces, want %d", len(got.Provinces), land)
	}
	checkGoods(t, set, got)
	checkGovernance(t, set, got)
	checkEvents(t, set, got)
	move := got.Movement
	galleys := slices.Contains(move.Ships, "galleys")
	if len(move.LandCosts) != world.TerrainCount || len(move.SeaCosts) != world.TerrainCount || !galleys ||
		slices.Contains(move.Ships, "pikemen") || move.LandCosts[world.Plains] != 100 || move.LandCosts[world.Ocean] != 0 ||
		move.SeaCosts[world.Ocean] != 100 || move.SeaCosts[world.UnknownTerrain] != 150 || move.UnitsPerOrder != 400 || move.WaypointsPerOrder != 8 {
		t.Errorf("movement = %+v", move)
	}
	merchants, _ := set.Units.Get("merchant_ships")
	if _, has := got.Carries["galleys"]; has || got.Carries["merchant_ships"] != merchants.Carries {
		t.Errorf("ships carry %v", got.Carries)
	}
	guns := got.Units[slices.IndexFunc(got.Units, func(u unitView) bool { return u.Key == "arquebusiers" })]
	if want, _ := set.Units.Get("arquebusiers"); !reflect.DeepEqual(guns, unitView{
		namedView: namedView{"arquebusiers", want.Name}, Class: "ranged", Upkeep: want.Upkeep, Food: want.Food,
		Supplies: []amountView{{"gunpowder", want.Supplies[0].Amount}}, Requires: []string{"gunpowder"},
	}) {
		t.Errorf("arquebusiers = %+v", guns)
	}
	if got.War != (warView{-80, -100, -15, 10, -60, -20}) {
		t.Errorf("war = %+v", got.War)
	}
	if got.Diplomacy != (diplomacyView{-200, 200, 70, 100, 24, 10, 10, 8, 168, 24, 720, 168, 48, 720, 200, 5, 24, 48, 30, 72, -50, -15, 30, 5, 500}) {
		t.Errorf("diplomacy = %+v", got.Diplomacy)
	}
	if got.Conference != (conferenceView{100, 10, 30, 10, 24, 24, 10, 20, 60, 50, 100_000}) {
		t.Errorf("conference = %+v", got.Conference)
	}
	if got.Congress != (congressView{25, 15, 3, 10, 25, -20}) {
		t.Errorf("congress = %+v", got.Congress)
	}
	if got.Minor != (minorView{100, 50, 200, 100, 1, 20, 40}) {
		t.Errorf("minor = %+v", got.Minor)
	}
	checkTechs(t, set, got)
}

// checkGoods compares the goods. Each has the price that the scores and a liquidation use.
func checkGoods(t *testing.T, set *content.Set, got catalogueView) {
	t.Helper()
	want := []goodView{}
	for key, g := range set.Goods.All() {
		price, ok := set.Balance.Get("liquidation_price_" + key)
		if !ok || price.Value <= 0 {
			t.Errorf("%s has no reference price", key)
		}
		want = append(want, goodView{namedView{key, g.Name}, price.Value})
	}
	if !slices.Equal(got.Goods, want) {
		t.Errorf("goods = %+v\nwant    %+v", got.Goods, want)
	}
}

func checkGovernance(t *testing.T, set *content.Set, got catalogueView) {
	t.Helper()
	want := governanceView{
		LoadPerProvince: 10, LoadPerPopulation: 1, LoadDistanceHexes: 5, LoadNewProvince: 10, LoadForeignCulture: 5,
		CapacityPerSeat: 25, TaxEfficiencyMinimum: 20, OverextensionPerUnrest: 10, OverextensionPerUpkeep: 2,
		UnrestRebellion: 100, StartPopulationPerProvince: 4000,
	}
	if got.Governance != want {
		t.Errorf("governance = %+v", got.Governance)
	}
	graz, _ := set.Map.Get("graz")
	if i := slices.IndexFunc(got.Provinces, func(p provinceView) bool { return p.Key == "graz" }); i < 0 ||
		got.Provinces[i].Culture == "" || got.Provinces[i].Culture != graz.Culture {
		t.Errorf("no culture of graz")
	}
	england, _ := set.Nations.Get("england")
	if i := slices.IndexFunc(got.Nations, func(n cultureView) bool { return n.Key == "england" }); i < 0 ||
		england.Culture == "" || got.Nations[i].Culture != england.Culture || got.Nations[i].Capital != string(england.Capital) ||
		len(got.Nations[i].Provinces) != len(england.Provinces) || !slices.Contains(got.Nations[i].Provinces, got.Nations[i].Capital) {
		t.Errorf("nations = %+v", got.Nations)
	}
	for _, n := range got.Nations {
		if want, _ := set.Nations.Get(n.Key); n.Minor != want.Minor {
			t.Errorf("%s is a minor nation: %t", n.Key, n.Minor)
		}
	}
}

func checkTechs(t *testing.T, set *content.Set, got catalogueView) {
	t.Helper()
	count := 0
	for range set.Techs.All() {
		count++
	}
	if len(got.Techs) != count {
		t.Fatalf("%d technologies, want %d", len(got.Techs), count)
	}
	i := slices.IndexFunc(got.Techs, func(v techView) bool { return v.Key == "ocean_going_caravel" })
	if i < 0 {
		t.Fatal("no caravel")
	}
	caravel, _ := set.Techs.Get("ocean_going_caravel")
	points, _ := set.Balance.Get("tech_value_ocean_going_caravel")
	v := got.Techs[i]
	if v.Name != caravel.Name || v.Branch != "seafaring" || v.Year != caravel.AvailableFrom || v.Points != points.Value ||
		!slices.Equal(v.Needs, []string{"boat_building"}) || len(v.Effects) != len(caravel.Effects) ||
		v.Effects[0] != (effectView{Kind: "unit", Class: "transport", Stat: "speed", Percent: caravel.Effects[0].Percent}) {
		t.Errorf("caravel = %+v", v)
	}
	want := calendarView{FirstYear: 1500, YearTicks: map[string]int64{"0": 43200, "7": 10080, "14": 20160, "30": 43200}}
	if !reflect.DeepEqual(got.Calendar, want) {
		t.Errorf("calendar = %+v", got.Calendar)
	}
}

// checkEvents compares the historical events. A player reads whatever may happen, but not under which conditions.
func checkEvents(t *testing.T, set *content.Set, got catalogueView) {
	t.Helper()
	events := 0
	for range set.Events.All() {
		events++
	}
	if len(got.Events) != events {
		t.Errorf("%d events, want %d", len(got.Events), events)
	}
	at := slices.IndexFunc(got.Events, func(e historyView) bool { return e.Key == "thirty_years_war" })
	war, _ := set.Events.Get("thirty_years_war")
	embargo, _ := set.Balance.Get("relation_embargo")
	gift, _ := set.Balance.Get("relation_gift")
	want := historyView{
		namedView: namedView{war.Key, war.Name}, Text: war.Text, Sources: war.Sources,
		Effects: []eventEffectView{
			{Kind: "lose_good", Nation: "austria", Good: "grain", Percent: 15},
			{Kind: "lose_good", Nation: "denmark", Good: "grain", Percent: 10},
		},
		Choices: []choiceView{
			{namedView{"crush_the_revolt", war.Choices[0].Name}, []eventEffectView{
				{Kind: "relation", Nation: "austria", Other: "denmark", Points: embargo.Value},
				{Kind: "units", Nation: "austria", Unit: "pikemen", Province: "vienna", Count: 2},
			}},
			{namedView{"keep_the_promise", war.Choices[1].Name}, []eventEffectView{
				{Kind: "relation", Nation: "austria", Other: "denmark", Points: gift.Value},
			}},
		},
	}
	if !reflect.DeepEqual(got.Events[at], want) {
		t.Errorf("event = %+v\nwant    %+v", got.Events[at], want)
	}
	for _, e := range got.Events {
		event, _ := set.Events.Get(e.Key)
		if event.Ahistorical != (e.Explanation != "") {
			t.Errorf("%s does not say where the game differs from history", e.Key)
		}
		for i, c := range event.Choices {
			for j, effect := range c.Effects {
				if effect.Kind == content.EffectTransferMoney && (e.Choices[i].Effects[j].Amount != effect.Money || e.Choices[i].Effects[j].Good != "") {
					t.Errorf("%s: %+v, want %d money", e.Key, e.Choices[i].Effects[j], effect.Money)
				}
			}
		}
	}
}
