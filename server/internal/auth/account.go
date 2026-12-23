package auth

import (
	"net/http"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// deleteWord is what a player types to confirm that the account should go.
const deleteWord = "DELETE"

// exportAccount sends the player a file with everything stored about them.
func (a *Auth) exportAccount(w http.ResponseWriter, r *http.Request, user store.User) {
	document, err := a.store.ExportUser(r.Context(), user.ID)
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="imperyalismo-account.json"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(document)
}

// deleteAccount removes the player for ever, and with that ends the sessions in every browser. The
// request must repeat the word that the player typed, so a single wrong click cannot do it.
func (a *Auth) deleteAccount(w http.ResponseWriter, r *http.Request, user store.User) {
	var body struct {
		Confirm string `json:"confirm"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Confirm != deleteWord {
		writeError(w, http.StatusUnprocessableEntity, "not_confirmed")
		return
	}
	if err := a.store.DeleteUser(r.Context(), user.ID); err != nil {
		a.internalError(w, r, err)
		return
	}
	a.signedOut(w, r)
}
