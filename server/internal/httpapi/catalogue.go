package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// Catalogue serves the public game data that the screens of a match show: names, costs and recipes. It is
// the same for everybody and has nothing from any match.
type Catalogue struct {
	gate Gate
	body []byte
}

// All amounts are in thousandths, and the good of money is empty, as in the game protocol.
type (
	catalogueView struct {
		Goods     []namedView    `json:"goods"`
		Buildings []buildingView `json:"buildings"`
		// Provinces are those on land.
		Provinces []namedView `json:"provinces"`
		// ArtisanCost and MasterCost are what it takes to train one worker.
		ArtisanCost []amountView `json:"artisan_cost"`
		MasterCost  []amountView `json:"master_cost"`
		// SurveyCost is what it takes to survey a province, and SurveyMinutes how long, in economy ticks.
		SurveyCost    []amountView `json:"survey_cost"`
		SurveyMinutes int64        `json:"survey_minutes"`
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
	body, _ := json.Marshal(newCatalogueView(set)) // Strings and numbers never fail.
	return &Catalogue{gate: gate, body: body}
}

// Register implements Routes.
func (c *Catalogue) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/catalogue", c.gate.RequireUser(c.get))
}

func (c *Catalogue) get(w http.ResponseWriter, _ *http.Request, _ store.User) {
	sendJSON(w, http.StatusOK, json.RawMessage(c.body))
}

func newCatalogueView(set *content.Set) catalogueView {
	view := catalogueView{Goods: []namedView{}, Buildings: []buildingView{}, Provinces: []namedView{}}
	for key, g := range set.Goods.All() {
		view.Goods = append(view.Goods, namedView{key, g.Name})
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
			view.Provinces = append(view.Provinces, namedView{key, p.Name})
		}
	}
	artisan, master := economy.TrainingCosts(set)
	view.ArtisanCost, view.MasterCost = viewCost(artisan), viewCost(master)
	survey, minutes := economy.SurveyCost(set)
	view.SurveyCost, view.SurveyMinutes = viewCost(survey), minutes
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
