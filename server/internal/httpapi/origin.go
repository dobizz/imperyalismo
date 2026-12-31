package httpapi

import (
	"net/http"
	"strings"
)

// requireOrigin refuses requests that could change something unless they come from a page of the
// game. Browsers always send Origin with such requests and pages cannot forge it, so another site
// cannot act with a player's cookie. SameSite cookies alone do not stop pages on a sibling domain.
// Payment providers and agents are no browsers and send no Origin; see isWebhook and isAgents.
func requireOrigin(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if isWebhook(r.URL.Path) || isAgents(r.URL.Path) {
				break
			}
			if sent := r.Header.Values("Origin"); len(sent) != 1 || sent[0] != origin {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"foreign_origin"}`))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// isWebhook reports whether a path receives notifications from a payment provider. Its handler must
// check a signature and must never look at cookies.
func isWebhook(path string) bool {
	provider, ok := strings.CutPrefix(path, "/api/billing/webhooks/")
	return ok && provider != "" && !strings.Contains(provider, "/")
}

// isAgents reports whether a path is the one where AI agents connect. Its handler must check an access token and the Origin, if
// there is one, and must never look at cookies.
func isAgents(path string) bool { return path == "/mcp" }
