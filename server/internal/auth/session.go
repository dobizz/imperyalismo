package auth

import (
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// UserHandler answers a request from a signed-in player.
type UserHandler func(w http.ResponseWriter, r *http.Request, user store.User)

// SessionHandler answers a request from a signed-in player and also gets the hash of the session token,
// which [store.Store.SessionUser] takes. Use it for something that must end with the session.
type SessionHandler func(w http.ResponseWriter, r *http.Request, user store.User, session []byte)

// RequireUser passes on only requests with a live session of an active account, and answers 401 to
// the rest. It asks the database every time, so revoking a session or banning a player takes
// effect at once.
func (a *Auth) RequireUser(next UserHandler) http.HandlerFunc {
	return a.RequireSession(func(w http.ResponseWriter, r *http.Request, user store.User, _ []byte) { next(w, r, user) })
}

// RequireSession works like [Auth.RequireUser] and also passes on which session it is.
func (a *Auth) RequireSession(next SessionHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := a.user(r)
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusUnauthorized, "not_signed_in")
		case err != nil:
			a.internalError(w, r, err)
		default:
			session, _ := a.sessionHash(r) // There is one, or there would be no user.
			next(w, r, user, session)
		}
	}
}

func (a *Auth) user(r *http.Request) (store.User, error) {
	hash, ok := a.sessionHash(r)
	if !ok {
		return store.User{}, store.ErrNotFound
	}
	return a.store.SessionUser(r.Context(), hash, a.now())
}

func (a *Auth) sessionHash(r *http.Request) ([]byte, bool) {
	cookie, err := r.Cookie(a.sessionCookie())
	if err != nil {
		return nil, false
	}
	return hashToken(cookie.Value), true
}

type userView struct {
	// DisplayName is empty until the player has chosen one.
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
}

// currentSession says who is signed in, if anyone. Being signed out is a normal answer here and
// not an error, because the client asks on every visit.
func (a *Auth) currentSession(w http.ResponseWriter, r *http.Request) {
	var answer struct {
		User *userView `json:"user"`
	}
	user, err := a.user(r)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		a.internalError(w, r, err)
		return
	}
	if err == nil {
		answer.User = &userView{DisplayName: user.DisplayName, Email: user.Email}
	}
	writeJSON(w, answer)
}

// logout ends the session. It succeeds without one too, so a client can always reach a clean state.
// The answer says where to go next to sign out of the issuer as well.
func (a *Auth) logout(w http.ResponseWriter, r *http.Request) {
	user, err := a.user(r)
	if err == nil {
		hash, _ := a.sessionHash(r)
		err = a.store.RevokeSession(r.Context(), user.ID, hash, a.now())
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		a.internalError(w, r, err)
		return
	}
	a.signedOut(w, r)
}

// signedOut makes the browser forget its session, and says where to go next.
func (a *Auth) signedOut(w http.ResponseWriter, r *http.Request) {
	a.clearCookie(w, a.sessionCookie())
	next := a.provider.logoutURL(r.Context())
	if next == "" {
		next = "/"
	}
	writeJSON(w, map[string]string{"redirect": next})
}

type sessionView struct {
	// ID is the stored hash. It cannot be used to sign in.
	ID        string    `json:"id"`
	UserAgent string    `json:"user_agent"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Current   bool      `json:"current"`
}

func (a *Auth) listSessions(w http.ResponseWriter, r *http.Request, user store.User) {
	sessions, err := a.store.Sessions(r.Context(), user.ID, a.now())
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	current, _ := a.sessionHash(r)
	views := make([]sessionView, 0, len(sessions))
	for _, s := range sessions {
		views = append(views, sessionView{
			ID:        base64.RawURLEncoding.EncodeToString(s.TokenHash),
			UserAgent: s.UserAgent,
			CreatedAt: s.CreatedAt,
			ExpiresAt: s.ExpiresAt,
			Current:   subtle.ConstantTimeCompare(s.TokenHash, current) == 1,
		})
	}
	writeJSON(w, views)
}

func (a *Auth) revokeSession(w http.ResponseWriter, r *http.Request, user store.User) {
	hash, err := base64.RawURLEncoding.DecodeString(r.PathValue("id"))
	if err == nil {
		err = a.store.RevokeSession(r.Context(), user.ID, hash, a.now())
	} else {
		err = store.ErrNotFound
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case err != nil:
		a.internalError(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *Auth) internalError(w http.ResponseWriter, r *http.Request, err error) {
	a.logger.ErrorContext(r.Context(), "request failed", "error", err)
	writeError(w, http.StatusInternalServerError, "internal")
}
