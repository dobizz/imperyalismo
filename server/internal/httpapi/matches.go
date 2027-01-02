package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

// maxLobbyBody is the largest request body that the lobby reads, in bytes.
const maxLobbyBody = 4 << 10

// Gate lets only signed-in players through.
type Gate interface {
	RequireUser(next auth.UserHandler) http.HandlerFunc
}

// Matches serves the lobby. The endpoints are described in docs/design/architecture.md.
type Matches struct {
	lobby  *lobby.Lobby
	gate   Gate
	logger *slog.Logger
}

// NewMatches returns the routes of the lobby.
func NewMatches(l *lobby.Lobby, gate Gate, logger *slog.Logger) *Matches {
	return &Matches{lobby: l, gate: gate, logger: logger}
}

// Register implements Routes.
func (h *Matches) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/matches", h.gate.RequireUser(h.list))
	mux.HandleFunc("POST /api/matches", h.gate.RequireUser(h.create))
	mux.HandleFunc("GET /api/matches/{id}", h.gate.RequireUser(h.get))
	mux.HandleFunc("GET /api/matches/{id}/results", h.gate.RequireUser(h.results))
	mux.HandleFunc("POST /api/matches/{id}/join", h.gate.RequireUser(h.join))
	mux.HandleFunc("POST /api/matches/tutorial", h.gate.RequireUser(h.tutorial))
	mux.HandleFunc("POST /api/matches/join", h.gate.RequireUser(h.joinByCode))
	mux.HandleFunc("DELETE /api/matches/{id}/seat", h.gate.RequireUser(h.leave))
	mux.HandleFunc("GET /api/nations", h.gate.RequireUser(h.nations))
	mux.HandleFunc("PUT /api/matches/{id}/nation", h.gate.RequireUser(h.pickNation))
	mux.HandleFunc("POST /api/matches/{id}/start", h.gate.RequireUser(h.start))
}

type matchSummary struct {
	ID   store.MatchID `json:"id"`
	Name string        `json:"name"`
	// Host is the host's display name, or null if they have none.
	Host   *string `json:"host"`
	IsHost bool    `json:"is_host"`
	Status string  `json:"status"`
	// DurationDays is null for a match without an end.
	DurationDays *int `json:"duration_days"`
	MaxSeats     int  `json:"max_seats"`
	SeatsTaken   int  `json:"seats_taken"`
	Bots         int  `json:"bots"`
	Private      bool `json:"private"`
	Tutorial     bool `json:"tutorial"`
	// LateJoin says that the match runs, and that one can still join it and take over the nation of a bot.
	LateJoin bool `json:"late_join"`
	// Suspended says that the match stands still since the game was updated, until an operator does something.
	Suspended bool      `json:"suspended"`
	CreatedAt time.Time `json:"created_at"`
}

type matchDetails struct {
	matchSummary
	// Seats is empty for somebody who could join a match that has started: who plays what is for those in it.
	Seats []seatView `json:"seats"`
	// Winner is the number of the seat that has won, or null.
	Winner *int `json:"winner"`
	// EndedBy says why the match is over: "time", "last_nation", "nobody", or null while it goes on.
	EndedBy *string `json:"ended_by"`
	// InviteCode is only for the host of a private match. A tutorial has none to give away.
	InviteCode string `json:"invite_code,omitempty"`
}

type seatView struct {
	No int `json:"seat_no"`
	// Player is the display name, or null for a bot or a player who has none.
	Player     *string `json:"player"`
	You        bool    `json:"you"`
	Controller string  `json:"controller"`
	BotLevel   *string `json:"bot_level"`
	Nation     *string `json:"nation"`
	// Picked says that the player reserved the nation.
	Picked bool `json:"picked"`
	// Agent says that the player lets an AI agent play. It depends only on that, not on whether an agent has ever come.
	Agent bool `json:"agent"`
	// Eliminated says that the nation has lost the game, which everybody in the match may know.
	Eliminated bool `json:"eliminated"`
	// Elimination and EliminatedTick are how and when it lost. They are only for its own player, and null for others.
	Elimination    *string `json:"elimination"`
	EliminatedTick *int64  `json:"eliminated_tick"`
}

// orNull turns a zero value into null.
func orNull[T comparable](value T) *T {
	var zero T
	if value == zero {
		return nil
	}
	return &value
}

func summarize(m store.Match, viewer store.UserID) matchSummary {
	view := matchSummary{
		ID: m.ID, Name: m.Name, IsHost: m.Host == viewer, Status: m.Status, DurationDays: orNull(m.DurationDays),
		MaxSeats: m.MaxSeats, SeatsTaken: len(m.Seats), Private: m.Private, Tutorial: m.Tutorial, LateJoin: !m.Tutorial && m.TakesLateJoins(), Suspended: m.Suspended, CreatedAt: m.CreatedAt,
	}
	if host, ok := m.SeatOf(m.Host); ok && m.Host != "" {
		view.Host = orNull(host.PlayerName)
	}
	for _, seat := range m.Seats {
		if seat.Controller == store.ControllerBot {
			view.Bots++
		}
	}
	return view
}

func summarizeAll(matches []store.Match, viewer store.UserID) []matchSummary {
	views := make([]matchSummary, 0, len(matches))
	for _, m := range matches {
		views = append(views, summarize(m, viewer))
	}
	return views
}

// details needs the numbers of the seats with an agent.
func details(m store.Match, viewer store.UserID, agents []int) matchDetails {
	view := matchDetails{matchSummary: summarize(m, viewer), Seats: make([]seatView, 0, len(m.Seats)), Winner: orNull(m.WinnerSeat), EndedBy: orNull(m.EndedBy)}
	if view.IsHost && !m.Tutorial {
		view.InviteCode = m.InviteCode
	}
	if _, member := m.SeatOf(viewer); !member && m.Status != store.StatusLobby {
		return view
	}
	for _, seat := range m.Seats {
		one := seatView{
			No: seat.No, Player: orNull(seat.PlayerName), You: seat.User == viewer, Controller: seat.Controller,
			BotLevel: orNull(seat.BotLevel), Nation: orNull(seat.Nation), Picked: seat.Picked,
			Agent: slices.Contains(agents, seat.No), Eliminated: seat.Elimination != "",
		}
		if one.You {
			one.Elimination, one.EliminatedTick = orNull(seat.Elimination), orNull(seat.EliminatedTick)
		}
		view.Seats = append(view.Seats, one)
	}
	return view
}

func (h *Matches) list(w http.ResponseWriter, r *http.Request, user store.User) {
	open, mine, finished, err := h.lobby.List(r.Context(), user.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	sendJSON(w, http.StatusOK, map[string][]matchSummary{
		"open": summarizeAll(open, user.ID), "mine": summarizeAll(mine, user.ID), "finished": summarizeAll(finished, user.ID),
	})
}

func (h *Matches) create(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct {
		Name         string   `json:"name"`
		DurationDays *int     `json:"duration_days"`
		MaxSeats     int      `json:"max_seats"`
		Private      bool     `json:"private"`
		Bots         []string `json:"bots"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	settings := lobby.Settings{Name: body.Name, Seats: body.MaxSeats, Private: body.Private, Bots: body.Bots}
	if body.DurationDays != nil {
		if *body.DurationDays == 0 { // Only null means a match without an end.
			h.fail(w, r, lobby.ErrInvalidDuration)
			return
		}
		settings.DurationDays = *body.DurationDays
	}
	m, err := h.lobby.Create(r.Context(), user.ID, settings)
	h.answer(w, r, http.StatusCreated, user, m, err)
}

// tutorial needs no body and ignores one.
func (h *Matches) tutorial(w http.ResponseWriter, r *http.Request, user store.User) {
	m, err := h.lobby.Tutorial(r.Context(), user.ID)
	h.answer(w, r, http.StatusOK, user, m, err)
}

func (h *Matches) get(w http.ResponseWriter, r *http.Request, user store.User) {
	m, err := h.lobby.Match(r.Context(), user.ID, r.PathValue("id"))
	h.answer(w, r, http.StatusOK, user, m, err)
}

func (h *Matches) join(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct {
		InviteCode string `json:"invite_code"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	m, err := h.lobby.Join(r.Context(), user.ID, r.PathValue("id"), body.InviteCode)
	h.answer(w, r, http.StatusOK, user, m, err)
}

func (h *Matches) joinByCode(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct {
		InviteCode string `json:"invite_code"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	m, err := h.lobby.JoinByCode(r.Context(), user.ID, body.InviteCode)
	h.answer(w, r, http.StatusOK, user, m, err)
}

// leave needs no body and ignores one.
func (h *Matches) leave(w http.ResponseWriter, r *http.Request, user store.User) {
	if err := h.lobby.Leave(r.Context(), user.ID, r.PathValue("id")); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type nationView struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

func (h *Matches) nations(w http.ResponseWriter, _ *http.Request, _ store.User) {
	list := func(nations []lobby.Nation) []nationView {
		views := []nationView{}
		for _, n := range nations {
			views = append(views, nationView(n))
		}
		return views
	}
	sendJSON(w, http.StatusOK, map[string][]nationView{"nations": list(h.lobby.Nations()), "minor": list(h.lobby.MinorNations())})
}

func (h *Matches) pickNation(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct {
		Nation string `json:"nation"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	m, err := h.lobby.PickNation(r.Context(), user.ID, r.PathValue("id"), body.Nation)
	h.answer(w, r, http.StatusOK, user, m, err)
}

// start needs no body and ignores one.
func (h *Matches) start(w http.ResponseWriter, r *http.Request, user store.User) {
	m, err := h.lobby.Start(r.Context(), user.ID, r.PathValue("id"))
	h.answer(w, r, http.StatusOK, user, m, err)
}

// answer sends the match, or the error if there is one.
func (h *Matches) answer(w http.ResponseWriter, r *http.Request, status int, user store.User, m store.Match, err error) {
	var agents []int
	if err == nil {
		agents, err = h.lobby.SeatsWithAgents(r.Context(), m.ID)
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	sendJSON(w, status, details(m, user.ID, agents))
}

// refusalStatus is the status of each refusal that is not a conflict with the state of the match.
var refusalStatus = map[lobby.Refusal]int{
	lobby.ErrInvalidName:     http.StatusBadRequest,
	lobby.ErrInvalidDuration: http.StatusBadRequest,
	lobby.ErrInvalidSeats:    http.StatusBadRequest,
	lobby.ErrInvalidBots:     http.StatusBadRequest,
	lobby.ErrUnknownNation:   http.StatusBadRequest,
	lobby.ErrPremiumRequired: http.StatusForbidden,
	lobby.ErrNotHost:         http.StatusForbidden,
	lobby.ErrTooFewNations:   http.StatusServiceUnavailable,
}

func (h *Matches) fail(w http.ResponseWriter, r *http.Request, err error) {
	var refusal lobby.Refusal
	switch {
	case errors.Is(err, store.ErrNotFound):
		sendError(w, http.StatusNotFound, "not_found")
	case errors.As(err, &refusal):
		status, ok := refusalStatus[refusal]
		if !ok {
			status = http.StatusConflict
		}
		sendError(w, status, string(refusal))
	default:
		telemetry.LogFailure(r.Context(), h.logger, "request failed", err)
		sendError(w, http.StatusInternalServerError, "internal")
	}
}

// readJSON reads the only JSON value in a request body. If that fails it answers and returns false.
func readJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	return readJSONUpTo(w, r, maxLobbyBody, into)
}

func readJSONUpTo(w http.ResponseWriter, r *http.Request, limit int64, into any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(into)
	if err == nil {
		if _, err = decoder.Token(); errors.Is(err, io.EOF) {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		sendError(w, http.StatusRequestEntityTooLarge, "too_large")
	} else {
		sendError(w, http.StatusBadRequest, "bad_request")
	}
	return false
}

func sendJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func sendError(w http.ResponseWriter, status int, code string) {
	sendJSON(w, status, map[string]string{"error": code})
}
