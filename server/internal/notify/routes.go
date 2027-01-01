package notify

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const maxBody = 4 << 10

// Routes are how players choose their alerts.
type Routes struct {
	store  settingsStore
	login  *auth.Auth
	logger *slog.Logger
	// sends is false on a server without a mail server.
	sends bool
	now   func() time.Time
}

type settingsStore interface {
	AlertSettings(ctx context.Context, user store.UserID) (store.AlertSettings, error)
	SaveAlertSettings(ctx context.Context, user store.UserID, a store.AlertSettings) error
	StopAlertEmails(ctx context.Context, token string) error
}

// NewRoutes returns the routes. sendsEmail says whether this server can send any.
func NewRoutes(s settingsStore, login *auth.Auth, sendsEmail bool, logger *slog.Logger) *Routes {
	return &Routes{store: s, login: login, logger: logger, sends: sendsEmail, now: time.Now}
}

// Register adds the routes.
func (h *Routes) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/account/alerts", h.login.RequireUser(h.read))
	mux.HandleFunc("PUT /api/account/alerts", h.login.RequireUser(h.save))
	// The secret from an email stands for the player here, so this never looks at cookies.
	mux.HandleFunc("POST /api/alerts/stop", h.stop)
}

type quietView struct {
	From  string `json:"from"`
	Until string `json:"until"`
}

// settingsView is what a client gets and sends. The last two fields are only for the client.
type settingsView struct {
	Email   []string `json:"email"`
	Browser []string `json:"browser"`
	// Quiet is null without quiet hours.
	Quiet    *quietView `json:"quiet"`
	TimeZone string     `json:"time_zone"`

	QuietSeconds int64 `json:"quiet_seconds"`
	SendsEmail   bool  `json:"sends_email"`
}

func (h *Routes) read(w http.ResponseWriter, r *http.Request, user store.User) {
	a, err := h.store.AlertSettings(r.Context(), user.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	view := settingsView{
		Email: append([]string{}, a.Email...), Browser: append([]string{}, a.Browser...), TimeZone: a.TimeZone,
		// Rounded up, so that whoever waits so long is not too early.
		QuietSeconds: int64((quietFor(a, h.now()) + time.Second - 1) / time.Second), SendsEmail: h.sends,
	}
	if q := a.Quiet; q != nil {
		view.Quiet = &quietView{From: clockText(q.From), Until: clockText(q.Until)}
	}
	answer(w, http.StatusOK, view)
}

func (h *Routes) save(w http.ResponseWriter, r *http.Request, user store.User) {
	var view settingsView
	if !readJSON(w, r, &view) {
		return
	}
	a := store.AlertSettings{Email: view.Email, Browser: view.Browser, TimeZone: view.TimeZone}
	valid := true
	if q := view.Quiet; q != nil {
		from, okFrom := clockMinutes(q.From)
		until, okUntil := clockMinutes(q.Until)
		a.Quiet, valid = &store.QuietHours{From: from, Until: until}, okFrom && okUntil
	}
	a, err := check(a)
	if err != nil || !valid {
		answer(w, http.StatusUnprocessableEntity, map[string]string{"error": "invalid_settings"})
		return
	}
	if err := h.store.SaveAlertSettings(r.Context(), user.ID, a); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// stop turns off all emails for whoever has the secret of the player.
func (h *Routes) stop(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	switch err := h.store.StopAlertEmails(r.Context(), body.Token); {
	case errors.Is(err, store.ErrNotFound):
		answer(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	case err != nil:
		h.fail(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Routes) fail(w http.ResponseWriter, r *http.Request, err error) {
	telemetry.LogFailure(r.Context(), h.logger, "request failed", err)
	answer(w, http.StatusInternalServerError, map[string]string{"error": "internal"})
}

var clockFormat = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])$`)

// clockMinutes reads a time of the day such as "22:30".
func clockMinutes(text string) (int, bool) {
	parts := clockFormat.FindStringSubmatch(text)
	if parts == nil {
		return 0, false
	}
	hours, _ := strconv.Atoi(parts[1])
	minutes, _ := strconv.Atoi(parts[2])
	return hours*60 + minutes, true
}

func clockText(minutes int) string {
	return time.Date(2000, 1, 1, 0, minutes, 0, 0, time.UTC).Format("15:04")
}

func readJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(value) != nil {
		answer(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return false
	}
	return true
}

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
