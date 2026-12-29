package httpapi

import (
	"net/http"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// matchResults is all that is told about a match that is over. It names no units, no provinces but claimed ones, and
// nothing that was secret, except the scores and how each nation lost.
type matchResults struct {
	ID   store.MatchID `json:"id"`
	Name string        `json:"name"`
	// DurationDays is null for a match without an end.
	DurationDays *int `json:"duration_days"`
	// EndedBy is "time", "last_nation" or "nobody".
	EndedBy string `json:"ended_by"`
	EndTick int64  `json:"end_tick"`
	// Winner is the number of a seat, or null.
	Winner *int `json:"winner"`
	// Ranking has the best seat first.
	Ranking []rankView  `json:"ranking"`
	Events  []eventView `json:"events"`
	Days    []dayView   `json:"days"`
}

type rankView struct {
	// Rank is null for a player whom a sanction has taken out of the ranking. The others keep theirs.
	Rank *int `json:"rank"`
	No   int  `json:"seat_no"`
	// Player is the display name, or null for a bot, a deleted account or a player who has none.
	Player         *string `json:"player"`
	You            bool    `json:"you"`
	Controller     string  `json:"controller"`
	BotLevel       *string `json:"bot_level"`
	Nation         *string `json:"nation"`
	Economy        int     `json:"economy"`
	Diplomacy      int     `json:"diplomacy"`
	Military       int     `json:"military"`
	Total          int     `json:"total"`
	Elimination    *string `json:"elimination"`
	EliminatedTick *int64  `json:"eliminated_tick"`
}

type eventView struct {
	Tick int64 `json:"tick"`
	// Kind is "annexation", "embargo", "claim" or "condemnation".
	Kind  string `json:"kind"`
	Seat  int    `json:"seat_no"`
	Other int    `json:"other_seat"`
	// Province is null except for a claim.
	Province *string `json:"province"`
}

type dayView struct {
	Tick   int64       `json:"tick"`
	Totals []totalView `json:"totals"`
}

type totalView struct {
	Seat  int `json:"seat_no"`
	Total int `json:"total"`
}

func (h *Matches) results(w http.ResponseWriter, r *http.Request, user store.User) {
	m, results, err := h.lobby.Results(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	sendJSON(w, http.StatusOK, viewResults(m, results, user.ID))
}

func viewResults(m store.Match, r store.Results, viewer store.UserID) matchResults {
	view := matchResults{
		ID: m.ID, Name: m.Name, DurationDays: orNull(m.DurationDays), EndedBy: r.EndedBy, EndTick: r.Tick, Winner: orNull(r.Winner),
		Ranking: []rankView{}, Events: []eventView{}, Days: []dayView{},
	}
	seats := make(map[int]store.Seat, len(m.Seats))
	for _, seat := range m.Seats {
		seats[seat.No] = seat
	}
	for _, x := range r.Ranking {
		seat := seats[x.Seat]
		view.Ranking = append(view.Ranking, rankView{
			Rank: orNull(x.Rank), No: x.Seat, Player: orNull(seat.PlayerName), You: seat.User == viewer, Controller: seat.Controller,
			BotLevel: orNull(seat.BotLevel), Nation: orNull(seat.Nation), Economy: x.Economy, Diplomacy: x.Diplomacy,
			Military: x.Military, Total: x.Economy + x.Diplomacy + x.Military,
			Elimination: orNull(seat.Elimination), EliminatedTick: orNull(seat.EliminatedTick),
		})
	}
	for _, x := range r.Events {
		view.Events = append(view.Events, eventView{x.Tick, x.Kind, x.Seat, x.Other, orNull(x.Province)})
	}
	for _, x := range r.Days {
		if last := len(view.Days) - 1; last < 0 || view.Days[last].Tick != x.Tick {
			view.Days = append(view.Days, dayView{Tick: x.Tick})
		}
		day := &view.Days[len(view.Days)-1]
		day.Totals = append(day.Totals, totalView{x.Seat, x.Total})
	}
	return view
}
