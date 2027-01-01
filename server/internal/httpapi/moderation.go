package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/chat"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const (
	// maxTextBody is the largest request body with a text of a report, a sanction or an appeal, in bytes.
	maxTextBody = 16 << 10
	// maxReviewed is how many signals one request can mark, which is as many as a case shows.
	maxReviewed = 100
	// maxSanctionDays is the longest that a sanction with an end lasts.
	maxSanctionDays = 365
)

// AccountGate lets signed-in players through, and to some routes also those whom a sanction bars.
type AccountGate interface {
	Gate
	RequireAccount(next auth.UserHandler) http.HandlerFunc
}

// Moderation serves reports, the sanctions of a player and their appeals, and the tools of moderators under /api/admin/. See
// "Moderation" in docs/design/anti-cheat.md. What a moderator may see is decided in store/moderation.go, for all routes alike.
type Moderation struct {
	store  *store.Store
	gate   AccountGate
	logger *slog.Logger
	admin  *http.ServeMux
}

type moderatorKey struct{}

// moderatorHandler answers a request of a moderator.
type moderatorHandler func(w http.ResponseWriter, r *http.Request, moderator store.UserID)

// NewModeration returns the routes.
func NewModeration(s *store.Store, gate AccountGate, logger *slog.Logger) *Moderation {
	h := &Moderation{store: s, gate: gate, logger: logger, admin: http.NewServeMux()}
	for pattern, handler := range h.tools() {
		h.admin.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			moderator, _ := r.Context().Value(moderatorKey{}).(store.UserID)
			for _, name := range []string{"account", "id"} { // PostgreSQL would refuse anything else with an error.
				if value := r.PathValue(name); value != "" && !lobby.ValidID(value) {
					h.fail(w, r, store.ErrNotFound)
					return
				}
			}
			handler(w, r, moderator)
		})
	}
	h.admin.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { h.fail(w, r, store.ErrNotFound) })
	return h
}

// tools are all routes for moderators. The test of the seat goes through this list, so a new one must be in the test as well.
func (h *Moderation) tools() map[string]moderatorHandler {
	return map[string]moderatorHandler{
		"GET /api/admin/cases":                                  h.cases,
		"POST /api/admin/accounts/find":                         h.find,
		"GET /api/admin/cases/{account}":                        h.openCase,
		"GET /api/admin/cases/{account}/matches/{id}":           h.evidence,
		"POST /api/admin/cases/{account}/sanctions":             h.issue,
		"POST /api/admin/cases/{account}/sanctions/{id}/lift":   h.lift,
		"POST /api/admin/cases/{account}/reports/{id}/decision": h.decideReport,
		"POST /api/admin/cases/{account}/signals/review":        h.review,
		"POST /api/admin/cases/{account}/appeals/{id}/decision": h.decideAppeal,
	}
}

// Register implements Routes.
func (h *Moderation) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/matches/{id}/reports", h.gate.RequireUser(h.report))
	mux.HandleFunc("GET /api/account/sanctions", h.gate.RequireAccount(h.ownSanctions))
	mux.HandleFunc("POST /api/account/sanctions/{id}/appeal", h.gate.RequireAccount(h.appeal))
	// One door for all of it: whoever is no moderator gets the same answer whether or not there is something behind it.
	mux.HandleFunc("GET /api/admin/", h.gate.RequireUser(h.enter))
	mux.HandleFunc("POST /api/admin/", h.gate.RequireUser(h.enter))
}

func (h *Moderation) enter(w http.ResponseWriter, r *http.Request, user store.User) {
	if !user.IsModerator() {
		h.fail(w, r, store.ErrNotFound)
		return
	}
	h.admin.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), moderatorKey{}, user.ID)))
}

func (h *Moderation) fail(w http.ResponseWriter, r *http.Request, err error) {
	for _, known := range []struct {
		err    error
		status int
		code   string
	}{
		{store.ErrNotFound, http.StatusNotFound, "not_found"},
		{store.ErrTooManyReports, http.StatusTooManyRequests, "too_many_reports"},
		{store.ErrAlreadyReported, http.StatusConflict, "already_reported"},
		{store.ErrSeatChanged, http.StatusConflict, "seat_changed"},
		{store.ErrNotInForce, http.StatusConflict, "not_in_force"},
		{store.ErrAppealed, http.StatusConflict, "already_appealed"},
		{store.ErrOwnReport, http.StatusConflict, "own_report"},
		{store.ErrOwnSanction, http.StatusConflict, "own_sanction"},
		{store.ErrDecided, http.StatusConflict, "already_decided"},
	} {
		if errors.Is(err, known.err) {
			sendError(w, known.status, known.code)
			return
		}
	}
	telemetry.LogFailure(r.Context(), h.logger, "request failed", err)
	sendError(w, http.StatusInternalServerError, "internal")
}

// done answers a change that has nothing to tell.
func (h *Moderation) done(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Moderation) report(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct {
		Seat int `json:"seat_no"`
		// Player is the name of the player who is meant, or null if they have none.
		Player  *string `json:"player"`
		Reason  string  `json:"reason"`
		Details string  `json:"details"`
	}
	if !readJSONUpTo(w, r, maxTextBody, &body) {
		return
	}
	if !lobby.ValidID(r.PathValue("id")) {
		h.fail(w, r, store.ErrNotFound)
		return
	}
	if !slices.Contains([]string{"cheating", "abuse", "name", "other"}, body.Reason) {
		sendError(w, http.StatusUnprocessableEntity, "invalid_reason")
		return
	}
	details := ""
	if body.Details != "" {
		var err error
		if details, err = chat.CleanUpTo(body.Details, store.MaxModerationText); err != nil {
			sendError(w, http.StatusUnprocessableEntity, "invalid_text")
			return
		}
	}
	name := ""
	if body.Player != nil {
		name = *body.Player
	}
	h.done(w, r, h.store.Report(r.Context(), store.NewReport{
		Reporter: user.ID, Match: store.MatchID(r.PathValue("id")), Seat: body.Seat, Name: name, Reason: body.Reason, Details: details,
	}))
}

type ownSanctionView struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	Reason   string     `json:"reason"`
	StartsAt time.Time  `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
	LiftedAt *time.Time `json:"lifted_at"`
	InForce  bool       `json:"in_force"`
	// Appeal is "open", "granted", "rejected", or null without one.
	Appeal *string `json:"appeal"`
}

func (h *Moderation) ownSanctions(w http.ResponseWriter, r *http.Request, user store.User) {
	list, err := h.store.SanctionsOf(r.Context(), user.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	views := []ownSanctionView{}
	for _, x := range list {
		views = append(views, ownSanctionView{x.ID, x.Kind, x.Reason, x.StartsAt, x.EndsAt, x.LiftedAt, x.InForce, orNull(x.Appeal)})
	}
	sendJSON(w, http.StatusOK, map[string]any{"sanctions": views})
}

func (h *Moderation) appeal(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct {
		Text string `json:"text"`
	}
	if !readJSONUpTo(w, r, maxTextBody, &body) {
		return
	}
	text, err := chat.CleanUpTo(body.Text, store.MaxModerationText)
	if err != nil {
		sendError(w, http.StatusUnprocessableEntity, "invalid_text")
		return
	}
	if !lobby.ValidID(r.PathValue("id")) {
		h.fail(w, r, store.ErrNotFound)
		return
	}
	h.done(w, r, h.store.Appeal(r.Context(), user.ID, r.PathValue("id"), text))
}

type caseSummaryView struct {
	Account store.UserID `json:"account"`
	Name    *string      `json:"name"`
	Reports int          `json:"reports"`
	Signals int          `json:"signals"`
	Weight  int          `json:"weight"`
	Appeals int          `json:"appeals"`
	Since   time.Time    `json:"since"`
}

func (h *Moderation) cases(w http.ResponseWriter, r *http.Request, moderator store.UserID) {
	list, err := h.store.OpenCases(r.Context(), moderator)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	views := []caseSummaryView{}
	for _, x := range list {
		views = append(views, caseSummaryView{x.Account, orNull(x.Name), x.Reports, x.Signals, x.Weight, x.Appeals, x.Since})
	}
	sendJSON(w, http.StatusOK, map[string]any{"cases": views})
}

// find changes nothing but the audit trail. It is a POST so that the name is in no address and no log.
func (h *Moderation) find(w http.ResponseWriter, r *http.Request, moderator store.UserID) {
	var body struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	name, err := chat.Clean(body.Name) // PostgreSQL refuses some characters.
	if err != nil {
		h.fail(w, r, store.ErrNotFound)
		return
	}
	account, err := h.store.FindAccount(r.Context(), moderator, name)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	sendJSON(w, http.StatusOK, map[string]store.UserID{"account": account})
}

type matchRefView struct {
	ID     store.MatchID `json:"id"`
	Name   string        `json:"name"`
	Status string        `json:"status"`
}

type reportView struct {
	ID        string        `json:"id"`
	Reason    string        `json:"reason"`
	Details   string        `json:"details"`
	Status    string        `json:"status"`
	CreatedAt time.Time     `json:"created_at"`
	Reporter  *string       `json:"reporter"`
	Own       bool          `json:"own"`
	Match     *matchRefView `json:"match"`
}

type signalView struct {
	ID        string          `json:"id"`
	Kind      string          `json:"kind"`
	Weight    int             `json:"weight"`
	Evidence  json.RawMessage `json:"evidence"`
	CreatedAt time.Time       `json:"created_at"`
	Reviewed  bool            `json:"reviewed"`
	Match     *matchRefView   `json:"match"`
}

type appealView struct {
	ID        string     `json:"id"`
	Text      string     `json:"text"`
	Status    string     `json:"status"`
	CreatedAt *time.Time `json:"created_at"`
	DecidedAt *time.Time `json:"decided_at"`
}

type sanctionView struct {
	ID       string      `json:"id"`
	Kind     string      `json:"kind"`
	Reason   string      `json:"reason"`
	StartsAt time.Time   `json:"starts_at"`
	EndsAt   *time.Time  `json:"ends_at"`
	LiftedAt *time.Time  `json:"lifted_at"`
	InForce  bool        `json:"in_force"`
	IssuedBy *string     `json:"issued_by"`
	Own      bool        `json:"own"`
	Appeal   *appealView `json:"appeal"`
}

type auditView struct {
	Action    string          `json:"action"`
	Actor     *string         `json:"actor"`
	Details   json.RawMessage `json:"details"`
	CreatedAt time.Time       `json:"created_at"`
}

type caseView struct {
	Account   store.UserID   `json:"account"`
	Name      *string        `json:"name"`
	Status    string         `json:"status"`
	CreatedAt time.Time      `json:"created_at"`
	Reports   []reportView   `json:"reports"`
	Signals   []signalView   `json:"signals"`
	Sanctions []sanctionView `json:"sanctions"`
	History   []auditView    `json:"history"`
}

func viewMatchRef(m store.MatchRef) *matchRefView {
	if m.ID == "" {
		return nil
	}
	return &matchRefView{m.ID, m.Name, m.Status}
}

func (h *Moderation) openCase(w http.ResponseWriter, r *http.Request, moderator store.UserID) {
	c, err := h.store.Case(r.Context(), moderator, store.UserID(r.PathValue("account")))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	view := caseView{
		Account: c.Account, Name: orNull(c.Name), Status: c.Status, CreatedAt: c.CreatedAt,
		Reports: []reportView{}, Signals: []signalView{}, Sanctions: []sanctionView{}, History: []auditView{},
	}
	for _, x := range c.Reports {
		view.Reports = append(view.Reports, reportView{x.ID, x.Reason, x.Details, x.Status, x.CreatedAt, orNull(x.Reporter), x.Own, viewMatchRef(x.Match)})
	}
	for _, x := range c.Signals {
		view.Signals = append(view.Signals, signalView{x.ID, x.Kind, x.Weight, x.Evidence, x.CreatedAt, x.Reviewed, viewMatchRef(x.Match)})
	}
	for _, x := range c.Sanctions {
		one := sanctionView{x.ID, x.Kind, x.Reason, x.StartsAt, x.EndsAt, x.LiftedAt, x.InForce, orNull(x.IssuedBy), x.Own, nil}
		if x.Appeal.ID != "" {
			one.Appeal = &appealView{x.Appeal.ID, x.Appeal.Text, x.Appeal.Status, x.Appeal.CreatedAt, x.Appeal.DecidedAt}
		}
		view.Sanctions = append(view.Sanctions, one)
	}
	for _, x := range c.History {
		view.History = append(view.History, auditView{x.Action, orNull(x.Actor), x.Details, x.CreatedAt})
	}
	sendJSON(w, http.StatusOK, view)
}

type commandCountView struct {
	Source    string    `json:"source"`
	Count     int       `json:"count"`
	FirstTick int64     `json:"first_tick"`
	LastTick  int64     `json:"last_tick"`
	FirstAt   time.Time `json:"first_at"`
	LastAt    time.Time `json:"last_at"`
}

type chatLineView struct {
	// Private says that the message was only for a player who has reported this one.
	Private bool      `json:"private"`
	Text    string    `json:"text"`
	SentAt  time.Time `json:"sent_at"`
}

type evidenceView struct {
	Match matchRefView `json:"match"`
	Tick  int64        `json:"tick"`
	// LogGone says that commands, hashes and chat were removed long after the end.
	LogGone  bool               `json:"log_gone"`
	Seat     *int               `json:"seat_no"`
	Nation   *string            `json:"nation"`
	Hashes   int                `json:"hashes"`
	Commands []commandCountView `json:"commands"`
	Chat     []chatLineView     `json:"chat"`
}

func (h *Moderation) evidence(w http.ResponseWriter, r *http.Request, moderator store.UserID) {
	e, err := h.store.Evidence(r.Context(), moderator, store.UserID(r.PathValue("account")), store.MatchID(r.PathValue("id")))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	view := evidenceView{
		Match: matchRefView(e.Match), Tick: e.Tick, LogGone: e.LogGone, Seat: orNull(e.Seat), Nation: orNull(e.Nation), Hashes: e.Hashes,
		Commands: []commandCountView{}, Chat: []chatLineView{},
	}
	for _, x := range e.Commands {
		view.Commands = append(view.Commands, commandCountView(x))
	}
	for _, x := range e.Chat {
		view.Chat = append(view.Chat, chatLineView{x.Recipient != 0, x.Body, x.SentAt})
	}
	sendJSON(w, http.StatusOK, view)
}

func (h *Moderation) issue(w http.ResponseWriter, r *http.Request, moderator store.UserID) {
	var body struct {
		Kind   string `json:"kind"`
		Reason string `json:"reason"`
		// Days is null for a sanction without an end.
		Days *int `json:"days"`
	}
	if !readJSONUpTo(w, r, maxTextBody, &body) {
		return
	}
	reason, err := chat.CleanUpTo(body.Reason, store.MaxModerationText)
	if err != nil {
		sendError(w, http.StatusUnprocessableEntity, "invalid_text")
		return
	}
	if !validLength(body.Kind, body.Days) {
		sendError(w, http.StatusUnprocessableEntity, "invalid_sanction")
		return
	}
	n := store.NewSanction{Kind: body.Kind, Reason: reason}
	if body.Days != nil {
		n.Days = *body.Days
	}
	h.done(w, r, h.store.IssueSanction(r.Context(), moderator, store.UserID(r.PathValue("account")), n))
}

// validLength checks the kind of a sanction and how long it lasts. A suspension without an end is a ban, and a ban has none. A
// warning has no length either.
func validLength(kind string, days *int) bool {
	if days != nil && (*days < 1 || *days > maxSanctionDays) {
		return false
	}
	switch kind {
	case store.SanctionWarning, store.SanctionBan:
		return days == nil
	case store.SanctionSuspension:
		return days != nil
	case store.SanctionUnranked, store.SanctionChatMute:
		return true
	}
	return false
}

// lift needs no body and ignores one.
func (h *Moderation) lift(w http.ResponseWriter, r *http.Request, moderator store.UserID) {
	h.done(w, r, h.store.LiftSanction(r.Context(), moderator, store.UserID(r.PathValue("account")), r.PathValue("id")))
}

func (h *Moderation) decideReport(w http.ResponseWriter, r *http.Request, moderator store.UserID) {
	var body struct {
		Actioned *bool `json:"actioned"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Actioned == nil {
		sendError(w, http.StatusBadRequest, "bad_request")
		return
	}
	h.done(w, r, h.store.DecideReport(r.Context(), moderator, store.UserID(r.PathValue("account")), r.PathValue("id"), *body.Actioned))
}

func (h *Moderation) review(w http.ResponseWriter, r *http.Request, moderator store.UserID) {
	var body struct {
		Signals []string `json:"signals"`
	}
	if !readJSONUpTo(w, r, maxTextBody, &body) {
		return
	}
	if len(body.Signals) == 0 || len(body.Signals) > maxReviewed || slices.ContainsFunc(body.Signals, func(id string) bool { return !lobby.ValidID(id) }) {
		sendError(w, http.StatusBadRequest, "bad_request")
		return
	}
	h.done(w, r, h.store.ReviewSignals(r.Context(), moderator, store.UserID(r.PathValue("account")), body.Signals))
}

func (h *Moderation) decideAppeal(w http.ResponseWriter, r *http.Request, moderator store.UserID) {
	var body struct {
		Granted *bool `json:"granted"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Granted == nil {
		sendError(w, http.StatusBadRequest, "bad_request")
		return
	}
	h.done(w, r, h.store.DecideAppeal(r.Context(), moderator, store.UserID(r.PathValue("account")), r.PathValue("id"), *body.Granted))
}
