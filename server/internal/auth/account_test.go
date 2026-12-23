package auth

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

func TestExportAccount(t *testing.T) {
	t.Parallel()
	b := newGame(t, "https://play.example").browser()
	b.wantStatus("signed out", http.MethodGet, "/api/account/export", http.StatusUnauthorized)
	b.signIn()
	res := b.wantStatus("export", http.MethodGet, "/api/account/export", http.StatusOK)
	if h := res.Header; h.Get("Content-Type") != "application/json" || h.Get("Cache-Control") != "no-store" ||
		!strings.HasPrefix(h.Get("Content-Disposition"), "attachment;") {
		t.Errorf("headers = %v", h)
	}
	document, err := io.ReadAll(res.Body)
	if err != nil || !json.Valid(document) || !strings.Contains(string(document), "alice@example.com") {
		t.Errorf("export = %s, %v", document, err)
	}
	if strings.Contains(string(document), "token_hash") {
		t.Error("the export has session hashes")
	}
}

func TestDeleteAccount(t *testing.T) {
	t.Parallel()
	g := newGame(t, "https://play.example")
	laptop, phone := g.browser(), g.browser()
	const target, confirmed = "/api/account/delete", `{"confirm":"DELETE"}`
	laptop.wantAnswer("signed out", http.MethodPost, target, confirmed, http.StatusUnauthorized, "not_signed_in")
	laptop.signIn()
	phone.signIn()
	laptop.wantAnswer("no confirmation", http.MethodPost, target, `{}`, http.StatusUnprocessableEntity, "not_confirmed")
	laptop.wantAnswer("wrong confirmation", http.MethodPost, target, `{"confirm":"yes"}`, http.StatusUnprocessableEntity, "not_confirmed")
	laptop.wantAnswer("no body", http.MethodPost, target, "", http.StatusBadRequest, "bad_request")
	phone.wantStatus("still there", http.MethodGet, "/api/auth/sessions", http.StatusOK)

	token := laptop.cookies["__Host-session"]
	res := laptop.send(http.MethodPost, target, confirmed)
	var next struct{ Redirect string }
	if err := json.NewDecoder(res.Body).Decode(&next); err != nil || !strings.HasPrefix(next.Redirect, g.issuer.URL+"/logout?") {
		t.Errorf("answer = %d %+v, %v", res.StatusCode, next, err)
	}
	if _, kept := laptop.cookies["__Host-session"]; kept {
		t.Error("the session cookie was kept")
	}
	laptop.cookies["__Host-session"] = token
	laptop.wantStatus("old cookie", http.MethodGet, "/api/auth/sessions", http.StatusUnauthorized)
	phone.wantStatus("another browser", http.MethodGet, "/api/auth/sessions", http.StatusUnauthorized)
	phone.signIn()
	if n := len(phone.sessions()); n != 1 {
		t.Errorf("the new account has %d sessions, want 1", n)
	}
}

func TestAccountReportsDatabaseErrors(t *testing.T) {
	t.Parallel()
	g := newGame(t, "https://play.example")
	// The account can disappear between the check of the session and the work.
	for path, handler := range map[string]UserHandler{"/export": g.auth.exportAccount, "/delete": g.auth.deleteAccount} {
		g.mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			handler(w, r, store.User{ID: "00000000-0000-4000-8000-000000000000"})
		})
		g.browser().wantAnswer(path, http.MethodPost, path, `{"confirm":"DELETE"}`, http.StatusInternalServerError, "internal")
	}
}
