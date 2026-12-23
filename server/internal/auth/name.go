package auth

import (
	_ "embed" // for the blocked words
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// The database checks the same limits.
	minNameLength = 3
	maxNameLength = 24
	// maxBody is far more than any request to this package needs.
	maxBody = 4 << 10
)

// namePattern keeps to the letters that everyone can type and tell apart. The database can then
// settle which names look alike. Separators stand alone between letters or digits.
var namePattern = regexp.MustCompile(`^[A-Za-z0-9]+([ _-][A-Za-z0-9]+)*$`)

//go:embed blocked_names.txt
var blockedNames string

var blockedParts, blockedAnywhere = parseBlocked(blockedNames)

func parseBlocked(list string) (parts map[string]bool, anywhere []string) {
	parts = map[string]bool{}
	for line := range strings.Lines(list) {
		word := strings.TrimSpace(line)
		if word == "" || strings.HasPrefix(word, "#") {
			continue
		}
		if inside, ok := strings.CutPrefix(word, "*"); ok {
			anywhere = append(anywhere, fold(inside))
		} else {
			parts[fold(word)] = true
		}
	}
	return parts, anywhere
}

var lookalikes = strings.NewReplacer("0", "o", "1", "i", "l", "i", "3", "e", "4", "a", "5", "s", "7", "t")

// fold gives words that look alike the same form. Everything that the database's index on names
// treats as equal must also be equal here, or "Admln" could pass for staff.
func fold(word string) string { return lookalikes.Replace(strings.ToLower(word)) }

func isBlocked(name string) bool {
	parts := strings.FieldsFunc(fold(name), func(r rune) bool {
		return strings.ContainsRune(" _-", r)
	})
	whole := strings.Join(parts, "")
	return slices.ContainsFunc(append(parts, whole), func(part string) bool { return blockedParts[part] }) ||
		slices.ContainsFunc(blockedAnywhere, func(word string) bool { return strings.Contains(whole, word) })
}

// checkName returns why a display name is not allowed, or "".
func checkName(name string) string {
	switch length := utf8.RuneCountInString(name); {
	case length < minNameLength:
		return "name_too_short"
	case length > maxNameLength:
		return "name_too_long"
	case !namePattern.MatchString(name):
		return "name_characters"
	case isBlocked(name):
		return "name_blocked"
	}
	return ""
}

// setName gives the player a display name.
func (a *Auth) setName(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	name := strings.TrimSpace(body.Name)
	if reason := checkName(name); reason != "" {
		writeError(w, http.StatusUnprocessableEntity, reason)
		return
	}
	switch err := a.store.SetDisplayName(r.Context(), user.ID, name); {
	case errors.Is(err, store.ErrNameTaken):
		writeError(w, http.StatusConflict, "name_taken")
	case err != nil:
		a.internalError(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// readJSON reads the body of a request, or answers it and returns false.
func readJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(into); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return false
	}
	return true
}
