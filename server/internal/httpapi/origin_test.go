package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

type changeRoute struct{}

func (changeRoute) Register(mux *http.ServeMux) {
	mux.HandleFunc("/change", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
}

func TestOrigin(t *testing.T) {
	const game = "https://play.example"
	origins := []struct {
		name    string
		headers []string
		allowed bool
	}{
		{"own", []string{game}, true},
		{"missing", nil, false},
		{"empty", []string{""}, false},
		{"null", []string{"null"}, false},
		{"another site", []string{"https://evil.example"}, false},
		{"plain http", []string{"http://play.example"}, false},
		{"another port", []string{game + ":8443"}, false},
		{"subdomain", []string{"https://x.play.example"}, false},
		{"longer name", []string{game + ".evil.example"}, false},
		{"two", []string{game, "https://evil.example"}, false},
	}
	methods := map[string]bool{ // true if the method can change something
		http.MethodGet: false, http.MethodHead: false, http.MethodOptions: false,
		http.MethodPost: true, http.MethodPut: true, http.MethodPatch: true, http.MethodDelete: true, "INVENTED": true,
	}
	handler := NewHandler(nil, game, changeRoute{})
	for method, changes := range methods {
		for _, o := range origins {
			r := httptest.NewRequestWithContext(t.Context(), method, "/change", nil)
			r.Header["Origin"] = o.headers
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, r)
			want := http.StatusNoContent
			if changes && !o.allowed {
				want = http.StatusForbidden
			}
			if rec.Code != want {
				t.Errorf("%s with %s origin: status = %d, want %d", method, o.name, rec.Code, want)
			}
		}
	}
}

func TestOnlyWebhooksAndAgentsNeedNoOrigin(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/billing/webhooks/paypal": true, "/api/billing/webhooks/": false, "/api/billing/webhooks": false,
		"/api/billing/webhooks/paypal/x": false, "/api/billing/webhooks/../checkouts": false,
		"/api/billing/checkouts": false, "/x/api/billing/webhooks/paypal": false,
		"/mcp": true, "/mcp/": false, "/mcp/x": false, "/x/mcp": false, "/MCP": false,
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
		r.URL.Path = path
		rec := httptest.NewRecorder()
		NewHandler(nil, "https://play.example").ServeHTTP(rec, r)
		if got := rec.Code != http.StatusForbidden; got != want {
			t.Errorf("%s answered %d, want let in = %v", path, rec.Code, want)
		}
	}
}
