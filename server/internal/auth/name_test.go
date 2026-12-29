package auth

import (
	"net/http"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

func TestCheckName(t *testing.T) {
	for name, want := range map[string]string{
		"Lapulapu": "", "abc": "", "Juan de la Cruz": "", "x-Y_9": "", strings.Repeat("a", 24): "",

		"": "name_too_short", "ab": "name_too_short", "éé": "name_too_short",
		strings.Repeat("a", 25): "name_too_long",

		"José": "name_characters", "Lарu": "name_characters", "a  b": "name_characters", "-abc": "name_characters",
		"abc_": "name_characters", "a\tb": "name_characters", "a\u200bb": "name_characters", "<b>": "name_characters",
		"abc\n": "name_characters",

		"Admin": "name_blocked", "The Admin": "name_blocked", "adm1n": "name_blocked", "ad-min": "name_blocked",
		"Imperyalismo Team": "name_blocked", "xXf_u_c_kXx": "name_blocked", "N4zi": "name_blocked",
		"Admln": "name_blocked", "lmperyalismo Team": "name_blocked", "Imperya1ismo": "name_blocked", "s1ut": "name_blocked",
		// Harmless names that contain a blocked word.
		"Badminton": "", "Grape": "", "Scunthorpe": "", "Modesto": "", "Lila": "", "Adeline": "",
	} {
		if got := checkName(name); got != want {
			t.Errorf("checkName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestParseBlocked(t *testing.T) {
	parts, anywhere := parseBlocked("# note\n\nstaff\n *evil \n")
	if len(parts) != 1 || !parts["staff"] || len(anywhere) != 1 || anywhere[0] != "evii" {
		t.Errorf("parseBlocked() = %v, %v", parts, anywhere)
	}
	// Entries in any other form would never match anything.
	for line := range strings.Lines(blockedNames) {
		word := strings.TrimPrefix(strings.TrimSpace(line), "*")
		if !strings.HasPrefix(word, "#") && strings.Trim(word, "abcdefghijklmnopqrstuvwxyz") != "" {
			t.Errorf("blocked word %q has something other than lowercase letters", word)
		}
	}
}

func TestSetName(t *testing.T) {
	t.Parallel()
	g := newGame(t, "https://play.example")
	alice, bob := g.browser(), g.browser()
	const target = "/api/account/name"
	alice.wantAnswer("signed out", http.MethodPut, target, `{"name":"Lapulapu"}`, http.StatusUnauthorized, "not_signed_in")
	alice.signIn()
	g.issuer.claims = map[string]any{"sub": "bob-id"}
	bob.signIn()

	alice.wantAnswer("valid", http.MethodPut, target, `{"name":" Lapu Lapu "}`, http.StatusNoContent, "")
	alice.wantBody("after choosing", http.MethodGet, "/api/auth/session", `{"user":{"display_name":"Lapu Lapu","email":"alice@example.com","moderator":false}}`)
	for _, c := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"too short", `{"name":"ab"}`, http.StatusUnprocessableEntity, "name_too_short"},
		{"spaces do not count", `{"name":"  a  "}`, http.StatusUnprocessableEntity, "name_too_short"},
		{"blocked", `{"name":"Moderator"}`, http.StatusUnprocessableEntity, "name_blocked"},
		{"taken", `{"name":"Lapu Lapu"}`, http.StatusConflict, "name_taken"},
		{"taken in another case", `{"name":"lapu lapu"}`, http.StatusConflict, "name_taken"},
		{"looks like a taken one", `{"name":"1apu-Iapu"}`, http.StatusConflict, "name_taken"},
		{"no name", `{}`, http.StatusUnprocessableEntity, "name_too_short"},
		{"wrong type", `{"name":5}`, http.StatusBadRequest, "bad_request"},
		{"not JSON", `name=x`, http.StatusBadRequest, "bad_request"},
		{"too large", `{"name":"` + strings.Repeat("a", maxBody) + `"}`, http.StatusBadRequest, "bad_request"},
	} {
		bob.wantAnswer(c.name, http.MethodPut, target, c.body, c.status, c.code)
	}
	bob.wantAnswer("another name", http.MethodPut, target, `{"name":"Magellan"}`, http.StatusNoContent, "")
}

func TestSetNameReportsDatabaseErrors(t *testing.T) {
	t.Parallel()
	g := newGame(t, "https://play.example")
	// The account can disappear between the check of the session and the change.
	g.mux.HandleFunc("PUT /gone", func(w http.ResponseWriter, r *http.Request) {
		g.auth.setName(w, r, store.User{ID: "00000000-0000-4000-8000-000000000000"})
	})
	g.browser().wantAnswer("no such account", http.MethodPut, "/gone", `{"name":"Nobody"}`, http.StatusInternalServerError, "internal")
}
