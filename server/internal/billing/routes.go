package billing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/auth"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const (
	maxOrderBytes = 4 << 10
	// maxEventBytes is far above the few kilobytes of real notifications.
	maxEventBytes = 256 << 10
	// readTimeout is how long a sender may take to deliver a body.
	readTimeout = 10 * time.Second
	// workTimeout limits everything done for one request. It is shorter than retryAfter.
	workTimeout = time.Minute
)

// Routes is the HTTP side of a Service.
type Routes struct {
	service *Service
	login   *auth.Auth
}

// NewRoutes returns the routes of s. Only players signed in at login can buy. Those whom a sanction bars can still see and
// cancel what they pay for.
func NewRoutes(s *Service, login *auth.Auth) *Routes { return &Routes{service: s, login: login} }

// Register adds the routes.
func (h *Routes) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/billing/store", h.login.RequireAccount(h.overview))
	mux.HandleFunc("POST /api/billing/checkouts", h.login.RequireUser(h.start))
	mux.HandleFunc("POST /api/billing/checkouts/{id}/cancel", h.login.RequireAccount(h.cancel))
	// httpapi lets these in without the Origin of the game. They never look at cookies.
	mux.HandleFunc("POST /api/billing/webhooks/{provider}", h.notify)
}

// start answers with the page where the player pays. The client names a product and a provider;
// everything else about the sale is ours.
func (h *Routes) start(w http.ResponseWriter, r *http.Request, user store.User) {
	var order struct {
		Product  string `json:"product"`
		Provider string `json:"provider"`
	}
	body, err := readBody(w, r, maxOrderBytes)
	if err != nil || json.Unmarshal(body, &order) != nil {
		answer(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), workTimeout)
	defer cancel()
	url, err := h.service.Start(ctx, user.ID, order.Provider, order.Product)
	switch {
	case errors.Is(err, ErrNotForSale):
		answer(w, http.StatusNotFound, map[string]string{"error": "not_for_sale"})
	case errors.Is(err, ErrAlreadyOwned):
		answer(w, http.StatusConflict, map[string]string{"error": "already_owned"})
	case errors.Is(err, ErrPending):
		answer(w, http.StatusConflict, map[string]string{"error": "payment_pending"})
	case errors.Is(err, ErrCovered):
		answer(w, http.StatusConflict, map[string]string{"error": "already_covered"})
	case errors.Is(err, ErrClosed):
		answer(w, http.StatusServiceUnavailable, map[string]string{"error": "payments_off"})
	case err != nil:
		telemetry.LogFailure(ctx, h.service.Logger, "checkout not started", err)
		answer(w, http.StatusBadGateway, map[string]string{"error": "unavailable"})
	default:
		answer(w, http.StatusCreated, map[string]string{"url": url})
	}
}

// overview answers with everything that the pages of the store show.
func (h *Routes) overview(w http.ResponseWriter, r *http.Request, user store.User) {
	overview, err := h.service.Overview(r.Context(), user.ID)
	if err != nil {
		telemetry.LogFailure(r.Context(), h.service.Logger, "store not shown", err)
		answer(w, http.StatusInternalServerError, map[string]string{"error": "internal"})
		return
	}
	answer(w, http.StatusOK, overview)
}

// cancel ends a subscription, and answers with what the pages show then. A subscription of somebody else and one that does not
// exist give the same answer.
func (h *Routes) cancel(w http.ResponseWriter, r *http.Request, user store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), workTimeout)
	defer cancel()
	err := h.service.Cancel(ctx, user.ID, r.PathValue("id"))
	switch {
	case errors.Is(err, store.ErrNotFound):
		answer(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	case errors.Is(err, ErrClosed):
		answer(w, http.StatusServiceUnavailable, map[string]string{"error": "payments_off"})
	case err != nil:
		telemetry.LogFailure(ctx, h.service.Logger, "subscription not cancelled", err)
		answer(w, http.StatusBadGateway, map[string]string{"error": "unavailable"})
	default:
		h.overview(w, r, user)
	}
}

// notify receives a notification from a provider. Any answer but 2xx makes the provider try again.
func (h *Routes) notify(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(w, r, maxEventBytes)
	if err != nil {
		answer(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), workTimeout)
	defer cancel()
	err = h.service.Notify(ctx, r.PathValue("provider"), r.Header, body)
	switch {
	case errors.Is(err, ErrUnknownProvider):
		answer(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	case errors.Is(err, ErrForged):
		h.service.Logger.WarnContext(ctx, "payment notification refused", "error", err)
		answer(w, http.StatusBadRequest, map[string]string{"error": "not_genuine"})
	case err != nil:
		telemetry.LogFailure(ctx, h.service.Logger, "payment notification not processed", err)
		answer(w, http.StatusServiceUnavailable, map[string]string{"error": "unavailable"})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	// Not every ResponseWriter can do this, for example in tests. The size limit always holds.
	control := http.NewResponseController(w)
	_ = control.SetReadDeadline(time.Now().Add(readTimeout))
	// Lifted again, because the server ends a request whose connection times out.
	defer func() { _ = control.SetReadDeadline(time.Time{}) }()
	return io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
}

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
