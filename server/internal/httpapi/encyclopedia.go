package httpapi

import (
	"net/http"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

// Encyclopedia serves what the pages of the encyclopedia show beyond the [Catalogue]: sources, dates, rulers and what
// else content/ says about each nation, good, technology, event and topic. Like the catalogue it is the same for everybody and
// has nothing from any match. It is apart from it because only those who open a page need it.
type Encyclopedia struct {
	gate Gate
	body static
}

type (
	encyclopediaView struct {
		Goods   []goodPage   `json:"goods"`
		Nations []nationPage `json:"nations"`
		Techs   []techPage   `json:"techs"`
		Events  []eventPage  `json:"events"`
		Topics  []topicPage  `json:"topics"`
		// Units have the goods that it takes to recruit one before any technology changes that.
		Units []unitCostView `json:"units"`
	}
	// recordView says how an entry relates to history.
	recordView struct {
		Key     string   `json:"key"`
		Sources []string `json:"sources"`
		// Circa marks an uncertain date.
		Circa bool `json:"circa"`
		// Explanation says where the game differs from history, or is empty.
		Explanation string `json:"explanation"`
	}
	goodPage struct {
		recordView
		// Text is about history, here and below. It is empty if content/ has none.
		Text string `json:"text"`
		Tier string `json:"tier"`
		// Deposit is visible, hidden or empty, and Start staple, speciality or empty.
		Deposit string `json:"deposit"`
		Start   string `json:"start"`
		Luxury  bool   `json:"luxury"`
		// CoinValue is in thousandths of a ducat, or 0.
		CoinValue int64 `json:"coin_value"`
		// Research says that research uses it up.
		Research bool `json:"research"`
		// Regions are where a match may place its deposits. How likely that is, and how many, is left out.
		Regions []regionView `json:"regions"`
	}
	regionView struct {
		recordView
		Name string `json:"name"`
	}
	nationPage struct {
		recordView
		Name      string      `json:"name"`
		Text      string      `json:"text"`
		Minor     bool        `json:"minor"`
		Culture   string      `json:"culture"`
		Capital   string      `json:"capital"`
		Provinces []string    `json:"provinces"`
		Rulers    []rulerView `json:"rulers"`
		HeadStart string      `json:"head_start"`
		Regional  []string    `json:"regional"`
		// Leaning is missing for a minor nation.
		Leaning *leaningView `json:"leaning,omitempty"`
	}
	rulerView struct {
		Name  string `json:"name"`
		Title string `json:"title"`
		From  int64  `json:"from"`
		Circa bool   `json:"circa"`
	}
	leaningView struct {
		Kind    string   `json:"kind"`
		Reason  string   `json:"reason"`
		Sources []string `json:"sources"`
	}
	techPage struct {
		recordView
		Text string `json:"text"`
		// Common says that every nation knows it at the start.
		Common bool `json:"common"`
	}
	// eventPage has what the catalogue lacks. Its text and sources are there. Both leave out the conditions.
	eventPage struct {
		Key     string   `json:"key"`
		Circa   bool     `json:"circa"`
		From    int64    `json:"from"`
		To      int64    `json:"to"`
		Actors  []string `json:"actors"`
		Default string   `json:"default"`
		Hours   int64    `json:"hours"`
		// Times is how often it can happen in a match, and EveryYears the shortest time between two, or 0.
		Times      int64 `json:"times"`
		EveryYears int64 `json:"every_years"`
	}
	topicPage struct {
		recordView
		Name string `json:"name"`
		Text string `json:"text"`
	}
	unitCostView struct {
		Key  string       `json:"key"`
		Cost []amountView `json:"cost"`
	}
)

// NewEncyclopedia returns the route of the encyclopedia.
func NewEncyclopedia(set *content.Set, gate Gate) *Encyclopedia {
	return &Encyclopedia{gate: gate, body: newStatic(newEncyclopediaView(set))}
}

// Register implements Routes.
func (e *Encyclopedia) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/encyclopedia", e.gate.RequireUser(e.body.serve))
}

func newEncyclopediaView(set *content.Set) encyclopediaView {
	view := encyclopediaView{
		Goods: []goodPage{}, Nations: []nationPage{}, Techs: []techPage{}, Events: []eventPage{}, Topics: []topicPage{},
		Units: []unitCostView{},
	}
	regions := map[string][]regionView{}
	for key, r := range set.Deposits.All() {
		// A region of weight 0 says that the good was never there.
		if r.Weight > 0 || r.Max > 0 {
			regions[string(r.Good)] = append(regions[string(r.Good)], regionView{newRecord(key, r.Sources, r.Accuracy), r.Name})
		}
	}
	for key, g := range set.Goods.All() {
		research, _ := set.Balance.Get("research_" + key + "_per_value")
		view.Goods = append(view.Goods, goodPage{
			recordView: newRecord(key, g.Sources, g.Accuracy), Text: g.Text, Tier: g.Tier, Deposit: g.Deposit, Start: g.Start,
			Luxury: g.Luxury, CoinValue: g.CoinValue, Research: research.Value > 0, Regions: orEmpty(regions[key]),
		})
	}
	for key, n := range set.Nations.All() {
		nation := nationPage{
			recordView: newRecord(key, n.Sources, n.Accuracy), Name: n.Name, Text: n.Text, Minor: n.Minor, Culture: n.Culture,
			Capital: string(n.Capital), Provinces: keysOf(n.Provinces), Rulers: []rulerView{},
			HeadStart: string(n.HeadStart), Regional: keysOf(n.Regional),
		}
		for _, r := range n.Rulers {
			nation.Rulers = append(nation.Rulers, rulerView(r))
		}
		if l := n.Leaning; l.Kind != "" {
			nation.Leaning = &leaningView{l.Kind, l.Reason, orEmpty(l.Sources)}
		}
		view.Nations = append(view.Nations, nation)
	}
	for key, t := range set.Techs.All() {
		view.Techs = append(view.Techs, techPage{newRecord(key, t.Sources, t.Accuracy), t.Text, t.Common})
	}
	for key, e := range set.Events.All() {
		view.Events = append(view.Events, eventPage{
			Key: key, Circa: e.Circa, From: e.Window.From, To: e.Window.To, Actors: keysOf(e.Actors),
			Default: e.Default, Hours: e.TimeoutHours, Times: max(e.Times, 1), EveryYears: e.EveryYears,
		})
	}
	for key, t := range set.Topics.All() {
		view.Topics = append(view.Topics, topicPage{newRecord(key, t.Sources, t.Accuracy), t.Name, t.Text})
	}
	for key, u := range set.Units.All() {
		view.Units = append(view.Units, unitCostView{key, viewIngredients(u.Cost.Goods)})
	}
	return view
}

func newRecord(key string, sources []string, a content.Accuracy) recordView {
	return recordView{key, orEmpty(sources), a.Circa, a.Explanation}
}

// orEmpty returns a list that is never null in JSON.
func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

func keysOf[Ref ~string](refs []Ref) []string {
	keys := make([]string, 0, len(refs))
	for _, r := range refs {
		keys = append(keys, string(r))
	}
	return keys
}
